# ovirt\_vm

Manages a VM resource within oVirt.

## Example Usage

### Boot VM From an Existing Template (Disk)

```hcl
resource "ovirt_vm" "vm" {
  name       = "my_vm"
  cluster_id = "3e7e71ed-24ea-4812-8ef9-a09a858d31e4"
  memory     = 4096
  # there has one or more disks in the specified template
  template_id = "5ba458ca-00a4-0358-00cb-000000000223"
}
```

### Boot VM From a New Disk

```hcl
resource "ovirt_vm" "vm" {
  name       = "my_vm"
  cluster_id = "3e7e71ed-24ea-4812-8ef9-a09a858d31e4"
  memory     = 4096 # in megabytes

  block_device {
    disk_id   = "${ovirt_disk.boot_disk_1.id}"
    interface = "virtio"
  }

}

resource "ovirt_disk" "boot_disk_1" {
  name              = "boot_disk_1"
  alias             = "boot_disk_1"
  size              = 60 # in gigabytes
  format            = "cow"
  storage_domain_id = "5ba458ca-00a4-0358-00cb-000000000223"
  sparse            = true
}
```

### Boot VM From an Existing Disk

```hcl
resource "ovirt_vm" "vm" {
  name       = "my_vm"
  cluster_id = "3e7e71ed-24ea-4812-8ef9-a09a858d31e4"
  memory     = 4096 # in megabytes

  block_device {
    disk_id   = "${data.boot_disk.disks.0.id}"
    interface = "virtio"
  }

}

data "ovirt_disks" "boot_disk" {
  name_regex = "boot_disk_1"
}
```

### Attach a New Disks to VM

```hcl
resource "ovirt_vm" "vm" {
  name       = "my_vm"
  cluster_id = "3e7e71ed-24ea-4812-8ef9-a09a858d31e4"
  memory     = 4096 # in megabytes
  # there has one or more disks in the specified template
  template_id = "5ba458ca-00a4-0358-00cb-000000000223"
}

resource "ovirt_disk" "attached_disk_1" {
  name              = "attached_disk_1"
  alias             = "attached_disk_1"
  size              = 60 # in gigabytes
  format            = "cow"
  storage_domain_id = "5ba458ca-00a4-0358-00cb-000000000223"
  sparse            = true
}

resource "ovirt_disk_attachment" "attachment" {
  vm_id     = "${ovirt_vm.vm.id}"
  disk_id   = "${ovirt_disk.attached_disk_1.id}"
  bootable  = false
  interface = "virtio"
  active    = true
  read_only = false
}
```

### Attach multiple vNICs to VM

```hcl
resource "ovirt_vm" "vm" {
  name       = "my_vm"
  cluster_id = "3e7e71ed-24ea-4812-8ef9-a09a858d31e4"
  memory     = 4096 # in megabytes
  # there has one or more disks in the specified template
  template_id = "5ba458ca-00a4-0358-00cb-000000000223"
}

resource "ovirt_vnic" "nic1" {
  name            = "nic1"
  vm_id           = "${ovirt_vm.vm.id}"
  vnic_profile_id = "ce6f1f2e-7262-40f6-a005-531c9cec0f28"
}

resource "ovirt_vnic" "nic2" {
  name            = "nic2"
  vm_id           = "${ovirt_vm.vm.id}"
  vnic_profile_id = "ce6f1f2e-7262-40f6-a005-531c9cec0f28"
}
```

### VM with User Data

```hcl
resource "ovirt_vm" "my_vm_1" {
  name        = "my_vm_1"
  cluster_id  = "b0280bd4-4152-42ad-aa37-1e73ab30b0da"
  template_id = "5ba458ca-00a4-0358-00cb-000000000223"
  memory      = 4096 # in megabytes

  initialization {
    authorized_ssh_key = "${file(pathexpand("~/.ssh/id_rsa.pub"))}"
    host_name          = "vm-basic-updated"
    timezone           = "Asia/Shanghai"
    user_name          = "root"
    custom_script      = "echo hello2"
    dns_search         = "university.edu"
    dns_servers        = "8.8.8.8"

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
}
```

## Argument Reference

The following arguments are supported:

* `name` - (Required) A unique name for the VM. Changing this renames the VM.
* `description` - (Optional) The description of the VM.
* `comment` - (Optional) The comment of the VM.
* `cluster_id` - (Required) The ID of cluster the VM belongs to. Changing this moves the VM to another cluster, if the engine allows it for the state the VM is in.
* `auto_start` - (Optional) If the VM should be started automatically. Default is `true`. Changing this will cause the VM to stay in down state after creation.
* `template_id` - (Optional) The ID of template the VM based on. Default is `00000000-0000-0000-0000-000000000000`. Changing this creates a new VM.
* `memory` - (Optional) The amount of memory of the VM (in megabytes). Changing this restarts the VM.
* `maximum_memory` - (Optional) The limit for memory hot plug (in megabytes). A value less than `memory` is raised to it.
* `cores` - (Optional) The amount of cores. Default is `1`. Changing this restarts the VM.
* `sockets` - (Optional) The amount of sockets. Default is `1`. Changing this restarts the VM.
* `threads` - (Optional) The amount of threads. Default is `1`. Changing this restarts the VM.
* `hostcpu_passthrough` - (Optional) Pass the CPU of the host through to the VM. Default is `false`. Conflicts with `type` and `auto_pinning_policy`. Changing this restarts the VM.
* `nics` - (Optional) The vNICs to create with the VM, in addition to those of the template. The nics structure is documented below.
* `root_block_device` - (Optional) Parameters of the boot disk that comes from the template. The root_block_device structure is documented below.
* `block_device` - (Optional) Configurations of bootable disk block device. The block_device structure is documented below. Changing this creates a new VM. You can specify at most one block_device.
* `boot_devices` - (Optional) The boot devices for the vm (the enum supports cdrom, hd, or network).
* `initialization` - (Optional) Configurations of initialization. The initialization structure is documented below. Changint this updates the VM's initialization. You can specify at most one initialization.
* `auto_pinning_policy` - (Optional) The policy for automatically pinning the CPUs and NUMAs of the VM.
* `hugepages` - (Optional) The hugepages size the VM should use. Default is disabled (no hugepages usage). The valid values are `2048` or `1048576`.

A restart is a shutdown of the guest, the change and a start. A VM that is down is not started.

The `nics` block supports:

* `name` - (Required) The name of the vNIC. Changing this renames the vNIC.
* `vnic_profile_id` - (Required) The ID of the vNIC profile. Changing this creates a new VM.
* `mac` - (Optional) The MAC address. Changing this creates a new VM.
* `security_group_ids` - (Optional) The [security groups](security_group.md) of this vNIC. A change applies at once, without a restart. The vNIC profile must not have groups: the engine would replace the ones of the vNIC at the next start of the VM. Needs an OVN network and `legacy_network = false`.
* `ip_address` - (Optional) The address the VM gets by DHCP, any free one of the subnet if not set. Can be changed without a new VM, but a running one takes the new address only when it renews its lease (`dhcp-lease-time` of `ovirt-provider-ovn`, a day by default) or restarts. Floating IPs move along, load balancer members with the old address are replaced if they refer to this argument. The network needs a subnet before the VM is created. Needs an OVN network and `legacy_network = false`.
* `secondary_ip_addresses` - (Optional) More addresses from the subnet for this vNIC. OVN reserves them, security groups and floating IPs know them, but DHCP gives the VM only `ip_address`: configure them in the VM, for example with cloud-init. Needs `ovirt-provider-ovn` 1.5.0, an OVN network and `legacy_network = false`.

The `root_block_device` block supports:

* `size` - (Optional) The size of the disk (in gigabytes). It can only be extended, also in comparison to the disk of the template.
* `disk_profile_id` - (Optional) The ID of the disk profile.

The `block_device` block supports:

* `disk_id` - (Required) The ID of attached disk. Changing this creates a new disk attachment.
* `active` - (Optional) The flag to indicate whether the disk is active. Default is `true`. Changing this updates the attachment's active.
* `bootable` - (Optional) The flag to indicate whether the disk is bootable. Default is `false`. Changing this updates the attachment's bootable.
* `interface` - (Required) The interface of the attachment. Valid values are `ide`, `sata`, `spapr_vscsi`, `virtio` and `virtio_scsi`. Changing this creates a new attachment.
* `pass_discard` - (Optional) The flag to indicate whether the VM passes discard commands to the storage. Changing this creates a new attachment.
* `read_only` - (Optional) The flag to indicate whether the disk is connected to the VM as read only. Default is `false`. Changing this creates a new attachment.
* `use_scsi_reservation` - (Optional) The flag to indicate whether SCSI reservation is enabled for this disk. Default is `false`. Changing this creates a new attachment.

The `initialization` block supports:

* `host_name` - (Optional) Set the hostname for the VM.
* `timezone` - (Optional) Set the timezone for the VM.
* `user_name` - (Optional) Set the user name for the VM.
* `custom_script` - (Optional) Set the custom script for the VM.
* `dns_servers` - (Optional) Set the dns server for the VM.
* `dns_search` - (Optional) Set the dns server for the VM.
* `nic_configuration` - (Optional) Configurations to initilize the vNICs in VM. The nic_configuration structure is documented below. 
* `authorized_ssh_key` - (Optional) Set the ssh key for the VM. Default is `""`.

The `nic_configuration` block supports:

* `label` - (Required) Speficy the vNIC to apply this configuration.
* `boot_proto` - (Required) Set the boot protocol for the vNIC configuration. Valid values are `autoconf`, `dhcp`, `none` and `static`.
* `address` - (Optional) Set the IP address for the vNIC.
* `netmask` - (Optional) Set the netmask for the vNIC.
* `gateway` - (Optional) Set the gateway for the vNIC.
* `on_boot` - (Optional) The flag to indicate whether the vNIC will be activated at VM booting. Default is `true`.

## Attributes Reference

In addition to all arguments above, the following attributes are exported:

* `id` - The ID of oVirt VM
* `status` - The detected status of oVirt VM
* `nic` - The first vNIC of the VM: `device_id`, `name`, `vnic_profile_id` and `mac`
* `root_block_device.0.disk_id` - The ID of the boot disk

## Import

VMs can be imported using the `id`, e.g.

```
$ terraform import ovirt_vm.vm 90593465-e777-4d8d-8e98-51a6d799f6e6
```
