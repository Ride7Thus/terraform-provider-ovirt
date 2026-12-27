# ovirt\_vnic

Manages a vNIC resource within oVirt.

## Example Usage

```hcl
resource "ovirt_vnic" "vnic" {
  name            = "myvnic"
  vm_id           = "fd0dc842-57d4-4ae4-82ea-3a16516fbef7"
  vnic_profile_id = "3e7644a7-1f54-49b9-87e0-d46819fba4c5"
}
```

## Argument Reference

The following arguments are supported:

* `name` - (Required) A unique name of the vNIC. Changing this creates a new vNIC.
* `vm_id` - (Required) The ID of vm the vNIC attached to. Changing this creates a new vNIC.
* `vnic_profile_id` - (Required) The ID of the vNIC profile applied to the vNIC. Changing this create a new vNIC.
* `security_group_ids` - (Optional) The [security groups](security_group.md) of this vNIC. A change applies at once, also to a running VM. The vNIC profile must not have groups: the engine would replace the ones of the vNIC at the next start of the VM. Needs an OVN network and `legacy_network = false`.
* `ip_address` - (Optional) The address the VM gets by DHCP, any free one of the subnet if not set. Can be changed without a new VM, but a running one takes the new address only when it renews its lease (`dhcp-lease-time` of `ovirt-provider-ovn`, a day by default) or restarts. Floating IPs move along, load balancer members with the old address are replaced if they refer to this argument. The network needs a subnet before the VM is created. Needs an OVN network and `legacy_network = false`.
* `secondary_ip_addresses` - (Optional) More addresses from the subnet for this vNIC. OVN reserves them, security groups and floating IPs know them, but DHCP gives the VM only `ip_address`: configure them in the VM, for example with cloud-init. Needs `ovirt-provider-ovn` 1.5.0, an OVN network and `legacy_network = false`.

## Attributes Reference

In addition to all arguments above, the following attributes are exported:

* `id` - The ID of oVirt vNIC

## Import

vNIC can be imported using the `id`, e.g.

```
$ terraform import ovirt_vnic.vnic 43631f2d-2558-4a42-adaa-2e9807144dc8
```