# Data Source: ovirt\_kubernetes\_backups

The backups of a [Kubernetes cluster](../resources/kubernetes_cluster.md), the newest first. A backup has all objects of the Kubernetes
API, not the data on persistent volumes. The service makes them at an interval, and before an upgrade or a restore.

Needs `ovirt-k8s-service` on the host of the engine, see the [provider configuration](../index.md#kubernetes).

## Example Usage

```hcl
data "ovirt_kubernetes_backups" "prod" {
  kubernetes_cluster_id = ovirt_kubernetes_cluster.prod.id
}

output "last_backup" {
  value = try([for b in data.ovirt_kubernetes_backups.prod.backups : b.finished_at if b.status == "AVAILABLE"][0], "none")
}
```

## Argument Reference

* `kubernetes_cluster_id` - (Required) The ID of the Kubernetes cluster.

## Attributes Reference

`backups` is a list of the backups, empty if there are none, with these attributes:

* `id` - The ID of the backup
* `status` - `CREATING` or `AVAILABLE`
* `status_reason` - Why it could not be made the last time, it is tried again; may be empty
* `reason` - What it was made for: `schedule`, `user`, `upgrade` or `restore`
* `kubernetes_version` - The minor version of Kubernetes the cluster had
* `platform_version` - The release of Kubernetes the control plane had
* `size_bytes` - The size of the backup, 0 until it is there
* `user` - Who has asked for it, may be empty
* `created_at` - When it was asked for
* `finished_at` - When it was finished, empty until then
