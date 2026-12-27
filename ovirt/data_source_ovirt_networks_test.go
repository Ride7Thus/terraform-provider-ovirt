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

func TestAccOvirtNetworksDataSource_nameRegexFilter(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("net")
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: o.network("network", name) + fmt.Sprintf(`
data "ovirt_networks" "name_regex_filtered" {
  name_regex = "^%s*"
  depends_on = [ovirt_network.network]
}
`, name),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_networks.name_regex_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_networks.name_regex_filtered", "networks.#", "1"),
					resource.TestCheckResourceAttr("data.ovirt_networks.name_regex_filtered", "networks.0.name", name),
				),
			},
		},
	})
}

func TestAccOvirtNetworksDataSource_searchFilter(t *testing.T) {
	o := testAccFindObjects(t)
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "ovirt_networks" "search_filtered" {
  search = {
    criteria       = "datacenter = %s and name = %s"
    max            = 1
    case_sensitive = false
  }
}
`, o.datacenterName, o.networkName),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_networks.search_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_networks.search_filtered", "networks.#", "1"),
					resource.TestCheckResourceAttr("data.ovirt_networks.search_filtered", "networks.0.name", o.networkName),
				),
			},
		},
	})
}
