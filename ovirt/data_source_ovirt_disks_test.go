// Copyright (C) 2018 Joey Ma <majunjiev@gmail.com>
// All rights reserved.
//
// This software may be modified and distributed under the terms
// of the BSD-2 license.  See the LICENSE file for details.

package ovirt

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccOvirtDisksDataSource_nameRegexFilter(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("disk")
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: o.disk("d1", name+"-1", 1) + o.disk("d2", name+"-2", 2) + fmt.Sprintf(`
data "ovirt_disks" "name_regex_filtered" {
  name_regex = "^%s-*"
  depends_on = [ovirt_disk.d1, ovirt_disk.d2]
}
`, name),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_disks.name_regex_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_disks.name_regex_filtered", "disks.#", "2"),
					resource.TestMatchResourceAttr("data.ovirt_disks.name_regex_filtered", "disks.0.name", regexp.MustCompile("^"+name+"-[12]$")),
					resource.TestMatchResourceAttr("data.ovirt_disks.name_regex_filtered", "disks.1.name", regexp.MustCompile("^"+name+"-[12]$")),
				),
			},
		},
	})
}

func TestAccOvirtDisksDataSource_searchFilter(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("disk")
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: o.disk("d1", name+"-1", 1) + o.disk("d2", name+"-2", 2) + fmt.Sprintf(`
data "ovirt_disks" "search_filtered" {
  search = {
    criteria       = "name = %s-* and provisioned_size > 1073741824"
    max            = 2
    case_sensitive = false
  }
  depends_on = [ovirt_disk.d1, ovirt_disk.d2]
}
`, name),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_disks.search_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_disks.search_filtered", "disks.#", "1"),
					resource.TestCheckResourceAttr("data.ovirt_disks.search_filtered", "disks.0.name", name+"-2"),
					resource.TestCheckResourceAttr("data.ovirt_disks.search_filtered", "disks.0.size", "2147483648"),
				),
			},
		},
	})
}
