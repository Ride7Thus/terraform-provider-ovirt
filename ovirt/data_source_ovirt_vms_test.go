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
)

func TestAccOvirtVMsDataSource_nameRegexFilter(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("vms")
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: o.vmDown("vm", name) + fmt.Sprintf(`
data "ovirt_vms" "name_regex_filtered" {
  name_regex = "^%s*"
  depends_on = [ovirt_vm.vm]
}
`, name),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_vms.name_regex_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_vms.name_regex_filtered", "vms.#", "1"),
					resource.TestCheckResourceAttr("data.ovirt_vms.name_regex_filtered", "vms.0.name", name),
				),
			},
		},
	})
}

func TestAccOvirtVMsDataSource_searchFilter(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("vms")
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: o.vmDown("vm", name) + fmt.Sprintf(`
data "ovirt_vms" "search_filtered" {
  search = {
    criteria       = "name = %s and status = down"
    max            = 2
    case_sensitive = false
  }
  depends_on = [ovirt_vm.vm]
}
`, name),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_vms.search_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_vms.search_filtered", "vms.#", "1"),
					resource.TestCheckResourceAttr("data.ovirt_vms.search_filtered", "vms.0.name", name),
					resource.TestCheckResourceAttr("data.ovirt_vms.search_filtered", "vms.0.status", "down"),
					resource.TestCheckResourceAttr("data.ovirt_vms.search_filtered", "vms.0.cluster_id", o.clusterID),
					resource.TestCheckResourceAttr("data.ovirt_vms.search_filtered", "vms.0.memory", "256"),
				),
			},
		},
	})
}
