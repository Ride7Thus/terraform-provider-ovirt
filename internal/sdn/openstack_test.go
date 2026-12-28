package sdn

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

type request struct {
	Method, Path string
	Body         map[string]any
}

// fakeAPI logs in everybody and answers the other requests with replies.
func fakeAPI(t *testing.T, replies map[string]string) (Backend, func() []request) {
	t.Helper()
	return fakeAPIOf(t, "load-balancer", replies)
}

func fakeAPIOf(t *testing.T, balancerType string, replies map[string]string) (Backend, func() []request) {
	t.Helper()
	var mu sync.Mutex
	var requests []request
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v2.0/tokens" {
			fmt.Fprintf(w, `{"access":{"token":{"id":"t","expires":"2100-01-01T00:00:00Z"},"serviceCatalog":[
				{"type":"network","name":"neutron","endpoints":[{"publicURL":"%[1]s/","region":"RegionOne"}]},
				{"type":"%[2]s","name":"octavia","endpoints":[{"publicURL":"%[1]s/","region":"RegionOne"}]}]}}`, server.URL, balancerType)
			return
		}
		if r.URL.Path == "/" {
			fmt.Fprintf(w, `{"versions":[{"id":"v2.0","status":"CURRENT","links":[{"href":"%s/v2.0/","rel":"self"}]}]}`, server.URL)
			return
		}
		if r.Header.Get("X-Auth-Token") != "t" {
			t.Errorf("%s %s without the token", r.Method, r.URL)
		}
		got := request{Method: r.Method, Path: r.URL.Path}
		if data, _ := io.ReadAll(r.Body); len(data) > 0 {
			if err := json.Unmarshal(data, &got.Body); err != nil {
				t.Errorf("%s %s: %s", r.Method, r.URL, err)
			}
		}
		mu.Lock()
		requests = append(requests, got)
		mu.Unlock()
		reply, ok := replies[r.Method+" "+r.URL.Path]
		switch {
		case !ok:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":{"message":"no such thing","code":404,"title":"Not Found"}}`)
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, reply)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			fmt.Fprint(w, reply)
		}
	}))
	t.Cleanup(server.Close)
	backend, err := NewOpenStack(t.Context(), OpenStackConfig{AuthURL: server.URL + "/v2.0/", Username: "admin@internal", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	return backend, func() []request {
		mu.Lock()
		defer mu.Unlock()
		return requests
	}
}

func TestNetworkRequests(t *testing.T) {
	reply := `{"network":{"id":"n1","name":"net","description":"d","mtu":1442,"port_security_enabled":true,"ovn_metadata_enabled":true,
		"provider:network_type":"vlan","provider:physical_network":"phys","provider:segmentation_id":7}}`
	backend, requests := fakeAPI(t, map[string]string{"POST /v2.0/networks": reply, "PUT /v2.0/networks/n1": reply})

	network, err := backend.CreateNetwork(t.Context(), Network{Name: "net", PhysicalNetwork: "phys", VLAN: 7})
	if err != nil {
		t.Fatal(err)
	}
	want := Network{ID: "n1", Name: "net", Description: "d", MTU: 1442, PortSecurity: true, Metadata: true, PhysicalNetwork: "phys", VLAN: 7}
	if *network != want {
		t.Errorf("got %+v, want %+v", *network, want)
	}
	if _, err := backend.UpdateNetwork(t.Context(), Network{ID: "n1", Name: "net"}); err != nil {
		t.Fatal(err)
	}
	// false and empty values have to be in the request, or they would not be changed
	wantBodies := []map[string]any{
		{"name": "net", "description": "", "port_security_enabled": false, "ovn_metadata_enabled": false,
			"provider:network_type": "vlan", "provider:physical_network": "phys", "provider:segmentation_id": 7.0},
		{"name": "net", "description": "", "port_security_enabled": false, "ovn_metadata_enabled": false},
	}
	for i, r := range requests() {
		if !reflect.DeepEqual(r.Body["network"], any(wantBodies[i])) {
			t.Errorf("request %d is %v, want %v", i, r.Body["network"], wantBodies[i])
		}
	}
}

func TestSecurityGroupRule(t *testing.T) {
	backend, requests := fakeAPI(t, map[string]string{"POST /v2.0/security-group-rules": `{"security_group_rule":{"id":"r1","security_group_id":"g1",
		"direction":"ingress","ethertype":"IPv4","protocol":"tcp","port_range_min":22,"port_range_max":22,
		"remote_ip_prefix":"10.0.0.0/8","remote_group_id":null,"description":null}}`})
	port := 22
	rule, err := backend.CreateSecurityGroupRule(t.Context(), SecurityGroupRule{
		SecurityGroupID: "g1", Ingress: true, Protocol: "tcp", PortMin: &port, PortMax: &port, RemoteCIDR: "10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	if !rule.Ingress || rule.IPv6 || *rule.PortMin != 22 || rule.RemoteCIDR != "10.0.0.0/8" || rule.RemoteGroupID != "" {
		t.Errorf("got %+v", rule)
	}
	want := map[string]any{"security_group_id": "g1", "direction": "ingress", "ethertype": "IPv4", "protocol": "tcp",
		"port_range_min": 22.0, "port_range_max": 22.0, "remote_ip_prefix": "10.0.0.0/8"}
	if got := requests()[0].Body["security_group_rule"]; !reflect.DeepEqual(got, any(want)) {
		t.Errorf("the request is %v, want %v", got, want)
	}
}

func TestNotFound(t *testing.T) {
	backend, _ := fakeAPI(t, nil)
	if _, err := backend.Subnet(t.Context(), "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v", err)
	}
	if err := backend.DeleteNetwork(t.Context(), "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestPortSecurityGroups(t *testing.T) {
	port := func(owner, groups string) string {
		return `{"id":"p1","network_id":"n1","name":"eth0","mac_address":"02:00:00:00:00:01","device_id":"nic1","device_owner":"` + owner + `","security_groups":[` + groups + `]}`
	}
	backend, requests := fakeAPI(t, map[string]string{
		"GET /v2.0/ports": `{"ports":[` + port("network:router_interface", "") + "," + port("oVirt", `"Default","g1"`) + `]}`,
		// the default group is found by its name
		"GET /v2.0/security-groups/Default": `{"security_group":{"id":"g0","name":"Default"}}`,
		"POST /v2.0/ports":                  `{"port":` + port("oVirt", `"g1"`) + `}`,
		"PUT /v2.0/ports/p1":                `{"port":` + port("oVirt", `"Default"`) + `}`,
	})
	got, err := backend.PortOfNIC(t.Context(), "nic1")
	if err != nil {
		t.Fatal(err)
	}
	want := &Port{ID: "p1", NetworkID: "n1", NICID: "nic1", Name: "eth0", MAC: "02:00:00:00:00:01", SecurityGroupIDs: []string{"g0", "g1"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if _, err := backend.PortOfNIC(t.Context(), "nic2"); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v for a vNIC without a port", err)
	}
	if _, err := backend.CreatePort(t.Context(), Port{NetworkID: "n1", NICID: "nic1", Name: "eth0", MAC: "02:00:00:00:00:01", SecurityGroupIDs: []string{"g1", "g0"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.SetPortSecurityGroups(t.Context(), "p1", nil); err != nil {
		t.Fatal(err)
	}
	for _, r := range requests() {
		body, _ := r.Body["port"].(map[string]any)
		switch r.Method {
		case http.MethodPost:
			if body["device_owner"] != "oVirt" || body["device_id"] != "nic1" || !reflect.DeepEqual(body["security_groups"], []any{"g1", "Default"}) {
				t.Errorf("the engine would not find the port or it has other groups: %v", body)
			}
		case http.MethodPut:
			if !reflect.DeepEqual(body, map[string]any{"security_groups": []any{"Default"}}) {
				t.Errorf("got %v", body)
			}
		}
	}
}

// All kinds of updates get through the client library.
func TestUpdates(t *testing.T) {
	backend, requests := fakeAPI(t, map[string]string{
		"PUT /v2.0/subnets/s1":         `{"subnet":{"id":"s1","name":"s","cidr":"10.0.0.0/24","dns_nameservers":["10.0.0.2"]}}`,
		"PUT /v2.0/security-groups/g1": `{"security_group":{"id":"g1","name":"g"}}`,
	})
	if _, err := backend.UpdateSubnet(t.Context(), Subnet{ID: "s1", Name: "s", DNSServers: []string{"10.0.0.2"}}); err != nil {
		t.Error(err)
	}
	if _, err := backend.UpdateSecurityGroup(t.Context(), SecurityGroup{ID: "g1", Name: "g"}); err != nil {
		t.Error(err)
	}
	want := []map[string]any{
		{"subnet": map[string]any{"name": "s", "description": "", "dns_nameservers": []any{"10.0.0.2"}}},
		{"security_group": map[string]any{"name": "g", "description": ""}},
	}
	for i, r := range requests() {
		if !reflect.DeepEqual(r.Body, want[i]) {
			t.Errorf("request %d is %v, want %v", i, r.Body, want[i])
		}
	}
}

func TestPortIPs(t *testing.T) {
	backend, requests := fakeAPI(t, map[string]string{
		"POST /v2.0/ports":  `{"port":{"id":"p1","network_id":"n1","fixed_ips":[{"subnet_id":"s1","ip_address":"10.0.0.9"},{"subnet_id":"s1","ip_address":"10.0.0.7"}]}}`,
		"GET /v2.0/subnets": `{"subnets":[{"id":"s0","network_id":"n0"},{"id":"s1","network_id":"n1"}]}`,
	})
	ip := func(ip string) map[string]any { return map[string]any{"ip_address": ip} }
	for name, tc := range map[string]struct {
		ip        string
		secondary []string
		want      any
	}{
		"any":              {"", nil, nil},
		"fixed":            {"10.0.0.9", nil, []any{ip("10.0.0.9")}},
		"several":          {"10.0.0.9", []string{"10.0.0.7"}, []any{ip("10.0.0.9"), ip("10.0.0.7")}},
		"any and a second": {"", []string{"10.0.0.7"}, []any{map[string]any{"subnet_id": "s1"}, ip("10.0.0.7")}},
	} {
		port, err := backend.CreatePort(t.Context(), Port{NetworkID: "n1", NICID: "nic1", IP: tc.ip, SecondaryIPs: tc.secondary})
		if err != nil || port.IP != "10.0.0.9" || !reflect.DeepEqual(port.SecondaryIPs, []string{"10.0.0.7"}) {
			t.Fatalf("got %+v, %v", port, err)
		}
		all := requests()
		if got := all[len(all)-1].Body["port"].(map[string]any)["fixed_ips"]; !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got the addresses %v, want %v", name, got, tc.want)
		}
	}
	if _, err := backend.CreatePort(t.Context(), Port{NetworkID: "n2", NICID: "nic1", SecondaryIPs: []string{"10.0.0.7"}}); err == nil {
		t.Error("no error for a network without a subnet")
	}
}

func TestRouter(t *testing.T) {
	reply := `{"router":{"id":"r1","name":"r","description":"","routes":[{"destination":"10.9.0.0/16","nexthop":"10.0.0.7"}],
		"external_gateway_info":{"network_id":"ext","enable_snat":true,"external_fixed_ips":[{"subnet_id":"s0","ip_address":"192.0.2.5"}]}}}`
	backend, requests := fakeAPI(t, map[string]string{
		"POST /v2.0/routers":   reply,
		"PUT /v2.0/routers/r1": `{"router":{"id":"r1","name":"r","external_gateway_info":null,"routes":[]}}`,
	})
	full := Router{ID: "r1", Name: "r", ExternalNetworkID: "ext", ExternalIP: "192.0.2.5", SNAT: true, Routes: []Route{{"10.9.0.0/16", "10.0.0.7"}}}
	created, err := backend.CreateRouter(t.Context(), full)
	if err != nil || !reflect.DeepEqual(*created, full) {
		t.Fatalf("got %+v, %v", created, err)
	}
	updated, err := backend.UpdateRouter(t.Context(), Router{ID: "r1", Name: "r"})
	if err != nil || !reflect.DeepEqual(*updated, Router{ID: "r1", Name: "r"}) {
		t.Fatalf("got %+v, %v", updated, err)
	}
	want := []map[string]any{
		{"name": "r", "description": "", "routes": []any{map[string]any{"destination": "10.9.0.0/16", "nexthop": "10.0.0.7"}},
			"external_gateway_info": map[string]any{"network_id": "ext", "enable_snat": true, "external_fixed_ips": []any{map[string]any{"ip_address": "192.0.2.5"}}}},
		// null and an empty list remove the gateway and the routes
		{"name": "r", "description": "", "routes": []any{}, "external_gateway_info": nil},
	}
	for i, r := range requests() {
		if !reflect.DeepEqual(r.Body["router"], any(want[i])) {
			t.Errorf("request %d is %v, want %v", i, r.Body["router"], want[i])
		}
	}
}

func TestRouterInterface(t *testing.T) {
	backend, requests := fakeAPI(t, map[string]string{
		"GET /v2.0/ports": `{"ports":[
			{"id":"p0","device_id":"r1","device_owner":"network:router_gateway","fixed_ips":[{"subnet_id":"s0","ip_address":"192.0.2.5"}]},
			{"id":"p1","device_id":"r1","device_owner":"network:router_interface","fixed_ips":[{"subnet_id":"s1","ip_address":"10.0.0.1"}]}]}`,
		"PUT /v2.0/routers/r1/add_router_interface":    `{"id":"r1","subnet_id":"s1"}`,
		"PUT /v2.0/routers/r1/remove_router_interface": `{"id":"r1","subnet_id":"s1"}`,
	})
	added, err := backend.AddRouterInterface(t.Context(), "r1", "s1")
	if err != nil || *added != (RouterInterface{"r1", "s1", "10.0.0.1"}) {
		t.Fatalf("got %+v, %v", added, err)
	}
	if err := backend.RemoveRouterInterface(t.Context(), "r1", "s1"); err != nil {
		t.Fatal(err)
	}
	// the gateway is not an interface
	if err := backend.RemoveRouterInterface(t.Context(), "r1", "s0"); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v", err)
	}
	puts := 0
	for _, r := range requests() {
		if r.Method == http.MethodPut {
			puts++
			if !reflect.DeepEqual(r.Body, map[string]any{"subnet_id": "s1"}) {
				t.Errorf("got %v", r.Body)
			}
		}
	}
	if puts != 2 {
		t.Errorf("%d changes, want 2", puts)
	}
}

func TestFloatingIP(t *testing.T) {
	backend, requests := fakeAPI(t, map[string]string{
		"POST /v2.0/floatingips":   `{"floatingip":{"id":"f1","floating_network_id":"ext","floating_ip_address":"192.0.2.9","port_id":"p1","description":""}}`,
		"PUT /v2.0/floatingips/f1": `{"floatingip":{"id":"f1","floating_network_id":"ext","floating_ip_address":"192.0.2.9","port_id":null,"description":""}}`,
	})
	created, err := backend.CreateFloatingIP(t.Context(), FloatingIP{NetworkID: "ext", PortID: "p1"})
	if err != nil || *created != (FloatingIP{ID: "f1", NetworkID: "ext", IP: "192.0.2.9", PortID: "p1"}) {
		t.Fatalf("got %+v, %v", created, err)
	}
	updated, err := backend.UpdateFloatingIP(t.Context(), FloatingIP{ID: "f1"})
	if err != nil || updated.PortID != "" {
		t.Fatalf("got %+v, %v", updated, err)
	}
	want := []map[string]any{
		{"floating_network_id": "ext", "port_id": "p1", "description": ""},
		{"port_id": nil, "description": ""},
	}
	for i, r := range requests() {
		if !reflect.DeepEqual(r.Body["floatingip"], any(want[i])) {
			t.Errorf("request %d is %v, want %v", i, r.Body["floatingip"], want[i])
		}
	}
}

func TestLoadBalancer(t *testing.T) {
	const lb = "/v2.0/lbaas/"
	listener := `{"listener":{"id":"l1","name":"web","description":"","protocol":"TCP","protocol_port":80,"default_pool_id":"p1","loadbalancers":[{"id":"b1"}]}}`
	member := `{"member":{"id":"m1","name":"a","address":"10.0.0.9","protocol_port":8080,"subnet_id":"s1","admin_state_up":true}}`
	balancer := `{"loadbalancer":{"id":"b1","name":"b","vip_subnet_id":"s1","vip_address":"10.0.0.5","vip_port_id":"vp"}}`
	monitor := `{"healthmonitor":{"id":"h1","type":"TCP","delay":5,"timeout":3,"max_retries":2,"max_retries_down":4}}`
	backend, requests := fakeAPI(t, map[string]string{
		"POST " + lb + "loadbalancers":       balancer,
		"POST " + lb + "listeners":           listener,
		"GET " + lb + "listeners/l1":         listener,
		"PUT " + lb + "listeners/l1":         listener,
		"DELETE " + lb + "listeners/l1":      "",
		"GET " + lb + "pools/p1":             `{"pool":{"id":"p1","healthmonitor_id":"h1"}}`,
		"DELETE " + lb + "pools/p1":          "",
		"GET " + lb + "healthmonitors/h1":    monitor,
		"PUT " + lb + "healthmonitors/h1":    monitor,
		"DELETE " + lb + "healthmonitors/h1": "",
		"POST " + lb + "pools/p1/members":    member,
		"PUT " + lb + "pools/p1/members/m1":  member,
	})
	// changes returns the requests since the last call that change something.
	seen := 0
	changes := func() []request {
		var result []request
		for _, r := range requests()[seen:] {
			seen++
			if r.Method != http.MethodGet {
				result = append(result, r)
			}
		}
		return result
	}
	check := func(want ...request) {
		t.Helper()
		if got := changes(); !reflect.DeepEqual(got, want) {
			t.Errorf("got the requests\n%v, want\n%v", got, want)
		}
	}

	b, err := backend.CreateLoadBalancer(t.Context(), LoadBalancer{Name: "b", SubnetID: "s1"})
	if err != nil || *b != (LoadBalancer{ID: "b1", Name: "b", SubnetID: "s1", IP: "10.0.0.5", PortID: "vp"}) {
		t.Fatalf("got %+v, %v", b, err)
	}
	check(request{"POST", lb + "loadbalancers", map[string]any{"loadbalancer": map[string]any{"name": "b", "description": "", "vip_subnet_id": "s1"}}})

	health := &HealthCheck{5, 3, 2, 4}
	timing := map[string]any{"delay": 5.0, "timeout": 3.0, "max_retries": 2.0, "max_retries_down": 4.0}
	full := Listener{ID: "l1", LoadBalancerID: "b1", Name: "web", Protocol: TCP, Port: 80, HealthCheck: health}
	l, err := backend.CreateListener(t.Context(), full)
	if err != nil || l.ID != "l1" {
		t.Fatalf("got %+v, %v", l, err)
	}
	withType := map[string]any{"type": "TCP"}
	for k, v := range timing {
		withType[k] = v
	}
	check(request{"POST", lb + "listeners", map[string]any{"listener": map[string]any{
		"loadbalancer_id": "b1", "name": "web", "description": "", "protocol": "TCP", "protocol_port": 80.0,
		"default_pool": map[string]any{"name": "web", "protocol": "TCP", "lb_algorithm": "SOURCE_IP_PORT", "healthmonitor": withType}}}})

	if l, err = backend.Listener(t.Context(), "l1"); err != nil || !reflect.DeepEqual(*l, full) {
		t.Errorf("got %+v, %v", l, err)
	}
	named := request{"PUT", lb + "listeners/l1", map[string]any{"listener": map[string]any{"name": "web", "description": ""}}}
	if _, err := backend.UpdateListener(t.Context(), full); err != nil {
		t.Error(err)
	}
	check(named, request{"PUT", lb + "healthmonitors/h1", map[string]any{"healthmonitor": timing}})
	full.HealthCheck = nil
	if _, err := backend.UpdateListener(t.Context(), full); err != nil {
		t.Error(err)
	}
	check(named, request{"DELETE", lb + "healthmonitors/h1", nil})

	m, err := backend.CreateMember(t.Context(), Member{ListenerID: "l1", Name: "a", Address: "10.0.0.9", Port: 8080, Enabled: true})
	if err != nil || *m != (Member{ID: "m1", ListenerID: "l1", Name: "a", Address: "10.0.0.9", Port: 8080, SubnetID: "s1", Enabled: true}) {
		t.Errorf("got %+v, %v", m, err)
	}
	m.Enabled = false
	if _, err := backend.UpdateMember(t.Context(), *m); err != nil {
		t.Error(err)
	}
	check(
		request{"POST", lb + "pools/p1/members", map[string]any{"member": map[string]any{"name": "a", "address": "10.0.0.9", "protocol_port": 8080.0, "admin_state_up": true}}},
		request{"PUT", lb + "pools/p1/members/m1", map[string]any{"member": map[string]any{"name": "a", "admin_state_up": false}}},
	)
	if err := backend.DeleteListener(t.Context(), "l1"); err != nil {
		t.Error(err)
	}
	check(request{"DELETE", lb + "pools/p1", nil}, request{"DELETE", lb + "listeners/l1", nil})
}

func TestNoLoadBalancers(t *testing.T) {
	backend, _ := fakeAPIOf(t, "other", map[string]string{"GET /v2.0/networks/n1": `{"network":{"id":"n1","name":"net"}}`})
	if _, err := backend.Network(t.Context(), "n1"); err != nil {
		t.Error(err)
	}
	if _, err := backend.Listener(t.Context(), "l1"); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

// Floating IPs of addresses that stay are left alone, the one of the first address
// follows it, and all of them are given back if the change fails.
func TestSetPortIPs(t *testing.T) {
	port := func(ips ...string) string {
		var fixed []string
		for _, ip := range ips {
			fixed = append(fixed, `{"subnet_id":"s1","ip_address":"`+ip+`"}`)
		}
		return `{"port":{"id":"p1","network_id":"n1","fixed_ips":[` + strings.Join(fixed, ",") + `]}}`
	}
	floating := func(id, port, ip string) string {
		return `{"id":"` + id + `","port_id":"` + port + `","fixed_ip_address":"` + ip + `"}`
	}
	attach := func(id string, port, ip any) request {
		body := map[string]any{"port_id": port}
		if ip != nil {
			body["fixed_ip_address"] = ip
		}
		return request{"PUT", "/v2.0/floatingips/" + id, map[string]any{"floatingip": body}}
	}
	change := func(ips ...any) request {
		fixed := []any{}
		for _, ip := range ips {
			fixed = append(fixed, map[string]any{"ip_address": ip})
		}
		return request{"PUT", "/v2.0/ports/p1", map[string]any{"port": map[string]any{"fixed_ips": fixed}}}
	}
	for name, tc := range map[string]struct {
		before, after []string // no after is a failure
		floating      string
		ip            string
		secondary     []string
		want          []request
	}{
		// before 1.5.0 there is one address, and no fixed_ip_address in requests
		"one address": {[]string{"10.0.0.1"}, []string{"10.0.0.9"}, floating("f1", "p1", "10.0.0.1") + "," + floating("f2", "p2", "10.0.0.1"),
			"10.0.0.9", nil, []request{attach("f1", nil, nil), change("10.0.0.9"), attach("f1", "p1", nil)}},
		"failure": {[]string{"10.0.0.1"}, nil, floating("f1", "p1", "10.0.0.1"),
			"10.0.0.9", nil, []request{attach("f1", nil, nil), change("10.0.0.9"), attach("f1", "p1", nil)}},
		"any address": {[]string{"10.0.0.1"}, []string{"10.0.0.4"}, "", "", nil, []request{change()}},
		"second added": {[]string{"10.0.0.1"}, []string{"10.0.0.1", "10.0.0.2"}, floating("f1", "p1", "10.0.0.1"),
			"10.0.0.1", []string{"10.0.0.2"}, []request{change("10.0.0.1", "10.0.0.2")}},
		"first changed": {[]string{"10.0.0.1", "10.0.0.2"}, []string{"10.0.0.9", "10.0.0.2"}, floating("f1", "p1", "10.0.0.1") + "," + floating("f2", "p1", "10.0.0.2"),
			"10.0.0.9", []string{"10.0.0.2"}, []request{attach("f1", nil, nil), change("10.0.0.9", "10.0.0.2"), attach("f1", "p1", "10.0.0.9")}},
		"second removed": {[]string{"10.0.0.1", "10.0.0.2"}, []string{"10.0.0.1"}, floating("f1", "p1", "10.0.0.1") + "," + floating("f2", "p1", "10.0.0.2"),
			"10.0.0.1", nil, []request{attach("f2", nil, nil), change("10.0.0.1")}},
		"failure with several": {[]string{"10.0.0.1", "10.0.0.2"}, nil, floating("f2", "p1", "10.0.0.2"),
			"10.0.0.1", nil, []request{attach("f2", nil, nil), change("10.0.0.1"), attach("f2", "p1", "10.0.0.2")}},
	} {
		t.Run(name, func(t *testing.T) {
			replies := map[string]string{
				"GET /v2.0/ports/p1":       port(tc.before...),
				"GET /v2.0/floatingips":    `{"floatingips":[` + tc.floating + `]}`,
				"PUT /v2.0/floatingips/f1": `{"floatingip":{"id":"f1"}}`,
				"PUT /v2.0/floatingips/f2": `{"floatingip":{"id":"f2"}}`,
			}
			if tc.after != nil {
				replies["PUT /v2.0/ports/p1"] = port(tc.after...)
			}
			backend, requests := fakeAPI(t, replies)
			if _, err := backend.SetPortIPs(t.Context(), "p1", tc.ip, tc.secondary); (err == nil) != (tc.after != nil) {
				t.Errorf("got %v", err)
			}
			got := slices.DeleteFunc(slices.Clone(requests()), func(r request) bool { return r.Method == http.MethodGet })
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got\n%v, want\n%v", got, tc.want)
			}
		})
	}
}

func TestLists(t *testing.T) {
	backend, _ := fakeAPI(t, map[string]string{
		"GET /v2.0/networks":            `{"networks":[{"id":"n1","name":"a","mtu":1442},{"id":"n2","name":"b"}]}`,
		"GET /v2.0/subnets":             `{"subnets":[{"id":"s1","network_id":"n1","cidr":"10.0.0.0/24","dns_nameservers":["10.0.0.2"]}]}`,
		"GET /v2.0/security-groups":     `{"security_groups":[{"id":"g1","name":"Default","description":null,"security_group_rules":[{"id":"r1","direction":"ingress"}]}]}`,
		"GET /v2.0/routers":             `{"routers":[{"id":"r1","name":"r","external_gateway_info":{"network_id":"n2","enable_snat":true,"external_fixed_ips":[{"ip_address":"192.0.2.2"}]}}]}`,
		"GET /v2.0/floatingips":         `{"floatingips":[]}`,
		"GET /v2.0/lbaas/loadbalancers": `{"loadbalancers":[{"id":"b1","name":"b","vip_subnet_id":"s1","vip_address":"10.0.0.9","vip_port_id":"p1"}]}`,
	})
	check := func(got any, err error, want any) {
		t.Helper()
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v, %v, want %+v", got, err, want)
		}
	}
	networks, err := backend.Networks(t.Context())
	check(networks, err, []Network{{ID: "n1", Name: "a", MTU: 1442}, {ID: "n2", Name: "b"}})
	named, err := backend.NetworksByName(t.Context(), "b")
	check(named, err, []Network{{ID: "n2", Name: "b"}})
	subnets, err := backend.Subnets(t.Context())
	check(subnets, err, []Subnet{{ID: "s1", NetworkID: "n1", CIDR: "10.0.0.0/24", DNSServers: []string{"10.0.0.2"}}})
	groups, err := backend.SecurityGroups(t.Context())
	check(groups, err, []SecurityGroup{{ID: "g1", Name: "Default", Rules: []SecurityGroupRule{{ID: "r1", Ingress: true}}}})
	routers, err := backend.Routers(t.Context())
	check(routers, err, []Router{{ID: "r1", Name: "r", ExternalNetworkID: "n2", ExternalIP: "192.0.2.2", SNAT: true}})
	floatingIPs, err := backend.FloatingIPs(t.Context())
	check(floatingIPs, err, []FloatingIP{})
	balancers, err := backend.LoadBalancers(t.Context())
	check(balancers, err, []LoadBalancer{{ID: "b1", Name: "b", SubnetID: "s1", IP: "10.0.0.9", PortID: "p1"}})
}
