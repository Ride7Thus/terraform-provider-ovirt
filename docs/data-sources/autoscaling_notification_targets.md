# Data Source: ovirt\_autoscaling\_notification\_targets

The [notification targets](../resources/autoscaling_notification_target.md) of `ovirt-autoscaling`.

Needs `ovirt-autoscaling` on the host of the engine, see the [provider configuration](../index.md#autoscaling).

## Example Usage

```hcl
data "ovirt_autoscaling_notification_targets" "ops" {
  name_regex = "^ops$"
}
```

## Argument Reference

* `name_regex` - (Optional) A regular expression for the name.

It is an error if nothing matches.

## Attributes Reference

`notification_targets` is a list of the found objects with these attributes:

* `id` - The ID of the target
* `name` - The name
* `type` - `webhook`, `sns`, `sqs` or `amqp`
