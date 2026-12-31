# ovirt\_kubernetes\_cluster

Manages a Kubernetes cluster of `ovirt-k8s-service`. The service creates the VMs of the control plane, a load balancer and an address
for the Kubernetes API, they are not in the state of Terraform. The worker nodes are in [node groups](kubernetes_node_group.md).

Needs `ovirt-k8s-service` on the host of the engine, see the [provider configuration](../index.md#kubernetes). Also needs `legacy_network = false`.

## Example Usage

```hcl
resource "ovirt_kubernetes_cluster" "prod" {
  name                = "prod"
  kubernetes_version  = "1.37"
  deletion_protection = true
  ssh_authorized_keys = [trimspace(file("~/.ssh/id_ed25519.pub"))]

  network {
    vnic_profile_id     = ovirt_vnic_profile.nodes.id
    subnet_id           = ovirt_router_interface.nodes.subnet_id
    external_network_id = ovirt_router.r.external_network_id
  }
}
```

The subnet is taken from its `ovirt_router_interface`, so that it is connected to the router before the cluster is created and until
it is deleted.

## Argument Reference

* `name` - (Required) The name, up to 40 lowercase letters, digits and `-`. Changing this creates a new cluster.
* `kubernetes_version` - (Required) A minor version of Kubernetes the service has, e.g. `1.37`, see [ovirt_kubernetes_version](kubernetes_version.md). The next one [upgrades](#upgrade) the cluster.
* `upgrade_trigger` - (Optional) Any text. Another one replaces the control plane by one of the image the catalog has now, see [below](#upgrade).
* `network` - (Required) The network of the cluster. Changing this creates a new cluster.
  * `vnic_profile_id` - (Required) The ID of the vNIC profile of the nodes, one of the network of the subnet.
  * `subnet_id` - (Required) The ID of the `ovirt_subnet` of the nodes. It has to be connected to a router with an external network.
  * `external_network_id` - (Required) The ID of the external `ovirt_network` of the router. The address of the Kubernetes API is a floating IP of it. If the network is in several data centers, any of its IDs will do.
  * `vip_subnet_id` - (Optional) The ID of the `ovirt_subnet` of the load balancer, behind the same router. The one of the nodes if not set.
  * `pod_cidr` - (Optional) The addresses of the pods, `/8` to `/24`. Default is `10.244.0.0/16`.
  * `service_cidr` - (Optional) The addresses of the services, `/12` to `/28`. Default is `10.96.0.0/12`.
* `os` - (Optional) The operating system of the control plane, and of node groups that set none. It is one of the images of the version, its default one if not set. Changing this creates a new cluster.
* `control_plane` - (Optional) The VMs of the control plane. Changing this creates a new cluster, removing the block changes nothing.
  * `replicas` - (Optional) The number of VMs: 1, 3 or 5, as far as the service supports it. Default is 1.
  * `cpu` - (Optional) The vCPUs of a VM, at least 2. Default is 2.
  * `memory_gb` - (Optional) The memory of a VM in GiB, at least 2. Default is 4.
  * `disk_size_gb` - (Optional) The disk of a VM in GiB, not smaller than the one of the template. Default is 40.
* `ovirt_cluster_id` - (Optional) The ID of the oVirt cluster of the VMs, the one of the template if not set. Changing this creates a new cluster.
* `ssh_authorized_keys` - (Optional) Public keys for the nodes. A change is for new nodes only. Without any, nobody can log in.
* `deletion_protection` - (Optional) Refuse to delete the cluster. It has to be set to `false` and applied before. Default is `false`.
* `delete_volumes` - (Optional) Delete the persistent volumes **with their data** when the cluster is deleted. With `false`, a cluster that has some cannot be deleted. It has to be applied before the deletion. Default is `false`.
* `tags` - (Optional) A map of tags. Keys with `ovks:` are reserved.
* `network_provider_id` - (Optional) The ID of the external network provider in the engine, needed only if there are several. Changing this creates a new cluster.

A change of anything but `kubernetes_version`, `upgrade_trigger`, `ssh_authorized_keys`, `deletion_protection`, `delete_volumes` and
`tags` replaces the cluster with everything in it. `deletion_protection` keeps that from happening too.

With one VM in the control plane, the `max_size` of all node groups together is limited, to 10 unless the administrator of the service
has set another number.

If the creation fails, the next apply replaces the cluster. `deletion_protection` does not count for a cluster whose creation has failed.

## Upgrade

Another `kubernetes_version` upgrades the cluster in place, one minor version at a time. The plan fails for an older version, and for one
that is not the next. Try the new version on another cluster first: the way back is only the [restore of a backup](#backups).

The service makes a backup first. Then the control plane VM is and its data moves to the new one. The Kubernetes API does not answer for some minutes meanwhile, the
pods on the nodes go on. The node groups keep their version until they are [upgraded](kubernetes_node_group.md#upgrade), after the
cluster. With the ID of the template as `upgrade_trigger` of both, one apply does everything in this order, and also follows newer
images of the same version:

```hcl
locals {
  # both versions stay in the catalog until nothing uses the old one
  version = ovirt_kubernetes_version.v1_37
  image   = one([for i in local.version.images : i.template_id if i.os == "debian-13"])
}

resource "ovirt_kubernetes_cluster" "prod" {
  # ...
  os                 = "debian-13"
  kubernetes_version = local.version.version
  upgrade_trigger    = local.image
}

resource "ovirt_kubernetes_node_group" "web" {
  # ...
  kubernetes_cluster_id = ovirt_kubernetes_cluster.prod.id
  upgrade_trigger       = local.image
}
```

To upgrade to a newer image at a time of your choice, set `upgrade_trigger` to a text of your own instead, such as a date, and change it
then. Without a newer image, nothing happens. Removing it upgrades nothing. Adding it to a cluster that exists, as after an import,
counts as a change.

If the new VM does not come up, the apply ends with the reason the service gives. Put another image of the same version into the catalog
and change `upgrade_trigger`. If it is the backup that fails, see the documentation of the service.

## Backups

The service backs up all objects of the Kubernetes API by itself, but not the data on persistent volumes, see
[ovirt_kubernetes_backups](../data-sources/kubernetes_backups.md). The backups are deleted with the cluster. Making one at any other time
and the restore are actions of the service, in its UI or API, not of Terraform.

A restore also brings back the version of Kubernetes the cluster had. Set `kubernetes_version` to it before the next apply, or that
apply upgrades the cluster again.

## Attributes Reference

* `id` - The ID of the cluster
* `status` - `ACTIVE` or another state of the service
* `platform_version` - The release of Kubernetes, e.g. `1.37.5`
* `upgrade_available` - Whether the catalog has another image for the control plane
* `endpoint` - The URL of the Kubernetes API
* `certificate_authority_data` - The CA certificate of the cluster, PEM in base64
* `autoscaling_group_id` - The ID of the [autoscaling group](autoscaling_group.md) of the control plane
* `load_balancer_id` - The ID of the load balancer of the Kubernetes API
* `floating_ip_id` - The ID of the floating IP of the Kubernetes API
* `data_disk_id` - The ID of the disk with all data of the cluster. It outlives the VM of the control plane, only a restore brings another one

These objects belong to the service, do not change them or manage them with Terraform. For access to the cluster see
[ovirt_kubernetes_kubeconfig](../ephemeral-resources/kubernetes_kubeconfig.md).

## Timeouts

`create`, `update` and `delete` are 60 minutes by default.

## Import

```
$ terraform import ovirt_kubernetes_cluster.prod <id>
```
