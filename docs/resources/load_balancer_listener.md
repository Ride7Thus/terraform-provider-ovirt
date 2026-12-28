# ovirt\_load\_balancer\_listener

Manages a port of a [load balancer](load_balancer.md). A connection goes to one of the [members](load_balancer_member.md),
chosen by the addresses and ports of both ends.

Needs `legacy_network = false` in the [provider configuration](../index.md#legacy_network).

## Example Usage

```hcl
resource "ovirt_load_balancer_listener" "https" {
  load_balancer_id = ovirt_load_balancer.web.id
  name             = "https"
  protocol         = "tcp"
  port             = 443

  health_check {
    interval = 10
  }
}
```

## Argument Reference

* `load_balancer_id` - (Required) The ID of the load balancer. Changing this creates a new listener.
* `name` - (Required) The name of the listener.
* `protocol` - (Required) `tcp`, `udp` or `sctp`. Changing this creates a new listener.
* `port` - (Required) The port of the load balancer. Changing this creates a new listener.
* `description` - (Optional) A description of the listener.
* `health_check` - (Optional) Connect to the members, only those that answer get connections. Without it, all of them do. Not for `sctp`. An empty block has the defaults:
  * `interval` - (Optional) Seconds between two checks of a member. Default is `5`.
  * `timeout` - (Optional) Seconds to wait for an answer, at most `interval`. Default is `3`.
  * `healthy_threshold` - (Optional) Good checks in a row until a member gets connections. Default is `2`.
  * `unhealthy_threshold` - (Optional) Failed checks in a row until a member gets none. Default is `3`.
* `network_provider_id` - (Optional) The ID of the external network provider in the engine, needed only if there are several.

## Attributes Reference

* `id` - The ID of the listener

## Import

```
$ terraform import ovirt_load_balancer_listener.https <id>
```
