# ovirt\_autoscaling\_notification

Manages the events of an [autoscaling group](autoscaling_group.md) a [target](autoscaling_notification_target.md) gets messages for. A
group can have one for every target.

Needs `ovirt-autoscaling` on the host of the engine, see the [provider configuration](../index.md#autoscaling).

## Example Usage

```hcl
resource "ovirt_autoscaling_notification" "web" {
  autoscaling_group_id   = ovirt_autoscaling_group.web.id
  notification_target_id = ovirt_autoscaling_notification_target.ops.id
  events = [
    "autoscaling:EC2_INSTANCE_LAUNCH_ERROR",
    "autoscaling:EC2_INSTANCE_TERMINATE",
  ]
}
```

## Argument Reference

* `autoscaling_group_id` - (Required) The ID of the group. Changing this creates a new notification.
* `notification_target_id` - (Required) The ID of the target. Changing this creates a new notification.
* `events` - (Required) The events: `autoscaling:EC2_INSTANCE_LAUNCH`, `autoscaling:EC2_INSTANCE_LAUNCH_ERROR`, `autoscaling:EC2_INSTANCE_TERMINATE`, `autoscaling:EC2_INSTANCE_TERMINATE_ERROR`, `autoscaling:EC2_INSTANCE_TERMINATION_WARNING` or `autoscaling:EC2_INSTANCE_TERMINATION_WARNING_CANCELLED`.

## Attributes Reference

* `id` - `<group id>:<target id>`

## Import

```
$ terraform import ovirt_autoscaling_notification.web <group id>:<target id>
```
