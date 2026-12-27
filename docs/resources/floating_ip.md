# ovirt\_floating\_ip

Manages an address of an external network. It can be given to a vNIC of a VM or to a
[load balancer](load_balancer.md) in a network behind a [router](router.md).

Needs `legacy_network = false` in the [provider configuration](../index.md#legacy_network). For an address that is in use, the
network provider needs a gateway chassis: `ovn-gateway-chassis` in the configuration of `ovirt-provider-ovn`.

## Example Usage

```hcl
resource "ovirt_floating_ip" "web" {
  network_id = ovirt_router.r.external_network_id
  vm_id      = ovirt_vm.web.id
  nic_name   = "eth0"

  depends_on = [ovirt_router_interface.app]
}
```

`depends_on` is necessary: the network of the vNIC or load balancer has to be connected to the router first, and it cannot be
disconnected while the address is in use.

A vNIC with several addresses can have a floating IP for each of them, that needs `ovirt-provider-ovn` 1.5.0:

```hcl
resource "ovirt_floating_ip" "second" {
  network_id     = ovirt_router.r.external_network_id
  vm_id          = ovirt_vm.web.id
  nic_name       = "eth0"
  nic_ip_address = "10.0.0.11"

  depends_on = [ovirt_router_interface.app]
}
```

A floating IP follows a changed `ip_address`. It is detached from a secondary address that is removed.

## Argument Reference

* `network_id` - (Required) The ID of the external `ovirt_network`, the same as `external_network_id` of the router. Changing this creates a new address, except between the copies of one OVN network in several data centers.
* `ip_address` - (Optional) The address, any free one of the network if not set. Changing this creates a new address.
* `description` - (Optional) A description of the address.
* `vm_id` - (Optional) The ID of the VM that gets the address. Without it, the address is only reserved.
* `nic_name` - (Optional) The name of the vNIC of the VM. Required with `vm_id`.
* `nic_ip_address` - (Optional) The address of the vNIC, `ip_address` or one of `secondary_ip_addresses`. The first one if not set. Each address can have a floating IP.
* `load_balancer_id` - (Optional) The ID of the load balancer that gets the address. Conflicts with `vm_id`.

## Attributes Reference

* `id` - The ID of the floating IP
* `network_provider_id` - The ID of the network provider in the engine

## Import

```
$ terraform import ovirt_floating_ip.web <id>
```

The VM or load balancer is not known after an import. The next apply sets it, that does not interrupt connections.
