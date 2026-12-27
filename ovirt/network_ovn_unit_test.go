package ovirt

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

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
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/sso/") {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"access_token":"t"}`)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		network, ok := networks[r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			network = `<fault><reason>Operation Failed</reason><detail>Entity not found</detail></fault>`
		}
		fmt.Fprint(w, network)
	}))
	defer server.Close()
	conn, err := ovirtsdk4.NewConnectionBuilder().URL(server.URL + "/ovirt-engine/api").Username("u@internal").Password("p").Insecure(true).Build()
	if err != nil {
		t.Fatal(err)
	}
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
