# Data Source: ovirt\_kubernetes\_clusters

The [Kubernetes clusters](../resources/kubernetes_cluster.md) of `ovirt-k8s-service`.

Needs `ovirt-k8s-service` on the host of the engine, see the [provider configuration](../index.md#kubernetes).

## Example Usage

```hcl
data "ovirt_kubernetes_clusters" "prod" {
  name_regex = "^prod$"
}
```

## Argument Reference

* `name_regex` - (Optional) A regular expression for the name.

It is an error if nothing matches.

## Attributes Reference

`kubernetes_clusters` is a list of the found objects with these attributes:

* `id` - The ID of the cluster
* `name` - The name
* `status` - `CREATING`, `ACTIVE`, `UPDATING`, `FAILED` or `DELETING`
* `status_reason` - Why it has this status, may be empty
* `kubernetes_version` - The minor version of Kubernetes
* `platform_version` - The release of Kubernetes
* `upgrade_available` - Whether the catalog has another image for the control plane
* `os` - The operating system of the control plane, and of node groups that set none
* `endpoint` - The URL of the Kubernetes API, empty until there is one
* `certificate_authority_data` - The CA certificate of the cluster, PEM in base64
* `ovirt_cluster_id` - The ID of the oVirt cluster of the VMs, empty for the one of the template
* `tags` - The tags
