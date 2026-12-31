package ovirt

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
)

// fakeEngine answers with the XML of a path. Without one there is no such object.
func fakeEngine(t *testing.T, answer func(path string) string) *ovirtsdk4.Connection {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/sso/") {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"access_token":"t"}`)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		object := answer(r.URL.Path)
		if object == "" {
			w.WriteHeader(http.StatusNotFound)
			object = `<fault><reason>Operation Failed</reason><detail>Entity not found</detail></fault>`
		}
		fmt.Fprint(w, object)
	}))
	t.Cleanup(server.Close)
	conn, err := ovirtsdk4.NewConnectionBuilder().URL(server.URL + "/ovirt-engine/api").Username("u@internal").Password("p").Insecure(true).Build()
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

// The engine has an OVN network once in every data center. Taking one for the other
// must not replace a floating IP.
func TestIsOtherNetwork(t *testing.T) {
	networks := map[string]string{
		"a1":   `<network id="a1"><name>a</name><external_provider id="p"/></network>`,
		"a2":   `<network id="a2"><name>a</name><external_provider id="p"/></network>`,
		"b":    `<network id="b"><name>b</name><external_provider id="p"/></network>`,
		"q":    `<network id="q"><name>a</name><external_provider id="q"/></network>`,
		"host": `<network id="host"><name>a</name></network>`,
		"dc2":  `<network id="dc2"><name>a</name></network>`,
	}
	conn := fakeEngine(t, func(path string) string { return networks[path[strings.LastIndex(path, "/")+1:]] })
	for _, tc := range []struct {
		before, after string
		want          bool
	}{
		{"a1", "a1", false},
		{"a1", "a2", false},
		{"a1", "b", true},
		{"a1", "q", true},
		{"host", "dc2", true},
		{"gone", "a1", true},
		{"a1", "", true},
		{"", "a1", true},
	} {
		if got, err := isOtherNetwork(conn, tc.before, tc.after); err != nil || got != tc.want {
			t.Errorf("%q to %q: got %t, %v", tc.before, tc.after, got, err)
		}
	}
}

func TestPortSettingsFirstIP(t *testing.T) {
	for name, tc := range map[string]struct {
		before, after portSettings
		want          string
	}{
		"configured":           {portSettings{}, portSettings{ip: "10.0.0.9"}, "10.0.0.9"},
		"never configured":     {portSettings{}, portSettings{secondary: []string{"10.0.0.2"}}, "10.0.0.1"},
		"not configured now":   {portSettings{ip: "10.0.0.1"}, portSettings{secondary: []string{"10.0.0.2"}}, ""},
		"becomes a second one": {portSettings{}, portSettings{secondary: []string{"10.0.0.1"}}, ""},
	} {
		if got := tc.after.firstIP(tc.before, "10.0.0.1"); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestAddressForFloatingIP(t *testing.T) {
	one := &sdn.Port{IP: "10.0.0.1"}
	two := &sdn.Port{IP: "10.0.0.1", SecondaryIPs: []string{"10.0.0.2"}}
	for _, tc := range []struct {
		port             *sdn.Port
		configured, want string
		fails            bool
	}{
		{one, "", "", false},
		{one, "10.0.0.1", "", false},
		{one, "10.0.0.2", "", true},
		{two, "", "10.0.0.1", false},
		{two, "10.0.0.2", "10.0.0.2", false},
		{two, "10.0.0.3", "", true},
	} {
		if got, err := addressForFloatingIP(tc.port, tc.configured); got != tc.want || (err != nil) != tc.fails {
			t.Errorf("%v, %q: got %q, %v", tc.port, tc.configured, got, err)
		}
	}
}

// An import does not know the target. It must not differ from a floating IP without one.
func TestReadFloatingIPTargetImport(t *testing.T) {
	d := resourceOvirtFloatingIP(&providerContext{}).Data(nil)
	d.SetId("f1")
	if err := readFloatingIPTarget(t.Context(), nil, d, nil, &sdn.FloatingIP{ID: "f1", PortID: "p1", PortIP: "10.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"vm_id", "nic_name", "nic_ip_address", "load_balancer_id"} {
		if value, ok := d.State().Attributes[key]; ok {
			t.Errorf("%s is set to %q", key, value)
		}
	}
}
