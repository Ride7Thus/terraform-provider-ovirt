# Data Source: ovirt\_subnets

The subnets of OVN networks.

Needs `legacy_network = false` in the [provider configuration](../index.md#legacy_network).

## Example Usage

```hcl
data "ovirt_networks" "app" {
  name_regex = "^app$"
}

data "ovirt_subnets" "app" {
  network_id = data.ovirt_networks.app.networks.0.id
}

resource "ovirt_router_interface" "app" {
  router_id = ovirt_router.r.id
  subnet_id = data.ovirt_subnets.app.subnets.0.id
}
```

## Argument Reference

* `name_regex` - (Optional) A regular expression for the name.
* `network_id` - (Optional) The ID of the network in the engine.
* `network_provider_id` - (Optional) The ID of the external network provider in the engine, needed only if there are several.

It is an error if nothing matches.

## Attributes Reference

`subnets` is a list of the found objects with these attributes:

* `id` - The ID of the subnet
* `name` - The name
* `description` - The description
* `network_id` - The ID of the network in the engine, see below
* `cidr` - The addresses of the subnet
* `gateway_ip` - The default gateway of the VMs, empty if there is none
* `dns_servers` - The DNS servers of the VMs

The engine can have one OVN network in several data centers, each with an ID of its own. `network_id` is the one of the argument, or the
first one in alphabetical order if the argument is not set. It is empty if the engine does not know the network.
