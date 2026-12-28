package ovirt

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

func TestVMStartWatch(t *testing.T) {
	event := func(index, code int, vmID, description string) string {
		return fmt.Sprintf(`<event id="%[1]d"><index>%[1]d</index><code>%d</code><description>%s</description><vm id="%s"/></event>`, index, code, description, vmID)
	}
	const reason = "VM a is down with error. Exit message: filterref is not supported."
	onHost := event(12, eventVMDownError, "1", reason) + event(13, eventRunVMFailedOnHost, "1", "Failed to run VM a on Host h.")
	for name, tc := range map[string]struct {
		status, events string
		noEvents       bool // the user may not read them
		grace          time.Duration
		want           string
	}{
		"failed": {"down", event(14, eventRunVMFailed, "1", "Failed to run VM a.") + onHost, false, time.Hour, reason},
		"failed on two hosts": {"down", onHost + event(14, eventVMDownError, "1", reason) + event(15, eventRunVMFailed, "1", "Failed to run VM a."),
			false, time.Hour, reason},
		"failed without a reason":     {"down", event(14, eventRunVMFailed, "1", "Failed to run VM a."), false, time.Hour, "Failed to run VM a."},
		"tries another host":          {"down", onHost, false, 0, ""},
		"an earlier failure":          {"down", event(9, eventRunVMFailed, "1", "Failed to run VM a."), false, 0, ""},
		"another VM":                  {"down", event(14, eventRunVMFailed, "2", "Failed to run VM b."), false, 0, ""},
		"not started yet":             {"down", "", false, 0, ""},
		"stopped, may come back":      {"down", event(12, eventVMDown, "1", "VM a is down."), false, time.Hour, ""},
		"stopped":                     {"down", event(12, eventVMDown, "1", "VM a is down."), false, 0, "VM a is down."},
		"running after a first error": {"powering_up", onHost, false, 0, ""},
		"no permission for events":    {"down", "", true, 0, ""},
	} {
		t.Run(name, func(t *testing.T) {
			engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/xml")
				switch {
				case strings.Contains(r.URL.Path, "/sso/"):
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, `{"access_token":"t"}`)
				case strings.HasSuffix(r.URL.Path, "/events") && tc.noEvents:
					w.WriteHeader(http.StatusForbidden)
					fmt.Fprint(w, `<fault><reason>Operation Failed</reason><detail>not allowed</detail></fault>`)
				case strings.HasSuffix(r.URL.Path, "/events"):
					fmt.Fprintf(w, `<events>%s</events>`, tc.events)
				default:
					fmt.Fprintf(w, `<vm id="1"><status>%s</status></vm>`, tc.status)
				}
			}))
			defer engine.Close()
			conn, err := ovirtsdk4.NewConnectionBuilder().URL(engine.URL + "/ovirt-engine/api").Username("u@internal").Password("p").Insecure(true).Build()
			if err != nil {
				t.Fatal(err)
			}
			after := int64(10)
			watch := vmStartWatch{conn: conn, vmID: "1", after: &after, grace: tc.grace}
			_, status, err := watch.refresh()
			got := ""
			if err != nil {
				got = err.Error()
			}
			if status != tc.status || got != tc.want {
				t.Errorf("got status %s and error %q, want %q", status, got, tc.want)
			}
		})
	}
}
