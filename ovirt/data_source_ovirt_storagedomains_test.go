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

func TestAccOvirtStorageDomainsDataSource_nameRegexFilter(t *testing.T) {
	o := testAccFindObjects(t)
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "ovirt_storagedomains" "name_regex_filtered" {
  name_regex = %q
}
`, "^"+regexp.QuoteMeta(o.storageName)+"$"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_storagedomains.name_regex_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_storagedomains.name_regex_filtered", "storagedomains.#", "1"),
					resource.TestCheckResourceAttr("data.ovirt_storagedomains.name_regex_filtered", "storagedomains.0.name", o.storageName),
				),
			},
		},
	})
}

func TestAccOvirtStorageDomainsDataSource_searchFilter(t *testing.T) {
	o := testAccFindObjects(t)
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "ovirt_storagedomains" "search_filtered" {
  search = {
    criteria       = "status != unattached and name = %s and datacenter = %s"
    max            = 2
    case_sensitive = false
  }
}
`, o.storageName, o.datacenterName),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_storagedomains.search_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_storagedomains.search_filtered", "storagedomains.#", "1"),
					resource.TestCheckResourceAttr("data.ovirt_storagedomains.search_filtered", "storagedomains.0.name", o.storageName),
					testCheckResourceAttrNotEqual("data.ovirt_storagedomains.search_filtered", "storagedomains.0.external_status", true, ""),
				),
			},
		},
	})
}
