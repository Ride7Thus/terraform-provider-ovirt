# Data Source: ovirt\_network\_providers

The external network providers of the engine, for example `ovirt-provider-ovn`. Reads only the engine, `legacy_network` does not matter.

## Example Usage

```hcl
data "ovirt_network_providers" "ovn" {
  name_regex = "^ovirt-provider-ovn$"
}

resource "ovirt_cluster" "c" {
  name                = "ovn"
  datacenter_id       = ovirt_datacenter.dc.id
  cpu_arch            = "x86_64"
  cpu_type            = "Secure Intel Nehalem Family"
  network_provider_id = data.ovirt_network_providers.ovn.network_providers.0.id
}
```

## Argument Reference

* `name_regex` - (Optional) A regular expression for the name.

It is an error if nothing matches.

## Attributes Reference

`network_providers` is a list of the found objects with these attributes:

* `id` - The ID of the network provider, for `network_provider_id` of other resources
* `name` - The name
* `description` - The description
* `url` - The address of its API
* `read_only` - Whether the engine leaves changes of networks to others. `ovirt_network` with `ovn` works in both cases
* `auto_sync` - Whether the engine imports the networks of this provider by itself
