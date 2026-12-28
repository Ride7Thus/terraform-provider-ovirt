# ovirt\_autoscaling\_notification\_target

Manages where `ovirt-autoscaling` sends the messages of [lifecycle hooks](autoscaling_lifecycle_hook.md) and of
[groups](autoscaling_notification.md).

Needs `ovirt-autoscaling` on the host of the engine, see the [provider configuration](../index.md#autoscaling).

## Example Usage

```hcl
resource "ovirt_autoscaling_notification_target" "ops" {
  name   = "ops"
  type   = "webhook"
  url    = "https://ops.example.com/autoscaling"
  secret = var.webhook_secret
}
```

## Argument Reference

* `name` - (Required) The name, unique among the targets.
* `type` - (Required) `webhook`, `sns`, `sqs` or `amqp`. Changing this creates a new target.
* `url` - (Optional) The URL. Required for `webhook`, `sqs` and `amqp`.
* `topic_arn` - (Optional) The topic. Required for `sns`.
* `region` - (Optional) The region. Required for `sns` and `sqs`.
* `endpoint_url` - (Optional) The endpoint of an API that is compatible with `sns` or `sqs`.
* `access_key_id` - (Optional) The access key for `sns` and `sqs`.
* `exchange`, `routing_key` - (Optional) For `amqp`.
* `secret` - (Optional) The key a `webhook` is signed with, the secret access key of `access_key_id`, or the password for `amqp`. The service does not return it, so a change outside of Terraform is not noticed. It is in the state.
* `verify_tls` - (Optional) Check the certificate. Default is `true`.
* `ca_file` - (Optional) A file with CA certificates on the host of the service.

## Attributes Reference

* `id` - The ID of the target

## Import

`secret` is not imported.

```
$ terraform import ovirt_autoscaling_notification_target.ops <id>
```
