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

func TestAccOvirtDataCentersDataSource_nameRegexFilter(t *testing.T) {
	o := testAccFindObjects(t)
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "ovirt_datacenters" "name_regex_filtered" {
  name_regex = %q
}
`, "^"+regexp.QuoteMeta(o.datacenterName)+"$"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_datacenters.name_regex_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_datacenters.name_regex_filtered", "datacenters.#", "1"),
					resource.TestCheckResourceAttr("data.ovirt_datacenters.name_regex_filtered", "datacenters.0.name", o.datacenterName),
				),
			},
		},
	})
}

func TestAccOvirtDataCentersDataSource_searchFilter(t *testing.T) {
	o := testAccFindObjects(t)
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "ovirt_datacenters" "search_filtered" {
  search = {
    criteria       = "name = %s and status = up and Storage.name = %s"
    max            = 2
    case_sensitive = false
  }
}
`, o.datacenterName, o.storageName),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_datacenters.search_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_datacenters.search_filtered", "datacenters.#", "1"),
					resource.TestCheckResourceAttr("data.ovirt_datacenters.search_filtered", "datacenters.0.name", o.datacenterName),
				),
			},
		},
	})
}
