# Data Source: ovirt\_kubernetes\_nodes

The nodes of a [Kubernetes cluster](../resources/kubernetes_cluster.md), both control plane and workers.

Needs `ovirt-k8s-service` on the host of the engine, see the [provider configuration](../index.md#kubernetes).

## Example Usage

```hcl
data "ovirt_kubernetes_nodes" "prod" {
  kubernetes_cluster_id = ovirt_kubernetes_cluster.prod.id
}
```

## Argument Reference

* `kubernetes_cluster_id` - (Required) The ID of the Kubernetes cluster.

## Attributes Reference

`nodes` is a list of the nodes, empty if there are none, with these attributes:

* `vm_id` - The ID of the VM in the engine
* `name` - The name
* `role` - `control-plane` or `worker`
* `node_group_id` - The ID of the [node group](../resources/kubernetes_node_group.md), empty for the control plane
* `lifecycle_state` - The state in `ovirt-autoscaling`, e.g. `InService`
* `bootstrap_state` - `Waiting`, `Issued`, `Running`, `Ready`, `Failed` or `Rejected`
* `bootstrap_message` - What the node tells about it, may be empty
* `kubernetes_ready` - Whether the node is ready in Kubernetes
* `kubelet_version` - The version of the kubelet
* `internal_ip` - The address of the node
