// Copyright (C) 2018 Joey Ma <majunjiev@gmail.com>
// All rights reserved.
//
// This software may be modified and distributed under the terms
// of the BSD-2 license.  See the LICENSE file for details.

package ovirt

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

func TestAccOvirtStorageDomain_nfs(t *testing.T) {
	var sd ovirtsdk4.StorageDomain
	nfsAddr, nfsPath, ok := strings.Cut(testAccSkipUnlessSet(t, envTestNFS)[0], ":")
	if !ok {
		t.Fatalf("%s must be <address>:/<path>", envTestNFS)
	}
	o := testAccFindObjects(t)
	name, hostID, dcID := testAccName("sd"), o.hostID, o.datacenterID
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      testAccCheckStorageDomainDestroy,
		IDRefreshName:     "ovirt_storage_domain.dataNFS",
		Steps: []resource.TestStep{
			{
				Config: testAccStorageDomainNFS(name, hostID, dcID, nfsAddr, nfsPath),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckStorageDomainExists("ovirt_storage_domain.dataNFS", &sd),
					resource.TestCheckResourceAttr("ovirt_storage_domain.dataNFS", "name", name),
					resource.TestCheckResourceAttr("ovirt_storage_domain.dataNFS", "datacenter_id", dcID),
					resource.TestCheckResourceAttr("ovirt_storage_domain.dataNFS", "nfs.#", "1"),
					resource.TestCheckResourceAttr("ovirt_storage_domain.dataNFS", "nfs.0.address", nfsAddr),
					resource.TestCheckResourceAttr("ovirt_storage_domain.dataNFS", "nfs.0.path", nfsPath),
				),
			},
		},
	})
}

func testAccCheckStorageDomainDestroy(s *terraform.State) error {
	conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "ovirt_storage_domain" {
			continue
		}
		getResp, err := conn.SystemService().StorageDomainsService().
			StorageDomainService(rs.Primary.ID).
			Get().
			Send()
		if err != nil {
			if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
				continue
			}
			return err
		}
		if _, ok := getResp.StorageDomain(); ok {
			return fmt.Errorf("StorageDomain %s still exist", rs.Primary.ID)
		}
	}
	return nil
}

func testAccCheckStorageDomainExists(n string, v *ovirtsdk4.StorageDomain) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("Not found: %s", n)
		}
		if rs.Primary.ID == "" {
			return fmt.Errorf("No StorageDomain ID is set")
		}
		conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
		getResp, err := conn.SystemService().StorageDomainsService().
			StorageDomainService(rs.Primary.ID).
			Get().
			Send()
		if err != nil {
			return err
		}
		sd, ok := getResp.StorageDomain()
		if ok {
			*v = *sd
			return nil
		}
		return fmt.Errorf("StorageDomain %s not exist", rs.Primary.ID)
	}
}

func testAccStorageDomainNFS(name, hostID, dcID, nfsAddr, nfsPath string) string {
	return fmt.Sprintf(`
resource "ovirt_storage_domain" "dataNFS" {
  name              = "%s"
  host_id           = "%s"
  type              = "data"
  datacenter_id     = "%s"
  description       = "nfs storage domain descriptions"
  wipe_after_delete = "true"

  nfs {
    address = "%s"
    path    = "%s"
  }
}
`, name, hostID, dcID, nfsAddr, nfsPath)
}
