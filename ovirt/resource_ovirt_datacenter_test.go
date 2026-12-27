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

func TestAccOvirtDataCenter_basic(t *testing.T) {
	name := testAccName("dc")
	var dc ovirtsdk4.DataCenter
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		IDRefreshName:     "ovirt_datacenter.datacenter",
		CheckDestroy:      testAccCheckDataCenterDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccDataCenter(name, "my new dc", false),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataCenterExists("ovirt_datacenter.datacenter", &dc),
					resource.TestCheckResourceAttr("ovirt_datacenter.datacenter", "name", name),
					resource.TestCheckResourceAttr("ovirt_datacenter.datacenter", "local", "false"),
					resource.TestCheckResourceAttrSet("ovirt_datacenter.datacenter", "status"),
				),
			},
			{
				Config: testAccDataCenter(name+"-update", "my updated new dc", true),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataCenterExists("ovirt_datacenter.datacenter", &dc),
					resource.TestCheckResourceAttr("ovirt_datacenter.datacenter", "name", name+"-update"),
					resource.TestCheckResourceAttr("ovirt_datacenter.datacenter", "local", "true"),
				),
			},
		},
	})
}

func testAccCheckDataCenterDestroy(s *terraform.State) error {
	conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "ovirt_datacenter" {
			continue
		}
		getResp, err := conn.SystemService().DataCentersService().
			DataCenterService(rs.Primary.ID).
			Get().
			Send()
		if err != nil {
			if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
				continue
			}
			return err
		}
		if _, ok := getResp.DataCenter(); ok {
			return fmt.Errorf("DataCenter %s still exist", rs.Primary.ID)
		}
	}
	return nil
}

func testAccCheckOvirtDataCenterExists(n string, v *ovirtsdk4.DataCenter) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("Not found: %s", n)
		}
		if rs.Primary.ID == "" {
			return fmt.Errorf("No DataCenter ID is set")
		}
		conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
		getResp, err := conn.SystemService().DataCentersService().
			DataCenterService(rs.Primary.ID).
			Get().
			Send()
		if err != nil {
			return err
		}
		dc, ok := getResp.DataCenter()
		if ok {
			*v = *dc
			return nil
		}
		return fmt.Errorf("DataCenter %s not exist", rs.Primary.ID)
	}
}

func testAccDataCenter(name, description string, local bool) string {
	return fmt.Sprintf(`
resource "ovirt_datacenter" "datacenter" {
  name        = "%s"
  description = "%s"
  local       = %t
}
`, name, description, local)
}
