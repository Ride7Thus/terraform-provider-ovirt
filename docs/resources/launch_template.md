# ovirt\_launch\_template

Manages what the VMs of [autoscaling groups](autoscaling_group.md) are created with. A version of a launch template never changes:
every change here, except of `name` and `description`, makes a new one. Earlier versions stay in the service.

Needs `ovirt-autoscaling` on the host of the engine, see the [provider configuration](../index.md#autoscaling).

## Example Usage

```hcl
resource "ovirt_launch_template" "web" {
  name         = "web"
  template_id  = data.ovirt_templates.debian.templates.0.id
  cpu          = 2
  memory_gb    = 4
  disk_size_gb = 20

  initialization {
    authorized_ssh_keys = file("~/.ssh/id_ed25519.pub")
    custom_script       = <<-EOT
      #cloud-config
      packages: [nginx]
    EOT
  }
}
```

## Argument Reference

* `name` - (Required) The name, unique among the launch templates.
* `description` - (Optional) A description of the launch template.
* `update_default_version` - (Optional) Make a new version the default one: groups with `launch_template_version = "$Default"` launch it from then on. Default is `true`.

The arguments of a version:

* `template_id` - (Required) The ID of the template of the engine. The VMs are clones, they do not depend on it.
* `version_description` - (Optional) A description of the version.
* `cluster_id` - (Optional) The ID of the cluster for the VMs. Default is the one of the template.
* `cpu` - (Optional) The number of vCPUs, instead of those of the template.
* `memory_gb` - (Optional) The memory in GiB, instead of that of the template.
* `instance_type_id` - (Optional) The ID of an instance type, instead of `cpu` and `memory_gb`.
* `cpu_profile_id` - (Optional) The ID of a CPU profile.
* `disk_size_gb` - (Optional) The size in GiB the boot disk is grown to before the first start.
* `vnic_profiles` - (Optional) The vNIC profile of a vNIC, can be repeated. `network_interfaces` of a group win.
  * `nic` - (Required) The name of the vNIC. One the template does not have is added.
  * `vnic_profile_id` - (Required) The ID of the vNIC profile.
* `placement` - (Optional) Where the VMs run.
  * `affinity` - (Optional) `migratable`, `user_migratable` or `pinned`.
  * `host_ids` - (Optional) The IDs of the hosts the VMs may run on.
  * `affinity_group_ids` - (Optional) The IDs of affinity groups.
  * `affinity_label_ids` - (Optional) The IDs of affinity labels.
* `custom_properties` - (Optional) A custom property of the VMs, can be repeated.
  * `name` - (Required) The name.
  * `value` - (Required) The value.
* `initialization` - (Optional) What is set here replaces the same in the initialization of the template.
  * `custom_script` - (Optional) A cloud-config, an ignition config or a sysprep answer file, as the operating system of the template needs it. It may use `{{ vm_name }}`, `{{ vm_id }}`, `{{ group }}` and `{{ tags.<key> }}`.
  * `user_name` - (Optional) The user name.
  * `authorized_ssh_keys` - (Optional) The SSH keys of the user.
  * `dns_servers`, `dns_search` - (Optional) DNS servers and search domains, separated by spaces.
  * `timezone` - (Optional) The time zone.
  * `regenerate_ssh_keys` - (Optional) Generate new SSH host keys. Default is `true`.
  * `nic_configurations` - (Optional) The network of the guest, can be repeated.
    * `name` - (Required) The name in the guest, for example `eth0`.
    * `boot_protocol` - (Optional) `dhcp`, `static` or `none`. Default is `dhcp`. All VMs would get the same static address.
    * `address`, `netmask`, `gateway` - (Optional) The static address.
    * `on_boot` - (Optional) Bring it up at the start. Default is `true`.
* `tags` - (Optional) A map of tags for the instances. Those of the group win.
* `lifecycle_helper` - (Optional) Install the lifecycle helper of `ovirt-autoscaling` in guests with cloud-init. Default is `true`.

## Attributes Reference

* `id` - The ID of the launch template
* `latest_version` - The number of the latest version, the one that is configured here
* `default_version` - The number of the version for `$Default`

## Import

```
$ terraform import ovirt_launch_template.web <id>
```
