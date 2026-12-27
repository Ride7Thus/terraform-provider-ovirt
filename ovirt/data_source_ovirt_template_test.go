package ovirt

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccOvirtTemplatesDataSource_nameRegexFilter(t *testing.T) {
	o := testAccFindObjects(t)
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "ovirt_templates" "name_regex_filtered" {
  name_regex = %q
}
`, "^"+regexp.QuoteMeta(o.templateName)+"$"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_templates.name_regex_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_templates.name_regex_filtered", "templates.#", "1"),
					resource.TestCheckResourceAttr("data.ovirt_templates.name_regex_filtered", "templates.0.name", o.templateName),
				),
			},
		},
	})
}

func TestAccOvirtTemplatesDataSource_searchFilter(t *testing.T) {
	o := testAccFindObjects(t)
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "ovirt_templates" "search_filtered" {
  search = {
    criteria       = "name = %s"
    max            = 2
    case_sensitive = false
  }
}
`, o.templateName),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtDataSourceID("data.ovirt_templates.search_filtered"),
					resource.TestCheckResourceAttr("data.ovirt_templates.search_filtered", "templates.#", "1"),
					resource.TestCheckResourceAttr("data.ovirt_templates.search_filtered", "templates.0.name", o.templateName),
				),
			},
		},
	})
}
