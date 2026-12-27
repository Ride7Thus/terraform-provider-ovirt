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

func TestAccOvirtClustersDataSource_nameRegexFilter(t *testing.T) {
	o := testAccFindObjects(t)
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "ovirt_clusters" "name_regex_filtered" {
  name_regex = %q
}

output "whole" {
  value = data.ovirt_clusters.name_regex_filtered
}
`, "^"+regexp.QuoteMeta(o.clusterName)+"$"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_clusters.name_regex_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_clusters.name_regex_filtered", "clusters.#", "1"),
					resource.TestCheckResourceAttr("data.ovirt_clusters.name_regex_filtered", "clusters.0.name", o.clusterName),
				),
			},
		},
	})
}

func TestAccOvirtClustersDataSource_searchFilter(t *testing.T) {
	o := testAccFindObjects(t)
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "ovirt_clusters" "search_filtered" {
  search = {
    criteria       = "name = %s"
    max            = 2
    case_sensitive = false
  }
}
`, o.clusterName),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_clusters.search_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_clusters.search_filtered", "clusters.#", "1"),
					resource.TestCheckResourceAttr("data.ovirt_clusters.search_filtered", "clusters.0.name", o.clusterName),
				),
			},
		},
	})
}
