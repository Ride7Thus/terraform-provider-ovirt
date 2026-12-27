# ovirt\_router

Manages a router, which connects the subnets of OVN networks with each other and with an external network. The subnets are
connected with [ovirt_router_interface](router_interface.md).

Needs `legacy_network = false` in the [provider configuration](../index.md#legacy_network).

## Example Usage

```hcl
resource "ovirt_network" "external" {
  name          = "external"
  datacenter_id = ovirt_datacenter.dc.id
  ovn {
    physical_network = "physnet1"
  }
}

resource "ovirt_subnet" "external" {
  network_id = ovirt_network.external.id
  name       = "external"
  cidr       = "192.0.2.0/24"
  gateway_ip = "192.0.2.1"
}

resource "ovirt_router" "r" {
  name                = "main"
  external_network_id = ovirt_subnet.external.network_id
}

resource "ovirt_router_interface" "app" {
  router_id = ovirt_router.r.id
  subnet_id = ovirt_subnet.app.id
}
```

## Argument Reference

* `name` - (Required) The name of the router.
* `description` - (Optional) A description of the router.
* `external_network_id` - (Optional) The ID of the `ovirt_network` the default route leads to. Its subnet needs a `gateway_ip`. Take it from the `ovirt_subnet`, as above, so that the subnet exists before the router.
* `external_ip_address` - (Optional) The address of the router in the external network, any free one if not set.
* `snat` - (Optional) Let the VMs reach the external network with the address of the router. Default is `true`. Without `external_network_id` it has no effect.
* `route` - (Optional) A static route, can be repeated:
  * `cidr` - (Required) The destination.
  * `next_hop` - (Required) The address of the next router.
* `network_provider_id` - (Optional) The ID of the external network provider in the engine, needed only if there are several. Changing this creates a new router.

The network and the address of the external gateway cannot be changed while floating IPs are given to vNICs behind the router.

## Attributes Reference

* `id` - The ID of the router

## Import

```
$ terraform import ovirt_router.r <id>
```
