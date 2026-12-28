# ovirt\_autoscaling\_load\_balancer\_attachment

Makes the instances of an [autoscaling group](autoscaling_group.md) members of a [listener](load_balancer_listener.md). The service adds
an instance before it is in service and removes it before the VM goes. Members that are managed as
[ovirt_load_balancer_member](load_balancer_member.md) stay.

Needs `ovirt-autoscaling` on the host of the engine, see the [provider configuration](../index.md#autoscaling).
It also needs `legacy_network = false`, and the service needs access to `ovirt-provider-ovn`.

## Example Usage

```hcl
resource "ovirt_autoscaling_load_balancer_attachment" "web" {
  autoscaling_group_id = ovirt_autoscaling_group.web.id
  listener_id          = ovirt_load_balancer_listener.https.id
  port                 = 8443
}
```

The security groups of the instances have to allow the connections to the port.

## Argument Reference

* `autoscaling_group_id` - (Required) The ID of the group. Changing this creates a new attachment.
* `listener_id` - (Required) The ID of the listener. Changing this creates a new attachment.
* `port` - (Required) The port of the instances. Changing this creates a new attachment.
* `subnet_id` - (Optional) The ID of the `ovirt_subnet` with the addresses of the instances. Default is the one of the load balancer. Changing this creates a new attachment.
* `deregistration_delay` - (Optional) Seconds a leaving instance gets no new connections while the open ones go on, 0 to 3600. Default is `300`. Removing the attachment takes that long as well.
* `network_provider_id` - (Optional) The ID of the external network provider in the engine, needed only if there are several.

## Attributes Reference

* `id` - The ID of the attachment

## Timeouts

* `delete` - (Default 90 minutes) The connections of the instances end first

## Import

```
$ terraform import ovirt_autoscaling_load_balancer_attachment.web <group id>:<listener id>:<port>
```
