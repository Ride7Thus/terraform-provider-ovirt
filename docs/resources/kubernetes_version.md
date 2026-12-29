# ovirt\_kubernetes\_version

Manages a version of Kubernetes in the catalog of `ovirt-k8s-service`: the templates its nodes are made from.

Needs `ovirt-k8s-service` on the host of the engine, see the [provider configuration](../index.md#kubernetes).

## Example Usage

```hcl
resource "ovirt_kubernetes_version" "v1_37" {
  version    = "1.37"
  default_os = "debian-13"

  images {
    os          = "debian-13"
    patch       = "1.37.5"
    template_id = var.debian_template_id
  }
  images {
    os          = "rocky-9"
    patch       = "1.37.5"
    template_id = var.rocky_template_id
  }
}
```

## Argument Reference

* `version` - (Required) The minor version, e.g. `1.37`, one the service supports. Changing this creates a new version.
* `default_os` - (Required) The operating system of clusters that set none, one of `images`.
* `images` - (Required) An image, can be repeated for other operating systems.
  * `os` - (Required) The operating system, e.g. `debian-13`.
  * `patch` - (Required) The release of Kubernetes in the template, e.g. `1.37.5`.
  * `template_id` - (Required) The ID of the template, built as `ovirt-k8s-service` describes it.
* `status` - (Optional) `available` or `deprecated`: no new clusters, those there are keep working. Default is `available`.

Another template is for new clusters and node groups. Those there are stay as they are until the [cluster](kubernetes_cluster.md#upgrade)
or the [node group](kubernetes_node_group.md#upgrade) is upgraded. For the next version of a cluster, add another resource and keep the
one it uses until everything is upgraded. A version cannot be removed while a cluster uses it, nor an image while a cluster or a node
group does.

## Attributes Reference

* `id` - The version

## Import

```
$ terraform import ovirt_kubernetes_version.v1_37 1.37
```
