# oVirt Provider
The oVirt provider is used to interact with the many resources supported by oVirt. The provider needs to be configured with the proper credentials before it can be used.

Use the navigation to the left to read about the available resources.

## Example Usage

```hcl
terraform {
  required_providers {
    ovirt = {
      source = "ride7thus/ovirt"
    }
  }
}

# Configure the oVirt Provider
provider "ovirt" {
  url      = "https://engine-api/ovirt-engine/api"
  username = "admin@internal"
  password = "thepassword"
  cafile   = "/path/to/ca.pem"
  headers = {
    filter      = true
    all_content = true
  }
}

# Create a VM
resource "ovirt_vm" "test-vm" {
  # ...
}
```

## Configuration Reference

The following arguments are supported:

* `url` - (Required) The oVirt engine API URL. If omitted, the `OVIRT_URL` environment variable is used.
* `username` - (Required) The username for accessing oVirt engine API. If omitted, the `OVIRT_USERNAME` environment variable is used.
* `password` - (Required) The password of the user for accessing oVirt engine API. If omitted, the `OVIRT_PASSWORD` environment variable is used.
* `cafile` - (Optional) Path to a file containing the CA certificate for the oVirt engine API in PEM format. If omitted, the `OVIRT_CAFILE` environment variable is used.
* `ca_bundle` - (Optional) The CA certificate for the oVirt engine API in PEM format. If omitted, the `OVIRT_CA_BUNDLE` environment variable is used.
* `insecure` - (Optional) Disable oVirt engine certificate verification. This is *not* recommended. If omitted, the `OVIRT_INSECURE` environment variable is used.
* `legacy_network` - (Optional) Manage networks only through the engine, see below. Default is `true`. If omitted, the `OVIRT_LEGACY_NETWORK` environment variable is used.
* `autoscaling_url` - (Optional) The URL of `ovirt-autoscaling`, see [below](#autoscaling). Default is `/ovirt-autoscaling-api` on the host of `url`. If omitted, the `OVIRT_AUTOSCALING_URL` environment variable is used.
* `kubernetes_url` - (Optional) The URL of `ovirt-k8s-service`, see [below](#kubernetes). Default is `/ovirt-k8s-service-api` on the host of `url`. If omitted, the `OVIRT_KUBERNETES_URL` environment variable is used.
* `headers` - (Optional) A bunch of key-value pairs as the headers of the HTTP connection. The headers will be sent along with each API request, and could be overwrote with the header values specified in individual request.

## legacy\_network

With `legacy_network = true`, the default, networks are managed only through the API of the engine, as in earlier versions. The
provider does not connect to anything else.

`legacy_network = false` adds the functions of the external network provider of the engine, `ovirt-provider-ovn`:

* the block `ovn` of [ovirt_network](resources/network.md)
* [ovirt_subnet](resources/subnet.md), [ovirt_security_group](resources/security_group.md) and [ovirt_security_group_rule](resources/security_group_rule.md)
* [ovirt_router](resources/router.md), [ovirt_router_interface](resources/router_interface.md) and [ovirt_floating_ip](resources/floating_ip.md)
* [ovirt_load_balancer](resources/load_balancer.md), [ovirt_load_balancer_listener](resources/load_balancer_listener.md) and [ovirt_load_balancer_member](resources/load_balancer_member.md)
* `security_group_ids`, `ip_address` and `secondary_ip_addresses` of `nics` in [ovirt_vm](resources/vm.md), of [ovirt_vnic](resources/vnic.md), `security_group_ids` of [ovirt_vnic_profile](resources/vnic_profile.md)
* the data sources [ovirt_subnets](data-sources/subnets.md), [ovirt_security_groups](data-sources/security_groups.md), [ovirt_routers](data-sources/routers.md), [ovirt_floating_ips](data-sources/floating_ips.md) and [ovirt_load_balancers](data-sources/load_balancers.md)

They are an error in the plan while `legacy_network` is `true`. Existing networks do not change with the option: only a network
with the block `ovn` is one of OVN.

There is nothing else to configure. The addresses of the network provider come from the engine, `username` and `password` have to
be accepted by it, and its certificate is checked like the one of the engine. The machine that runs Terraform has to reach its
ports, 9696 and 35357 by default.

## Autoscaling

[ovirt_launch_template](resources/launch_template.md), [ovirt_autoscaling_group](resources/autoscaling_group.md) and the other
`ovirt_autoscaling_*` resources and data sources manage [ovirt-autoscaling](https://github.com/Ride7Thus/ovirt-autoscaling), a service
that runs next to the engine. They need version 2.1.0 or later. The provider connects to it only if they are used, with `username` and
`password`: by default the service accepts users with the role `SuperUser` on the system.

Load balancers and security groups for the instances need `legacy_network = false` as well.

## Kubernetes

[ovirt_kubernetes_cluster](resources/kubernetes_cluster.md), [ovirt_kubernetes_node_group](resources/kubernetes_node_group.md) and the
other `ovirt_kubernetes_*` resources and data sources manage [ovirt-k8s-service](https://github.com/Ride7Thus/ovirt-k8s-service), a
service that runs next to the engine and makes Kubernetes clusters of VMs. It needs `ovirt-autoscaling` and `ovirt-provider-ovn`. The
provider connects to it only if they are used, with `username` and `password`: by default the service accepts users with the role
`SuperUser` on the system.

`ovirt_kubernetes_cluster` needs `legacy_network = false` as well.
