// Copyright (C) 2018 Joey Ma <majunjiev@gmail.com>
// All rights reserved.
//
// This software may be modified and distributed under the terms
// of the BSD-2 license.  See the LICENSE file for details.

package ovirt

import (
	"fmt"
	"slices"
	"sort"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

func TestAccOvirtTag_basic(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("tag")
	var tag ovirtsdk4.Tag
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		IDRefreshName:     "ovirt_tag.tag",
		CheckDestroy:      testAccCheckTagDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccTag(o, name, name, "my new tag", "ovirt_vm.vm1.id, ovirt_vm.vm2.id, ovirt_vm.vm3.id", o.hostID),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtTagExists("ovirt_tag.tag", &tag),
					resource.TestCheckResourceAttr("ovirt_tag.tag", "name", name),
					resource.TestCheckResourceAttr("ovirt_tag.tag", "description", "my new tag"),
					resource.TestCheckResourceAttr("ovirt_tag.tag", "vm_ids.#", "3"),
					testAccCheckOvirtTagAttachedEntities(&tag, "vm_ids", []string{
						"ovirt_vm.vm1", "ovirt_vm.vm2", "ovirt_vm.vm3",
					}),
					resource.TestCheckResourceAttr("ovirt_tag.tag", "host_ids.#", "1"),
					testAccCheckOvirtTagAttachedEntities(&tag, "host_ids", []string{
						o.hostID,
					}),
				),
			},
			{
				Config: testAccTag(o, name, name+"-update", "my updated new tag", "ovirt_vm.vm1.id, ovirt_vm.vm4.id", ""),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtTagExists("ovirt_tag.tag", &tag),
					resource.TestCheckResourceAttr("ovirt_tag.tag", "name", name+"-update"),
					resource.TestCheckResourceAttr("ovirt_tag.tag", "description", "my updated new tag"),
					resource.TestCheckResourceAttr("ovirt_tag.tag", "vm_ids.#", "2"),
					testAccCheckOvirtTagAttachedEntities(&tag, "vm_ids", []string{
						"ovirt_vm.vm1", "ovirt_vm.vm4",
					}),
					resource.TestCheckResourceAttr("ovirt_tag.tag", "host_ids.#", "0"),
					testAccCheckOvirtTagAttachedEntities(&tag, "host_ids", nil),
				),
			},
		},
	})
}

func testAccCheckTagDestroy(s *terraform.State) error {
	conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "ovirt_tag" {
			continue
		}
		getResp, err := conn.SystemService().TagsService().
			TagService(rs.Primary.ID).
			Get().
			Send()
		if err != nil {
			if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
				continue
			}
			return err
		}
		if _, ok := getResp.Tag(); ok {
			return fmt.Errorf("Tag %s still exist", rs.Primary.ID)
		}
	}
	return nil
}

func testAccCheckOvirtTagExists(n string, v *ovirtsdk4.Tag) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("Not found: %s", n)
		}
		if rs.Primary.ID == "" {
			return fmt.Errorf("No Tag ID is set")
		}
		conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
		getResp, err := conn.SystemService().TagsService().
			TagService(rs.Primary.ID).
			Get().
			Send()
		if err != nil {
			return err
		}
		tag, ok := getResp.Tag()
		if ok {
			*v = *tag
			return nil
		}
		return fmt.Errorf("Tag %s not exist", rs.Primary.ID)
	}
}

// testAccCheckOvirtTagAttachedEntities expects IDs or addresses of resources.
func testAccCheckOvirtTagAttachedEntities(v *ovirtsdk4.Tag, field string, expected []string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		systemService := testAccProvider.Meta().(*ovirtsdk4.Connection).SystemService()
		var ids []string
		var err error
		switch field {
		case "vm_ids":
			ids, err = searchVmsByTag(systemService.VmsService(), v.MustName())
		case "host_ids":
			ids, err = searchHostsByTag(systemService.HostsService(), v.MustName())
		default:
			return fmt.Errorf("Unsupported Tag attached to Entity %s", field)
		}
		if err != nil {
			return err
		}
		want := make([]string, 0, len(expected))
		for _, e := range expected {
			if rs, ok := s.RootModule().Resources[e]; ok {
				e = rs.Primary.ID
			}
			want = append(want, e)
		}
		sort.Strings(ids)
		sort.Strings(want)
		if !slices.Equal(ids, want) {
			return fmt.Errorf("Attribute '%s' expected %#v, got %#v", field, want, ids)
		}
		return nil
	}
}

func testAccTag(o *testAccObjects, vmName, name, description, vms, hostID string) string {
	hosts := ""
	if hostID != "" {
		hosts = fmt.Sprintf("host_ids = [%q]", hostID)
	}
	return o.vmDown("vm1", vmName+"-1") + o.vmDown("vm2", vmName+"-2") +
		o.vmDown("vm3", vmName+"-3") + o.vmDown("vm4", vmName+"-4") + fmt.Sprintf(`
resource "ovirt_tag" "tag" {
  name        = "%s"
  parent_id   = "%s"
  description = "%s"
  vm_ids      = [%s]
  %s
}
`, name, rootTagID, description, vms, hosts)
}
