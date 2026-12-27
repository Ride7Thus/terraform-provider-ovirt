package ovirt

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestDataSourceID(t *testing.T) {
	id := func(name string, arguments map[string]interface{}, keys ...string) string {
		return dataSourceID(schema.TestResourceDataRaw(t, ProviderContext()().DataSourcesMap[name].Schema, arguments), keys...)
	}
	vms := func(criteria, regex string) string {
		return id("ovirt_vms", map[string]interface{}{
			"name_regex": regex,
			"search":     map[string]interface{}{"criteria": criteria, "max": "2", "case_sensitive": "false"},
		}, "search", "name_regex")
	}
	first := vms("name = a", "^a")
	for i := 0; i < 20; i++ {
		if again := vms("name = a", "^a"); again != first {
			t.Fatalf("the ID of the same query changed from %s to %s", first, again)
		}
	}
	if vms("name = b", "^a") == first || vms("name = a", "^b") == first {
		t.Error("different queries have the same ID")
	}
	latest := func(v bool) string {
		return id("ovirt_templates", map[string]interface{}{"latest": v}, "search", "name_regex", "latest")
	}
	if latest(true) == latest(false) {
		t.Error("latest does not change the ID")
	}
}
