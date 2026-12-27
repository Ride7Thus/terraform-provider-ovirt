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

func TestAccOvirtDisk_basic(t *testing.T) {
	var disk ovirtsdk4.Disk
	o := testAccFindObjects(t)
	name := testAccName("disk")
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		IDRefreshName:     "ovirt_disk.disk",
		CheckDestroy:      testAccCheckDiskDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccDisk(o, name, name, 2),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDiskExists("ovirt_disk.disk", &disk),
					resource.TestCheckResourceAttr("ovirt_disk.disk", "name", name),
					resource.TestCheckResourceAttr("ovirt_disk.disk", "alias", name),
					resource.TestCheckResourceAttr("ovirt_disk.disk", "size", "2"),
					resource.TestCheckResourceAttr("ovirt_disk.disk", "format", "cow"),
				),
			},
			{
				Config: testAccDisk(o, name, name+"-update", 3),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDiskExists("ovirt_disk.disk", &disk),
					resource.TestCheckResourceAttr("ovirt_disk.disk", "name", name+"-update"),
					resource.TestCheckResourceAttr("ovirt_disk.disk", "alias", name+"-update"),
					resource.TestCheckResourceAttr("ovirt_disk.disk", "size", "3"),
					resource.TestCheckResourceAttr("ovirt_disk.disk", "format", "cow"),
				),
			},
		},
	})
}

func testAccCheckDiskDestroy(s *terraform.State) error {
	conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "ovirt_disk" && rs.Type != "ovirt_image_transfer" {
			continue
		}
		getResp, err := conn.SystemService().DisksService().
			DiskService(rs.Primary.ID).
			Get().
			Send()
		if err != nil {
			if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
				continue
			}
			return err
		}
		if _, ok := getResp.Disk(); ok {
			return fmt.Errorf("Disk %s still exist", rs.Primary.ID)
		}
	}
	return nil
}

func testAccCheckOvirtDiskExists(n string, v *ovirtsdk4.Disk) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("Not found: %s", n)
		}
		if rs.Primary.ID == "" {
			return fmt.Errorf("No Disk ID is set")
		}
		conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
		getResp, err := conn.SystemService().DisksService().
			DiskService(rs.Primary.ID).
			Get().
			Send()
		if err != nil {
			return err
		}
		disk, ok := getResp.Disk()
		if ok {
			*v = *disk
			return nil
		}
		return fmt.Errorf("Disk %s not exist", rs.Primary.ID)
	}
}

func testAccDisk(o *testAccObjects, vmName, diskName string, size int) string {
	return o.disk("disk", diskName, size) + o.vmDown("vm", vmName, `
  block_device {
    disk_id   = ovirt_disk.disk.id
    interface = "virtio"
  }`)
}
