# Data Source: ovirt\_floating\_ips

The floating IPs of external networks.

Needs `legacy_network = false` in the [provider configuration](../index.md#legacy_network).

## Example Usage

```hcl
data "ovirt_networks" "external" {
  name_regex = "^external$"
}

data "ovirt_floating_ips" "all" {
  network_id = data.ovirt_networks.external.networks.0.id
}

output "free" {
  value = [for f in data.ovirt_floating_ips.all.floating_ips : f.ip_address if !f.attached]
}
```

## Argument Reference

* `network_id` - (Optional) The ID of the external network in the engine.
* `ip_address` - (Optional) The floating IP itself.
* `network_provider_id` - (Optional) The ID of the external network provider in the engine, needed only if there are several.

It is an error if nothing matches.

## Attributes Reference

`floating_ips` is a list of the found objects with these attributes:

* `id` - The ID of the floating IP
* `network_id` - The ID of the external network in the engine. If the network is in several data centers, it is the one of the argument, or the first one in alphabetical order
* `ip_address` - The address in the external network
* `description` - The description
* `attached` - Whether a vNIC or a load balancer has it
* `target_ip_address` - The address of the vNIC or the load balancer it leads to
