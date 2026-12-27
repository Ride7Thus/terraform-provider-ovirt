package ovirt

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
)

func TestAccOvirtOVN_network(t *testing.T) {
	testAccSkipUnlessSet(t, envTestOVN)
	t.Setenv("OVIRT_LEGACY_NETWORK", "false")
	o := testAccFindObjects(t)
	name := testAccName("ovn")
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy: resource.ComposeTestCheckFunc(
			testAccCheckNetworkDestroy, testAccCheckVnicProfileDestroy, testAccCheckOVNDestroy(t)),
		Steps: []resource.TestStep{
			{
				Config: testAccOVN(o, name, "one", 1400, true, 22, `dns_servers = ["10.71.0.53", "10.71.0.54"]`, "security_group_ids = [ovirt_security_group.g.id]"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("ovirt_network.n", "ovn.0.id"),
					resource.TestCheckResourceAttrSet("ovirt_network.n", "ovn.0.network_provider_id"),
					resource.TestCheckResourceAttr("ovirt_network.n", "mtu", "1400"),
					resource.TestCheckResourceAttr("ovirt_network.n", "cluster_ids.#", "1"),
					resource.TestCheckResourceAttr("ovirt_subnet.s", "dns_servers.#", "2"),
					resource.TestCheckResourceAttrPair("ovirt_vnic_profile.p", "security_group_ids.0", "ovirt_security_group.g", "id"),
				),
			},
			{
				Config: testAccOVN(o, name, "two", 1300, false, 443, "", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovirt_network.n", "name", name+"-two"),
					resource.TestCheckResourceAttr("ovirt_network.n", "mtu", "1300"),
					resource.TestCheckResourceAttr("ovirt_network.n", "ovn.0.metadata", "false"),
					resource.TestCheckResourceAttr("ovirt_subnet.s", "dns_servers.#", "0"),
					resource.TestCheckResourceAttr("ovirt_security_group_rule.r", "port_min", "443"),
					resource.TestCheckResourceAttr("ovirt_vnic_profile.p", "security_group_ids.#", "0"),
				),
			},
			{ResourceName: "ovirt_network.n", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"cluster_ids"}},
			{ResourceName: "ovirt_security_group.g", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"delete_default_rules"}},
			{ResourceName: "ovirt_security_group_rule.r", ImportState: true, ImportStateVerify: true},
			{ResourceName: "ovirt_vnic_profile.p", ImportState: true, ImportStateVerify: true},
			{ResourceName: "ovirt_subnet.s", ImportState: true, ImportStateVerify: true, ImportStateIdFunc: func(s *terraform.State) (string, error) {
				subnet := s.RootModule().Resources["ovirt_subnet.s"].Primary
				return subnet.Attributes["network_id"] + ":" + subnet.ID, nil
			}},
		},
	})
}

func TestAccOvirtOVN_legacy(t *testing.T) {
	o := testAccFindObjects(t)
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{{
			Config:      testAccOVN(o, testAccName("ovn"), "one", 1400, true, 22, "", ""),
			ExpectError: regexp.MustCompile(`legacy_network\s+=\s+false`),
		}},
	})
}

// The groups of the vNICs: before the first start of the VM, while it runs and after a
// change. The engine takes the port and does not replace its groups.
func TestAccOvirtOVN_vmSecurityGroups(t *testing.T) {
	testAccSkipUnlessSet(t, envTestOVN)
	t.Setenv("OVIRT_LEGACY_NETWORK", "false")
	o := testAccFindObjects(t)
	name := testAccName("ovnvm")
	config := func(memory int, nics, vnic, profile string) string {
		return testAccOVN(o, name, "one", 1400, false, 22, "", profile) + fmt.Sprintf(`
resource "ovirt_security_group" "g2" {
  name = "%[1]s-2"
}

resource "ovirt_vm" "vm" {
  name        = "%[1]s"
  cluster_id  = "%[2]s"
  template_id = "%[3]s"
  memory      = %[4]d
  nics {
    name            = "eth0"
    vnic_profile_id = ovirt_vnic_profile.p.id
    %[5]s
  }
}

resource "ovirt_vnic" "eth1" {
  name            = "eth1"
  vm_id           = ovirt_vm.vm.id
  vnic_profile_id = ovirt_vnic_profile.p.id
  %[6]s
}
`, name, o.clusterID, o.templateID, memory, nics, vnic)
	}
	const g, g2 = "ovirt_security_group.g", "ovirt_security_group.g2"
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      resource.ComposeTestCheckFunc(testAccCheckVMDestroy, testAccCheckNetworkDestroy, testAccCheckOVNDestroy(t)),
		Steps: []resource.TestStep{
			{
				Config: config(512, "security_group_ids = [ovirt_security_group.g.id]", "security_group_ids = [ovirt_security_group.g2.id]", ""),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckPortGroups(t, "eth0", g), testAccCheckPortGroups(t, "eth1", g2)),
			},
			{
				Config: config(512, "security_group_ids = [ovirt_security_group.g.id, ovirt_security_group.g2.id]", "", ""),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckPortGroups(t, "eth0", g, g2), testAccCheckPortGroups(t, "eth1", "Default")),
			},
			{
				// more memory restarts the VM, the engine must keep the groups
				Config: config(640, "security_group_ids = [ovirt_security_group.g.id, ovirt_security_group.g2.id]", "", ""),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckPortGroups(t, "eth0", g, g2), testAccCheckPortGroups(t, "eth1", "Default")),
			},
			{
				Config:      config(640, "security_group_ids = [ovirt_security_group.g2.id]", "", "security_group_ids = [ovirt_security_group.g.id]"),
				ExpectError: regexp.MustCompile(`has\s+security\s+groups,\s+and\s+so\s+has\s+its\s+vNIC\s+profile`),
			},
		},
	})
}

// testAccCheckPortGroups takes resources, or Default for the default group.
func testAccCheckPortGroups(t *testing.T, nic string, groups ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		backend, err := testAccOVNBackend(t)
		if err != nil {
			return err
		}
		ids, err := vmNICIDs(testAccProvider.Meta().(*ovirtsdk4.Connection), s.RootModule().Resources["ovirt_vm.vm"].Primary.ID)
		if err != nil {
			return err
		}
		port, err := backend.PortOfNIC(t.Context(), ids[nic])
		if err != nil {
			return err
		}
		var want []string
		for _, group := range groups {
			if group == "Default" {
				found, err := backend.SecurityGroup(t.Context(), group)
				if err != nil {
					return err
				}
				want = append(want, found.ID)
				continue
			}
			want = append(want, s.RootModule().Resources[group].Primary.ID)
		}
		slices.Sort(want)
		slices.Sort(port.SecurityGroupIDs)
		if !slices.Equal(want, port.SecurityGroupIDs) {
			return fmt.Errorf("the port of %s has groups %v, want %v", nic, port.SecurityGroupIDs, want)
		}
		return nil
	}
}

func testAccOVNBackend(t *testing.T) (sdn.Backend, error) {
	backend, _, err := testAccProviderContext.networkBackend(t.Context(), testAccProvider.Meta().(*ovirtsdk4.Connection), "")
	return backend, err
}

func testAccOVN(o *testAccObjects, name, suffix string, mtu int, metadata bool, port int, subnet, profile string) string {
	return fmt.Sprintf(`
resource "ovirt_network" "n" {
  name          = "%[1]s-%[2]s"
  description   = "%[2]s"
  datacenter_id = "%[3]s"
  cluster_ids   = ["%[4]s"]
  mtu           = %[5]d
  ovn {
    metadata = %[6]t
  }
}

resource "ovirt_subnet" "s" {
  network_id  = ovirt_network.n.id
  name        = "%[1]s-%[2]s"
  description = "%[2]s"
  cidr        = "10.71.0.0/24"
  gateway_ip  = "10.71.0.1"
  %[8]s
}

resource "ovirt_security_group" "g" {
  name        = "%[1]s-%[2]s"
  description = "%[2]s"
}

resource "ovirt_security_group_rule" "r" {
  security_group_id = ovirt_security_group.g.id
  direction         = "ingress"
  protocol          = "tcp"
  port_min          = %[7]d
  port_max          = %[7]d
  remote_cidr       = "10.0.0.0/8"
  description       = "%[2]s"
}

resource "ovirt_vnic_profile" "p" {
  name       = "%[1]s-profile"
  network_id = ovirt_network.n.id
  %[9]s
}
`, name, suffix, o.datacenterID, o.clusterID, mtu, metadata, port, subnet, profile)
}

// testAccCheckOVNDestroy looks at the network provider: the engine forgets a network
// that is still there.
func testAccCheckOVNDestroy(t *testing.T) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "ovirt_network" && rs.Type != "ovirt_security_group" {
				continue
			}
			backend, err := testAccOVNBackend(t)
			if err != nil {
				return err
			}
			if rs.Type == "ovirt_network" {
				_, err = backend.Network(t.Context(), rs.Primary.Attributes["ovn.0.id"])
			} else {
				_, err = backend.SecurityGroup(t.Context(), rs.Primary.ID)
			}
			if !errors.Is(err, sdn.ErrNotFound) {
				return fmt.Errorf("%s %s is still there: %v", rs.Type, rs.Primary.ID, err)
			}
		}
		return nil
	}
}
