// Copyright (C) 2019 oVirt Maintainers
// All rights reserved.
//
// This software may be modified and distributed under the terms
// of the BSD-2 license.  See the LICENSE file for details.

package ovirt

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

func TestAccOvirtImageTransfer_basic(t *testing.T) {
	o := testAccFindObjects(t)
	alias := testAccName("image")
	source := filepath.Join(t.TempDir(), "image.raw")
	if err := os.WriteFile(source, make([]byte, 1<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	var disk ovirtsdk4.Disk
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		IDRefreshName:     "ovirt_image_transfer.transfer",
		CheckDestroy:      testAccCheckDiskDestroy,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "ovirt_image_transfer" "transfer" {
  alias             = "%s"
  source_url        = "%s"
  storage_domain_id = "%s"
  sparse            = true
}
`, alias, source, o.storageDomainID),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDiskExists("ovirt_image_transfer.transfer", &disk),
					resource.TestCheckResourceAttr("ovirt_image_transfer.transfer", "alias", alias),
					resource.TestCheckResourceAttrPair("ovirt_image_transfer.transfer", "disk_id", "ovirt_image_transfer.transfer", "id"),
				),
			},
		},
	})
}
