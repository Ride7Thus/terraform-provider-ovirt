# ovirt\_autoscaling\_group

Manages a group of VMs of `ovirt-autoscaling`. The service creates, replaces and removes the VMs, they are not in the state of
Terraform.

An instance is in service once its guest agent reports an IP address, so the template needs a guest agent and a network that comes up
on its own. A cloud image leaves that to cloud-init. The engine passes the `initialization` on a SATA CD-ROM, and an image whose
kernel has no SATA driver, such as Debian `genericcloud`, does not see it: use a network with the
[metadata service](network.md) then.

Needs `ovirt-autoscaling` on the host of the engine, see the [provider configuration](../index.md#autoscaling).

## Example Usage

```hcl
resource "ovirt_autoscaling_cluster_profile" "small" {
  cpu_max = 16
  ram_max = 64
}

resource "ovirt_autoscaling_group" "web" {
  name                    = "web"
  naming_template         = "web"
  launch_template_id      = ovirt_launch_template.web.id
  launch_template_version = ovirt_launch_template.web.latest_version
  cluster_profile_id      = ovirt_autoscaling_cluster_profile.small.id
  min_size                = 2
  max_size                = 6

  network_interfaces {
    nic                = "nic1"
    network_id         = ovirt_network.app.id
    security_group_ids = [ovirt_security_group.web.id]
  }

  instance_refresh {
    min_healthy_percentage = 100
    max_healthy_percentage = 150
    auto_rollback          = true
  }
}
```

## Argument Reference

* `name` - (Required) The name, unique among the groups.
* `naming_template` - (Required) The VMs are called `<naming_template>-<six characters>`.
* `launch_template_id` - (Required) The ID of the [launch template](launch_template.md).
* `launch_template_version` - (Optional) A number, `$Default` or `$Latest`. Default is `$Default`. With `$Default` and `$Latest`, Terraform sees no change of the group if the launch template changes: only new instances get the new version. With `latest_version` of the launch template, as above, a change can start an `instance_refresh`.
* `cluster_profile_id` - (Required) The ID of the [cluster profile](autoscaling_cluster_profile.md) that limits the group.
* `min_size` - (Required) The least number of instances.
* `max_size` - (Required) The greatest number of instances.
* `desired_capacity` - (Optional) The number of instances. If not set, a new group has `min_size`, and later it stays as it is. Leave it out if policies change it, otherwise every apply sets it back.
* `scaling_mode` - (Optional) `metrics`: the [policies](autoscaling_policy.md) change `desired_capacity` as well. `manual`: only Terraform and the API do. Default is `metrics`.
* `soft_scale_down_enabled` - (Optional) Remove an instance if the load is far below the threshold of a policy. Default is `true`.
* `tags` - (Optional) A map of tags for the instances.
* `termination_notice_seconds` - (Optional) How long an instance is warned before it is removed, `0` or 60 to 3600. Default is `120`.
* `new_instances_protected_from_scale_in` - (Optional) Do not remove new instances when the group shrinks. Default is `false`.
* `health_check_type` - (Optional) `ovirt`: the status of the VM. `lb`: also the health checks of the load balancers. Default is `ovirt`.
* `health_check_grace_period` - (Optional) Seconds in service before an instance is checked. Default is `300`.
* `instance_maintenance_policy` - (Optional) How many instances run while some are replaced. Without it, an unhealthy instance is removed first.
  * `min_healthy_percentage` - (Required) The least percentage of `desired_capacity` in service, 0 to 100.
  * `max_healthy_percentage` - (Required) The greatest percentage of `desired_capacity` that runs, 100 to 200.
* `max_instance_lifetime` - (Optional) Seconds until an instance is replaced, 86400 to 31536000. No limit if not set.
* `network_interfaces` - (Optional) The network of a vNIC, can be repeated. The service makes a vNIC profile `asg-<group>-<nic>` for it.
  * `nic` - (Required) The name of the vNIC. One the template does not have is added.
  * `network_id` - (Required) The ID of the network. It has to be attached to the cluster.
  * `security_group_ids` - (Optional) The IDs of the [security groups](security_group.md), the default group if not set. A change applies to running VMs at once. Needs an OVN network and `legacy_network = false`.
* `instance_refresh` - (Optional) Replace the instances if `launch_template_id`, `launch_template_version` or `network_interfaces` change. Without it, only new instances get the change. An empty block has the defaults. While a refresh runs, the launch template can not change again.
  * `min_healthy_percentage`, `max_healthy_percentage` - (Optional) As in `instance_maintenance_policy`. Default are its values, or `90` and `100`.
  * `instance_warmup` - (Optional) Seconds in service until a new instance counts. Default is `health_check_grace_period`.
  * `skip_matching` - (Optional) Keep instances that are up to date. Default is `true`.
  * `checkpoint_percentages` - (Optional) A list of percentages of replaced instances to wait at, the last one is `100`.
  * `checkpoint_delay` - (Optional) Seconds to wait there. Default is `3600`.
  * `auto_rollback` - (Optional) Go back to the former launch template if the refresh fails. The next plan shows the difference. Default is `false`.
  * `scale_in_protected_instances` - (Optional) `Refresh`, `Ignore` or `Wait` until they are not protected. Default is `Ignore`.
* `wait_for_instances` - (Optional) Wait until `desired_capacity` instances are in service, and for the end of an instance refresh. If that fails, so does the apply. Default is `false`. Lifecycle hooks and load balancer attachments are created after the group, so with `true` the first instances do not wait for the hooks.

## Attributes Reference

* `id` - The ID of the group

The instances are in the data source [ovirt_autoscaling_instances](../data-sources/autoscaling_instances.md).

## Timeouts

* `create` - (Default 30 minutes) For `wait_for_instances`
* `update` - (Default 60 minutes) For `wait_for_instances`, once for the instance refresh and once for the instances
* `delete` - (Default 30 minutes) The VMs are shut down and removed first

## Import

`instance_refresh` and `wait_for_instances` are not in the service, an import does not know them.

```
$ terraform import ovirt_autoscaling_group.web <id>
```
