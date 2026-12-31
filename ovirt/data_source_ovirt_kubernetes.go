package ovirt

import (
	"context"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/ovirt/terraform-provider-ovirt/internal/service"
)

func dataSourceOvirtKubernetesClusters(c *providerContext) *schema.Resource {
	return serviceDataSource(func() *service.Client { return c.kubernetes }, "kubernetes_clusters", "clusters",
		"Kubernetes clusters of ovirt-k8s-service.", mergeFields(
			computedFields(schema.TypeString, "id", "name", "status_reason", "kubernetes_version", "os", "ovirt_cluster_id"),
			kubernetesClusterAttributes(),
			map[string]*schema.Schema{"tags": {Type: schema.TypeMap, Computed: true, Elem: &schema.Schema{Type: schema.TypeString}}},
		))
}

// kubernetesList is a data source with everything of a list, which may be empty.
func kubernetesList(c *providerContext, name, description string, arguments, attributes map[string]*schema.Schema,
	path func(d *schema.ResourceData) []string) *schema.Resource {
	keys := make([]string, 0, len(arguments))
	for key := range arguments {
		keys = append(keys, key)
	}
	return &schema.Resource{
		Description: description,
		ReadWithoutTimeout: withContext(func(ctx context.Context, d *schema.ResourceData, _ interface{}) error {
			objects, err := c.kubernetes.List(ctx, path(d)...)
			if err != nil {
				return err
			}
			found := make([]map[string]interface{}, 0, len(objects))
			for _, object := range objects {
				found = append(found, flattenAttributes(attributes, object))
			}
			d.SetId(dataSourceID(d, keys...))
			return d.Set(name, found)
		}),
		Schema: mergeFields(arguments, map[string]*schema.Schema{name: computedList(attributes)}),
	}
}

func dataSourceOvirtKubernetesVersions(c *providerContext) *schema.Resource {
	return kubernetesList(c, "kubernetes_versions", "Kubernetes versions ovirt-k8s-service creates clusters of.", nil, mergeFields(
		computedFields(schema.TypeString, "version", "status", "default_os", "patch", "template_id"),
		map[string]*schema.Schema{"images": computedList(computedFields(schema.TypeString, "os", "patch", "template_id"))},
	), func(*schema.ResourceData) []string { return []string{"kubernetes-versions"} })
}

func dataSourceOvirtKubernetesBackups(c *providerContext) *schema.Resource {
	return kubernetesList(c, "backups", "The backups of a Kubernetes cluster of ovirt-k8s-service, the newest first.",
		map[string]*schema.Schema{"kubernetes_cluster_id": {Type: schema.TypeString, Required: true}},
		mergeFields(
			computedFields(schema.TypeString, "id", "status", "status_reason", "reason", "kubernetes_version", "platform_version",
				"user", "created_at", "finished_at"),
			computedFields(schema.TypeInt, "size_bytes"),
		), func(d *schema.ResourceData) []string {
			return []string{"clusters", d.Get("kubernetes_cluster_id").(string), "backups"}
		})
}

func dataSourceOvirtKubernetesNodes(c *providerContext) *schema.Resource {
	return kubernetesList(c, "nodes", "The nodes of a Kubernetes cluster of ovirt-k8s-service.",
		map[string]*schema.Schema{"kubernetes_cluster_id": {Type: schema.TypeString, Required: true}},
		mergeFields(
			computedFields(schema.TypeString, "vm_id", "name", "role", "node_group_id", "lifecycle_state", "bootstrap_state",
				"bootstrap_message", "kubelet_version", "internal_ip"),
			computedFields(schema.TypeBool, "kubernetes_ready"),
		), func(d *schema.ResourceData) []string {
			return []string{"clusters", d.Get("kubernetes_cluster_id").(string), "nodes"}
		})
}
