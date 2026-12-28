# ovirt\_security\_group\_rule

Allows traffic in a [security group](security_group.md). What no rule allows is dropped. A change of any argument creates a new
rule.

Needs `legacy_network = false` in the [provider configuration](../index.md#legacy_network).

## Example Usage

```hcl
resource "ovirt_security_group_rule" "ssh" {
  security_group_id = ovirt_security_group.web.id
  direction         = "ingress"
  protocol          = "tcp"
  port_min          = 22
  port_max          = 22
  remote_cidr       = "10.0.0.0/8"
}
```

## Argument Reference

* `security_group_id` - (Required) The ID of the security group.
* `direction` - (Required) `ingress` for traffic to the VM, `egress` for traffic from it.
* `ip_version` - (Optional) `4` or `6`. Default is `4`.
* `protocol` - (Optional) Such as `tcp`, `udp` or `icmp`. Every protocol if not set.
* `port_min`, `port_max` - (Optional) The range of ports, needs `protocol`. All ports if not set.
* `remote_cidr` - (Optional) The addresses at the other end.
* `remote_group_id` - (Optional) The security group of the vNICs at the other end. Conflicts with `remote_cidr`.
* `description` - (Optional) A description of the rule.
* `network_provider_id` - (Optional) The ID of the external network provider in the engine, needed only if there are several.

## Attributes Reference

* `id` - The ID of the rule

## Import

```
$ terraform import ovirt_security_group_rule.ssh <id>
```
