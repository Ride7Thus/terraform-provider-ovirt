package ovirt

import (
	"reflect"
	"testing"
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
