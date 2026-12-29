# Data Source: ovirt\_kubernetes\_versions

The [versions of Kubernetes](../resources/kubernetes_version.md) `ovirt-k8s-service` has.

Needs `ovirt-k8s-service` on the host of the engine, see the [provider configuration](../index.md#kubernetes).

## Example Usage

```hcl
data "ovirt_kubernetes_versions" "all" {}

locals {
  available = [for v in data.ovirt_kubernetes_versions.all.kubernetes_versions : v.version if v.status == "available"]
}
```

## Attributes Reference

`kubernetes_versions` is a list of the versions, empty if there are none, with these attributes:

* `version` - The minor version, e.g. `1.37`
* `status` - `available` or `deprecated`
* `default_os` - The operating system of clusters that set none
* `patch` - The release of Kubernetes in the image of `default_os`
* `template_id` - The ID of the template of `default_os`
* `images` - The images with their `os`, `patch` and `template_id`
