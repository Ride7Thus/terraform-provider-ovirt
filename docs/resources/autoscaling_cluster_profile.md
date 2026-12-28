# ovirt\_autoscaling\_cluster\_profile

Manages a limit for [autoscaling groups](autoscaling_group.md): a group does not grow beyond what fits into it.

Needs `ovirt-autoscaling` on the host of the engine, see the [provider configuration](../index.md#autoscaling).

## Example Usage

```hcl
resource "ovirt_autoscaling_cluster_profile" "small" {
  cpu_max = 16
  ram_max = 64
}
```

## Argument Reference

* `cpu_max` - (Required) The number of vCPUs.
* `ram_max` - (Required) The memory in GiB.

The limit is for every group by itself, not for all groups with the profile together.

## Attributes Reference

* `id` - The ID of the profile

## Import

```
$ terraform import ovirt_autoscaling_cluster_profile.small <id>
```
