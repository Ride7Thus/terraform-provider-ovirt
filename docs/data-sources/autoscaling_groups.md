# Data Source: ovirt\_autoscaling\_groups

The [autoscaling groups](../resources/autoscaling_group.md).

Needs `ovirt-autoscaling` on the host of the engine, see the [provider configuration](../index.md#autoscaling).

## Example Usage

```hcl
data "ovirt_autoscaling_groups" "web" {
  name_regex = "^web$"
}
```

## Argument Reference

* `name_regex` - (Optional) A regular expression for the name.

It is an error if nothing matches.

## Attributes Reference

`autoscaling_groups` is a list of the found objects with these attributes:

* `id` - The ID of the group
* `name` - The name
* `naming_template` - What the names of the VMs begin with
* `launch_template_id` - The ID of the launch template
* `launch_template_version` - A number, `$Default` or `$Latest`
* `cluster_profile_id` - The ID of the cluster profile
* `min_size` - The least number of instances
* `max_size` - The greatest number of instances
* `desired_capacity` - The number of instances
* `scaling_mode` - `metrics` or `manual`
* `tags` - The tags
