package ovirt

import (
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

// With legacy_network, the default, the extended functions fail in the plan and
// everything else is planned as before.
func TestLegacyNetwork(t *testing.T) {
	network := map[string]interface{}{"name": "n", "datacenter_id": "d"}
	with := func(m map[string]interface{}, key string, value interface{}) map[string]interface{} {
		result := map[string]interface{}{key: value}
		for k, v := range m {
			result[k] = v
		}
		return result
	}
	profile := map[string]interface{}{"name": "p", "network_id": "n"}
	vnic := map[string]interface{}{"name": "eth0", "vm_id": "v", "vnic_profile_id": "p"}
	vm := func(nic map[string]interface{}) map[string]interface{} {
		return map[string]interface{}{"name": "v", "cluster_id": "c", "nics": []interface{}{with(with(nic, "name", "eth0"), "vnic_profile_id", "p")}}
	}
	for name, tc := range map[string]struct {
		resource string
		config   map[string]interface{}
		extended bool
	}{
		"network":                  {"ovirt_network", network, false},
		"network of clusters":      {"ovirt_network", with(network, "cluster_ids", []interface{}{"c"}), false},
		"OVN network":              {"ovirt_network", with(network, "ovn", []interface{}{map[string]interface{}{"metadata": true}}), true},
		"profile":                  {"ovirt_vnic_profile", profile, false},
		"profile with groups":      {"ovirt_vnic_profile", with(profile, "security_group_ids", []interface{}{"g"}), true},
		"vNIC":                     {"ovirt_vnic", vnic, false},
		"vNIC with groups":         {"ovirt_vnic", with(vnic, "security_group_ids", []interface{}{"g"}), true},
		"VM":                       {"ovirt_vm", vm(map[string]interface{}{}), false},
		"VM with groups":           {"ovirt_vm", vm(map[string]interface{}{"security_group_ids": []interface{}{"g"}}), true},
		"subnet":                   {"ovirt_subnet", map[string]interface{}{"network_id": "n", "name": "s", "cidr": "10.0.0.0/24"}, true},
		"security group":           {"ovirt_security_group", map[string]interface{}{"name": "g"}, true},
		"vNIC with address":        {"ovirt_vnic", with(vnic, "ip_address", "10.0.0.9"), true},
		"VM with address":          {"ovirt_vm", vm(map[string]interface{}{"ip_address": "10.0.0.9"}), true},
		"vNIC with more addresses": {"ovirt_vnic", with(vnic, "secondary_ip_addresses", []interface{}{"10.0.0.9"}), true},
		"VM with more addresses":   {"ovirt_vm", vm(map[string]interface{}{"secondary_ip_addresses": []interface{}{"10.0.0.9"}}), true},
		"router":                   {"ovirt_router", map[string]interface{}{"name": "r", "external_network_id": "n"}, true},
		"router interface":         {"ovirt_router_interface", map[string]interface{}{"router_id": "r", "subnet_id": "s"}, true},
		"load balancer":            {"ovirt_load_balancer", map[string]interface{}{"name": "b", "subnet_id": "s"}, true},
		"listener": {"ovirt_load_balancer_listener", map[string]interface{}{"load_balancer_id": "b", "name": "l", "protocol": "tcp", "port": 80,
			"health_check": []interface{}{map[string]interface{}{}}}, true},
		"member":      {"ovirt_load_balancer_member", map[string]interface{}{"listener_id": "l", "ip_address": "10.0.0.9", "port": 80}, true},
		"floating IP": {"ovirt_floating_ip", map[string]interface{}{"network_id": "n"}, true},
		"rule":        {"ovirt_security_group_rule", map[string]interface{}{"security_group_id": "g", "direction": "ingress"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			for _, legacy := range []bool{true, false} {
				c := &providerContext{semaphores: newSemaphoreProvider()}
				provider := c.Provider()
				c.networks.legacy = legacy
				_, err := provider.ResourcesMap[tc.resource].Diff(t.Context(), nil, terraform.NewResourceConfigRaw(tc.config), nil)
				if refused := err != nil && strings.Contains(err.Error(), "legacy_network"); refused != (legacy && tc.extended) || (err != nil && !refused) {
					t.Errorf("legacy_network = %t: got error %v", legacy, err)
				}
			}
		})
	}
}

func TestLegacyNetworkDefault(t *testing.T) {
	t.Setenv("OVIRT_LEGACY_NETWORK", "")
	value, err := (&providerContext{}).Provider().Schema["legacy_network"].DefaultValue()
	if err != nil || value != true {
		t.Errorf("got %v, %v", value, err)
	}
}

func TestSelectNetworkProvider(t *testing.T) {
	provider := func(id string, unmanaged bool) *ovirtsdk4.OpenStackNetworkProvider {
		return ovirtsdk4.NewOpenStackNetworkProviderBuilder().Id(id).Unmanaged(unmanaged).MustBuild()
	}
	for name, tc := range map[string]struct {
		providers []*ovirtsdk4.OpenStackNetworkProvider
		id, want  string
	}{
		"none":           {nil, "", ""},
		"the only one":   {[]*ovirtsdk4.OpenStackNetworkProvider{provider("a", false)}, "", "a"},
		"unmanaged":      {[]*ovirtsdk4.OpenStackNetworkProvider{provider("a", true), provider("b", false)}, "", "b"},
		"several":        {[]*ovirtsdk4.OpenStackNetworkProvider{provider("a", false), provider("b", false)}, "", ""},
		"several, by ID": {[]*ovirtsdk4.OpenStackNetworkProvider{provider("a", false), provider("b", false)}, "b", "b"},
		"wrong ID":       {[]*ovirtsdk4.OpenStackNetworkProvider{provider("a", false)}, "x", ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := selectNetworkProvider(tc.providers, tc.id)
			if (tc.want == "") != (err != nil) || (err == nil && got.MustId() != tc.want) {
				t.Errorf("got %v, %v", got, err)
			}
		})
	}
}

func TestWithSecurityGroups(t *testing.T) {
	property := func(name, value string) *ovirtsdk4.CustomProperty {
		return ovirtsdk4.NewCustomPropertyBuilder().Name(name).Value(value).MustBuild()
	}
	other := property("other", "x")
	set := withSecurityGroups([]*ovirtsdk4.CustomProperty{other, property(securityGroupsProperty, "old")}, []string{"a", "b"})
	if len(set) != 2 || set[0] != other || set[1].MustValue() != "a,b" {
		t.Errorf("got %v", set)
	}
	if got := securityGroupsOf([]*ovirtsdk4.CustomProperty{other, property(securityGroupsProperty, "a, b")}); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("got %v", got)
	}
	if cleared := withSecurityGroups(set, nil); len(cleared) != 1 || cleared[0] != other {
		t.Errorf("got %v", cleared)
	}
}

func TestHealthCheckPlan(t *testing.T) {
	for name, tc := range map[string]struct {
		protocol string
		check    map[string]interface{}
		want     string
	}{
		"defaults": {"tcp", map[string]interface{}{}, ""},
		"timing":   {"udp", map[string]interface{}{"interval": 2}, "greater than interval"},
		"sctp":     {"sctp", map[string]interface{}{}, "sctp"},
	} {
		t.Run(name, func(t *testing.T) {
			provider := (&providerContext{semaphores: newSemaphoreProvider()}).Provider()
			_, err := provider.ResourcesMap["ovirt_load_balancer_listener"].Diff(t.Context(), nil, terraform.NewResourceConfigRaw(map[string]interface{}{
				"load_balancer_id": "b", "name": "l", "protocol": tc.protocol, "port": 80, "health_check": []interface{}{tc.check}}), nil)
			if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got %v, want %q", err, tc.want)
			}
		})
	}
}
