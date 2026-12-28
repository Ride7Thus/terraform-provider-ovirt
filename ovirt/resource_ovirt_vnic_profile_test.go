// Copyright (C) 2018 Joey Ma <majunjiev@gmail.com>
// All rights reserved.
//
// This software may be modified and distributed under the terms
// of the BSD-2 license.  See the LICENSE file for details.

package ovirt

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

func TestAccOvirtVnicProfile_basic(t *testing.T) {
	o := testAccFindObjects(t)
	// the engine creates a profile with the name of the network itself
	network := testAccName("net")
	name := testAccName("profile")
	var profile ovirtsdk4.VnicProfile
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      testAccCheckVnicProfileDestroy,
		IDRefreshName:     "ovirt_vnic_profile.profile",
		Steps: []resource.TestStep{
			{
				Config: testAccVnicProfile(o, network, name, false),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVnicProfileExists("ovirt_vnic_profile.profile", &profile),
					resource.TestCheckResourceAttr("ovirt_vnic_profile.profile", "name", name),
					resource.TestCheckResourceAttr("ovirt_vnic_profile.profile", "migratable", "false"),
					resource.TestCheckResourceAttr("ovirt_vnic_profile.profile", "port_mirroring", "false"),
				),
			},
			{
				Config: testAccVnicProfile(o, network, name+"-update", true),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVnicProfileExists("ovirt_vnic_profile.profile", &profile),
					resource.TestCheckResourceAttr("ovirt_vnic_profile.profile", "name", name+"-update"),
					resource.TestCheckResourceAttr("ovirt_vnic_profile.profile", "migratable", "true"),
					resource.TestCheckResourceAttr("ovirt_vnic_profile.profile", "port_mirroring", "true"),
				),
			},
		},
	})
}

func testAccCheckVnicProfileDestroy(s *terraform.State) error {
	conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "ovirt_vnic_profile" {
			continue
		}
		getResp, err := conn.SystemService().VnicProfilesService().
			ProfileService(rs.Primary.ID).
			Get().
			Send()
		if err != nil {
			if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
				continue
			}
			return err
		}
		if _, ok := getResp.Profile(); ok {
			return fmt.Errorf("VnicProfile %s still exist", rs.Primary.ID)
		}
	}
	return nil
}

func testAccCheckOvirtVnicProfileExists(n string, v *ovirtsdk4.VnicProfile) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("Not found: %s", n)
		}
		if rs.Primary.ID == "" {
			return fmt.Errorf("No VnicProfile ID is set")
		}
		conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
		getResp, err := conn.SystemService().VnicProfilesService().
			ProfileService(rs.Primary.ID).
			Get().
			Send()
		if err != nil {
			return err
		}
		profile, ok := getResp.Profile()
		if ok {
			*v = *profile
			return nil
		}
		return fmt.Errorf("VnicProfile %s not exist", rs.Primary.ID)
	}
}

func testAccVnicProfile(o *testAccObjects, networkName, name string, enabled bool) string {
	return o.network("network", networkName) + fmt.Sprintf(`
resource "ovirt_vnic_profile" "profile" {
  name           = "%s"
  network_id     = ovirt_network.network.id
  migratable     = %[2]t
  port_mirroring = %[2]t
}
`, name, enabled)
}

func TestAccOvirtVnicProfile_arguments(t *testing.T) {
	o := testAccFindObjects(t)
	network := testAccName("net")
	name := testAccName("profile")
	// there is no resource for a QoS
	qosService := testAccConnection(t).SystemService().DataCentersService().DataCenterService(o.datacenterID).QossService()
	resp, err := qosService.Add().Qos(ovirtsdk4.NewQosBuilder().Name(testAccName("qos")).Type(ovirtsdk4.QOSTYPE_NETWORK).
		InboundAverage(10).InboundPeak(20).InboundBurst(100).MustBuild()).Send()
	if err != nil {
		t.Fatal(err)
	}
	qosID := resp.MustQos().MustId()
	t.Cleanup(func() {
		if _, err := qosService.QosService(qosID).Remove().Send(); err != nil {
			t.Errorf("QoS %s stays in the engine: %s", qosID, err)
		}
	})
	const group = "5d1d2f8e-0c1f-4f0e-9d0e-3a8d6f1b2c3d"
	config := func(arguments string) string {
		return o.network("network", network) + fmt.Sprintf(`
resource "ovirt_vnic_profile" "profile" {
  name       = "%s"
  network_id = ovirt_network.network.id
  %s
}
`, name, arguments)
	}
	check := func(want map[string]string) resource.TestCheckFunc {
		var checks []resource.TestCheckFunc
		for key, value := range want {
			checks = append(checks, resource.TestCheckResourceAttr("ovirt_vnic_profile.profile", key, value))
		}
		return resource.ComposeTestCheckFunc(checks...)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      testAccCheckVnicProfileDestroy,
		Steps: []resource.TestStep{
			{
				// the filter is the default one of the engine
				Config: config(""),
				Check:  check(map[string]string{"network_filter": "vdsm-no-mac-spoofing", "pass_through": "false", "qos_id": ""}),
			},
			{
				Config: config(fmt.Sprintf(`network_filter = "clean-traffic"
  qos_id = "%s"
  custom_properties {
    name  = "SecurityGroups"
    value = "%s"
  }`, qosID, group)),
				Check: resource.ComposeTestCheckFunc(
					check(map[string]string{"network_filter": "clean-traffic", "qos_id": qosID, "custom_properties.#": "1"}),
					resource.TestCheckTypeSetElemNestedAttrs("ovirt_vnic_profile.profile", "custom_properties.*",
						map[string]string{"name": "SecurityGroups", "value": group})),
			},
			{
				// what is not configured any more stays, except the properties
				Config: config(""),
				Check:  check(map[string]string{"network_filter": "clean-traffic", "qos_id": qosID, "custom_properties.#": "0"}),
			},
			{
				Config: config(`qos_id = "none"
  pass_through = true
  migratable   = true`),
				Check: check(map[string]string{"network_filter": "none", "qos_id": "none", "pass_through": "true", "migratable": "true"}),
			},
			{ResourceName: "ovirt_vnic_profile.profile", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"qos_id"}},
			{
				// a new one, without the default filter from the start
				Taint:  []string{"ovirt_vnic_profile.profile"},
				Config: config(`pass_through = true`),
				Check:  check(map[string]string{"network_filter": "none", "pass_through": "true", "migratable": "false"}),
			},
			{
				Config:      config(`network_filter = "no-such-filter"`),
				ExpectError: regexp.MustCompile(`no\s+network\s+filter`),
			},
		},
	})
}
