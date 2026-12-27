package ovirt

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccOvirtNicsDataSource_nameRegexFilter(t *testing.T) {
	o := testAccFindObjects(t)
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: o.vmDown("vm", testAccName("nics"), fmt.Sprintf(`
  nics {
    name            = "eth0"
    vnic_profile_id = "%[1]s"
  }
  nics {
    name            = "data0"
    vnic_profile_id = "%[1]s"
  }`, o.vnicProfileID)) + `
data "ovirt_nics" "name_regex_filtered" {
  name_regex = "^eth0*"
  vm_id      = ovirt_vm.vm.id
}
`,
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_nics.name_regex_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_nics.name_regex_filtered", "nics.#", "1"),
					resource.TestCheckResourceAttr("data.ovirt_nics.name_regex_filtered", "nics.0.name", "eth0"),
					resource.TestCheckResourceAttrSet("data.ovirt_nics.name_regex_filtered", "nics.0.mac_address"),
				),
			},
		},
	})
}
