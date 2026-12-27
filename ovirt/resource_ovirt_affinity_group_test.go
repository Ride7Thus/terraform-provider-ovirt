package ovirt

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

func TestAccOvirtAffinityGroup_basic(t *testing.T) {
	var affinityGroup ovirtsdk4.AffinityGroup
	resourceName := "ovirt_affinity_group.affinity_group"
	o := testAccFindObjects(t)
	rString := testAccName("ag")
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      testAccCheckAffinityGroupDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccAffinityGroupBasic(o, rString),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckAffinityGroupExists(resourceName, &affinityGroup),
					testAccCheckAffinityGroupBasicValues(&affinityGroup),
					resource.TestCheckResourceAttr(resourceName, "name", rString),
					resource.TestCheckResourceAttr(resourceName, "description", fmt.Sprintf("Desc of affinity group %s", rString)),
					resource.TestCheckResourceAttr(resourceName, "priority", "3"),
					resource.TestCheckResourceAttr(resourceName, "host_enforcing", "false"),
					resource.TestCheckResourceAttr(resourceName, "host_positive", "false"),
					resource.TestCheckResourceAttr(resourceName, "vm_enforcing", "false"),
					resource.TestCheckResourceAttr(resourceName, "vm_positive", "true"),
					resource.TestCheckResourceAttr(resourceName, "host_list.#", "0"),
				),
			},
			{
				Config: testAccAffinityGroupBasicUpdate(o, rString),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckAffinityGroupExists(resourceName, &affinityGroup),
					testAccCheckAffinityGroupBasicUpdateValues(&affinityGroup),
					resource.TestCheckResourceAttr(resourceName, "name", rString),
					resource.TestCheckResourceAttr(resourceName, "host_enforcing", "true"),
					resource.TestCheckResourceAttr(resourceName, "host_positive", "true"),
					resource.TestCheckResourceAttr(resourceName, "vm_enforcing", "false"),
					resource.TestCheckResourceAttr(resourceName, "vm_positive", "false"),
					resource.TestCheckResourceAttr(resourceName, "vm_list.#", "0"),
				),
			},
			{
				ResourceName: resourceName,
				ImportState:  true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return o.clusterID + ":" + s.RootModule().Resources[resourceName].Primary.ID, nil
				},
				ImportStateVerify: true,
			},
		},
	})
}

func testAccCheckAffinityGroupDestroy(s *terraform.State) error {
	conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "ovirt_affinity_group" {
			continue
		}
		getResp, err := conn.SystemService().
			ClustersService().
			ClusterService(rs.Primary.Attributes["cluster_id"]).
			AffinityGroupsService().
			GroupService(rs.Primary.ID).
			Get().
			Send()
		if err != nil {
			if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
				continue
			}
			return err
		}
		if _, ok := getResp.Group(); ok {
			return fmt.Errorf("Affinity Group %s still exist", rs.Primary.ID)
		}
	}
	return nil
}

func testAccCheckAffinityGroupExists(n string, v *ovirtsdk4.AffinityGroup) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("Not found: %s", n)
		}
		if rs.Primary.ID == "" {
			return fmt.Errorf("No Cluster ID is set")
		}
		conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
		getResp, err := conn.SystemService().ClustersService().
			ClusterService(rs.Primary.Attributes["cluster_id"]).
			AffinityGroupsService().
			GroupService(rs.Primary.ID).
			Get().
			Send()
		if err != nil {
			return err
		}
		group, ok := getResp.Group()
		if ok {
			*v = *group
			return nil
		}
		return fmt.Errorf("Affinity Group %s not exist", rs.Primary.ID)
	}
}

func testAccCheckAffinityGroupBasicValues(group *ovirtsdk4.AffinityGroup) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if group.MustVmsRule().MustEnabled() != true {
			return fmt.Errorf("bad upstream state, VM rule not enabled")
		}
		if group.MustVmsRule().MustEnforcing() != false {
			return fmt.Errorf("bad upstream state, VM rule enforcing")
		}
		if group.MustVmsRule().MustPositive() != true {
			return fmt.Errorf("bad upstream state, VM rule not positive affinity")
		}
		if group.MustHostsRule().MustEnabled() != false {
			return fmt.Errorf("bad upstream state, Hosts rule enabled")
		}
		return nil
	}
}

func testAccCheckAffinityGroupBasicUpdateValues(group *ovirtsdk4.AffinityGroup) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if group.MustHostsRule().MustEnabled() != true {
			return fmt.Errorf("bad upstream state, host rule not enabled")
		}
		if group.MustHostsRule().MustEnforcing() != true {
			return fmt.Errorf("bad upstream state, host rule not enforcing")
		}
		if group.MustHostsRule().MustPositive() != true {
			return fmt.Errorf("bad upstream state, host rule not positive affinity")
		}
		if group.MustVmsRule().MustEnabled() != false {
			return fmt.Errorf("bad upstream state, vms rule enabled")
		}
		return nil
	}
}

func testAccAffinityGroupBasic(o *testAccObjects, name string) string {
	return o.vmDown("vm1", name+"-1") + o.vmDown("vm2", name+"-2") + fmt.Sprintf(`
resource "ovirt_affinity_group" "affinity_group" {
  name        = "%[1]s"
  description = "Desc of affinity group %[1]s"
  priority    = "3.0"
  cluster_id  = "%[2]s"

  vm_enforcing = false
  vm_positive  = true
  vm_list      = sort([ovirt_vm.vm1.id, ovirt_vm.vm2.id])
}
`, name, o.clusterID)
}

func testAccAffinityGroupBasicUpdate(o *testAccObjects, name string) string {
	return o.vmDown("vm1", name+"-1") + o.vmDown("vm2", name+"-2") + fmt.Sprintf(`
resource "ovirt_affinity_group" "affinity_group" {
  name        = "%[1]s"
  description = "Desc of affinity group %[1]s"
  cluster_id  = "%[2]s"

  host_enforcing = true
  host_positive  = true
  host_list      = ["%[3]s"]
}
`, name, o.clusterID, o.hostID)
}
