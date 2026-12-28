# ovirt\_security\_group

Manages a security group: rules for the traffic of vNICs in OVN networks. The rules are
[ovirt_security_group_rule](security_group_rule.md) resources.

Needs `legacy_network = false` in the [provider configuration](../index.md#legacy_network).

## Example Usage

```hcl
resource "ovirt_security_group" "web" {
  name = "web"
}

resource "ovirt_security_group_rule" "https" {
  security_group_id = ovirt_security_group.web.id
  direction         = "ingress"
  protocol          = "tcp"
  port_min          = 443
  port_max          = 443
}
```

A group is given to a single vNIC with `security_group_ids` in [ovirt_vm](vm.md) (`nics`) and [ovirt_vnic](vnic.md), or to
all vNICs of a profile with `security_group_ids` in [ovirt_vnic_profile](vnic_profile.md).

## Argument Reference

* `name` - (Required) The name of the group. `default` is the name of the group all other vNICs have.
* `description` - (Optional) A description of the group.
* `delete_default_rules` - (Optional) Delete the rules a new group has, they allow all egress traffic. Default is `false`. Changing this creates a new group.
* `network_provider_id` - (Optional) The ID of the external network provider in the engine, needed only if there are several. Changing this creates a new group.

## Attributes Reference

* `id` - The ID of the security group

## Import

```
$ terraform import ovirt_security_group.web <id>
```
