# ovirt\_cluster

Manages a cluster.

## Example Usage

```hcl
data "ovirt_network_providers" "ovn" {
  name_regex = "^ovirt-provider-ovn$"
}

resource "ovirt_cluster" "c" {
  name                  = "production"
  datacenter_id         = ovirt_datacenter.dc.id
  cpu_arch              = "x86_64"
  cpu_type              = "Secure Intel Nehalem Family"
  compatibility_version = "4.7"
  network_provider_id   = data.ovirt_network_providers.ovn.network_providers.0.id
}
```

## Argument Reference

* `name` - (Required) The name of the cluster.
* `datacenter_id` - (Required) The ID of the data center. Changing this creates a new cluster.
* `cpu_arch` - (Required) The architecture: `x86_64`, `ppc64`, `s390x` or `undefined`.
* `cpu_type` - (Required) The CPU type as the engine names it.
* `description` - (Optional) A description of the cluster.
* `management_network_id` - (Optional) The ID of the management network.
* `compatibility_version` - (Optional) The compatibility version, for example `4.7`.
* `memory_policy_over_commit_percent` - (Optional) How much memory the VMs can have, in percent of the memory of the hosts.
* `ballooning` - (Optional) Let the hosts take back memory the VMs do not need.
* `ksm` - (Optional) Share equal memory pages between VMs. Default is `false`.
* `gluster` - (Optional) The hosts are also Gluster servers.
* `threads_as_cores` - (Optional) Count the threads of the hosts as cores.
* `network_provider_id` - (Optional) The ID of the default external network provider, see [ovirt_network_providers](../data-sources/network_providers.md). `none` removes it. If not set, it stays as it is in the engine.

~> A change of `network_provider_id` makes the engine mark all hosts of the cluster for a reinstallation. A host gets the
configuration for OVN when it is added or reinstalled.

`network_provider_id` works with every value of `legacy_network`. The engine imports the networks of the provider into the
data center of the cluster if the synchronization of the provider is on (`auto_sync`).

## Attributes Reference

* `id` - The ID of the cluster

## Import

```
$ terraform import ovirt_cluster.c <id>
```
