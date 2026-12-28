# Data Source: ovirt\_security\_groups

The security groups of the network provider.

Needs `legacy_network = false` in the [provider configuration](../index.md#legacy_network).

## Example Usage

```hcl
data "ovirt_security_groups" "default" {
  name_regex = "^(?i)default$"
}

resource "ovirt_security_group_rule" "ssh" {
  security_group_id = data.ovirt_security_groups.default.security_groups.0.id
  direction         = "ingress"
  protocol          = "tcp"
  port_min          = 22
  port_max          = 22
}
```

## Argument Reference

* `name_regex` - (Optional) A regular expression for the name.
* `network_provider_id` - (Optional) The ID of the external network provider in the engine, needed only if there are several.

It is an error if nothing matches.

## Attributes Reference

`security_groups` is a list of the found objects with these attributes:

* `id` - The ID of the security group
* `name` - The name
* `description` - The description
