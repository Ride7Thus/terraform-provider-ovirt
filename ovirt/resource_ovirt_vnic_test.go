// Copyright (C) 2018 Joey Ma <majunjiev@gmail.com>
// All rights reserved.
//
// This software may be modified and distributed under the terms
// of the BSD-2 license.  See the LICENSE file for details.

package ovirt

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

func TestAccOvirtVnic_basic(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("vnic")
	var nic ovirtsdk4.Nic
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      testAccCheckVnicDestroy,
		IDRefreshName:     "ovirt_vnic.nic",
		Steps: []resource.TestStep{
			{
				Config: testAccVnic(o, name, "vm1", "eth0"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVnicExists("ovirt_vnic.nic", &nic),
					resource.TestCheckResourceAttr("ovirt_vnic.nic", "name", "eth0"),
					resource.TestCheckResourceAttrPair("ovirt_vnic.nic", "vm_id", "ovirt_vm.vm1", "id"),
					resource.TestCheckResourceAttr("ovirt_vnic.nic", "vnic_profile_id", o.vnicProfileID),
				),
			},
			{
				Config: testAccVnic(o, name, "vm2", "eth1"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVnicExists("ovirt_vnic.nic", &nic),
					resource.TestCheckResourceAttr("ovirt_vnic.nic", "name", "eth1"),
					resource.TestCheckResourceAttrPair("ovirt_vnic.nic", "vm_id", "ovirt_vm.vm2", "id"),
					resource.TestCheckResourceAttr("ovirt_vnic.nic", "vnic_profile_id", o.vnicProfileID),
				),
			},
		},
	})
}

func testAccCheckVnicDestroy(s *terraform.State) error {
	conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "ovirt_vnic" {
			continue
		}
		parts, err := parseResourceID(rs.Primary.ID, 2)
		if err != nil {
			return err
		}
		vmID, nicID := parts[0], parts[1]

		getResp, err := conn.SystemService().VmsService().
			VmService(vmID).
			NicsService().
			NicService(nicID).
			Get().
			Send()
		if err != nil {
			if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
				continue
			}
			return err
		}
		if _, ok := getResp.Nic(); ok {
			return fmt.Errorf("Vnic %s still exist", rs.Primary.ID)
		}
	}
	return nil
}

func testAccCheckOvirtVnicExists(n string, v *ovirtsdk4.Nic) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("Not found: %s", n)
		}
		if rs.Primary.ID == "" {
			return fmt.Errorf("No Vnic ID is set")
		}

		parts, err := parseResourceID(rs.Primary.ID, 2)
		if err != nil {
			return err
		}
		vmID, nicID := parts[0], parts[1]

		conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
		getResp, err := conn.SystemService().VmsService().
			VmService(vmID).
			NicsService().
			NicService(nicID).
			Get().
			Send()
		if err != nil {
			return err
		}
		nic, ok := getResp.Nic()
		if ok {
			*v = *nic
			return nil
		}
		return fmt.Errorf("Vnic %s not exist", rs.Primary.ID)
	}
}

func testAccVnic(o *testAccObjects, vmName, vm, name string) string {
	return o.vmDown("vm1", vmName+"-1") + o.vmDown("vm2", vmName+"-2") + fmt.Sprintf(`
resource "ovirt_vnic" "nic" {
  name            = "%s"
  vm_id           = ovirt_vm.%s.id
  vnic_profile_id = "%s"
}
`, name, vm, o.vnicProfileID)
}
