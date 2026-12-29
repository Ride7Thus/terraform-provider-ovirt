# ovirt\_kubernetes\_node\_group

Manages worker nodes of a [Kubernetes cluster](kubernetes_cluster.md) that are the same. The service creates, replaces and removes the
VMs, they are not in the state of Terraform.

Needs `ovirt-k8s-service` on the host of the engine, see the [provider configuration](../index.md#kubernetes).

## Example Usage

```hcl
resource "ovirt_kubernetes_node_group" "db" {
  kubernetes_cluster_id = ovirt_kubernetes_cluster.prod.id
  name                  = "db"
  min_size              = 1
  max_size              = 5
  cpu                   = 4
  memory_gb             = 8
  disk_size_gb          = 60
  labels                = { pool = "db" }

  taints {
    key    = "dedicated"
    value  = "db"
    effect = "NoSchedule"
  }
}
```

## Argument Reference

* `kubernetes_cluster_id` - (Required) The ID of the Kubernetes cluster. Changing this creates a new group.
* `name` - (Required) The name, up to 40 lowercase letters, digits and `-`. Changing this creates a new group.
* `os` - (Optional) The operating system of the nodes, one of the images of the version of the cluster. The one of the cluster if not set. Changing this creates a new group.
* `min_size` - (Required) The smallest number of nodes.
* `max_size` - (Required) The largest number of nodes, at least 1. The service limits the [sum of all groups](kubernetes_cluster.md#argument-reference) of a cluster with one VM in the control plane.
* `desired_size` - (Optional) The number of nodes. If it is not set, a new group has `min_size` nodes, and later Terraform leaves the number as it is, within the limits. With `autoscaling`, it is only the number a new group starts with.
* `autoscaling` - (Optional) Let the number of nodes follow the pods, from `min_size` to `max_size`: nodes are added for pods without room, and removed when they are hardly used. Default is `false`. When you turn it off, `desired_size` counts again.
* `cpu` - (Required) The vCPUs of a node.
* `memory_gb` - (Required) The memory of a node in GiB.
* `disk_size_gb` - (Required) The disk of a node in GiB, not smaller than the one of the template.
* `labels` - (Optional) A map of labels of the Kubernetes nodes. Most keys of `kubernetes.io` and `k8s.io` are reserved.
* `taints` - (Optional) A taint of the Kubernetes nodes, can be repeated.
  * `key` - (Required) The key.
  * `value` - (Optional) The value.
  * `effect` - (Required) `NoSchedule`, `PreferNoSchedule` or `NoExecute`.
* `ovirt_cluster_id` - (Optional) The ID of the oVirt cluster of the VMs, the one of the Kubernetes cluster if not set. Changing this creates a new group.
* `vnic_profile_id` - (Optional) The ID of the vNIC profile of the nodes, one of the same network as that of the Kubernetes cluster, which is the default. Changing this creates a new group.
* `upgrade_trigger` - (Optional) Any text. Another one replaces the nodes by ones of the image the catalog has now, see [below](#upgrade).
* `force_delete` - (Optional) Delete the VMs at once, without draining the nodes. It has to be applied before the deletion. Default is `false`.

A change of `cpu`, `memory_gb` or `disk_size_gb` replaces the nodes one after another. A change of `labels` or `taints` also applies to the
nodes there are.

Terraform waits until all nodes are ready. If they are not in time, the error has the reason the service gives.

## Upgrade

The nodes stay as they are when their image in the [catalog](kubernetes_version.md) changes. They are replaced one after another, each
drained before, once `upgrade_trigger` changes. Without a newer image, nothing happens. With the ID of the template, the upgrade follows
the catalog in the same apply:

```hcl
resource "ovirt_kubernetes_node_group" "web" {
  # ...
  os              = "debian-13"
  upgrade_trigger = one([for i in ovirt_kubernetes_version.v1_37.images : i.template_id if i.os == "debian-13"])
}
```

After an [upgrade of the cluster](kubernetes_cluster.md#upgrade), the nodes also get its version of Kubernetes. Until then they keep
theirs, for up to three minor versions.

The plan shows a change of `upgrade_trigger`, `kubernetes_version` and `platform_version`. To upgrade at a time of your choice, set it to a text of your own
instead, such as a date, and change it then. Removing it upgrades nothing. Adding it to a group that exists, as after an import, counts as
a change.

## Attributes Reference

* `id` - The ID of the group
* `status` - `ACTIVE`, `DEGRADED` if nodes are missing, or another state of the service
* `kubernetes_version` - The minor version of Kubernetes of the nodes, e.g. `1.37`
* `platform_version` - The release of Kubernetes in their image, e.g. `1.37.4`
* `upgrade_available` - Whether the catalog has another image for them
* `autoscaling_group_id` - The ID of the [autoscaling group](autoscaling_group.md) of the VMs. It belongs to the service, do not manage it with Terraform

## Timeouts

`create` and `delete` are 30 minutes by default, `update` is 60 minutes.

## Import

```
$ terraform import ovirt_kubernetes_node_group.db <id>
```
