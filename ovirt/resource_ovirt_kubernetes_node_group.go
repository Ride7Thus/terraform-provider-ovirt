package ovirt

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"

	"github.com/ovirt/terraform-provider-ovirt/internal/service"
)

func kubernetesClusterIDSchema() *schema.Schema {
	return &schema.Schema{
		Type:         schema.TypeString,
		Required:     true,
		ForceNew:     true,
		ValidateFunc: validation.StringIsNotEmpty,
		Description:  "ID of the ovirt_kubernetes_cluster",
	}
}

func kubernetesNodeGroupFields() map[string]*schema.Schema {
	size := func(description string) *schema.Schema {
		return &schema.Schema{Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntAtLeast(1), Description: description}
	}
	return map[string]*schema.Schema{
		"name": kubernetesNameSchema(),
		"os": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			ForceNew:    true,
			Description: "Operating system of the nodes, the one of the Kubernetes cluster if not set",
		},
		"cpu":          size("vCPUs of a node. A change replaces the nodes one after another"),
		"memory_gb":    size("Memory of a node. A change replaces the nodes one after another"),
		"disk_size_gb": size("Disk of a node. A change replaces the nodes one after another"),
		"autoscaling": {
			Type:        schema.TypeBool,
			Optional:    true,
			Default:     false,
			Description: "The number of nodes follows the pods, from min_size to max_size",
		},
		"labels": {
			Type:        schema.TypeMap,
			Optional:    true,
			Elem:        &schema.Schema{Type: schema.TypeString},
			Description: "Labels of the Kubernetes nodes",
		},
		"taints": {
			Type:     schema.TypeSet,
			Optional: true,
			MaxItems: 50,
			Elem: &schema.Resource{Schema: map[string]*schema.Schema{
				"key":   {Type: schema.TypeString, Required: true, ValidateFunc: validation.StringIsNotEmpty},
				"value": {Type: schema.TypeString, Optional: true},
				"effect": {
					Type:         schema.TypeString,
					Required:     true,
					ValidateFunc: validation.StringInSlice([]string{"NoSchedule", "PreferNoSchedule", "NoExecute"}, false),
				},
			}},
		},
		"ovirt_cluster_id": {
			Type:        schema.TypeString,
			Optional:    true,
			ForceNew:    true,
			Description: "ID of the ovirt_cluster of the VMs, the one of the Kubernetes cluster if not set",
		},
		"vnic_profile_id": {
			Type:        schema.TypeString,
			Optional:    true,
			ForceNew:    true,
			Description: "ID of the ovirt_vnic_profile of the nodes, the one of the Kubernetes cluster if not set",
		},
	}
}

// kubernetesScalingFields are an object of their own in the API.
func kubernetesScalingFields() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"min_size": {Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntAtLeast(0)},
		"max_size": {Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntAtLeast(1)},
		"desired_size": {
			Type:         schema.TypeInt,
			Optional:     true,
			Computed:     true,
			ValidateFunc: validation.IntAtLeast(0),
			DiffSuppressFunc: func(_, _, _ string, d *schema.ResourceData) bool {
				return d.Id() != "" && staysAutoscaled(d)
			},
			Description: "Number of nodes. If it is not set, a new group has min_size, and later it stays as it is",
		},
	}
}

// staysAutoscaled tells that only the service sets desired_size, and refuses another one. It
// takes one together with a change of autoscaling.
func staysAutoscaled(d interface {
	GetChange(string) (interface{}, interface{})
}) bool {
	before, after := d.GetChange("autoscaling")
	return before == true && after == true
}

func kubernetesNodeGroupAttributes() map[string]*schema.Schema {
	return mergeFields(
		computedFields(schema.TypeString, "status", "autoscaling_group_id", "kubernetes_version", "platform_version"),
		computedFields(schema.TypeBool, "upgrade_available"),
	)
}

func resourceOvirtKubernetesNodeGroup(c *providerContext) *schema.Resource {
	return &schema.Resource{
		Description:          "Worker nodes of a Kubernetes cluster of ovirt-k8s-service.",
		CreateWithoutTimeout: withContext(c.resourceOvirtKubernetesNodeGroupCreate),
		ReadWithoutTimeout:   withContext(c.resourceOvirtKubernetesNodeGroupRead),
		UpdateWithoutTimeout: withContext(c.resourceOvirtKubernetesNodeGroupUpdate),
		DeleteWithoutTimeout: withContext(c.resourceOvirtKubernetesNodeGroupDelete),
		Importer:             importWith(map[string]interface{}{"force_delete": false}),
		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(30 * time.Minute),
			Update: schema.DefaultTimeout(60 * time.Minute),
			Delete: schema.DefaultTimeout(30 * time.Minute),
		},
		CustomizeDiff: func(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
			desired := "desired_size"
			if d.Id() != "" && staysAutoscaled(d) {
				// the service moves it into new limits
				desired = ""
			}
			if err := planSizes(d, desired); err != nil {
				return err
			}
			return planNodeGroupUpgrade(d)
		},
		Schema: mergeFields(kubernetesNodeGroupFields(), kubernetesScalingFields(), kubernetesNodeGroupAttributes(), map[string]*schema.Schema{
			"kubernetes_cluster_id": kubernetesClusterIDSchema(),
			"upgrade_trigger": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "Another value replaces the nodes by ones of the image the catalog has now, for example the ID of its template",
			},
			"force_delete": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Delete the VMs at once, without draining the nodes",
			},
		}),
	}
}

// planNodeGroupUpgrade shows in the plan that the nodes get another image.
func planNodeGroupUpgrade(d *schema.ResourceDiff) error {
	const key = "upgrade_trigger"
	if d.Id() == "" || d.NewValueKnown(key) && (!d.HasChange(key) || d.Get(key).(string) == "") {
		return nil
	}
	for _, computed := range []string{"platform_version", "upgrade_available"} {
		if err := d.SetNewComputed(computed); err != nil {
			return err
		}
	}
	return nil
}

func (c *providerContext) resourceOvirtKubernetesNodeGroupCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	request := configuredFields(d, kubernetesNodeGroupFields())
	request["scaling"] = service.Fields{
		"min_size":     d.Get("min_size"),
		"max_size":     d.Get("max_size"),
		"desired_size": sizeInRange(d, "desired_size"),
	}
	group, err := c.kubernetes.Create(ctx, request, "clusters", d.Get("kubernetes_cluster_id").(string), "node-groups")
	if err != nil {
		return err
	}
	d.SetId(group["id"].(string))
	if err := c.waitForNodeGroup(ctx, d.Id(), d.Timeout(schema.TimeoutCreate)); err != nil {
		return err
	}
	return c.resourceOvirtKubernetesNodeGroupRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtKubernetesNodeGroupRead(ctx context.Context, d *schema.ResourceData, _ interface{}) error {
	group, err := c.kubernetes.Get(ctx, "node-groups", d.Id())
	if errors.Is(err, service.ErrNotFound) || err == nil && group["status"] == "DELETING" {
		d.SetId("")
		return nil
	}
	if err != nil {
		return err
	}
	if err := d.Set("kubernetes_cluster_id", group["cluster_id"]); err != nil {
		return err
	}
	if err := setFields(d, mergeFields(kubernetesNodeGroupFields(), kubernetesNodeGroupAttributes()), group); err != nil {
		return err
	}
	scaling, _ := group["scaling"].(map[string]interface{})
	return setFields(d, kubernetesScalingFields(), scaling)
}

func (c *providerContext) resourceOvirtKubernetesNodeGroupUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	d.Partial(true)
	changes := changedFields(d, kubernetesNodeGroupFields())
	// only what has changed: something else may change the number of nodes meanwhile
	scaling := changedFields(d, kubernetesScalingFields())
	if desired := sizeInRange(d, "desired_size"); desired != d.Get("desired_size").(int) && !staysAutoscaled(d) {
		scaling["desired_size"] = desired
	}
	if len(scaling) > 0 {
		changes["scaling"] = scaling
	}
	if len(changes) > 0 {
		if _, err := c.kubernetes.Update(ctx, changes, "node-groups", d.Id()); err != nil {
			return err
		}
	}
	// without another image in the catalog, the service does nothing
	upgrade := d.HasChange("upgrade_trigger") && d.Get("upgrade_trigger").(string) != ""
	if upgrade {
		if _, err := c.kubernetes.Create(ctx, nil, "node-groups", d.Id(), "upgrade"); err != nil {
			return fmt.Errorf("failed to upgrade node group %s: %w", d.Id(), err)
		}
	}
	// what follows is no longer about the configuration of the group
	d.Partial(false)
	if len(changes) > 0 || upgrade {
		if err := c.waitForNodeGroup(ctx, d.Id(), d.Timeout(schema.TimeoutUpdate)); err != nil {
			return err
		}
	}
	return c.resourceOvirtKubernetesNodeGroupRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtKubernetesNodeGroupDelete(ctx context.Context, d *schema.ResourceData, _ interface{}) error {
	var query url.Values
	if d.Get("force_delete").(bool) {
		query = url.Values{"force": {"true"}}
	}
	err := c.kubernetes.DeleteWith(ctx, query, "node-groups", d.Id())
	if errors.Is(err, service.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return c.waitUntilGone(ctx, fmt.Sprintf("node group %s", d.Id()), d.Timeout(schema.TimeoutDelete), func() (bool, error) {
		_, err := c.kubernetes.Get(ctx, "node-groups", d.Id())
		if errors.Is(err, service.ErrNotFound) {
			return true, nil
		}
		return false, err
	})
}

// waitForNodeGroup waits until all nodes are ready. A group that is DEGRADED may recover, so
// that is not the end.
func (c *providerContext) waitForNodeGroup(ctx context.Context, id string, timeout time.Duration) error {
	last := ""
	wait := &retry.StateChangeConf{
		Pending: []string{"CREATING", "UPDATING", "DEGRADED", "SCALING"},
		Target:  []string{"ACTIVE"},
		Refresh: func() (interface{}, string, error) {
			group, err := c.kubernetes.Get(ctx, "node-groups", id)
			if err != nil {
				return nil, "", err
			}
			last = ""
			if reason, _ := group["status_reason"].(string); reason != "" {
				last = ", last reason: " + reason
			}
			status, _ := group["status"].(string)
			ready, _ := group["nodes_ready"].(float64)
			scaling, _ := group["scaling"].(map[string]interface{})
			desired, _ := scaling["desired_size"].(float64)
			switch {
			case status == "FAILED":
				last = ""
				return group, status, fmt.Errorf("it is %s: %s", status, statusReason(group))
			case status == "ACTIVE" && ready < desired:
				// the service has not seen the new size yet
				return group, "SCALING", nil
			}
			return group, status, nil
		},
		Timeout:    timeout,
		MinTimeout: 10 * time.Second,
	}
	if _, err := wait.WaitForStateContext(ctx); err != nil {
		return fmt.Errorf("error waiting for the nodes of node group %s: %w%s", id, err, last)
	}
	return nil
}
