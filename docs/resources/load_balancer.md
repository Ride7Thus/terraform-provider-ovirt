# ovirt\_load\_balancer

Manages a load balancer in an OVN network: an address whose [listeners](load_balancer_listener.md) distribute connections to
their [members](load_balancer_member.md). It is a part of OVN and needs no VM of its own.

Needs `legacy_network = false` in the [provider configuration](../index.md#legacy_network).

## Example Usage

```hcl
resource "ovirt_load_balancer" "web" {
  name      = "web"
  subnet_id = ovirt_subnet.app.id
}

resource "ovirt_load_balancer_listener" "https" {
  load_balancer_id = ovirt_load_balancer.web.id
  name             = "https"
  protocol         = "tcp"
  port             = 443

  health_check {}
}

resource "ovirt_load_balancer_member" "web" {
  count       = length(ovirt_vm.web)
  listener_id = ovirt_load_balancer_listener.https.id
  name        = ovirt_vm.web[count.index].name
  ip_address  = ovirt_vm.web[count.index].nics[0].ip_address
  port        = 8443
}

resource "ovirt_floating_ip" "web" {
  network_id       = ovirt_router.r.external_network_id
  load_balancer_id = ovirt_load_balancer.web.id

  depends_on = [ovirt_router_interface.app]
}
```

## Argument Reference

* `name` - (Required) The name of the load balancer.
* `subnet_id` - (Required) The ID of the `ovirt_subnet` the address is in. Changing this creates a new load balancer.
* `ip_address` - (Optional) The address, any free one of the subnet if not set. Changing this creates a new load balancer.
* `description` - (Optional) A description of the load balancer.
* `network_provider_id` - (Optional) The ID of the external network provider in the engine, needed only if there are several. Changing this creates a new load balancer.

## Attributes Reference

* `id` - The ID of the load balancer

## Import

```
$ terraform import ovirt_load_balancer.web <id>
```
