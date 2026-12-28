package ovirt

import (
	"errors"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ovirt/terraform-provider-ovirt/internal/autoscaling"
)

func testAccAutoscalingClient(t *testing.T) *autoscaling.Client {
	t.Helper()
	testAccConnection(t)
	return testAccProviderContext.autoscaling
}

func testAccCheckAutoscalingDestroy(t *testing.T) resource.TestCheckFunc {
	collections := map[string]string{
		"ovirt_autoscaling_group":               "groups",
		"ovirt_autoscaling_policy":              "policies",
		"ovirt_autoscaling_cluster_profile":     "cluster-profiles",
		"ovirt_autoscaling_lifecycle_hook":      "lifecycle-hooks",
		"ovirt_autoscaling_notification_target": "notification-targets",
		"ovirt_launch_template":                 "launch-templates",
	}
	return func(s *terraform.State) error {
		client := testAccAutoscalingClient(t)
		for _, rs := range s.RootModule().Resources {
			collection, ok := collections[rs.Type]
			if !ok {
				continue
			}
			if _, err := client.Get(t.Context(), collection, rs.Primary.ID); !errors.Is(err, autoscaling.ErrNotFound) {
				return fmt.Errorf("%s %s is still there: %v", rs.Type, rs.Primary.ID, err)
			}
		}
		return nil
	}
}

// Everything that needs no instances: the group has none.
func TestAccOvirtAutoscaling_basic(t *testing.T) {
	testAccSkipUnlessSet(t, envTestAutoscaling)
	o := testAccFindObjects(t)
	name := testAccName("asg")
	config := func(suffix, version, group, rest string) string {
		return fmt.Sprintf(`
resource "ovirt_autoscaling_cluster_profile" "c" {
  cpu_max = 77
  ram_max = 77
}

resource "ovirt_launch_template" "t" {
  name        = "%[1]s-%[2]s"
  template_id = "%[3]s"
  %[4]s
}

resource "ovirt_autoscaling_group" "g" {
  name                    = "%[1]s-%[2]s"
  naming_template         = "%[1]s"
  launch_template_id      = ovirt_launch_template.t.id
  launch_template_version = ovirt_launch_template.t.latest_version
  cluster_profile_id      = ovirt_autoscaling_cluster_profile.c.id
  min_size                = 0
  %[5]s
}

resource "ovirt_autoscaling_notification_target" "n" {
  name   = "%[1]s-%[2]s"
  type   = "webhook"
  url    = "http://127.0.0.1:9/%[2]s"
  secret = "secret-%[2]s"
}
%[6]s
`, name, suffix, o.templateID, version, group, rest)
	}
	const (
		template, group = "ovirt_launch_template.t", "ovirt_autoscaling_group.g"
		policy, hook    = "ovirt_autoscaling_policy.up", "ovirt_autoscaling_lifecycle_hook.h"
		notification    = "ovirt_autoscaling_notification.n"
	)
	more := func(threshold float64, timeout int, metadata, event string) string {
		return fmt.Sprintf(`
resource "ovirt_autoscaling_policy" "up" {
  autoscaling_group_id = ovirt_autoscaling_group.g.id
  metric_name          = "cpu"
  comparison_operator  = ">"
  threshold            = %g
  evaluation_period    = 5
  adjustment_value     = 1
}

resource "ovirt_autoscaling_lifecycle_hook" "h" {
  autoscaling_group_id   = ovirt_autoscaling_group.g.id
  name                   = "configure"
  transition             = "autoscaling:EC2_INSTANCE_LAUNCHING"
  heartbeat_timeout      = %d
  notification_target_id = ovirt_autoscaling_notification_target.n.id
  %s
}

resource "ovirt_autoscaling_notification" "n" {
  autoscaling_group_id   = ovirt_autoscaling_group.g.id
  notification_target_id = ovirt_autoscaling_notification_target.n.id
  events                 = ["autoscaling:EC2_INSTANCE_LAUNCH", "%s"]
}

data "ovirt_autoscaling_groups" "d" {
  name_regex = "^${ovirt_autoscaling_group.g.name}$"
}

data "ovirt_launch_templates" "d" {
  name_regex = "^${ovirt_launch_template.t.name}$"
}

data "ovirt_autoscaling_notification_targets" "d" {
  name_regex = "^${ovirt_autoscaling_notification_target.n.name}$"
}

data "ovirt_autoscaling_instances" "d" {
  autoscaling_group_id = ovirt_autoscaling_group.g.id
}
`, threshold, timeout, metadata, event)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      testAccCheckAutoscalingDestroy(t),
		Steps: []resource.TestStep{
			{
				Config: config("one", fmt.Sprintf(`
  description         = "tests"
  version_description = "first"
  cpu                 = 2
  memory_gb           = 1
  disk_size_gb        = 20
  tags                = { role = "web" }
  vnic_profiles {
    nic             = "nic1"
    vnic_profile_id = "%s"
  }
  placement {
    affinity = "pinned"
    host_ids = ["%s"]
  }
  initialization {
    custom_script = "#cloud-config\nruncmd: [\"true\"]\n"
    dns_servers   = "192.0.2.53"
    nic_configurations {
      name = "eth0"
    }
  }`, o.vnicProfileID, o.hostID), `
  max_size              = 3
  tags                  = { team = "tests" }
  max_instance_lifetime = 86400
  instance_maintenance_policy {
    min_healthy_percentage = 0
    max_healthy_percentage = 100
  }`, more(80, 600, `notification_metadata = "m"`, "autoscaling:EC2_INSTANCE_TERMINATE")),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(template, "latest_version", "1"),
					resource.TestCheckResourceAttr(template, "initialization.0.regenerate_ssh_keys", "true"),
					resource.TestCheckResourceAttr(group, "desired_capacity", "0"),
					resource.TestCheckResourceAttr(group, "launch_template_version", "1"),
					resource.TestCheckResourceAttr(notification, "events.#", "2"),
					resource.TestCheckResourceAttrPair("data.ovirt_autoscaling_groups.d", "autoscaling_groups.0.id", group, "id"),
					resource.TestCheckResourceAttr("data.ovirt_autoscaling_groups.d", "autoscaling_groups.0.tags.team", "tests"),
					resource.TestCheckResourceAttrPair("data.ovirt_autoscaling_groups.d", "autoscaling_groups.0.cluster_profile_id", "ovirt_autoscaling_cluster_profile.c", "id"),
					resource.TestCheckResourceAttrPair("data.ovirt_launch_templates.d", "launch_templates.0.id", template, "id"),
					resource.TestCheckResourceAttrPair("data.ovirt_autoscaling_notification_targets.d", "notification_targets.0.id", "ovirt_autoscaling_notification_target.n", "id"),
					resource.TestCheckResourceAttr("data.ovirt_autoscaling_instances.d", "instances.#", "0"),
				),
			},
			{ResourceName: template, ImportState: true, ImportStateVerify: true},
			{ResourceName: group, ImportState: true, ImportStateVerify: true},
			{ResourceName: policy, ImportState: true, ImportStateVerify: true},
			{ResourceName: hook, ImportState: true, ImportStateVerify: true},
			{ResourceName: notification, ImportState: true, ImportStateVerify: true},
			{ResourceName: "ovirt_autoscaling_cluster_profile.c", ImportState: true, ImportStateVerify: true},
			{ResourceName: "ovirt_autoscaling_notification_target.n", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"secret"}},
			{
				// everything optional goes, the refresh has nothing to replace
				Config: config("two", "", `
  max_size             = 2
  scaling_mode         = "manual"
  wait_for_instances   = true
  instance_refresh {}`, more(70.5, 300, "", "autoscaling:EC2_INSTANCE_LAUNCH_ERROR")),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(template, "name", name+"-two"),
					resource.TestCheckResourceAttr(template, "description", ""),
					resource.TestCheckResourceAttr(template, "latest_version", "2"),
					resource.TestCheckResourceAttr(template, "default_version", "2"),
					resource.TestCheckResourceAttr(template, "initialization.#", "0"),
					resource.TestCheckResourceAttr(template, "cpu", "0"),
					resource.TestCheckResourceAttr(group, "name", name+"-two"),
					resource.TestCheckResourceAttr(group, "launch_template_version", "2"),
					resource.TestCheckResourceAttr(group, "tags.%", "0"),
					resource.TestCheckResourceAttr(group, "instance_maintenance_policy.#", "0"),
					resource.TestCheckResourceAttr(group, "max_instance_lifetime", "0"),
					resource.TestCheckResourceAttr(policy, "threshold", "70.5"),
					resource.TestCheckResourceAttr(hook, "notification_metadata", ""),
					resource.TestCheckTypeSetElemAttr(notification, "events.*", "autoscaling:EC2_INSTANCE_LAUNCH_ERROR"),
				),
			},
			{
				Config:      config("two", `cluster_id = "00000000-0000-0000-0000-000000000000"`, "max_size = 2", ""),
				ExpectError: regexp.MustCompile(`ovirt-autoscaling:`),
			},
		},
	})
}

// A group with a VM in an OVN network behind a load balancer. The second version of the
// launch template replaces the VM.
func TestAccOvirtOVN_autoscaling(t *testing.T) {
	testAccSkipUnlessSet(t, envTestOVN, envTestAutoscaling)
	t.Setenv("OVIRT_LEGACY_NETWORK", "false")
	o := testAccFindObjects(t)
	name := testAccName("asgvm")
	config := func(version string, delay int) string {
		// with the metadata service: a cloud image may not see the CD-ROM of cloud-init, and
		// brings up no network without cloud-init
		return testAccOVN(o, name, "one", 1400, true, 22, "", "") + fmt.Sprintf(`
resource "ovirt_load_balancer" "b" {
  name      = "%[1]s"
  subnet_id = ovirt_subnet.s.id
}

resource "ovirt_load_balancer_listener" "http" {
  load_balancer_id = ovirt_load_balancer.b.id
  name             = "http"
  protocol         = "tcp"
  port             = 80
}

resource "ovirt_autoscaling_cluster_profile" "c" {
  cpu_max = 77
  ram_max = 77
}

resource "ovirt_launch_template" "t" {
  name                = "%[1]s"
  template_id         = "%[2]s"
  version_description = "%[3]s"
}

resource "ovirt_autoscaling_group" "g" {
  name                       = "%[1]s"
  naming_template            = "%[1]s"
  launch_template_id         = ovirt_launch_template.t.id
  launch_template_version    = ovirt_launch_template.t.latest_version
  cluster_profile_id         = ovirt_autoscaling_cluster_profile.c.id
  min_size                   = 1
  max_size                   = 1
  scaling_mode               = "manual"
  termination_notice_seconds = 0
  wait_for_instances         = true
  network_interfaces {
    nic                = "nic1"
    network_id         = ovirt_network.n.id
    security_group_ids = [ovirt_security_group.g.id]
  }
  instance_refresh {
    min_healthy_percentage = 0
    instance_warmup        = 0
  }
  # an instance without an address fails after ten minutes
  timeouts {
    create = "15m"
    update = "20m"
  }
  depends_on = [ovirt_subnet.s]
}

resource "ovirt_autoscaling_load_balancer_attachment" "a" {
  autoscaling_group_id = ovirt_autoscaling_group.g.id
  listener_id          = ovirt_load_balancer_listener.http.id
  port                 = 8080
  deregistration_delay = %[4]d
}

data "ovirt_autoscaling_instances" "d" {
  autoscaling_group_id = ovirt_autoscaling_group.g.id
}
`, name, o.templateID, version, delay)
	}
	const group, attachment, instances = "ovirt_autoscaling_group.g", "ovirt_autoscaling_load_balancer_attachment.a", "data.ovirt_autoscaling_instances.d"
	var first string
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      resource.ComposeTestCheckFunc(testAccCheckAutoscalingDestroy(t), testAccCheckNetworkDestroy, testAccCheckOVNDestroy(t)),
		Steps: []resource.TestStep{
			{
				Config: config("one", 0),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(group, "desired_capacity", "1"),
					resource.TestCheckResourceAttr(instances, "instances.#", "1"),
					resource.TestCheckResourceAttr(instances, "instances.0.lifecycle_state", "InService"),
					resource.TestCheckResourceAttrPair(attachment, "subnet_id", "ovirt_subnet.s", "id"),
					resource.TestCheckResourceAttrWith(instances, "instances.0.vm_id", func(id string) error {
						first = id
						_, err := testAccConnection(t).SystemService().VmsService().VmService(id).Get().Send()
						return err
					}),
				),
			},
			{ResourceName: attachment, ImportState: true, ImportStateVerify: true, ImportStateIdFunc: func(s *terraform.State) (string, error) {
				a := s.RootModule().Resources[attachment].Primary.Attributes
				return a["autoscaling_group_id"] + ":" + a["listener_id"] + ":" + a["port"], nil
			}},
			{
				Config: config("two", 5),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(group, "launch_template_version", "2"),
					resource.TestCheckResourceAttr(attachment, "deregistration_delay", "5"),
					resource.TestCheckResourceAttr(instances, "instances.#", "1"),
					resource.TestCheckResourceAttr(instances, "instances.0.launch_template_version", "2"),
					resource.TestCheckResourceAttrWith(instances, "instances.0.vm_id", func(id string) error {
						if id == first {
							return errors.New("the VM has not been replaced")
						}
						return nil
					}),
				),
			},
		},
	})
}
