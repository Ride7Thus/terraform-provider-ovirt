# ovirt\_autoscaling\_lifecycle\_hook

Manages a hook of an [autoscaling group](autoscaling_group.md): an instance waits before it goes in service, or before it is removed,
until somebody completes the action through the API of the service.

Needs `ovirt-autoscaling` on the host of the engine, see the [provider configuration](../index.md#autoscaling).

## Example Usage

```hcl
resource "ovirt_autoscaling_lifecycle_hook" "drain" {
  autoscaling_group_id   = ovirt_autoscaling_group.web.id
  name                   = "drain"
  transition             = "autoscaling:EC2_INSTANCE_TERMINATING"
  default_result         = "CONTINUE"
  heartbeat_timeout      = 600
  notification_target_id = ovirt_autoscaling_notification_target.ops.id
}
```

## Argument Reference

* `autoscaling_group_id` - (Required) The ID of the group. Changing this creates a new hook.
* `name` - (Required) The name, unique in the group: letters, digits, `-`, `_`, `.` and `/`.
* `transition` - (Required) `autoscaling:EC2_INSTANCE_LAUNCHING` or `autoscaling:EC2_INSTANCE_TERMINATING`. Changing this creates a new hook.
* `default_result` - (Optional) What happens after `heartbeat_timeout`: `CONTINUE`, or `ABANDON`, which removes a new instance. Default is `ABANDON`.
* `heartbeat_timeout` - (Optional) Seconds to wait, 30 to 7200. Default is `3600`.
* `notification_target_id` - (Optional) The ID of the [target](autoscaling_notification_target.md) that gets a message for every instance.
* `notification_metadata` - (Optional) A text that is passed on in the message.

A hook is for the instances that get there after its creation.

## Attributes Reference

* `id` - The ID of the hook

## Import

```
$ terraform import ovirt_autoscaling_lifecycle_hook.drain <id>
```
