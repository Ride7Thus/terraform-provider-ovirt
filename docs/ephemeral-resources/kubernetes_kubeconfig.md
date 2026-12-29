# Ephemeral: ovirt\_kubernetes\_kubeconfig

Issues a kubeconfig of an administrator of a [Kubernetes cluster](../resources/kubernetes_cluster.md). It is not written to the plan or to
the state.

Needs `ovirt-k8s-service` on the host of the engine, see the [provider configuration](../index.md#kubernetes). Ephemeral resources need Terraform 1.10 or OpenTofu 1.11.

## Example Usage

```hcl
ephemeral "ovirt_kubernetes_kubeconfig" "prod" {
  kubernetes_cluster_id = ovirt_kubernetes_cluster.prod.id
  ttl_hours             = 2
}

provider "kubernetes" {
  host                   = ephemeral.ovirt_kubernetes_kubeconfig.prod.host
  cluster_ca_certificate = ephemeral.ovirt_kubernetes_kubeconfig.prod.cluster_ca_certificate
  client_certificate     = ephemeral.ovirt_kubernetes_kubeconfig.prod.client_certificate
  client_key             = ephemeral.ovirt_kubernetes_kubeconfig.prod.client_key
}
```

Every plan and every apply issues a new certificate, and the events of the cluster tell so. A certificate cannot be taken back before it
expires, so set `ttl_hours` no longer than an apply takes.

## Argument Reference

* `kubernetes_cluster_id` - (Required) The ID of the Kubernetes cluster.
* `ttl_hours` - (Optional) The hours the certificate is valid, 1 to 168. Default is 24.

## Attributes Reference

* `kubeconfig` - The file itself
* `expires_at` - The time the certificate expires
* `host` - The URL of the Kubernetes API
* `cluster_ca_certificate` - The CA certificate of the cluster in PEM format
* `client_certificate` - The certificate in PEM format
* `client_key` - The key of the certificate in PEM format
