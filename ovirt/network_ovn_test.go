package ovirt

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"testing"
	"time"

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
			switch rs.Type {
			case "ovirt_network", "ovirt_security_group", "ovirt_router", "ovirt_floating_ip", "ovirt_load_balancer":
			default:
				continue
			}
			backend, err := testAccOVNBackend(t)
			if err != nil {
				return err
			}
			switch rs.Type {
			case "ovirt_network":
				_, err = backend.Network(t.Context(), rs.Primary.Attributes["ovn.0.id"])
			case "ovirt_security_group":
				_, err = backend.SecurityGroup(t.Context(), rs.Primary.ID)
			case "ovirt_router":
				_, err = backend.Router(t.Context(), rs.Primary.ID)
			case "ovirt_load_balancer":
				_, err = backend.LoadBalancer(t.Context(), rs.Primary.ID)
			case "ovirt_floating_ip":
				_, err = backend.FloatingIP(t.Context(), rs.Primary.ID)
			}
			if !errors.Is(err, sdn.ErrNotFound) {
				return fmt.Errorf("%s %s is still there: %v", rs.Type, rs.Primary.ID, err)
			}
		}
		return nil
	}
}

// A VM behind a router: fixed addresses, a floating IP that moves from one vNIC to the
// other, and changes of the router. The external network is not connected to anything,
// but the network provider needs a gateway chassis for floating IPs.
func TestAccOvirtOVN_router(t *testing.T) {
	testAccSkipUnlessSet(t, envTestOVN)
	t.Setenv("OVIRT_LEGACY_NETWORK", "false")
	o := testAccFindObjects(t)
	name := testAccName("ovnr")
	config := func(memory int, router, eth0, eth1, floating string) string {
		return testAccOVN(o, name, "one", 1400, false, 22, "", "") + fmt.Sprintf(`
resource "ovirt_network" "ext" {
  name          = "%[1]s-ext"
  datacenter_id = "%[2]s"
  ovn {}
}

resource "ovirt_subnet" "ext" {
  network_id = ovirt_network.ext.id
  name       = "%[1]s-ext"
  cidr       = "192.0.2.0/24"
  gateway_ip = "192.0.2.1"
}

resource "ovirt_router" "r" {
  name = "%[1]s"
  %[6]s
  depends_on = [ovirt_subnet.ext]
}

resource "ovirt_router_interface" "i" {
  router_id = ovirt_router.r.id
  subnet_id = ovirt_subnet.s.id
}

resource "ovirt_vm" "vm" {
  name        = "%[1]s"
  cluster_id  = "%[3]s"
  template_id = "%[4]s"
  memory      = %[5]d
  nics {
    name            = "eth0"
    vnic_profile_id = ovirt_vnic_profile.p.id
    %[7]s
  }
  depends_on = [ovirt_subnet.s]
}

resource "ovirt_vnic" "eth1" {
  name            = "eth1"
  vm_id           = ovirt_vm.vm.id
  vnic_profile_id = ovirt_vnic_profile.p.id
  %[8]s
}
`, name, o.datacenterID, o.clusterID, o.templateID, memory, router, eth0, eth1) + floating
	}
	floating := func(attributes string) string {
		return `
resource "ovirt_floating_ip" "f" {
  network_id = ovirt_network.ext.id
  ` + attributes + `
  depends_on = [ovirt_router_interface.i, ovirt_vnic.eth1]
}
`
	}
	const (
		external = "external_network_id = ovirt_network.ext.id\n"
		route    = "route {\n cidr = \"10.72.0.0/16\"\n next_hop = \"10.71.0.99\"\n}\n"
	)
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      resource.ComposeTestCheckFunc(testAccCheckVMDestroy, testAccCheckNetworkDestroy, testAccCheckOVNDestroy(t)),
		Steps: []resource.TestStep{
			{
				Config: config(512, external+route, `ip_address = "10.71.0.20"`, "", ""),
				Check:  testAccCheckPortIP(t, "eth0", "10.71.0.20"),
			},
			{
				Config: config(512, external+route, `ip_address = "10.71.0.20"`, `ip_address = "10.71.0.21"`,
					floating("vm_id = ovirt_vm.vm.id\n nic_name = \"eth0\"")),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckPortIP(t, "eth0", "10.71.0.20"), testAccCheckPortIP(t, "eth1", "10.71.0.21"),
					resource.TestCheckResourceAttrSet("ovirt_router.r", "external_ip_address"),
					resource.TestCheckResourceAttr("ovirt_router.r", "snat", "true"),
					resource.TestCheckResourceAttr("ovirt_router.r", "route.#", "1"),
					resource.TestCheckResourceAttr("ovirt_router_interface.i", "ip_address", "10.71.0.1"),
					testAccCheckFloatingIP(t, "eth0"),
				),
			},
			{
				// the memory restarts the VM, the engine must keep the address of eth0
				Config: config(640, external+"snat = false", `ip_address = "10.71.0.20"`, `ip_address = "10.71.0.30"`,
					floating("vm_id = ovirt_vm.vm.id\n nic_name = \"eth1\"\n description = \"moved\"")),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckPortIP(t, "eth0", "10.71.0.20"), testAccCheckPortIP(t, "eth1", "10.71.0.30"),
					resource.TestCheckResourceAttr("ovirt_router.r", "snat", "false"),
					resource.TestCheckResourceAttr("ovirt_router.r", "route.#", "0"),
					testAccCheckFloatingIP(t, "eth1"),
				),
			},
			{
				// the floating IP has to stay with the vNIC that gets another address
				Config: config(640, external+"snat = false", `ip_address = "10.71.0.20"`, `ip_address = "10.71.0.31"`,
					floating("vm_id = ovirt_vm.vm.id\n nic_name = \"eth1\"\n description = \"moved\"")),
				Check: resource.ComposeTestCheckFunc(testAccCheckPortIP(t, "eth1", "10.71.0.31"), testAccCheckFloatingIP(t, "eth1")),
			},
			// the synchronization can have made a copy of the network in another data center
			{ResourceName: "ovirt_router.r", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"external_network_id"}},
			{ResourceName: "ovirt_router_interface.i", ImportState: true, ImportStateVerify: true},
			{ResourceName: "ovirt_floating_ip.f", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"vm_id", "nic_name", "network_id"}},
			{
				Config: config(640, external, "", "", floating("")),
				Check:  testAccCheckFloatingIP(t, ""),
			},
			{
				Config: config(640, external+"external_ip_address = \"192.0.2.77\"", "", "", floating("")),
				Check:  resource.TestCheckResourceAttr("ovirt_router.r", "external_ip_address", "192.0.2.77"),
			},
			{
				Config: config(640, "", "", "", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovirt_router.r", "external_network_id", ""),
					resource.TestCheckResourceAttr("ovirt_router.r", "external_ip_address", ""),
				),
			},
		},
	})
}

func testAccPortOfNIC(t *testing.T, s *terraform.State, nic string) (*sdn.Port, error) {
	backend, err := testAccOVNBackend(t)
	if err != nil {
		return nil, err
	}
	ids, err := vmNICIDs(testAccProvider.Meta().(*ovirtsdk4.Connection), s.RootModule().Resources["ovirt_vm.vm"].Primary.ID)
	if err != nil {
		return nil, err
	}
	return backend.PortOfNIC(t.Context(), ids[nic])
}

// testAccCheckPortIP takes an empty ip for any address.
func testAccCheckPortIP(t *testing.T, nic, ip string, secondary ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		port, err := testAccPortOfNIC(t, s, nic)
		if err != nil {
			return err
		}
		if port.IP == "" || ip != "" && port.IP != ip || !slices.Equal(sorted(port.SecondaryIPs), secondary) {
			return fmt.Errorf("%s has the addresses %s and %v, want %s and %v", nic, port.IP, port.SecondaryIPs, ip, secondary)
		}
		return nil
	}
}

// testAccCheckFloatingIP takes the vNIC that has the address, or none.
func testAccCheckFloatingIP(t *testing.T, nic string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		backend, err := testAccOVNBackend(t)
		if err != nil {
			return err
		}
		floatingIP, err := backend.FloatingIP(t.Context(), s.RootModule().Resources["ovirt_floating_ip.f"].Primary.ID)
		if err != nil {
			return err
		}
		want := ""
		if nic != "" {
			port, err := testAccPortOfNIC(t, s, nic)
			if err != nil {
				return err
			}
			want = port.ID
		}
		if floatingIP.PortID != want {
			return fmt.Errorf("the port %q has the floating IP, want %q", floatingIP.PortID, want)
		}
		return nil
	}
}

// The members need no VMs, only addresses.
func TestAccOvirtOVN_loadBalancer(t *testing.T) {
	testAccSkipUnlessSet(t, envTestOVN)
	t.Setenv("OVIRT_LEGACY_NETWORK", "false")
	o := testAccFindObjects(t)
	name := testAccName("ovnlb")
	config := func(suffix, check string, enabled bool, members int, address string) string {
		return testAccOVN(o, name, "one", 1400, false, 22, "", "") + fmt.Sprintf(`
resource "ovirt_load_balancer" "b" {
  name        = "%[1]s-%[2]s"
  description = "%[2]s"
  subnet_id   = ovirt_subnet.s.id
  %[6]s
}

resource "ovirt_load_balancer_listener" "http" {
  load_balancer_id = ovirt_load_balancer.b.id
  name             = "http-%[2]s"
  protocol         = "tcp"
  port             = 80
  %[3]s
}

resource "ovirt_load_balancer_listener" "dns" {
  load_balancer_id = ovirt_load_balancer.b.id
  name             = "dns"
  protocol         = "udp"
  port             = 53
}

resource "ovirt_load_balancer_member" "m" {
  count       = %[5]d
  listener_id = ovirt_load_balancer_listener.http.id
  name        = "m${count.index}-%[2]s"
  ip_address  = "10.71.0.${count.index + 20}"
  port        = 8080
  enabled     = %[4]t
}

resource "ovirt_load_balancer_member" "one" {
  listener_id = ovirt_load_balancer_listener.http.id
  ip_address  = "10.71.0.90"
  port        = 8080
  subnet_id   = ovirt_subnet.s.id
}
`, name, suffix, check, enabled, members, address)
	}
	const listener, member = "ovirt_load_balancer_listener.http", "ovirt_load_balancer_member.m.0"
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      resource.ComposeTestCheckFunc(testAccCheckNetworkDestroy, testAccCheckOVNDestroy(t)),
		Steps: []resource.TestStep{
			{
				Config: config("one", "health_check {}", true, 4, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("ovirt_load_balancer.b", "ip_address"),
					resource.TestCheckResourceAttr(listener, "health_check.0.interval", "5"),
					resource.TestCheckResourceAttr("ovirt_load_balancer_listener.dns", "health_check.#", "0"),
					resource.TestCheckResourceAttrPair(member, "subnet_id", "ovirt_subnet.s", "id"),
				),
			},
			{
				Config: config("two", "health_check {\n interval = 10\n timeout = 7\n healthy_threshold = 1\n unhealthy_threshold = 5\n}", false, 2, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovirt_load_balancer.b", "name", name+"-two"),
					resource.TestCheckResourceAttr(listener, "health_check.0.timeout", "7"),
					resource.TestCheckResourceAttr(member, "enabled", "false"),
				),
			},
			{ResourceName: "ovirt_load_balancer.b", ImportState: true, ImportStateVerify: true},
			{ResourceName: listener, ImportState: true, ImportStateVerify: true},
			{ResourceName: "ovirt_load_balancer_member.one", ImportState: true, ImportStateVerify: true, ImportStateIdFunc: func(s *terraform.State) (string, error) {
				m := s.RootModule().Resources["ovirt_load_balancer_member.one"].Primary
				return m.Attributes["listener_id"] + ":" + m.ID, nil
			}},
			{
				Config: config("two", "", true, 1, `ip_address = "10.71.0.200"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovirt_load_balancer.b", "ip_address", "10.71.0.200"),
					resource.TestCheckResourceAttr(listener, "health_check.#", "0"),
				),
			},
		},
	})
}

// A floating IP for a load balancer, and a new one for another network.
func TestAccOvirtOVN_floatingIP(t *testing.T) {
	testAccSkipUnlessSet(t, envTestOVN)
	t.Setenv("OVIRT_LEGACY_NETWORK", "false")
	o := testAccFindObjects(t)
	name := testAccName("ovnf")
	config := func(floating string) string {
		return testAccOVN(o, name, "one", 1400, false, 22, "", "") + fmt.Sprintf(`
resource "ovirt_network" "ext" {
  count         = 2
  name          = "%[1]s-ext${count.index}"
  datacenter_id = "%[2]s"
  ovn {}
}

resource "ovirt_subnet" "ext" {
  count      = 2
  network_id = ovirt_network.ext[count.index].id
  name       = "%[1]s-ext${count.index}"
  cidr       = ["192.0.2.0/24", "198.51.100.0/24"][count.index]
  gateway_ip = ["192.0.2.1", "198.51.100.1"][count.index]
}

resource "ovirt_router" "r" {
  name                = "%[1]s"
  external_network_id = ovirt_subnet.ext[0].network_id
}

resource "ovirt_router_interface" "i" {
  router_id = ovirt_router.r.id
  subnet_id = ovirt_subnet.s.id
}

resource "ovirt_load_balancer" "b" {
  name      = "%[1]s"
  subnet_id = ovirt_subnet.s.id
}
`, name, o.datacenterID) + floating
	}
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      resource.ComposeTestCheckFunc(testAccCheckNetworkDestroy, testAccCheckOVNDestroy(t)),
		Steps: []resource.TestStep{
			{Config: config("")},
			{
				Config: config(`
resource "ovirt_floating_ip" "f" {
  network_id       = ovirt_router.r.external_network_id
  load_balancer_id = ovirt_load_balancer.b.id
  depends_on       = [ovirt_router_interface.i]
}`),
				Check: func(s *terraform.State) error {
					backend, err := testAccOVNBackend(t)
					if err != nil {
						return err
					}
					floatingIP, err := backend.FloatingIP(t.Context(), s.RootModule().Resources["ovirt_floating_ip.f"].Primary.ID)
					if err != nil {
						return err
					}
					balancer, err := backend.LoadBalancer(t.Context(), s.RootModule().Resources["ovirt_load_balancer.b"].Primary.ID)
					if err != nil {
						return err
					}
					if floatingIP.PortID != balancer.PortID {
						return fmt.Errorf("the port %q has the floating IP, not the one of the load balancer", floatingIP.PortID)
					}
					return nil
				},
			},
			{
				Config: config(`
resource "ovirt_floating_ip" "f" {
  network_id = ovirt_subnet.ext[1].network_id
  depends_on = [ovirt_router_interface.i]
}`),
				Check: resource.TestMatchResourceAttr("ovirt_floating_ip.f", "ip_address", regexp.MustCompile(`^198\.51\.100\.`)),
			},
		},
	})
}

// Several addresses of one vNIC, and floating IPs for the first and a second one.
func TestAccOvirtOVN_secondaryIPs(t *testing.T) {
	testAccSkipUnlessSet(t, envTestOVN)
	testAccSkipUnlessSet(t, envTestOVNSecondaryIPs)
	t.Setenv("OVIRT_LEGACY_NETWORK", "false")
	o := testAccFindObjects(t)
	name := testAccName("ovns")
	config := func(eth0, eth1, floating string) string {
		return testAccOVN(o, name, "one", 1400, false, 22, "", "") + fmt.Sprintf(`
resource "ovirt_network" "ext" {
  name          = "%[1]s-ext"
  datacenter_id = "%[2]s"
  ovn {}
}

resource "ovirt_subnet" "ext" {
  network_id = ovirt_network.ext.id
  name       = "%[1]s-ext"
  cidr       = "192.0.2.0/24"
  gateway_ip = "192.0.2.1"
}

resource "ovirt_router" "r" {
  name                = "%[1]s"
  external_network_id = ovirt_subnet.ext.network_id
}

resource "ovirt_router_interface" "i" {
  router_id = ovirt_router.r.id
  subnet_id = ovirt_subnet.s.id
}

resource "ovirt_vm" "vm" {
  name        = "%[1]s"
  cluster_id  = "%[3]s"
  template_id = "%[4]s"
  memory      = 512
  nics {
    name            = "eth0"
    vnic_profile_id = ovirt_vnic_profile.p.id
    %[5]s
  }
  depends_on = [ovirt_subnet.s]
}

resource "ovirt_vnic" "eth1" {
  name            = "eth1"
  vm_id           = ovirt_vm.vm.id
  vnic_profile_id = ovirt_vnic_profile.p.id
  %[6]s
}
`, name, o.datacenterID, o.clusterID, o.templateID, eth0, eth1) + floating
	}
	floating := func(resourceName, ip string) string {
		return fmt.Sprintf(`
resource "ovirt_floating_ip" "%s" {
  network_id = ovirt_router.r.external_network_id
  vm_id      = ovirt_vm.vm.id
  nic_name   = "eth0"
  %s
  depends_on = [ovirt_router_interface.i]
}
`, resourceName, ip)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      resource.ComposeTestCheckFunc(testAccCheckVMDestroy, testAccCheckNetworkDestroy, testAccCheckOVNDestroy(t)),
		Steps: []resource.TestStep{
			{
				// eth1 gets its first address from the network provider
				Config: config(`ip_address = "10.71.0.20"
    secondary_ip_addresses = ["10.71.0.41", "10.71.0.40"]`, `secondary_ip_addresses = ["10.71.0.50"]`, ""),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckPortIP(t, "eth0", "10.71.0.20", "10.71.0.40", "10.71.0.41"), testAccCheckPortIP(t, "eth1", "", "10.71.0.50")),
			},
			{
				Config: config(`ip_address = "10.71.0.20"
    secondary_ip_addresses = ["10.71.0.41", "10.71.0.40"]`, "", floating("first", "")+floating("second", `nic_ip_address = "10.71.0.41"`)),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckPortIP(t, "eth1", ""),
					testAccCheckFloatingIPTarget(t, "first", "10.71.0.20"), testAccCheckFloatingIPTarget(t, "second", "10.71.0.41")),
			},
			{
				// the first address changes, the floating IP of the second one moves to a new one
				Config: config(`ip_address = "10.71.0.21"
    secondary_ip_addresses = ["10.71.0.42"]`, "", floating("first", "")+floating("second", `nic_ip_address = "10.71.0.42"`)),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckPortIP(t, "eth0", "10.71.0.21", "10.71.0.42"),
					testAccCheckFloatingIPTarget(t, "first", "10.71.0.21"), testAccCheckFloatingIPTarget(t, "second", "10.71.0.42")),
			},
			{
				Config: config(`ip_address = "10.71.0.21"`, "", floating("first", "")),
				Check:  resource.ComposeTestCheckFunc(testAccCheckPortIP(t, "eth0", "10.71.0.21"), testAccCheckFloatingIPTarget(t, "first", "10.71.0.21")),
			},
		},
	})
}

func testAccCheckFloatingIPTarget(t *testing.T, resourceName, ip string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		backend, err := testAccOVNBackend(t)
		if err != nil {
			return err
		}
		floatingIP, err := backend.FloatingIP(t.Context(), s.RootModule().Resources["ovirt_floating_ip."+resourceName].Primary.ID)
		if err != nil {
			return err
		}
		if floatingIP.PortIP != ip {
			return fmt.Errorf("floating IP %s leads to %s, want %s", resourceName, floatingIP.PortIP, ip)
		}
		return nil
	}
}

// The data sources find what the configuration creates. A network that is not in the
// engine yet or in several data centers must not disturb.
func TestAccOvirtOVN_dataSources(t *testing.T) {
	testAccSkipUnlessSet(t, envTestOVN)
	t.Setenv("OVIRT_LEGACY_NETWORK", "false")
	o := testAccFindObjects(t)
	name := testAccName("ovnd")
	config := testAccOVN(o, name, "one", 1400, false, 22, `dns_servers = ["10.71.0.53", "10.71.0.54"]`, "") + fmt.Sprintf(`
resource "ovirt_network" "ext" {
  name          = "%[1]s-ext"
  datacenter_id = "%[2]s"
  ovn {}
}

resource "ovirt_subnet" "ext" {
  network_id = ovirt_network.ext.id
  name       = "%[1]s-ext"
  cidr       = "192.0.2.0/24"
  gateway_ip = "192.0.2.1"
}

resource "ovirt_router" "r" {
  name                = "%[1]s"
  external_network_id = ovirt_subnet.ext.network_id
}

resource "ovirt_floating_ip" "f" {
  network_id  = ovirt_router.r.external_network_id
  description = "%[1]s"
}

resource "ovirt_load_balancer" "b" {
  name      = "%[1]s"
  subnet_id = ovirt_subnet.s.id
}

data "ovirt_network_providers" "all" {}

data "ovirt_networks" "n" {
  name_regex = "^${ovirt_network.n.name}$"
}

data "ovirt_subnets" "s" {
  network_id = ovirt_subnet.s.network_id
}

data "ovirt_subnets" "named" {
  name_regex = "^${ovirt_subnet.ext.name}$"
}

data "ovirt_security_groups" "g" {
  name_regex = "^${ovirt_security_group.g.name}$"
}

data "ovirt_security_groups" "default" {
  name_regex = "^(?i)default$"
}

data "ovirt_routers" "r" {
  name_regex = "^${ovirt_router.r.name}$"
}

data "ovirt_floating_ips" "f" {
  network_id = ovirt_floating_ip.f.network_id
  ip_address = ovirt_floating_ip.f.ip_address
}

data "ovirt_load_balancers" "b" {
  name_regex = "^${ovirt_load_balancer.b.name}$"
}
`, name, o.datacenterID)
	pair := func(data, list, attribute, resourceName, resourceAttribute string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr("data."+data, list+".#", "1"),
			resource.TestCheckResourceAttrPair("data."+data, list+".0."+attribute, resourceName, resourceAttribute))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      resource.ComposeTestCheckFunc(testAccCheckNetworkDestroy, testAccCheckOVNDestroy(t)),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.ovirt_networks.n", "networks.0.network_provider_id", "ovirt_network.n", "ovn.0.network_provider_id"),
					resource.TestCheckTypeSetElemAttrPair("data.ovirt_network_providers.all", "network_providers.*.id", "ovirt_network.n", "ovn.0.network_provider_id"),
					pair("ovirt_subnets.s", "subnets", "id", "ovirt_subnet.s", "id"),
					pair("ovirt_subnets.s", "subnets", "network_id", "ovirt_network.n", "id"),
					pair("ovirt_subnets.s", "subnets", "cidr", "ovirt_subnet.s", "cidr"),
					resource.TestCheckResourceAttr("data.ovirt_subnets.s", "subnets.0.dns_servers.#", "2"),
					pair("ovirt_subnets.named", "subnets", "id", "ovirt_subnet.ext", "id"),
					pair("ovirt_security_groups.g", "security_groups", "id", "ovirt_security_group.g", "id"),
					resource.TestCheckResourceAttr("data.ovirt_security_groups.default", "security_groups.#", "1"),
					pair("ovirt_routers.r", "routers", "id", "ovirt_router.r", "id"),
					pair("ovirt_routers.r", "routers", "external_ip_address", "ovirt_router.r", "external_ip_address"),
					resource.TestCheckResourceAttrSet("data.ovirt_routers.r", "routers.0.external_network_id"),
					pair("ovirt_floating_ips.f", "floating_ips", "id", "ovirt_floating_ip.f", "id"),
					resource.TestCheckResourceAttr("data.ovirt_floating_ips.f", "floating_ips.0.attached", "false"),
					pair("ovirt_load_balancers.b", "load_balancers", "id", "ovirt_load_balancer.b", "id"),
					pair("ovirt_load_balancers.b", "load_balancers", "ip_address", "ovirt_load_balancer.b", "ip_address"),
				),
			},
			{
				Config: config + `
data "ovirt_routers" "none" {
  name_regex = "^no such router$"
}
`,
				ExpectError: regexp.MustCompile("returned no results"),
			},
		},
	})
}

// The default network provider of a cluster, through the engine only.
func TestAccOvirtOVN_clusterProvider(t *testing.T) {
	testAccSkipUnlessSet(t, envTestOVN)
	o := testAccFindObjects(t)
	name := testAccName("ovnc")
	config := func(provider string) string {
		return fmt.Sprintf(`
resource "ovirt_datacenter" "dc" {
  name  = "%[1]s"
  local = false
}

data "ovirt_network_providers" "ovn" {}

resource "ovirt_cluster" "c" {
  name                  = "%[1]s"
  datacenter_id         = ovirt_datacenter.dc.id
  cpu_arch              = "%[2]s"
  cpu_type              = "%[3]s"
  compatibility_version = "%[4]s"
  %[5]s
}
`, name, o.cpuArch, o.cpuType, o.latestVersion, provider)
	}
	const ovn = "network_provider_id = data.ovirt_network_providers.ovn.network_providers.0.id"
	hasProvider := resource.TestCheckResourceAttrPair("ovirt_cluster.c", "network_provider_id", "data.ovirt_network_providers.ovn", "network_providers.0.id")
	hasNone := resource.TestCheckResourceAttr("ovirt_cluster.c", "network_provider_id", "")
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      resource.ComposeTestCheckFunc(testAccCheckClusterDestroy, testAccCheckDataCenterDestroy),
		Steps: []resource.TestStep{
			{Config: config(""), Check: hasNone},
			{Config: config(ovn), Check: hasProvider},
			{ResourceName: "ovirt_cluster.c", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"ksm", "management_network_id"}},
			// not configured: it stays as it is
			{Config: config(""), Check: hasProvider},
			{Config: config(`network_provider_id = "none"`), Check: resource.TestCheckResourceAttr("ovirt_cluster.c", "network_provider_id", "none")},
		},
	})
}

// The host refuses a network filter in OVN networks. The error has to have the reason,
// without waiting for the timeout.
func TestAccOvirtOVN_vmStartFailure(t *testing.T) {
	testAccSkipUnlessSet(t, envTestOVN)
	t.Setenv("OVIRT_LEGACY_NETWORK", "false")
	o := testAccFindObjects(t)
	name := testAccName("ovnf")
	config := testAccOVN(o, name, "one", 1400, false, 22, "", "")
	var profileID string
	var started time.Time
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      resource.ComposeTestCheckFunc(testAccCheckVMDestroy, testAccCheckNetworkDestroy, testAccCheckOVNDestroy(t)),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) error {
					profileID = s.RootModule().Resources["ovirt_vnic_profile.p"].Primary.ID
					return nil
				},
			},
			{
				PreConfig: func() {
					system := testAccProvider.Meta().(*ovirtsdk4.Connection).SystemService()
					var filterID string
					for _, filter := range system.NetworkFiltersService().List().MustSend().MustFilters().Slice() {
						if filter.MustName() == "vdsm-no-mac-spoofing" {
							filterID = filter.MustId()
						}
					}
					system.VnicProfilesService().ProfileService(profileID).Update().
						Profile(ovirtsdk4.NewVnicProfileBuilder().
							NetworkFilter(ovirtsdk4.NewNetworkFilterBuilder().Id(filterID).MustBuild()).MustBuild()).
						MustSend()
					started = time.Now()
				},
				Config: config + fmt.Sprintf(`
resource "ovirt_vm" "vm" {
  name        = "%[1]s"
  cluster_id  = "%[2]s"
  template_id = "%[3]s"
  memory      = 512
  nics {
    name            = "eth0"
    vnic_profile_id = ovirt_vnic_profile.p.id
  }
  depends_on = [ovirt_subnet.s]
}
`, name, o.clusterID, o.templateID),
				ExpectError: regexp.MustCompile(`filterref\s+is\s+not\s+supported`),
			},
		},
	})
	if elapsed := time.Since(started); elapsed > 5*time.Minute {
		t.Errorf("the failure took %s", elapsed)
	}
}
