# ovirt\_router\_interface

Connects a [subnet](subnet.md) to a [router](router.md), which takes the address `gateway_ip` of the subnet. A subnet can have
one router. A change of any argument creates a new interface.

Needs `legacy_network = false` in the [provider configuration](../index.md#legacy_network).

## Example Usage

```hcl
resource "ovirt_router_interface" "app" {
  router_id = ovirt_router.r.id
  subnet_id = ovirt_subnet.app.id
}
```

## Argument Reference

* `router_id` - (Required) The ID of the router.
* `subnet_id` - (Required) The ID of the subnet, it needs a `gateway_ip`.
* `network_provider_id` - (Optional) The ID of the external network provider in the engine, needed only if there are several.

## Attributes Reference

* `ip_address` - The address of the router in the subnet

## Import

```
$ terraform import ovirt_router_interface.app <router id>:<subnet id>
```
