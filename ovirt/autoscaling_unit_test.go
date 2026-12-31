package ovirt

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"

	"github.com/ovirt/terraform-provider-ovirt/internal/service"
)

// fakeService answers with replies by "METHOD path" and records the requests that
// change something. A reply for several requests is a list, its last one stays.
func fakeService(t *testing.T, replies map[string][]string) (*providerContext, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/tokens") {
			fmt.Fprint(w, `{"token":"t"}`)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		// without the version of the API
		key := r.Method + " " + r.URL.RequestURI()[len("/v2/"):]
		if r.Method != http.MethodGet {
			data, _ := io.ReadAll(r.Body)
			requests = append(requests, strings.TrimSpace(key+" "+string(data)))
		}
		list := replies[key]
		if len(list) == 0 {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"detail":"Object not found"}`)
			return
		}
		if len(list) > 1 {
			replies[key] = list[1:]
		}
		// an answer other than success starts with its status
		status, body := http.StatusOK, list[0]
		if _, err := fmt.Sscanf(body, "%d {", &status); err == nil {
			_, body, _ = strings.Cut(body, " ")
		}
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(server.Close)
	c := &providerContext{
		autoscaling: service.New(service.Config{Name: "ovirt-autoscaling", URL: server.URL, Version: "v2"}),
		kubernetes:  service.New(service.Config{Name: "ovirt-k8s-service", URL: server.URL, Version: "v1"}),
	}
	return c, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return requests
	}
}

// applyResource plans and applies like Terraform, prior is nil for a new object.
func applyResource(t *testing.T, r *schema.Resource, prior *terraform.InstanceState, config map[string]interface{}) *terraform.InstanceState {
	t.Helper()
	return applyResourceWith(t, r, nil, prior, config)
}

func applyResourceWith(t *testing.T, r *schema.Resource, meta interface{}, prior *terraform.InstanceState, config map[string]interface{}) *terraform.InstanceState {
	t.Helper()
	diff, err := r.Diff(t.Context(), prior, terraform.NewResourceConfigRaw(config), meta)
	if err != nil {
		t.Fatal(err)
	}
	state, diags := r.Apply(t.Context(), prior, diff, meta)
	if diags.HasError() {
		t.Fatal(diags)
	}
	again, err := r.Diff(t.Context(), state, terraform.NewResourceConfigRaw(config), meta)
	if err != nil {
		t.Fatal(err)
	}
	if again != nil && len(again.Attributes) > 0 {
		t.Errorf("the next plan is not empty: %v", again.Attributes)
	}
	return state
}

func sameJSON(t *testing.T, got, want string) bool {
	t.Helper()
	gotKey, gotBody, _ := strings.Cut(got, " {")
	wantKey, wantBody, _ := strings.Cut(want, " {")
	if gotKey != wantKey || gotBody == "" || wantBody == "" {
		return got == want
	}
	var a, b interface{}
	if json.Unmarshal([]byte("{"+gotBody), &a) != nil || json.Unmarshal([]byte("{"+wantBody), &b) != nil {
		t.Fatalf("no JSON: %s or %s", got, want)
	}
	return reflect.DeepEqual(a, b)
}

func checkRequests(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d requests, want %d: %s", len(got), len(want), strings.Join(got, "\n"))
	}
	for i := range got {
		if !sameJSON(t, got[i], want[i]) {
			t.Errorf("got  %s\nwant %s", got[i], want[i])
		}
	}
}

func TestLaunchTemplate(t *testing.T) {
	const version = `{"version_number":%d,"description":null,"template_id":"tpl","cluster_id":null,"cpu":%s,"memory_gb":null,"instance_type_id":null,
		"cpu_profile_id":null,"disk_size_gb":null,"vnic_profiles":[{"nic":"nic1","vnic_profile_id":"p"}],"custom_properties":[],"tags":{"a":"b"},
		"placement":{"affinity":"pinned","host_ids":["h"],"affinity_group_ids":[],"affinity_label_ids":[]},
		"initialization":{"custom_script":"#cloud-config","user_name":null,"authorized_ssh_keys":null,"dns_servers":null,"dns_search":null,
			"timezone":null,"regenerate_ssh_keys":null,"nic_configurations":[{"name":"eth0","boot_protocol":"dhcp","address":null,"netmask":null,"gateway":null,"on_boot":true}]},
		"lifecycle_helper":true,"warnings":[]}`
	const template = `{"id":"lt","name":"web","description":%s,"default_version":%d,"latest_version":%d}`
	c, requests := fakeService(t, map[string][]string{
		"POST launch-templates":              {fmt.Sprintf(template, `"d"`, 1, 1)},
		"GET launch-templates/lt":            {fmt.Sprintf(template, `"d"`, 1, 1), fmt.Sprintf(template, `"d"`, 1, 2), fmt.Sprintf(template, `null`, 2, 2)},
		"GET launch-templates/lt/versions/1": {fmt.Sprintf(version, 1, "2")},
		"GET launch-templates/lt/versions/2": {fmt.Sprintf(version, 2, "null")},
		"POST launch-templates/lt/versions":  {fmt.Sprintf(version, 2, "null")},
		"PATCH launch-templates/lt":          {fmt.Sprintf(template, `null`, 2, 2)},
	})
	r := resourceOvirtLaunchTemplate(c)
	config := map[string]interface{}{
		"name": "web", "description": "d", "template_id": "tpl", "cpu": 2,
		"vnic_profiles":  []interface{}{map[string]interface{}{"nic": "nic1", "vnic_profile_id": "p"}},
		"placement":      []interface{}{map[string]interface{}{"affinity": "pinned", "host_ids": []interface{}{"h"}}},
		"initialization": []interface{}{map[string]interface{}{"custom_script": "#cloud-config", "nic_configurations": []interface{}{map[string]interface{}{"name": "eth0"}}}},
		"tags":           map[string]interface{}{"a": "b"},
	}
	state := applyResource(t, r, nil, config)
	delete(config, "cpu")
	delete(config, "description")
	diff, err := r.Diff(t.Context(), state, terraform.NewResourceConfigRaw(config), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"latest_version", "default_version"} {
		if attribute := diff.Attributes[key]; attribute == nil || !attribute.NewComputed {
			t.Errorf("%s is not known after apply: %v", key, attribute)
		}
	}
	state = applyResource(t, r, state, config)
	if got := state.Attributes["latest_version"] + state.Attributes["default_version"]; got != "22" {
		t.Errorf("got versions %s", got)
	}
	data := `"template_id":"tpl","vnic_profiles":[{"nic":"nic1","vnic_profile_id":"p"}],"tags":{"a":"b"},"placement":{"affinity":"pinned","host_ids":["h"]},
		"initialization":{"custom_script":"#cloud-config","regenerate_ssh_keys":true,"nic_configurations":[{"name":"eth0","boot_protocol":"dhcp","on_boot":true}]},"lifecycle_helper":true`
	checkRequests(t, requests(),
		`POST launch-templates {"name":"web","description":"d","version":{"cpu":2,`+data+`}}`,
		`POST launch-templates/lt/versions {`+data+`}`,
		`PATCH launch-templates/lt {"description":null,"default_version":2}`)
}

const fakeGroup = `{"id":"g","name":"web","launch_template_id":"lt","launch_template_version":"%s","cluster_configuration_profile_id":"cp",
	"min_size":%d,"max_size":3,"desired_capacity":%d,"naming_template":"web","scaling_mode":"metrics","tags":%s,"soft_scale_down_enabled":true,
	"termination_notice_seconds":0,"new_instances_protected_from_scale_in":false,"health_check_type":"ovirt","health_check_grace_period":300,
	"instance_maintenance_policy":%s,"max_instance_lifetime":null,"network_interfaces":%s,"marked_for_deletion":false}`

func TestAutoscalingGroup(t *testing.T) {
	const nics = `[{"nic":"nic1","network_id":"n","security_group_ids":null}]`
	before := fmt.Sprintf(fakeGroup, "1", 0, 0, `{"a":"b"}`, `{"min_healthy_percentage":0,"max_healthy_percentage":100}`, nics)
	after := fmt.Sprintf(fakeGroup, "2", 1, 1, `{}`, `null`, `[]`)
	c, requests := fakeService(t, map[string][]string{
		"POST groups":                      {before},
		"GET groups/g":                     {before, after},
		"PATCH groups/g":                   {after},
		"POST groups/g/instance-refreshes": {`{"id":"r","status":"Pending"}`},
	})
	r := resourceOvirtAutoscalingGroup(c)
	config := map[string]interface{}{
		"name": "web", "naming_template": "web", "launch_template_id": "lt", "launch_template_version": "1", "cluster_profile_id": "cp",
		"min_size": 0, "max_size": 3, "termination_notice_seconds": 0, "tags": map[string]interface{}{"a": "b"},
		"instance_maintenance_policy": []interface{}{map[string]interface{}{"min_healthy_percentage": 0, "max_healthy_percentage": 100}},
		"network_interfaces":          []interface{}{map[string]interface{}{"nic": "nic1", "network_id": "n"}},
		"instance_refresh":            []interface{}{map[string]interface{}{"max_healthy_percentage": 150, "auto_rollback": true}},
	}
	state := applyResource(t, r, nil, config)
	for _, key := range []string{"tags", "instance_maintenance_policy", "network_interfaces"} {
		delete(config, key)
	}
	config["min_size"], config["launch_template_version"] = 1, "2"
	applyResource(t, r, state, config)
	checkRequests(t, requests(),
		`POST groups {"name":"web","naming_template":"web","launch_template_id":"lt","launch_template_version":"1","cluster_configuration_profile_id":"cp",
			"min_size":0,"max_size":3,"desired_capacity":0,"scaling_mode":"metrics","soft_scale_down_enabled":true,"tags":{"a":"b"},"termination_notice_seconds":0,
			"new_instances_protected_from_scale_in":false,"health_check_type":"ovirt","health_check_grace_period":300,
			"instance_maintenance_policy":{"min_healthy_percentage":0,"max_healthy_percentage":100},"network_interfaces":[{"nic":"nic1","network_id":"n"}]}`,
		// null would not change the tags and the network interfaces
		`PATCH groups/g {"min_size":1,"desired_capacity":1,"tags":{},"instance_maintenance_policy":null,"network_interfaces":[]}`,
		`POST groups/g/instance-refreshes {"desired_configuration":{"launch_template_id":"lt","launch_template_version":"2"},
			"preferences":{"max_healthy_percentage":150,"auto_rollback":true,"skip_matching":true,"checkpoint_delay":3600,"scale_in_protected_instances":"Ignore"}}`)
}

// Only what is configured differently changes, and only the launch template and the
// networks replace the instances.
func TestAutoscalingGroupUpdateWithoutRefresh(t *testing.T) {
	const nics = `[{"nic":"nic1","network_id":"n","security_group_ids":["b","a"]}]`
	c, requests := fakeService(t, map[string][]string{
		"POST groups":    {`{"id":"g"}`},
		"GET groups/g":   {fmt.Sprintf(fakeGroup, "1", 0, 2, `{}`, `null`, nics), fmt.Sprintf(fakeGroup, "1", 1, 2, `{}`, `null`, nics)},
		"PATCH groups/g": {`{"id":"g"}`},
	})
	r := resourceOvirtAutoscalingGroup(c)
	config := map[string]interface{}{
		"name": "web", "naming_template": "web", "launch_template_id": "lt", "launch_template_version": "1", "cluster_profile_id": "cp",
		"min_size": 0, "max_size": 3, "termination_notice_seconds": 0, "instance_refresh": []interface{}{map[string]interface{}{}},
		"network_interfaces": []interface{}{map[string]interface{}{"nic": "nic1", "network_id": "n", "security_group_ids": []interface{}{"a", "b"}}},
	}
	state := applyResource(t, r, nil, config)
	config["min_size"] = 1
	applyResource(t, r, state, config)
	if got := requests(); len(got) != 2 || !sameJSON(t, got[1], `PATCH groups/g {"min_size":1}`) {
		t.Errorf("got %s", strings.Join(got, "\n"))
	}
}

func TestAutoscalingGroupPlan(t *testing.T) {
	nic := map[string]interface{}{"nic": "nic1", "network_id": "n", "security_group_ids": []interface{}{"sg"}}
	for name, tc := range map[string]struct {
		legacy bool
		config map[string]interface{}
		want   string
	}{
		"good":                    {false, map[string]interface{}{"network_interfaces": []interface{}{nic}}, ""},
		"security groups, legacy": {true, map[string]interface{}{"network_interfaces": []interface{}{nic}}, "legacy_network"},
		"sizes":                   {true, map[string]interface{}{"min_size": 5}, "must not be greater than max_size"},
	} {
		c := &providerContext{}
		c.networks.legacy = tc.legacy
		config := map[string]interface{}{"name": "web", "naming_template": "web", "launch_template_id": "lt", "cluster_profile_id": "cp", "min_size": 1, "max_size": 3}
		for key, value := range tc.config {
			config[key] = value
		}
		_, err := resourceOvirtAutoscalingGroup(c).Diff(t.Context(), nil, terraform.NewResourceConfigRaw(config), nil)
		if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

func TestAutoscalingNotificationTarget(t *testing.T) {
	const target = `{"id":"t","name":"hook","type":"webhook","url":"http://a/","topic_arn":null,"region":null,"endpoint_url":null,"access_key_id":null,
		"exchange":null,"routing_key":null,"verify_tls":true,"ca_file":null,"secret_set":true,"used_by":[]}`
	c, requests := fakeService(t, map[string][]string{
		"POST notification-targets": {target}, "GET notification-targets/t": {target}, "PATCH notification-targets/t": {target}})
	r := resourceOvirtAutoscalingNotificationTarget(c)
	config := map[string]interface{}{"name": "hook", "type": "webhook", "url": "http://a/", "secret": "s"}
	state := applyResource(t, r, nil, config)
	if state.Attributes["secret"] != "s" {
		t.Errorf("the state has the secret %q", state.Attributes["secret"])
	}
	delete(config, "secret")
	state = applyResource(t, r, state, config)
	checkRequests(t, requests(),
		`POST notification-targets {"name":"hook","type":"webhook","url":"http://a/","verify_tls":true,"secret":"s"}`,
		// null would keep it
		`PATCH notification-targets/t {"secret":""}`)
	if state.ID != "t" {
		t.Errorf("got ID %s", state.ID)
	}
}

func TestAutoscalingPolicyIsGone(t *testing.T) {
	c, _ := fakeService(t, nil)
	state, diags := resourceOvirtAutoscalingPolicy(c).RefreshWithoutUpgrade(t.Context(), &terraform.InstanceState{ID: "p"}, nil)
	if diags.HasError() || state != nil {
		t.Errorf("got %v, %v", state, diags)
	}
}

func TestAutoscalingNotification(t *testing.T) {
	const all = `[{"autoscaling_group_id":"g","notification_target_id":"other","events":[]},
		{"autoscaling_group_id":"g","notification_target_id":"t","events":["autoscaling:EC2_INSTANCE_LAUNCH"]}]`
	c, requests := fakeService(t, map[string][]string{"PUT groups/g/notifications/t": {`{}`}, "GET groups/g/notifications": {all}})
	r := resourceOvirtAutoscalingNotification(c)
	state := applyResource(t, r, nil, map[string]interface{}{
		"autoscaling_group_id": "g", "notification_target_id": "t", "events": []interface{}{"autoscaling:EC2_INSTANCE_LAUNCH"}})
	if state.ID != "g:t" {
		t.Errorf("got ID %s", state.ID)
	}
	checkRequests(t, requests(), `PUT groups/g/notifications/t {"events":["autoscaling:EC2_INSTANCE_LAUNCH"]}`)
}

func TestInstancesInService(t *testing.T) {
	got := instancesInService([]service.Object{
		{"lifecycle_state": "InService", "health_status": "Healthy"},
		{"lifecycle_state": "InService", "health_status": "Unhealthy"},
		{"lifecycle_state": "InService:TerminationNotice", "health_status": "Healthy"},
		{"lifecycle_state": "Pending:Wait", "health_status": "Healthy"},
	})
	if got != 1 {
		t.Errorf("got %d", got)
	}
}
