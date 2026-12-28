# Data Source: ovirt\_routers

The routers of OVN networks.

Needs `legacy_network = false` in the [provider configuration](../index.md#legacy_network).

## Example Usage

```hcl
data "ovirt_routers" "main" {
  name_regex = "^main$"
}

resource "ovirt_router_interface" "app" {
  router_id = data.ovirt_routers.main.routers.0.id
  subnet_id = ovirt_subnet.app.id
}
```

## Argument Reference

* `name_regex` - (Optional) A regular expression for the name.
* `network_provider_id` - (Optional) The ID of the external network provider in the engine, needed only if there are several.

It is an error if nothing matches.

## Attributes Reference

`routers` is a list of the found objects with these attributes:

* `id` - The ID of the router
* `name` - The name
* `description` - The description
* `external_network_id` - The ID of the external network in the engine, empty without one. If the network is in several data centers, it is the first ID in alphabetical order
* `external_ip_address` - The address of the router in the external network
* `snat` - Whether the VMs reach the external network with the address of the router
