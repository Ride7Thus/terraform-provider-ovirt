// Copyright (C) 2019 Joey Ma <majunjiev@gmail.com>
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

func TestAccOvirtHostsDataSource_nameRegexFilter(t *testing.T) {
	o := testAccFindObjects(t)
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "ovirt_hosts" "name_regex_filtered" {
  name_regex = %q
}
`, "^"+regexp.QuoteMeta(o.hostName)+"$"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_hosts.name_regex_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_hosts.name_regex_filtered", "hosts.#", "1"),
					resource.TestCheckResourceAttr("data.ovirt_hosts.name_regex_filtered", "hosts.0.name", o.hostName),
				),
			},
		},
	})
}

func TestAccOvirtHostsDataSource_searchFilter(t *testing.T) {
	o := testAccFindObjects(t)
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "ovirt_hosts" "search_filtered" {
  search = {
    criteria       = "name = %s"
    max            = 2
    case_sensitive = false
  }
}
`, o.hostName),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_hosts.search_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_hosts.search_filtered", "hosts.#", "1"),
					resource.TestCheckResourceAttr("data.ovirt_hosts.search_filtered", "hosts.0.name", o.hostName),
				),
			},
		},
	})
}
