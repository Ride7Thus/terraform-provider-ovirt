# ovirt\_subnet

Manages the subnet of an OVN network: its addresses, given to the VMs by DHCP. An OVN network has at most one subnet.

Needs `legacy_network = false` in the [provider configuration](../index.md#legacy_network).

## Example Usage

```hcl
resource "ovirt_subnet" "app" {
  network_id  = ovirt_network.app.id
  name        = "app"
  cidr        = "10.0.0.0/24"
  gateway_ip  = "10.0.0.1"
  dns_servers = ["10.0.0.2"]
}
```

## Argument Reference

* `network_id` - (Required) The ID of an `ovirt_network` with the block `ovn`. Changing this creates a new subnet.
* `name` - (Required) The name of the subnet.
* `cidr` - (Required) The address range. Changing this creates a new subnet.
* `description` - (Optional) A description of the subnet.
* `gateway_ip` - (Optional) The default gateway of the VMs. They get none if it is not set. Removing it creates a new subnet.
* `dns_servers` - (Optional) The DNS servers of the VMs. Removing all of them creates a new subnet.

## Attributes Reference

* `id` - The ID of the subnet
* `network_provider_id` - The ID of the network provider in the engine

## Import

```
$ terraform import ovirt_subnet.app <network id>:<subnet id>
```
