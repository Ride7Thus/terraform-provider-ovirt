package ovirt

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
)

const fakeCluster = `{"id":"c","name":"prod","status":"%s","status_reason":%s,"kubernetes_version":"1.37","os":"debian-13","platform_version":"1.37.5","upgrade_available":false,
	"endpoint":"https://203.0.113.10:6443","certificate_authority_data":"Y2E=","control_plane":{"replicas":1,"cpu":2,"memory_gb":4,"disk_size_gb":40},
	"network":{"vnic_profile_id":"p","subnet_id":"s","vip_subnet_id":null,"external_network_id":"ovn-e","pod_cidr":"10.244.0.0/16","service_cidr":"10.96.0.0/12"},
	"ovirt_cluster_id":null,"ssh_authorized_keys":%s,"deletion_protection":%t,"tags":%s,"health":{"issues":[]},
	"progress":[{"step":"Certificates","state":"Done","message":null},{"step":"LoadBalancer","state":"Failed","message":"no address is free"}],
	"resources":{"autoscaling_group_id":"g","load_balancer_id":"lb","floating_ip_id":null,"data_disk_id":"d"}}`

func fakeClusterConfig() map[string]interface{} {
	return map[string]interface{}{
		"name": "prod", "kubernetes_version": "1.37",
		"network": []interface{}{map[string]interface{}{"vnic_profile_id": "p", "subnet_id": "s", "external_network_id": "e"}},
	}
}

// fakeOVN has the external network of the cluster, unless it is gone.
type fakeOVN struct {
	sdn.Backend
	gone bool
}

func (f *fakeOVN) Network(_ context.Context, id string) (*sdn.Network, error) {
	if f.gone || id != "ovn-e" {
		return nil, sdn.ErrNotFound
	}
	return &sdn.Network{ID: "ovn-e", Name: "external"}, nil
}

func (f *fakeOVN) NetworksByName(_ context.Context, name string) ([]sdn.Network, error) {
	return []sdn.Network{{ID: "ovn-e", Name: name}}, nil
}

// useFakeOVN gives the provider an engine that knows the network as "e", and as "e2" in another data
// center. The network "other" is another one.
func useFakeOVN(t *testing.T, c *providerContext) (*fakeOVN, *ovirtsdk4.Connection) {
	t.Helper()
	const network = `<network id="e"><name>external</name><external_provider id="p"/></network>`
	const second = `<network id="e2"><name>external</name><external_provider id="p"/></network>`
	conn := fakeEngine(t, func(path string) string {
		switch {
		case strings.HasSuffix(path, "/networks/e"):
			return network
		case strings.HasSuffix(path, "/networks/e2"):
			return second
		case strings.HasSuffix(path, "/networks/other"):
			return `<network id="other"><name>other</name><external_provider id="p"/></network>`
		case strings.HasSuffix(path, "/networks"):
			return "<networks>" + network + second + "</networks>"
		case strings.HasSuffix(path, "/openstacknetworkproviders"):
			return `<openstack_network_providers><openstack_network_provider id="p"><name>ovn</name></openstack_network_provider></openstack_network_providers>`
		}
		return ""
	})
	ovn := &fakeOVN{}
	c.networks.backends = map[string]sdn.Backend{"p": ovn}
	return ovn, conn
}

func TestKubernetesCluster(t *testing.T) {
	before := fmt.Sprintf(fakeCluster, "ACTIVE", "null", `["ssh-ed25519 A"]`, true, `{"a":"b"}`)
	after := fmt.Sprintf(fakeCluster, "ACTIVE", "null", `[]`, false, `{}`)
	c, requests := fakeService(t, map[string][]string{
		"POST clusters":    {fmt.Sprintf(fakeCluster, "CREATING", "null", `["ssh-ed25519 A"]`, true, `{"a":"b"}`)},
		"GET clusters/c":   {before, before, before, after},
		"PATCH clusters/c": {after},
	})
	ovn, conn := useFakeOVN(t, c)
	r := resourceOvirtKubernetesCluster(c)
	config := fakeClusterConfig()
	config["control_plane"] = []interface{}{map[string]interface{}{"cpu": 2}}
	config["ssh_authorized_keys"], config["deletion_protection"], config["tags"] = []interface{}{"ssh-ed25519 A"}, true, map[string]interface{}{"a": "b"}
	state := applyResourceWith(t, r, conn, nil, config)
	for key, want := range map[string]string{"network.0.external_network_id": "e", "network_provider_id": "p", "os": "debian-13", "endpoint": "https://203.0.113.10:6443", "load_balancer_id": "lb", "floating_ip_id": "", "data_disk_id": "d", "upgrade_available": "false",
		"network.0.pod_cidr": "10.244.0.0/16"} {
		if got := state.Attributes[key]; got != want {
			t.Errorf("%s is %q, want %q", key, got, want)
		}
	}
	// it must not be replaced if its external network is gone
	ovn.gone = true
	refreshed, diags := r.RefreshWithoutUpgrade(t.Context(), state.DeepCopy(), conn)
	if diags.HasError() || refreshed.Attributes["network.0.external_network_id"] != "e" {
		t.Errorf("got %v, %v", refreshed, diags)
	}
	ovn.gone = false
	// it is not replaced because the block with the defaults is gone either
	applyResourceWith(t, r, conn, state, fakeClusterConfig())
	checkRequests(t, requests(),
		`POST clusters {"name":"prod","kubernetes_version":"1.37","control_plane":{"replicas":1,"cpu":2,"memory_gb":4,"disk_size_gb":40},
			"network":{"vnic_profile_id":"p","subnet_id":"s","external_network_id":"ovn-e","pod_cidr":"10.244.0.0/16","service_cidr":"10.96.0.0/12"},
			"ssh_authorized_keys":["ssh-ed25519 A"],"deletion_protection":true,"tags":{"a":"b"}}`,
		`PATCH clusters/c {"ssh_authorized_keys":[],"deletion_protection":false,"tags":{}}`)
}

// fakeClusterOf is a cluster that works, with this version.
func fakeClusterOf(version string) string {
	return strings.ReplaceAll(fmt.Sprintf(fakeCluster, "ACTIVE", "null", `[]`, false, `{}`), "1.37", version)
}

func TestKubernetesClusterUpgrade(t *testing.T) {
	old, updated := fakeClusterOf("1.36"), fakeClusterOf("1.37")
	c, requests := fakeService(t, map[string][]string{
		"POST clusters": {old},
		// created, read, read after the new trigger, then the new version while it is made and when it works
		"GET clusters/c":          {old, old, old, old, strings.Replace(updated, "ACTIVE", "UPDATING", 1), updated},
		"PATCH clusters/c":        {updated},
		"POST clusters/c/upgrade": {old},
	})
	_, conn := useFakeOVN(t, c)
	r := resourceOvirtKubernetesCluster(c)
	config := fakeClusterConfig()
	config["kubernetes_version"], config["upgrade_trigger"] = "1.36", "template 1"
	state := applyResourceWith(t, r, conn, nil, config)

	config["upgrade_trigger"] = "template 2"
	state = applyResourceWith(t, r, conn, state, config)

	config["kubernetes_version"], config["upgrade_trigger"], config["deletion_protection"] = "1.37", "template 3", true
	diff, err := r.Diff(t.Context(), state, terraform.NewResourceConfigRaw(config), conn)
	if err != nil {
		t.Fatal(err)
	}
	if release := diff.Attributes["platform_version"]; release == nil || !release.NewComputed || diff.RequiresNew() {
		t.Errorf("the plan does not show the upgrade: %v", diff)
	}
	state, diags := r.Apply(t.Context(), state, diff, conn)
	if diags.HasError() || state.Attributes["status"] != "ACTIVE" || state.Attributes["platform_version"] != "1.37.5" {
		t.Errorf("got %v, %v", state, diags)
	}
	// without a trigger there is nothing to do
	config["deletion_protection"] = false
	delete(config, "upgrade_trigger")
	state.Attributes["deletion_protection"] = "false"
	applyResourceWith(t, r, conn, state, config)
	got := requests()
	if len(got) != 4 {
		t.Fatalf("got %s", strings.Join(got, "\n"))
	}
	checkRequests(t, got[1:], "POST clusters/c/upgrade {}", `PATCH clusters/c {"deletion_protection":true}`,
		`POST clusters/c/upgrade {"kubernetes_version":"1.37"}`)
}

// A cluster is never replaced because of its version.
func TestKubernetesClusterUpgradePlan(t *testing.T) {
	c, _ := fakeService(t, map[string][]string{"POST clusters": {fakeClusterOf("1.36")}, "GET clusters/c": {fakeClusterOf("1.36")}})
	_, conn := useFakeOVN(t, c)
	r := resourceOvirtKubernetesCluster(c)
	config := fakeClusterConfig()
	config["kubernetes_version"] = "1.36"
	state := applyResourceWith(t, r, conn, nil, config)
	for _, tc := range []struct{ version, name, want string }{
		{"1.35", "prod", "only the restore of a backup brings it back to 1.35"},
		{"1.38", "prod", "one at a time"},
		{"1.38", "other", ""},
	} {
		config["kubernetes_version"], config["name"] = tc.version, tc.name
		diff, err := r.Diff(t.Context(), state, terraform.NewResourceConfigRaw(config), conn)
		if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.version, err, tc.want)
		}
		if err == nil && !diff.RequiresNew() {
			t.Errorf("another name does not replace the cluster: %v", diff)
		}
	}
}

// After an import the state may have the ID from another data center than the configuration.
func TestKubernetesClusterExternalNetwork(t *testing.T) {
	c, requests := fakeService(t, map[string][]string{"POST clusters": {fakeClusterOf("1.37")}, "GET clusters/c": {fakeClusterOf("1.37")}})
	_, conn := useFakeOVN(t, c)
	r := resourceOvirtKubernetesCluster(c)
	config := fakeClusterConfig()
	state := applyResourceWith(t, r, conn, nil, config)
	network := config["network"].([]interface{})[0].(map[string]interface{})
	network["external_network_id"] = "e2"
	diff, err := r.Diff(t.Context(), state, terraform.NewResourceConfigRaw(config), conn)
	if err != nil || diff.RequiresNew() {
		t.Fatalf("the same network replaces the cluster: %v, %v", diff, err)
	}
	state = applyResourceWith(t, r, conn, state, config)
	if got := state.Attributes["network.0.external_network_id"]; got != "e2" {
		t.Errorf("the external network is %q", got)
	}
	if got := requests(); len(got) != 1 {
		t.Errorf("got %s", strings.Join(got, "\n"))
	}
	for key, value := range map[string]string{"external_network_id": "other", "subnet_id": "other"} {
		before := network[key]
		network[key] = value
		// a new cluster can have any version
		config["kubernetes_version"] = "1.36"
		if diff, err = r.Diff(t.Context(), state, terraform.NewResourceConfigRaw(config), conn); err != nil || !diff.RequiresNew() {
			t.Errorf("another %s does not replace the cluster: %v, %v", key, diff, err)
		}
		network[key] = before
	}
}

func TestKubernetesClusterUpgradeFails(t *testing.T) {
	waiting := strings.Replace(fmt.Sprintf(fakeCluster, "UPDATING", `"The new control plane node is not ready yet"`, `[]`, false, `{}`), `"Failed"`, `"Done"`, 1)
	c, _ := fakeService(t, map[string][]string{"GET clusters/c": {waiting}})
	if err := c.waitForKubernetesCluster(t.Context(), "c", 1e9); err == nil || !strings.Contains(err.Error(), "last reason: The new control plane node is not ready yet") {
		t.Errorf("got %v", err)
	}
}

func TestKubernetesClusterLegacy(t *testing.T) {
	c := &providerContext{}
	c.networks.legacy = true
	_, err := resourceOvirtKubernetesCluster(c).Diff(t.Context(), nil, terraform.NewResourceConfigRaw(fakeClusterConfig()), nil)
	if err == nil || !strings.Contains(err.Error(), "legacy_network") {
		t.Errorf("got %v", err)
	}
}

func TestKubernetesClusterFails(t *testing.T) {
	failed := fmt.Sprintf(fakeCluster, "FAILED", `"The load balancer cannot be made"`, `[]`, true, `{}`)
	c, _ := fakeService(t, map[string][]string{"POST clusters": {failed}, "GET clusters/c": {failed}})
	_, conn := useFakeOVN(t, c)
	r := resourceOvirtKubernetesCluster(c)
	diff, err := r.Diff(t.Context(), nil, terraform.NewResourceConfigRaw(fakeClusterConfig()), nil)
	if err != nil {
		t.Fatal(err)
	}
	state, diags := r.Apply(t.Context(), nil, diff, conn)
	if !diags.HasError() || !strings.Contains(diags[0].Summary, "it is FAILED: The load balancer cannot be made, step LoadBalancer: no address is free") {
		t.Errorf("got %v", diags)
	}
	if state == nil || state.ID != "c" {
		t.Errorf("the state does not know the cluster: %v", state)
	}
}

func destroy(t *testing.T, r *schema.Resource, attributes map[string]string) error {
	t.Helper()
	_, diags := r.Apply(t.Context(), &terraform.InstanceState{ID: attributes["id"], Attributes: attributes}, &terraform.InstanceDiff{Destroy: true}, nil)
	if diags.HasError() {
		return fmt.Errorf("%s", diags[0].Summary)
	}
	return nil
}

func TestKubernetesClusterDelete(t *testing.T) {
	c, requests := fakeService(t, map[string][]string{"DELETE clusters/c?delete_volumes=true": {`{}`}, "DELETE clusters/c": {`{}`}})
	r := resourceOvirtKubernetesCluster(c)
	for _, volumes := range []string{"true", "false"} {
		if err := destroy(t, r, map[string]string{"id": "c", "delete_volumes": volumes}); err != nil {
			t.Error(err)
		}
	}
	checkRequests(t, requests(), "DELETE clusters/c?delete_volumes=true", "DELETE clusters/c")
}

// The protection ends only for a cluster that never worked.
func TestKubernetesClusterDeleteProtected(t *testing.T) {
	const conflict = `409 {"detail":"The deletion protection of the cluster is on"}`
	for status, want := range map[string][]string{
		"ACTIVE": {"DELETE clusters/c"},
		"FAILED": {"DELETE clusters/c", `PATCH clusters/c {"deletion_protection":false}`, "DELETE clusters/c"},
	} {
		c, requests := fakeService(t, map[string][]string{
			"DELETE clusters/c": {conflict, `{}`},
			"GET clusters/c":    {fmt.Sprintf(fakeCluster, status, "null", `[]`, true, `{}`), `404 {"detail":"Cluster not found"}`},
			"PATCH clusters/c":  {`{}`},
		})
		err := destroy(t, resourceOvirtKubernetesCluster(c), map[string]string{"id": "c"})
		if (err != nil) != (status == "ACTIVE") || err != nil && !strings.Contains(err.Error(), "deletion protection") {
			t.Errorf("%s: got %v", status, err)
		}
		checkRequests(t, requests(), want...)
	}
}

const fakeNodeGroup = `{"id":"n","cluster_id":"c","name":"web","status":"%s","status_reason":%s,"scaling":{"min_size":%d,"desired_size":%d,"max_size":5},
	"nodes_ready":%d,"os":"debian-13","kubernetes_version":"1.37","platform_version":"1.37.4","upgrade_available":true,"autoscaling":false,"cpu":%d,"memory_gb":8,"disk_size_gb":60,"labels":%s,"taints":%s,"ovirt_cluster_id":null,"vnic_profile_id":null,"autoscaling_group_id":"g"}`

func TestKubernetesNodeGroup(t *testing.T) {
	const taints = `[{"key":"dedicated","value":"db","effect":"NoSchedule"},{"key":"spare","value":"","effect":"NoExecute"}]`
	before := fmt.Sprintf(fakeNodeGroup, "ACTIVE", "null", 1, 1, 1, 2, `{"pool":"web"}`, taints)
	// something else has changed the number of nodes
	scaled := fmt.Sprintf(fakeNodeGroup, "ACTIVE", "null", 1, 4, 4, 2, `{"pool":"web"}`, taints)
	after := fmt.Sprintf(fakeNodeGroup, "ACTIVE", "null", 2, 4, 4, 4, `{}`, `[]`)
	c, requests := fakeService(t, map[string][]string{
		"POST clusters/c/node-groups":     {before},
		"GET node-groups/n":               {before, before, scaled, after},
		"PATCH node-groups/n":             {after},
		"DELETE node-groups/n?force=true": {`{}`},
	})
	r := resourceOvirtKubernetesNodeGroup(c)
	config := map[string]interface{}{
		"kubernetes_cluster_id": "c", "name": "web", "min_size": 1, "max_size": 5, "cpu": 2, "memory_gb": 8, "disk_size_gb": 60,
		"labels": map[string]interface{}{"pool": "web"},
		"taints": []interface{}{
			map[string]interface{}{"key": "spare", "effect": "NoExecute"},
			map[string]interface{}{"key": "dedicated", "value": "db", "effect": "NoSchedule"},
		},
	}
	state := applyResource(t, r, nil, config)
	state, diags := r.RefreshWithoutUpgrade(t.Context(), state, nil)
	if diags.HasError() || state.Attributes["desired_size"] != "4" {
		t.Fatalf("got %v, %v", state, diags)
	}
	delete(config, "labels")
	delete(config, "taints")
	config["min_size"], config["cpu"], config["force_delete"] = 2, 4, true
	state = applyResource(t, r, state, config)
	if state.Attributes["desired_size"] != "4" {
		t.Errorf("desired_size is %s", state.Attributes["desired_size"])
	}
	got := requests()
	if len(got) != 2 || !strings.Contains(got[0], `"scaling":{"desired_size":1,"max_size":5,"min_size":1}`) {
		t.Fatalf("got %s", strings.Join(got, "\n"))
	}
	checkRequests(t, got[1:], `PATCH node-groups/n {"scaling":{"min_size":2},"cpu":4,"labels":{},"taints":[]}`)
}

// With autoscaling the service refuses another desired_size, unless autoscaling changes too.
func TestKubernetesNodeGroupAutoscaling(t *testing.T) {
	group := func(autoscaling string, minSize, desired int) string {
		return strings.Replace(fmt.Sprintf(fakeNodeGroup, "ACTIVE", "null", minSize, desired, desired, 2, `{}`, `[]`), `"autoscaling":false`, `"autoscaling":`+autoscaling, 1)
	}
	c, requests := fakeService(t, map[string][]string{
		"POST clusters/c/node-groups": {group("true", 1, 2)},
		// more pods, then min_size 5, then autoscaling is off
		"GET node-groups/n":   {group("true", 1, 2), group("true", 1, 2), group("true", 1, 4), group("true", 5, 5), group("true", 5, 5), group("false", 5, 5)},
		"PATCH node-groups/n": {`{}`},
	})
	r := resourceOvirtKubernetesNodeGroup(c)
	config := map[string]interface{}{"kubernetes_cluster_id": "c", "name": "web", "min_size": 1, "max_size": 5, "desired_size": 2, "autoscaling": true,
		"cpu": 2, "memory_gb": 8, "disk_size_gb": 60}
	state := applyResource(t, r, nil, config)
	state, diags := r.RefreshWithoutUpgrade(t.Context(), state, nil)
	if diags.HasError() || state.Attributes["desired_size"] != "4" {
		t.Fatalf("got %v, %v", state, diags)
	}
	diff, err := r.Diff(t.Context(), state, terraform.NewResourceConfigRaw(config), nil)
	if err != nil || diff != nil && len(diff.Attributes) > 0 {
		t.Errorf("the plan changes what the service has set: %v, %v", diff, err)
	}
	config["min_size"] = 5
	state = applyResource(t, r, state, config)
	config["autoscaling"], config["desired_size"] = false, 5
	applyResource(t, r, state, config)
	got := requests()
	if len(got) != 3 || !strings.Contains(got[0], `"autoscaling":true`) || !strings.Contains(got[0], `"desired_size":2`) {
		t.Fatalf("got %s", strings.Join(got, "\n"))
	}
	checkRequests(t, got[1:], `PATCH node-groups/n {"scaling":{"min_size":5}}`, `PATCH node-groups/n {"autoscaling":false}`)

	// both at once
	state.Attributes["desired_size"], state.Attributes["min_size"] = "4", "1"
	config["min_size"], config["desired_size"] = 1, 3
	if diff, err = r.Diff(t.Context(), state, terraform.NewResourceConfigRaw(config), nil); err != nil {
		t.Fatal(err)
	}
	if size := diff.Attributes["desired_size"]; size == nil || size.New != "3" {
		t.Errorf("the plan does not set the size when autoscaling ends: %v", diff)
	}
}

// An image in the catalog alone replaces no nodes, only another trigger does.
func TestKubernetesNodeGroupUpgrade(t *testing.T) {
	old := fmt.Sprintf(fakeNodeGroup, "ACTIVE", "null", 1, 1, 1, 2, `{}`, `[]`)
	c, requests := fakeService(t, map[string][]string{
		"POST clusters/c/node-groups": {old},
		"GET node-groups/n":           {old},
		"POST node-groups/n/upgrade":  {old},
	})
	r := resourceOvirtKubernetesNodeGroup(c)
	config := map[string]interface{}{"kubernetes_cluster_id": "c", "name": "web", "min_size": 1, "max_size": 5, "cpu": 2, "memory_gb": 8,
		"disk_size_gb": 60, "upgrade_trigger": "template 1"}
	state := applyResource(t, r, nil, config)
	if state.Attributes["os"] != "debian-13" || state.Attributes["upgrade_available"] != "true" || state.Attributes["platform_version"] != "1.37.4" {
		t.Errorf("got %v", state.Attributes)
	}
	config["upgrade_trigger"] = "template 2"
	diff, err := r.Diff(t.Context(), state, terraform.NewResourceConfigRaw(config), nil)
	if err != nil {
		t.Fatal(err)
	}
	// the version may be another one as well, after an upgrade of the cluster
	for _, key := range []string{"kubernetes_version", "platform_version"} {
		if version := diff.Attributes[key]; version == nil || !version.NewComputed || diff.RequiresNew() {
			t.Errorf("the plan does not show the upgrade: %v", diff)
		}
	}
	state = applyResource(t, r, state, config)
	delete(config, "upgrade_trigger")
	applyResource(t, r, state, config)
	if got := requests(); len(got) != 2 || got[1] != "POST node-groups/n/upgrade" {
		t.Errorf("got %s", strings.Join(got, "\n"))
	}
}

func TestKubernetesNodeGroupDelete(t *testing.T) {
	c, requests := fakeService(t, map[string][]string{"DELETE node-groups/n?force=true": {`{}`}, "DELETE node-groups/n": {`{}`}})
	r := resourceOvirtKubernetesNodeGroup(c)
	for _, force := range []string{"true", "false"} {
		if err := destroy(t, r, map[string]string{"id": "n", "force_delete": force}); err != nil {
			t.Error(err)
		}
	}
	checkRequests(t, requests(), "DELETE node-groups/n?force=true", "DELETE node-groups/n")
}

func TestKubernetesNodeGroupPlan(t *testing.T) {
	for name, tc := range map[string]struct {
		key   string
		value interface{}
		want  string
	}{
		"good":  {"min_size", 1, ""},
		"sizes": {"min_size", 9, "must not be greater than max_size"},
	} {
		config := map[string]interface{}{"kubernetes_cluster_id": "c", "name": "web", "min_size": 1, "max_size": 5, "cpu": 2, "memory_gb": 8, "disk_size_gb": 60}
		config[tc.key] = tc.value
		_, err := resourceOvirtKubernetesNodeGroup(&providerContext{}).Diff(t.Context(), nil, terraform.NewResourceConfigRaw(config), nil)
		if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

func TestKubernetesNodeGroupFails(t *testing.T) {
	c, _ := fakeService(t, map[string][]string{"GET node-groups/n": {fmt.Sprintf(fakeNodeGroup, "FAILED", `"no such cluster"`, 1, 1, 0, 2, `{}`, `[]`)}})
	if err := c.waitForNodeGroup(t.Context(), "n", 1e9); err == nil || !strings.Contains(err.Error(), "it is FAILED: no such cluster") {
		t.Errorf("got %v", err)
	}
	// ACTIVE is still about the size of before
	c, _ = fakeService(t, map[string][]string{"GET node-groups/n": {fmt.Sprintf(fakeNodeGroup, "ACTIVE", "null", 1, 3, 1, 2, `{}`, `[]`)}})
	if err := c.waitForNodeGroup(t.Context(), "n", 1e9); err == nil || !strings.Contains(err.Error(), "SCALING") {
		t.Errorf("got %v", err)
	}
}

func TestKubernetesVersion(t *testing.T) {
	const version = `{"version":"1.37","status":"%s","default_os":"%s","patch":"1.37.4","template_id":"x","images":[%s]}`
	image := func(os, patch, template string) string {
		return fmt.Sprintf(`{"os":%q,"patch":%q,"template_id":%q}`, os, patch, template)
	}
	before := fmt.Sprintf(version, "available", "rocky-9", image("debian-13", "1.37.4", "d")+","+image("rocky-9", "1.37.4", "r"))
	after := fmt.Sprintf(version, "deprecated", "ubuntu-24.04", image("debian-13", "1.37.5", "d5")+","+image("ubuntu-24.04", "1.37.5", "u"))
	c, requests := fakeService(t, map[string][]string{
		"POST kubernetes-versions":                         {before},
		"GET kubernetes-versions/1.37":                     {before, after},
		"PATCH kubernetes-versions/1.37":                   {after},
		"PUT kubernetes-versions/1.37/images/debian-13":    {before},
		"PUT kubernetes-versions/1.37/images/ubuntu-24.04": {after},
		"DELETE kubernetes-versions/1.37/images/rocky-9":   {""},
	})
	r := resourceOvirtKubernetesVersion(c)
	images := func(all ...[3]string) []interface{} {
		var list []interface{}
		for _, i := range all {
			list = append(list, map[string]interface{}{"os": i[0], "patch": i[1], "template_id": i[2]})
		}
		return list
	}
	state := applyResource(t, r, nil, map[string]interface{}{"version": "1.37", "default_os": "rocky-9",
		"images": images([3]string{"debian-13", "1.37.4", "d"}, [3]string{"rocky-9", "1.37.4", "r"})})
	applyResource(t, r, state, map[string]interface{}{"version": "1.37", "default_os": "ubuntu-24.04", "status": "deprecated",
		"images": images([3]string{"debian-13", "1.37.5", "d5"}, [3]string{"ubuntu-24.04", "1.37.5", "u"})})
	checkRequests(t, requests(),
		`POST kubernetes-versions {"version":"1.37","os":"rocky-9","patch":"1.37.4","template_id":"r","status":"available"}`,
		`PUT kubernetes-versions/1.37/images/debian-13 {"patch":"1.37.4","template_id":"d"}`,
		`PUT kubernetes-versions/1.37/images/debian-13 {"patch":"1.37.5","template_id":"d5"}`,
		`PUT kubernetes-versions/1.37/images/ubuntu-24.04 {"patch":"1.37.5","template_id":"u"}`,
		`PATCH kubernetes-versions/1.37 {"default_os":"ubuntu-24.04","status":"deprecated"}`,
		`DELETE kubernetes-versions/1.37/images/rocky-9`)
}

func TestKubernetesBackups(t *testing.T) {
	c, _ := fakeService(t, map[string][]string{"GET clusters/c/backups": {`[
		{"id":"b2","status":"CREATING","status_reason":"no space left on device","reason":"upgrade","kubernetes_version":"1.36","platform_version":"1.36.8",
			"size_bytes":null,"user":null,"created_at":"2026-12-31T12:00:00Z","finished_at":null},
		{"id":"b1","status":"AVAILABLE","status_reason":null,"reason":"user","kubernetes_version":"1.36","platform_version":"1.36.8",
			"size_bytes":3145728,"user":"admin@internal","created_at":"2026-12-31T06:00:00Z","finished_at":"2026-12-31T06:00:09Z"}]`}})
	r := dataSourceOvirtKubernetesBackups(c)
	d := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{"kubernetes_cluster_id": "c"})
	if diags := r.ReadWithoutTimeout(t.Context(), d, nil); diags.HasError() {
		t.Fatal(diags)
	}
	for key, want := range map[string]interface{}{"backups.#": 2, "backups.0.id": "b2", "backups.0.status_reason": "no space left on device",
		"backups.0.size_bytes": 0, "backups.0.finished_at": "", "backups.1.size_bytes": 3145728, "backups.1.user": "admin@internal"} {
		if got := d.Get(key); got != want {
			t.Errorf("%s is %v, want %v", key, got, want)
		}
	}
}

func openKubeconfig(t *testing.T, server tfprotov5.ProviderServer, id string, ttl interface{}) (map[string]tftypes.Value, []*tfprotov5.Diagnostic) {
	t.Helper()
	objectType := kubeconfigSchema().ValueType()
	values := map[string]tftypes.Value{}
	for _, attribute := range kubeconfigSchema().Block.Attributes {
		values[attribute.Name] = tftypes.NewValue(attribute.Type, nil)
	}
	values["kubernetes_cluster_id"] = tftypes.NewValue(tftypes.String, id)
	values["ttl_hours"] = tftypes.NewValue(tftypes.Number, ttl)
	config, err := tfprotov5.NewDynamicValue(objectType, tftypes.NewValue(objectType, values))
	if err != nil {
		t.Fatal(err)
	}
	checked, err := server.ValidateEphemeralResourceConfig(t.Context(), &tfprotov5.ValidateEphemeralResourceConfigRequest{TypeName: kubeconfigType, Config: &config})
	if err != nil {
		t.Fatal(err)
	}
	if len(checked.Diagnostics) > 0 {
		return nil, checked.Diagnostics
	}
	opened, err := server.OpenEphemeralResource(t.Context(), &tfprotov5.OpenEphemeralResourceRequest{TypeName: kubeconfigType, Config: &config})
	if err != nil {
		t.Fatal(err)
	}
	if len(opened.Diagnostics) > 0 {
		return nil, opened.Diagnostics
	}
	result, err := opened.Result.Unmarshal(objectType)
	if err != nil {
		t.Fatal(err)
	}
	values = map[string]tftypes.Value{}
	if err := result.As(&values); err != nil {
		t.Fatal(err)
	}
	return values, nil
}

func TestKubernetesKubeconfig(t *testing.T) {
	encoded := func(text string) string { return base64.StdEncoding.EncodeToString([]byte(text)) }
	file := fmt.Sprintf(`apiVersion: v1
clusters: [{name: prod, cluster: {server: "https://203.0.113.10:6443", certificate-authority-data: %s}}]
users: [{name: admin, user: {client-certificate-data: %s, client-key-data: %s}}]
`, encoded("the CA"), encoded("the certificate"), encoded("the key"))
	c, requests := fakeService(t, map[string][]string{
		"POST clusters/c/kubeconfig":      {fmt.Sprintf(`{"kubeconfig":%q,"expires_at":"2027-01-01T00:00:00Z"}`, file)},
		"POST clusters/broken/kubeconfig": {`{"kubeconfig":"users: [{user: {client-key-data: hidden!}}]\nclusters: [{}]","expires_at":"2027-01-01T00:00:00Z"}`},
	})
	server := c.server(c.Provider())
	got, diagnostics := openKubeconfig(t, server, "c", 2)
	if len(diagnostics) > 0 {
		t.Fatal(diagnostics[0].Summary)
	}
	for key, want := range map[string]string{"kubeconfig": file, "expires_at": "2027-01-01T00:00:00Z", "host": "https://203.0.113.10:6443",
		"cluster_ca_certificate": "the CA", "client_certificate": "the certificate", "client_key": "the key", "kubernetes_cluster_id": "c"} {
		var value string
		if err := got[key].As(&value); err != nil || value != want {
			t.Errorf("%s is %q, %v", key, value, err)
		}
	}
	if _, diagnostics = openKubeconfig(t, server, "c", nil); len(diagnostics) > 0 {
		t.Error(diagnostics[0].Summary)
	}
	checkRequests(t, requests(), `POST clusters/c/kubeconfig {"ttl_hours":2}`, `POST clusters/c/kubeconfig {"ttl_hours":24}`)
	for id, tc := range map[string]struct {
		ttl  interface{}
		want string
	}{
		"":       {1, "kubernetes_cluster_id: must not be empty"},
		"c":      {200, "ttl_hours: must be a whole number from 1 to 168"},
		"gone":   {1, "Object not found"},
		"broken": {1, "client_key in the kubeconfig is not base64"},
	} {
		_, diagnostics := openKubeconfig(t, server, id, tc.ttl)
		if len(diagnostics) != 1 || !strings.Contains(diagnostics[0].Summary, tc.want) || strings.Contains(diagnostics[0].Summary, "hidden") {
			t.Errorf("%q: got %v", id, diagnostics)
		}
	}
}

func TestServerHasEverything(t *testing.T) {
	server := Server()
	metadata, err := server.GetMetadata(t.Context(), &tfprotov5.GetMetadataRequest{})
	if err != nil {
		t.Fatal(err)
	}
	all, err := server.GetProviderSchema(t.Context(), &tfprotov5.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(metadata.EphemeralResources) != 1 || all.EphemeralResourceSchemas[kubeconfigType] == nil {
		t.Error("the ephemeral resource is missing")
	}
	if len(metadata.Resources) != len(all.ResourceSchemas) || len(all.ResourceSchemas) == 0 || len(all.DataSourceSchemas) == 0 {
		t.Errorf("%d and %d resources", len(metadata.Resources), len(all.ResourceSchemas))
	}
}
