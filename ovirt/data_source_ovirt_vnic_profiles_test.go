package ovirt

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccOvirtVNicProfilesDataSource_nameRegexFilter(t *testing.T) {
	o := testAccFindObjects(t)
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: o.network("network", testAccName("net")) + `
resource "ovirt_vnic_profile" "mirror" {
  name           = "mirror"
  network_id     = ovirt_network.network.id
  migratable     = true
  port_mirroring = true
}

resource "ovirt_vnic_profile" "no_mirror" {
  name           = "no_mirror"
  network_id     = ovirt_network.network.id
  migratable     = true
  port_mirroring = false
}

data "ovirt_vnic_profiles" "name_regex_filtered" {
  name_regex = ".*mirror$"
  network_id = ovirt_network.network.id
  depends_on = [ovirt_vnic_profile.mirror, ovirt_vnic_profile.no_mirror]
}
`,
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_vnic_profiles.name_regex_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_vnic_profiles.name_regex_filtered", "vnic_profiles.#", "2"),
					resource.TestMatchResourceAttr("data.ovirt_vnic_profiles.name_regex_filtered", "vnic_profiles.0.name", regexp.MustCompile("^(no_)?mirror$")),
					resource.TestMatchResourceAttr("data.ovirt_vnic_profiles.name_regex_filtered", "vnic_profiles.1.name", regexp.MustCompile("^(no_)?mirror$")),
				),
			},
		},
	})
}
