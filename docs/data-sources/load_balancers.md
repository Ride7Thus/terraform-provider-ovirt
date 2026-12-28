# Data Source: ovirt\_load\_balancers

The load balancers of OVN networks, without their listeners and members.

Needs `legacy_network = false` in the [provider configuration](../index.md#legacy_network).

## Example Usage

```hcl
data "ovirt_load_balancers" "web" {
  name_regex = "^web$"
}

resource "ovirt_floating_ip" "web" {
  network_id       = ovirt_router.r.external_network_id
  load_balancer_id = data.ovirt_load_balancers.web.load_balancers.0.id
}
```

## Argument Reference

* `name_regex` - (Optional) A regular expression for the name.
* `network_provider_id` - (Optional) The ID of the external network provider in the engine, needed only if there are several.

It is an error if nothing matches.

## Attributes Reference

`load_balancers` is a list of the found objects with these attributes:

* `id` - The ID of the load balancer
* `name` - The name
* `description` - The description
* `subnet_id` - The ID of the subnet its address is in
* `ip_address` - The address clients connect to
