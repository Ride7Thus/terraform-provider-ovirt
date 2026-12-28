package ovirt

import (
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

func TestWithProperties(t *testing.T) {
	property := func(name, value string) *ovirtsdk4.CustomProperty {
		return ovirtsdk4.NewCustomPropertyBuilder().Name(name).Value(value).MustBuild()
	}
	values := func(properties []*ovirtsdk4.CustomProperty) map[string]string {
		result := map[string]string{}
		for _, p := range properties {
			result[p.MustName()] = p.MustValue()
		}
		return result
	}
	current := []*ovirtsdk4.CustomProperty{property("foreign", "1"), property("a", "1"), property("b", "1")}
	got := withProperties(current, map[string]string{"a": "1", "b": "1"}, map[string]string{"b": "2", "c": "3"})
	if want := map[string]string{"foreign": "1", "b": "2", "c": "3"}; len(got) != 3 || !reflect.DeepEqual(values(got), want) {
		t.Errorf("got %v, want %v", values(got), want)
	}
	configured := configuredProperties(current, map[string]string{"a": "old", "gone": "1"})
	if want := []map[string]interface{}{{"name": "a", "value": "1"}}; !reflect.DeepEqual(configured, want) {
		t.Errorf("got %v, want %v", configured, want)
	}
}

func TestVnicProfilePlan(t *testing.T) {
	groups := map[string]interface{}{"name": "SecurityGroups", "value": "g"}
	for name, tc := range map[string]struct {
		legacy     bool
		properties []interface{}
		want       string
	}{
		"groups as a property":         {true, []interface{}{groups}, ""},
		"groups as a property, OVN":    {false, []interface{}{groups}, "use security_group_ids"},
		"other property":               {false, []interface{}{map[string]interface{}{"name": "queues", "value": "2"}}, ""},
		"one property with two values": {true, []interface{}{groups, map[string]interface{}{"name": "SecurityGroups", "value": "h"}}, "twice"},
	} {
		c := &providerContext{semaphores: newSemaphoreProvider()}
		c.networks.legacy = tc.legacy
		_, err := resourceOvirtVnicProfile(c).Diff(t.Context(), nil, terraform.NewResourceConfigRaw(
			map[string]interface{}{"name": "p", "network_id": "n", "custom_properties": tc.properties}), nil)
		if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

// Nothing that is not configured changes, except the filter a passthrough profile can
// not have.
func TestVnicProfileFilterPlan(t *testing.T) {
	for name, tc := range map[string]struct {
		config map[string]interface{}
		filter cty.Value
		want   *terraform.ResourceAttrDiff
	}{
		"not configured":            {nil, cty.NullVal(cty.String), nil},
		"none":                      {map[string]interface{}{"network_filter": "none"}, cty.StringVal("none"), &terraform.ResourceAttrDiff{Old: "f", New: "none"}},
		"passthrough":               {map[string]interface{}{"pass_through": true}, cty.NullVal(cty.String), &terraform.ResourceAttrDiff{Old: "f", New: "none"}},
		"passthrough with a filter": {map[string]interface{}{"pass_through": true, "network_filter": "f"}, cty.StringVal("f"), nil},
	} {
		state := &terraform.InstanceState{ID: "p", RawConfig: cty.ObjectVal(map[string]cty.Value{"network_filter": tc.filter}), Attributes: map[string]string{
			"id": "p", "name": "p", "network_id": "n", "migratable": "false", "port_mirroring": "false", "pass_through": "false", "network_filter": "f", "qos_id": "q"}}
		config := map[string]interface{}{"name": "p", "network_id": "n"}
		for key, value := range tc.config {
			config[key] = value
		}
		diff, err := resourceOvirtVnicProfile(&providerContext{}).Diff(t.Context(), state, terraform.NewResourceConfigRaw(config), nil)
		if err != nil {
			t.Fatal(err)
		}
		var got, qos *terraform.ResourceAttrDiff
		if diff != nil {
			got, qos = diff.Attributes["network_filter"], diff.Attributes["qos_id"]
		}
		if !reflect.DeepEqual(got, tc.want) || qos != nil {
			t.Errorf("%s: got %+v and a change of the QoS %v, want %+v", name, got, qos, tc.want)
		}
	}
}
