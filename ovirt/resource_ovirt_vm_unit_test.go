package ovirt

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

func TestExtendedDiskSize(t *testing.T) {
	const gib = int64(1) << 30
	for _, tc := range []struct {
		name    string
		current int64
		size    int
		want    int64
		wantErr bool
	}{
		{"extend", 10 * gib, 16, 16 * gib, false},
		{"same", 10 * gib, 10, 10 * gib, false},
		{"not whole GiB stays", 5 * gib / 2, 2, 5 * gib / 2, false},
		{"not whole GiB extends", 5 * gib / 2, 3, 3 * gib, false},
		{"shrink", 10 * gib, 9, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := extendedDiskSize(tc.current, tc.size)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("got %d, %v; want %d, error %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
}

func TestMergeNics(t *testing.T) {
	nic := func(name, profile, mac string) map[string]interface{} {
		return map[string]interface{}{"name": name, "vnic_profile_id": profile, "mac": mac}
	}
	actual := func(name, profile, mac string) map[string]interface{} {
		n := nic(name, profile, mac)
		n["device_id"] = "id-" + name
		return n
	}
	for _, tc := range []struct {
		name       string
		configured []interface{}
		actual     []map[string]interface{}
		want       []map[string]interface{}
	}{
		{
			"other order in the engine",
			[]interface{}{nic("eth1", "a", ""), nic("eth0", "b", "m0")},
			[]map[string]interface{}{actual("eth0", "b", "m0"), actual("eth1", "a", "m1")},
			[]map[string]interface{}{nic("eth1", "a", ""), nic("eth0", "b", "m0")},
		},
		{
			"a NIC of ovirt_vnic comes first",
			[]interface{}{nic("eth0", "a", "")},
			[]map[string]interface{}{actual("aux", "b", "m1"), actual("eth0", "a", "m0")},
			[]map[string]interface{}{nic("eth0", "a", "")},
		},
		{
			"renamed outside",
			[]interface{}{nic("eth0", "a", ""), nic("eth1", "b", "")},
			[]map[string]interface{}{actual("eth1", "b", "m1"), actual("lan", "a", "m0")},
			[]map[string]interface{}{nic("lan", "a", ""), nic("eth1", "b", "")},
		},
		{
			"removed outside",
			[]interface{}{nic("eth0", "a", ""), nic("eth1", "b", "")},
			[]map[string]interface{}{actual("eth1", "b", "m1")},
			[]map[string]interface{}{nic("eth1", "b", "")},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := mergeNics(tc.configured, tc.actual); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got  %v\nwant %v", got, tc.want)
			}
		})
	}
}

func TestPlanNicRenames(t *testing.T) {
	nics := func(names ...string) []interface{} {
		list := make([]interface{}, 0, len(names))
		for _, name := range names {
			list = append(list, map[string]interface{}{"name": name})
		}
		return list
	}
	for name, tc := range map[string]struct {
		actual, old, new, want []string
		steps                  int
	}{
		"nothing":            {actual: []string{"a", "b"}, old: []string{"a", "b"}, new: []string{"a", "b"}, want: []string{"a", "b"}},
		"rename":             {actual: []string{"a", "b"}, old: []string{"a", "b"}, new: []string{"c", "b"}, want: []string{"c", "b"}, steps: 1},
		"chain":              {actual: []string{"a", "b"}, old: []string{"a", "b"}, new: []string{"b", "c"}, want: []string{"b", "c"}, steps: 2},
		"exchange":           {actual: []string{"a", "b"}, old: []string{"a", "b"}, new: []string{"b", "a"}, want: []string{"b", "a"}, steps: 3},
		"cycle of three":     {actual: []string{"a", "b", "c"}, old: []string{"a", "b", "c"}, new: []string{"b", "c", "a"}, want: []string{"b", "c", "a"}, steps: 4},
		"two exchanges":      {actual: []string{"a", "b", "c", "d"}, old: []string{"a", "b", "c", "d"}, new: []string{"b", "a", "d", "c"}, want: []string{"b", "a", "d", "c"}, steps: 6},
		"taken by a stayer":  {actual: []string{"eth0", "nic1"}, old: []string{"eth0"}, new: []string{"nic1"}, want: []string{"eth0", "nic1"}},
		"chain to a stayer":  {actual: []string{"a", "b", "x"}, old: []string{"a", "b"}, new: []string{"b", "x"}, want: []string{"a", "b", "x"}},
		"gone in the engine": {actual: []string{"b"}, old: []string{"a", "b"}, new: []string{"c", "b"}, want: []string{"b"}},
	} {
		t.Run(name, func(t *testing.T) {
			var actual []map[string]interface{}
			names := map[string]string{}
			for i, n := range tc.actual {
				id := fmt.Sprintf("id%d", i)
				actual = append(actual, map[string]interface{}{"device_id": id, "name": n})
				names[id] = n
			}
			steps := planNicRenames(nics(tc.old...), nics(tc.new...), actual)
			if len(steps) != tc.steps {
				t.Errorf("got %d steps, want %d: %v", len(steps), tc.steps, steps)
			}
			for _, step := range steps {
				if names[step.id] != step.from {
					t.Fatalf("%v: the NIC has name %s", step, names[step.id])
				}
				for id, n := range names {
					if n == step.to {
						t.Fatalf("%v: the name is taken by %s", step, id)
					}
				}
				names[step.id] = step.to
			}
			for i, want := range tc.want {
				if got := names[fmt.Sprintf("id%d", i)]; got != want {
					t.Errorf("NIC %d has name %s, want %s", i, got, want)
				}
			}
		})
	}
}

// An interruption must neither wait for the VM nor power it off.
func TestVMPowerSeqInterrupted(t *testing.T) {
	ctx, interrupt := context.WithCancel(t.Context())
	defer interrupt()
	var mu sync.Mutex
	var actions []string
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/sso/"):
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"access_token":"token"}`)
		case r.Method == http.MethodPost:
			mu.Lock()
			actions = append(actions, path.Base(r.URL.Path))
			mu.Unlock()
			interrupt()
			w.Header().Set("Content-Type", "application/xml")
			fmt.Fprint(w, `<action><status>complete</status></action>`)
		default:
			w.Header().Set("Content-Type", "application/xml")
			fmt.Fprint(w, `<vm id="1"><status>up</status></vm>`)
		}
	}))
	defer engine.Close()
	conn, err := ovirtsdk4.NewConnectionBuilder().URL(engine.URL + "/ovirt-engine/api").
		Username("admin@internal").Password("password").Insecure(true).Build()
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	err = vmPowerSeqStart(ctx, conn, "1", vmGaranteeShutdown, 10*time.Minute)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("got error %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("the wait ended after %s", elapsed)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(actions) != 1 || actions[0] != "shutdown" {
		t.Errorf("got actions %v, want only shutdown", actions)
	}
}
