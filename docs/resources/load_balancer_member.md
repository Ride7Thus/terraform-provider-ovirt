# ovirt\_load\_balancer\_member

Manages a server that gets connections of a [listener](load_balancer_listener.md). Members that are not in the configuration are
left alone.

Needs `legacy_network = false` in the [provider configuration](../index.md#legacy_network).

## Example Usage

```hcl
resource "ovirt_load_balancer_member" "web" {
  listener_id = ovirt_load_balancer_listener.https.id
  ip_address  = ovirt_vm.web.nics[0].ip_address
  port        = 8443
}
```

The VM needs a fixed `ip_address`, and its [security groups](security_group.md) have to allow the connections to the port.

## Argument Reference

* `listener_id` - (Required) The ID of the listener. Changing this creates a new member.
* `ip_address` - (Required) The address of the server. Changing this creates a new member.
* `port` - (Required) The port of the server. Changing this creates a new member.
* `name` - (Optional) The name of the member.
* `enabled` - (Optional) Pass connections to the member. Default is `true`.
* `subnet_id` - (Optional) The ID of the `ovirt_subnet` with the address. If not set, it is found by the address, set it if several subnets have the same addresses. Changing this creates a new member.
* `network_provider_id` - (Optional) The ID of the external network provider in the engine, needed only if there are several.

## Attributes Reference

* `id` - The ID of the member

## Import

```
$ terraform import ovirt_load_balancer_member.web <listener id>:<member id>
```
