# ovirt\_autoscaling\_policy

Manages a rule that changes the number of instances of an [autoscaling group](autoscaling_group.md) by their average load. The group
needs `scaling_mode = "metrics"`.

Needs `ovirt-autoscaling` on the host of the engine, see the [provider configuration](../index.md#autoscaling).

## Example Usage

```hcl
resource "ovirt_autoscaling_policy" "up" {
  autoscaling_group_id = ovirt_autoscaling_group.web.id
  metric_name          = "cpu"
  comparison_operator  = ">"
  threshold            = 70
  evaluation_period    = 5
  adjustment_value     = 1
}
```

## Argument Reference

* `autoscaling_group_id` - (Required) The ID of the group. Changing this creates a new policy.
* `metric_name` - (Required) `cpu` or `ram`.
* `comparison_operator` - (Required) `>` and `>=` add instances, `<` and `<=` remove them.
* `threshold` - (Required) The load in percent, above 0 and up to 100.
* `evaluation_period` - (Required) The minutes the load is averaged over. At least 2 if the service takes the load from the data warehouse of the engine.
* `adjustment_value` - (Required) The number of instances to add or remove.

## Attributes Reference

* `id` - The ID of the policy

## Import

```
$ terraform import ovirt_autoscaling_policy.up <id>
```
