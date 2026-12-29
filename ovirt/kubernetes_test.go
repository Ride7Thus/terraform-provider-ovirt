package ovirt

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ovirt/terraform-provider-ovirt/internal/service"
)

// The ephemeral resource needs the whole server.
var testAccServerFactories = map[string]func() (tfprotov5.ProviderServer, error){
	"ovirt": func() (tfprotov5.ProviderServer, error) { return testAccProviderContext.server(testAccProvider), nil },
}

func testAccCheckKubernetesDestroy(t *testing.T) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		testAccConnection(t)
		collections := map[string]string{
			"ovirt_kubernetes_version":    "kubernetes-versions",
			"ovirt_kubernetes_cluster":    "clusters",
			"ovirt_kubernetes_node_group": "node-groups",
		}
		for name, rs := range s.RootModule().Resources {
			collection := collections[rs.Type]
			if collection == "" {
				continue
			}
			if _, err := testAccProviderContext.kubernetes.Get(t.Context(), collection, rs.Primary.ID); !errors.Is(err, service.ErrNotFound) {
				return fmt.Errorf("%s is still there: %v", name, err)
			}
		}
		return nil
	}
}

// No cluster can be made of this version: the template is not one with a node.
func TestAccOvirtKubernetes_version(t *testing.T) {
	template := testAccSkipUnlessSet(t, envTestKubernetesSubnet, envTestTemplate)[1]
	config := func(status, defaultOS string, systems ...string) string {
		images := ""
		for _, name := range systems {
			images += fmt.Sprintf(`
  images {
    os          = "%s"
    patch       = "1.9999.%d"
    template_id = "%s"
  }`, name, len(systems), template)
		}
		return fmt.Sprintf(`
resource "ovirt_kubernetes_version" "v" {
  version    = "1.9999"
  status     = "%s"
  default_os = "%s"%s
}

data "ovirt_kubernetes_versions" "d" {
  depends_on = [ovirt_kubernetes_version.v]
}

output "patch" {
  value = one([for v in data.ovirt_kubernetes_versions.d.kubernetes_versions : v.patch if v.version == "1.9999"])
}
`, status, defaultOS, images)
	}
	const version = "ovirt_kubernetes_version.v"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV5ProviderFactories: testAccServerFactories,
		CheckDestroy:             testAccCheckKubernetesDestroy(t),
		Steps: []resource.TestStep{
			{
				Config: config("available", "tfacc-1", "tfacc-1", "tfacc-2"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(version, "images.#", "2"),
					resource.TestCheckOutput("patch", "1.9999.2"),
				),
			},
			{ResourceName: version, ImportState: true, ImportStateVerify: true},
			{
				Config: config("deprecated", "tfacc-3", "tfacc-3"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(version, "images.#", "1"),
					resource.TestCheckOutput("patch", "1.9999.1"),
				),
			},
		},
	})
}

func TestAccOvirtKubernetes_basic(t *testing.T) {
	ids := testAccSkipUnlessSet(t, envTestKubernetesSubnet, envTestKubernetesExternal, envTestVnicProfile)
	t.Setenv("OVIRT_LEGACY_NETWORK", "false")
	name := testAccName("k8s")
	config := func(protection bool, settings, group string) string {
		return fmt.Sprintf(`
data "ovirt_kubernetes_versions" "all" {}

resource "ovirt_kubernetes_cluster" "c" {
  name                = "%[1]s"
  kubernetes_version  = [for v in data.ovirt_kubernetes_versions.all.kubernetes_versions : v.version if v.status == "available"][0]
  deletion_protection = %[5]t
  network {
    subnet_id           = "%[2]s"
    external_network_id = "%[3]s"
    vnic_profile_id     = "%[4]s"
  }
  %[6]s
}

resource "ovirt_kubernetes_node_group" "g" {
  kubernetes_cluster_id = ovirt_kubernetes_cluster.c.id
  name                  = "workers"
  max_size              = 3
  disk_size_gb          = 40
  %[7]s
}

ephemeral "ovirt_kubernetes_kubeconfig" "k" {
  kubernetes_cluster_id = ovirt_kubernetes_cluster.c.id
  ttl_hours             = 1
  lifecycle {
    postcondition {
      condition     = self.host == ovirt_kubernetes_cluster.c.endpoint && self.client_key != ""
      error_message = "The kubeconfig is not one of the cluster."
    }
  }
}

data "ovirt_kubernetes_nodes" "d" {
  kubernetes_cluster_id = ovirt_kubernetes_cluster.c.id
  depends_on            = [ovirt_kubernetes_node_group.g]
}

data "ovirt_kubernetes_clusters" "d" {
  name_regex = "^${ovirt_kubernetes_cluster.c.name}$"
}
`, name, ids[0], ids[1], ids[2], protection, settings, group)
	}
	const cluster, group = "ovirt_kubernetes_cluster.c", "ovirt_kubernetes_node_group.g"
	var clusterID, groupID string
	same := func(id *string) resource.CheckResourceAttrWithFunc {
		return func(value string) error {
			if *id != "" && *id != value {
				return errors.New("it has been replaced")
			}
			*id = value
			return nil
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV5ProviderFactories: testAccServerFactories,
		CheckDestroy:             testAccCheckKubernetesDestroy(t),
		Steps: []resource.TestStep{
			{
				Config: config(true, `tags = { env = "test" }`, `
  min_size  = 1
  cpu       = 1
  memory_gb = 2
  labels    = { pool = "one" }
  taints {
    key    = "dedicated"
    value  = "db"
    effect = "PreferNoSchedule"
  }`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(cluster, "status", "ACTIVE"),
					resource.TestCheckResourceAttrSet(cluster, "endpoint"),
					resource.TestCheckResourceAttrSet(cluster, "os"),
					resource.TestCheckResourceAttr(cluster, "control_plane.0.replicas", "1"),
					resource.TestCheckResourceAttr(group, "desired_size", "1"),
					resource.TestCheckResourceAttr("data.ovirt_kubernetes_nodes.d", "nodes.#", "2"),
					resource.TestCheckResourceAttrPair("data.ovirt_kubernetes_clusters.d", "kubernetes_clusters.0.id", cluster, "id"),
					resource.TestCheckResourceAttrWith(cluster, "id", same(&clusterID)),
					resource.TestCheckResourceAttrWith(group, "id", same(&groupID)),
				),
			},
			{ResourceName: cluster, ImportState: true, ImportStateVerify: true},
			{ResourceName: group, ImportState: true, ImportStateVerify: true},
			{
				Config: config(false, "", `
  min_size  = 2
  cpu       = 2
  memory_gb = 2`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(cluster, "tags.%", "0"),
					resource.TestCheckResourceAttr(group, "status", "ACTIVE"),
					resource.TestCheckResourceAttr(group, "desired_size", "2"),
					resource.TestCheckResourceAttr(group, "taints.#", "0"),
					resource.TestCheckResourceAttrWith(cluster, "id", same(&clusterID)),
					resource.TestCheckResourceAttrWith(group, "id", same(&groupID)),
				),
			},
			{
				Config: config(false, "", `
  min_size     = 2
  desired_size = 2
  cpu          = 2
  memory_gb    = 2
  autoscaling  = true`),
				Check: resource.TestCheckResourceAttr(group, "autoscaling", "true"),
			},
			{
				// the service moves the size, and the next plan has to be empty
				Config: config(false, "", `
  min_size     = 3
  desired_size = 2
  cpu          = 2
  memory_gb    = 2
  autoscaling  = true`),
				Check: resource.TestCheckResourceAttr(group, "desired_size", "3"),
			},
			{
				Config: config(false, "", `
  min_size     = 1
  desired_size = 1
  cpu          = 2
  memory_gb    = 2`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(group, "autoscaling", "false"),
					resource.TestCheckResourceAttr(group, "desired_size", "1"),
				),
			},
		},
	})
}

// Both groups have an image of their own. Only the one with the trigger gets the new image,
// in the same apply as the catalog.
func TestAccOvirtKubernetes_upgrade(t *testing.T) {
	values := testAccSkipUnlessSet(t, envTestKubernetesSubnet, envTestKubernetesExternal, envTestVnicProfile, envTestKubernetesImages)
	t.Setenv("OVIRT_LEGACY_NETWORK", "false")
	var releases, templates [2]string
	for i, image := range strings.SplitN(values[3], ",", 2) {
		releases[i], templates[i], _ = strings.Cut(image, "=")
	}
	if templates[1] == "" {
		t.Fatalf("%s must have two images", envTestKubernetesImages)
	}
	name := testAccName("k8sup")
	config := func(image int) string {
		return fmt.Sprintf(`
resource "ovirt_kubernetes_version" "v" {
  version    = "%[2]s"
  default_os = "tfacc-1"
  images {
    os          = "tfacc-1"
    patch       = "%[3]s"
    template_id = "%[4]s"
  }
  images {
    os          = "tfacc-2"
    patch       = "%[3]s"
    template_id = "%[4]s"
  }
}

resource "ovirt_kubernetes_cluster" "c" {
  name               = "%[1]s"
  kubernetes_version = ovirt_kubernetes_version.v.version
  network {
    subnet_id           = "%[5]s"
    external_network_id = "%[6]s"
    vnic_profile_id     = "%[7]s"
  }
}

resource "ovirt_kubernetes_node_group" "one" {
  kubernetes_cluster_id = ovirt_kubernetes_cluster.c.id
  name                  = "one"
  min_size              = 1
  max_size              = 2
  cpu                   = 1
  memory_gb             = 2
  disk_size_gb          = 40
  upgrade_trigger       = one([for i in ovirt_kubernetes_version.v.images : i.template_id if i.os == "tfacc-1"])
}

resource "ovirt_kubernetes_node_group" "two" {
  kubernetes_cluster_id = ovirt_kubernetes_cluster.c.id
  name                  = "two"
  os                    = "tfacc-2"
  min_size              = 1
  max_size              = 2
  cpu                   = 1
  memory_gb             = 2
  disk_size_gb          = 40
}
`, name, releases[0][:strings.LastIndex(releases[0], ".")], releases[image], templates[image], values[0], values[1], values[2])
	}
	const one, two = "ovirt_kubernetes_node_group.one", "ovirt_kubernetes_node_group.two"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV5ProviderFactories: testAccServerFactories,
		CheckDestroy:             testAccCheckKubernetesDestroy(t),
		Steps: []resource.TestStep{
			{
				Config: config(0),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(one, "os", "tfacc-1"),
					resource.TestCheckResourceAttr(two, "os", "tfacc-2"),
					resource.TestCheckResourceAttr(one, "platform_version", releases[0]),
					resource.TestCheckResourceAttr(one, "upgrade_available", "false"),
				),
			},
			{
				Config: config(1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(one, "status", "ACTIVE"),
					resource.TestCheckResourceAttr(one, "platform_version", releases[1]),
					resource.TestCheckResourceAttr(one, "upgrade_available", "false"),
					resource.TestCheckResourceAttr(two, "platform_version", releases[0]),
				),
			},
			{
				// the group is read before the catalog changes, so it is known only now
				RefreshState: true,
				Check:        resource.TestCheckResourceAttr(two, "upgrade_available", "true"),
			},
			{ResourceName: one, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"upgrade_trigger"}},
		},
	})
}
