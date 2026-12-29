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
* `min_size` - (Required) The smallest number of nodes.
* `max_size` - (Required) The largest number of nodes, at least 1.
* `desired_size` - (Optional) The number of nodes. If it is not set, a new group has `min_size` nodes, and later Terraform leaves the number as it is, within the limits. Do not set it if something else changes it.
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
* `force_delete` - (Optional) Delete the VMs at once, without draining the nodes. It has to be applied before the deletion. Default is `false`.

A change of `cpu`, `memory_gb` or `disk_size_gb` replaces the nodes one after another. A change of `labels` or `taints` also applies to the
nodes there are.

Terraform waits until all nodes are ready. If they are not in time, the error has the reason the service gives.

## Attributes Reference

* `id` - The ID of the group
* `status` - `ACTIVE`, `DEGRADED` if nodes are missing, or another state of the service
* `autoscaling_group_id` - The ID of the [autoscaling group](autoscaling_group.md) of the VMs. It belongs to the service, do not manage it with Terraform

## Timeouts

`create` and `delete` are 30 minutes by default, `update` is 60 minutes.

## Import

```
$ terraform import ovirt_kubernetes_node_group.db <id>
```
