# Data Source: ovirt\_autoscaling\_instances

The VMs of an [autoscaling group](../resources/autoscaling_group.md).

Needs `ovirt-autoscaling` on the host of the engine, see the [provider configuration](../index.md#autoscaling).

## Example Usage

```hcl
data "ovirt_autoscaling_instances" "web" {
  autoscaling_group_id = ovirt_autoscaling_group.web.id
}
```

## Argument Reference

* `autoscaling_group_id` - (Required) The ID of the group.

## Attributes Reference

`instances` is a list of the VMs, empty if there are none, with these attributes:

* `vm_id` - The ID of the VM in the engine
* `lifecycle_state` - `Pending`, `InService`, `Terminating` or another state of the service
* `health_status` - `Healthy` or `Unhealthy`
* `launch_template_id` - The ID of the launch template it was created with
* `launch_template_version` - The number of the version
* `protected_from_scale_in` - Whether it stays when the group shrinks
