package ovirt

import (
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
)

func TestMatchNetworks(t *testing.T) {
	engineNetwork := func(id, name, providerID string) *ovirtsdk4.Network {
		builder := ovirtsdk4.NewNetworkBuilder().Id(id).Name(name)
		if providerID != "" {
			builder.ExternalProvider(ovirtsdk4.NewOpenStackNetworkProviderBuilder().Id(providerID).MustBuild())
		}
		return builder.MustBuild()
	}
	networks := []sdn.Network{{ID: "o1", Name: "a"}, {ID: "o2", Name: "b"}, {ID: "o3", Name: "c"}}
	engine := []*ovirtsdk4.Network{
		engineNetwork("e3", "a", "p"), engineNetwork("e2", "a", "p"), // in two data centers
		engineNetwork("e4", "b", "p"),
		engineNetwork("e1", "a", "other"), engineNetwork("e0", "c", ""),
	}
	for preferred, want := range map[string]map[string]string{
		"":   {"o1": "e2", "o2": "e4"},
		"e3": {"o1": "e3", "o2": "e4"},
		"e1": {"o1": "e2", "o2": "e4"}, // a network of another provider
	} {
		if got := matchNetworks(networks, engine, "p", preferred); !reflect.DeepEqual(got, want) {
			t.Errorf("preferred %q: got %v, want %v", preferred, got, want)
		}
	}
}

func TestOVNDataSourcesLegacy(t *testing.T) {
	c := &providerContext{semaphores: newSemaphoreProvider()}
	c.networks.legacy = true
	sources := c.Provider().DataSourcesMap
	for _, name := range []string{"ovirt_subnets", "ovirt_security_groups", "ovirt_routers", "ovirt_floating_ips", "ovirt_load_balancers"} {
		diags := sources[name].ReadWithoutTimeout(t.Context(), sources[name].Data(nil), nil)
		if !diags.HasError() || !strings.Contains(diags[0].Summary, name+" needs the extended network functions") {
			t.Errorf("%s: got %v", name, diags)
		}
	}
}

// A provider that is not configured must stay as it is in the engine: a change marks
// the hosts for a reinstallation.
func TestClusterNetworkProviderPlan(t *testing.T) {
	for name, tc := range map[string]struct {
		state    string
		provider interface{}
		want     *terraform.ResourceAttrDiff
	}{
		"not configured": {"p", nil, nil},
		"same":           {"p", "p", nil},
		"other":          {"p", "q", &terraform.ResourceAttrDiff{Old: "p", New: "q"}},
		"removed":        {"p", "none", &terraform.ResourceAttrDiff{Old: "p", New: "none"}},
		"still none":     {"none", "none", nil},
		"none, imported": {"", "none", nil},
	} {
		state := &terraform.InstanceState{ID: "c", Attributes: map[string]string{"id": "c", "name": "c", "datacenter_id": "d",
			"cpu_arch": "x86_64", "cpu_type": "t", "ksm": "false", "description": "", "network_provider_id": tc.state}}
		config := map[string]interface{}{"name": "c", "datacenter_id": "d", "cpu_arch": "x86_64", "cpu_type": "t"}
		if tc.provider != nil {
			config["network_provider_id"] = tc.provider
		}
		diff, err := resourceOvirtCluster().Diff(t.Context(), state, terraform.NewResourceConfigRaw(config), nil)
		if err != nil {
			t.Fatal(err)
		}
		var got *terraform.ResourceAttrDiff
		if diff != nil {
			got = diff.Attributes["network_provider_id"]
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", name, got, tc.want)
		}
	}
	if providers := clusterNetworkProviders(noNetworkProvider); providers == nil || len(providers.Slice()) != 0 {
		t.Errorf("got %v, the engine needs an empty list to remove the provider", providers)
	}
}
