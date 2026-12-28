// Copyright (C) 2018 Joey Ma <majunjiev@gmail.com>
// All rights reserved.
//
// This software may be modified and distributed under the terms
// of the BSD-2 license.  See the LICENSE file for details.
package ovirt

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

func TestAccOvirtVM_basic(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("basic")
	var vm ovirtsdk4.Vm
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      testAccCheckVMDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccVMBasic(o, name, "8.8.8.8 8.8.4.4"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVMExists("ovirt_vm.vm", &vm),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "name", name),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "status", "up"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "memory", "512"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.dns_servers", "8.8.8.8 8.8.4.4"),
				),
			},
			{
				Config: testAccVMBasic(o, name, "114.114.114.114"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVMExists("ovirt_vm.vm", &vm),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "name", name),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "status", "up"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "memory", "512"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.dns_servers", "114.114.114.114"),
				),
			},
		},
	})
}

// testAccNICSets are nested sets the SDK writes as empty ones if there was no state
// before, instead of leaving them out. A plan has no difference.
var testAccNICSets = []string{"nics.0.security_group_ids", "nics.0.secondary_ip_addresses"}

func TestAccOvirtVM_bootDevice(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("boot")
	var vm ovirtsdk4.Vm
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		IDRefreshName:     "ovirt_vm.vm",
		IDRefreshIgnore:   testAccNICSets,
		CheckDestroy:      testAccCheckVMDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccVMDisk(o, name, `boot_devices = ["network"]`),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVMExists("ovirt_vm.vm", &vm),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "name", name),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "status", "down"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "boot_devices.#", "1"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "boot_devices.0", "network"),
				),
			},
		},
	})
}

func TestAccOvirtVM_noBootDevice(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("noboot")
	var vm ovirtsdk4.Vm
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		IDRefreshName:     "ovirt_vm.vm",
		IDRefreshIgnore:   testAccNICSets,
		CheckDestroy:      testAccCheckVMDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccVMDisk(o, name, ""),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVMExists("ovirt_vm.vm", &vm),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "name", name),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "status", "down"),
				),
			},
		},
	})
}

func TestAccOvirtVM_blockDevice(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("block")
	var vm ovirtsdk4.Vm
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		IDRefreshName:     "ovirt_vm.vm",
		CheckDestroy:      testAccCheckVMDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccVMBlockDevice(o, name),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVMExists("ovirt_vm.vm", &vm),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "name", name),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "status", "down"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "block_device.#", "1"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "block_device.0.interface", "virtio"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.#", "1"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.nic_configuration.#", "2"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.host_name", "vm-basic-1"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.timezone", "Asia/Shanghai"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.user_name", "root"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.custom_script", "echo hello"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.dns_search", "university.edu"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.dns_servers", "8.8.8.8 8.8.4.4"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.nic_configuration.0.label", "eth0"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.nic_configuration.0.address", "10.1.60.60"),
				),
			},
			{
				Config: testAccVMBlockDeviceUpdate(o, name),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVMExists("ovirt_vm.vm", &vm),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "name", name),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "status", "down"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "block_device.#", "1"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "block_device.0.interface", "virtio_scsi"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.#", "1"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.nic_configuration.#", "1"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.host_name", "vm-basic-updated"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.timezone", "Asia/Shanghai"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.user_name", "root"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.custom_script", "echo hello2"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.dns_search", "university.edu"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.dns_servers", "8.8.8.8"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.authorized_ssh_key", ""),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.nic_configuration.0.label", "eth0"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "initialization.0.nic_configuration.0.address", "10.1.60.66"),
				),
			},
		},
	})
}

func TestAccOvirtVM_template(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("template")
	var vm ovirtsdk4.Vm
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		IDRefreshName:     "ovirt_vm.vm",
		IDRefreshIgnore:   testAccNICSets,
		CheckDestroy:      testAccCheckVMDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccVMFromTemplate(o, name, "high_availability = true"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVMExists("ovirt_vm.vm", &vm),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "name", name),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "status", "up"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "template_id", o.templateID),
				),
			},
			{
				Config: testAccVMDisk(o, name, ""),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVMExists("ovirt_vm.vm", &vm),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "name", name),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "status", "down"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "template_id", BlankTemplateID),
				),
			},
		},
	})
}

func TestAccOvirtVM_templateClone(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("clone")
	var vm ovirtsdk4.Vm
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		IDRefreshName:     "ovirt_vm.vm",
		CheckDestroy:      testAccCheckVMDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccVMFromTemplate(o, name, "high_availability = true\n  clone = true\n  auto_start = false"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVMExists("ovirt_vm.vm", &vm),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "name", name),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "status", "down"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "template_id", o.templateID),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "clone", "true"),
				),
			},
		},
	})
}

func TestAccOvirtVM_vnic(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("vnic")
	var vm ovirtsdk4.Vm
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		IDRefreshName:     "ovirt_vm.vm",
		CheckDestroy:      testAccCheckVMDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccVMVnic(o, name, 1),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVMExists("ovirt_vm.vm", &vm),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "name", name),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "status", "down"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "template_id", o.templateID),
					resource.TestCheckResourceAttrSet("ovirt_vnic.vm_nic1", "id"),
					resource.TestCheckResourceAttr("ovirt_vnic.vm_nic1", "name", "tfacc1"),
				),
			},
			{
				Config: testAccVMVnic(o, name, 2),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVMExists("ovirt_vm.vm", &vm),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "name", name),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "status", "down"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "template_id", o.templateID),
					resource.TestCheckResourceAttrSet("ovirt_vnic.vm_nic2", "id"),
					resource.TestCheckResourceAttr("ovirt_vnic.vm_nic2", "name", "tfacc2"),
				),
			},
		},
	})
}

func TestAccOvirtVM_memory(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("memory")
	var vm ovirtsdk4.Vm
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		IDRefreshName:     "ovirt_vm.vm",
		CheckDestroy:      testAccCheckVMDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccVMFromTemplate(o, name, "high_availability = true"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVMExists("ovirt_vm.vm", &vm),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "name", name),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "status", "up"),
					// If not provided, memory is automatically set by ovirt-engine
					resource.TestCheckResourceAttrSet("ovirt_vm.vm", "memory"),
				),
			},
			{
				Config: testAccVMFromTemplate(o, name, "high_availability = true\n  memory = 640"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVMExists("ovirt_vm.vm", &vm),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "name", name),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "status", "up"),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "memory", "640"),
				),
			},
		},
	})
}

func TestAccOvirtVM_OperatingSystem(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("os")
	var vm ovirtsdk4.Vm
	os := "rhcos_x64"

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		IDRefreshName:     "ovirt_vm.vm",
		CheckDestroy:      testAccCheckVMDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccVMOperatingSystem(o, name, os),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVMExists("ovirt_vm.vm", &vm),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "os.0.type", os),
				),
			},
		},
	})
}

func TestAccOvirtVM_rootDevice(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("root")
	config := func(size int, description string) string {
		return testAccVMFromTemplate(o, name, fmt.Sprintf(`auto_start = false
  description = "%s"
  root_block_device {
    size = %d
  }`, description, size))
	}
	var vm ovirtsdk4.Vm
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      testAccCheckVMDestroy,
		Steps: []resource.TestStep{
			{
				Config: config(o.templateDiskGiB, "one"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVMExists("ovirt_vm.vm", &vm),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "root_block_device.0.size", fmt.Sprint(o.templateDiskGiB)),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "description", "one"),
				),
			},
			{
				Config: config(o.templateDiskGiB+1, ""),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtVMExists("ovirt_vm.vm", &vm),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "root_block_device.0.size", fmt.Sprint(o.templateDiskGiB+1)),
					resource.TestCheckResourceAttr("ovirt_vm.vm", "description", ""),
				),
			},
			{
				Config:      config(o.templateDiskGiB, ""),
				ExpectError: regexp.MustCompile("only size extension is supported"),
			},
		},
	})
}

func TestAccOvirtVM_nicNames(t *testing.T) {
	o := testAccFindObjects(t)
	name := testAccName("nics")
	macs := fmt.Sprintf("02:77:%02x:%02x:%02x", rand.IntN(256), rand.IntN(256), rand.IntN(256))
	config := func(first, second string) string {
		return o.vmDown("vm", name, fmt.Sprintf(`
  nics {
    name            = "%[1]s"
    vnic_profile_id = "%[3]s"
    mac             = "%[4]s:01"
  }
  nics {
    name            = "%[2]s"
    vnic_profile_id = "%[3]s"
    mac             = "%[4]s:02"
  }`, first, second, o.vnicProfileID, macs))
	}
	// the MAC addresses show that the NICs are renamed, not created again
	check := func(first, second string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			resource.TestCheckTypeSetElemNestedAttrs("data.ovirt_nics.all", "nics.*", map[string]string{"name": first, "mac_address": macs + ":01"}),
			resource.TestCheckTypeSetElemNestedAttrs("data.ovirt_nics.all", "nics.*", map[string]string{"name": second, "mac_address": macs + ":02"}),
		)
	}
	all := `
data "ovirt_nics" "all" {
  vm_id      = ovirt_vm.vm.id
  depends_on = [ovirt_vm.vm]
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      testAccCheckVMDestroy,
		Steps: []resource.TestStep{
			{Config: config("eth0", "eth1") + all, Check: check("eth0", "eth1")},
			{Config: config("eth1", "eth0") + all, Check: check("eth1", "eth0")},
			{Config: config("eth0", "eth2") + all, Check: check("eth0", "eth2")},
		},
	})
}

func testAccCheckVMDestroy(s *terraform.State) error {
	conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "ovirt_vm" {
			continue
		}
		getResp, err := conn.SystemService().VmsService().
			VmService(rs.Primary.ID).
			Get().
			Send()
		if err != nil {
			if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
				continue
			}
			return err
		}
		if _, ok := getResp.Vm(); ok {
			return fmt.Errorf("VM %s still exist", rs.Primary.ID)
		}
	}
	return nil
}

func testAccCheckOvirtVMExists(n string, v *ovirtsdk4.Vm) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("Not found: %s", n)
		}
		if rs.Primary.ID == "" {
			return fmt.Errorf("No VM ID is set")
		}
		conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
		getResp, err := conn.SystemService().VmsService().
			VmService(rs.Primary.ID).
			Get().
			Send()
		if err != nil {
			return err
		}
		vm, ok := getResp.Vm()
		if ok {
			*v = *vm
			return nil
		}
		return fmt.Errorf("VM %s not exist", rs.Primary.ID)
	}
}

// testAccVMFromTemplate is started unless arguments say otherwise.
func testAccVMFromTemplate(o *testAccObjects, name, arguments string) string {
	return fmt.Sprintf(`
resource "ovirt_vm" "vm" {
  name        = "%s"
  cluster_id  = "%s"
  template_id = "%s"
  %s
}
`, name, o.clusterID, o.templateID, arguments)
}

func testAccVMBasic(o *testAccObjects, name, dnsServers string) string {
	return testAccVMFromTemplate(o, name, fmt.Sprintf(`memory = 512
  initialization {
    host_name     = "vm-basic-1"
    timezone      = "Asia/Shanghai"
    user_name     = "root"
    custom_script = "echo hello"
    dns_search    = "university.edu"
    dns_servers   = "%s"
  }`, dnsServers))
}

func testAccVMDisk(o *testAccObjects, name, arguments string) string {
	return o.disk("vm_disk", name, 1) + o.vmDown("vm", name, fmt.Sprintf(`
  block_device {
    disk_id   = ovirt_disk.vm_disk.id
    interface = "virtio"
  }

  nics {
    name            = "data"
    vnic_profile_id = "%s"
  }
`, o.vnicProfileID), arguments)
}

func testAccVMBlockDevice(o *testAccObjects, name string) string {
	return o.disk("vm_disk", name, 1) + o.vmDown("vm", name, `
  initialization {
    host_name     = "vm-basic-1"
    timezone      = "Asia/Shanghai"
    user_name     = "root"
    custom_script = "echo hello"
    dns_search    = "university.edu"
    dns_servers   = "8.8.8.8 8.8.4.4"

    nic_configuration {
      label      = "eth0"
      boot_proto = "static"
      address    = "10.1.60.60"
      gateway    = "10.1.60.1"
      netmask    = "255.255.255.0"
    }
    nic_configuration {
      label      = "eth1"
      boot_proto = "static"
      address    = "10.1.60.61"
      gateway    = "10.1.60.1"
      netmask    = "255.255.255.0"
    }
  }

  block_device {
    disk_id   = ovirt_disk.vm_disk.id
    interface = "virtio"
  }`)
}

func testAccVMBlockDeviceUpdate(o *testAccObjects, name string) string {
	return o.disk("vm_disk", name, 1) + o.vmDown("vm", name, `
  initialization {
    host_name     = "vm-basic-updated"
    timezone      = "Asia/Shanghai"
    user_name     = "root"
    custom_script = "echo hello2"
    dns_search    = "university.edu"
    dns_servers   = "8.8.8.8"
    nic_configuration {
      label      = "eth0"
      boot_proto = "static"
      address    = "10.1.60.66"
      gateway    = "10.1.60.1"
      netmask    = "255.255.255.0"
    }
  }

  block_device {
    disk_id   = ovirt_disk.vm_disk.id
    interface = "virtio_scsi"
  }`)
}

func testAccVMVnic(o *testAccObjects, name string, number int) string {
	return testAccVMFromTemplate(o, name, "auto_start = false") + fmt.Sprintf(`
resource "ovirt_vnic" "vm_nic%[1]d" {
  vm_id           = ovirt_vm.vm.id
  name            = "tfacc%[1]d"
  vnic_profile_id = "%[2]s"
}
`, number, o.vnicProfileID)
}

func testAccVMOperatingSystem(o *testAccObjects, name, os string) string {
	return testAccVMFromTemplate(o, name, fmt.Sprintf(`auto_start = false
  memory = 1024
  os {
    type = "%s"
  }
  initialization {
    custom_script = ""
    host_name     = "master-1"
  }`, os))
}
