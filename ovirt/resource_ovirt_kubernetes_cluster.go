package ovirt

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/customdiff"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
	"github.com/ovirt/terraform-provider-ovirt/internal/service"
)

func kubernetesNameSchema() *schema.Schema {
	return &schema.Schema{
		Type:     schema.TypeString,
		Required: true,
		ForceNew: true,
		ValidateFunc: validation.StringMatch(regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,38}[a-z0-9])?$`),
			"must be up to 40 lowercase letters, digits and '-', and start and end with a letter or a digit"),
	}
}

func kubernetesMinorVersionSchema() *schema.Schema {
	return &schema.Schema{
		Type:         schema.TypeString,
		Required:     true,
		ValidateFunc: validation.StringMatch(regexp.MustCompile(`^1\.(0|[1-9][0-9]{0,3})$`), "must be a minor version of Kubernetes, e.g. 1.37"),
	}
}

func kubernetesClusterFields() map[string]*schema.Schema {
	size := func(minimum, value int) *schema.Schema {
		return &schema.Schema{
			Type:         schema.TypeInt,
			Optional:     true,
			ForceNew:     true,
			Default:      value,
			ValidateFunc: validation.IntAtLeast(minimum),
		}
	}
	network := func(s schema.Schema) *schema.Schema {
		s.Type, s.ForceNew = schema.TypeString, true
		return &s
	}
	// the engine has the network once in each data center: only another one in OVN makes a new cluster
	external := network(schema.Schema{Required: true, Description: "ID of the external ovirt_network the address of the Kubernetes API is from"})
	external.ForceNew = false
	return map[string]*schema.Schema{
		"name":               kubernetesNameSchema(),
		"kubernetes_version": kubernetesMinorVersionSchema(),
		"os": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			ForceNew:    true,
			Description: "Operating system of the control plane, and of node groups that set none. The default one of the version if not set",
		},
		"control_plane": {
			Type:     schema.TypeList,
			Optional: true,
			Computed: true,
			ForceNew: true,
			MaxItems: 1,
			Elem: &schema.Resource{Schema: map[string]*schema.Schema{
				"replicas": {
					Type:         schema.TypeInt,
					Optional:     true,
					ForceNew:     true,
					Default:      1,
					ValidateFunc: validation.IntInSlice([]int{1, 3, 5}),
				},
				"cpu":          size(2, 2),
				"memory_gb":    size(2, 4),
				"disk_size_gb": size(1, 40),
			}},
		},
		"network": {
			Type:     schema.TypeList,
			Required: true,
			ForceNew: true,
			MaxItems: 1,
			Elem: &schema.Resource{Schema: map[string]*schema.Schema{
				"vnic_profile_id":     network(schema.Schema{Required: true, Description: "ID of the ovirt_vnic_profile of the nodes"}),
				"subnet_id":           network(schema.Schema{Required: true, Description: "ID of the ovirt_subnet of the nodes"}),
				"vip_subnet_id":       network(schema.Schema{Optional: true, Description: "ID of the ovirt_subnet of the load balancer, the one of the nodes if not set"}),
				"external_network_id": external,
				"pod_cidr":            network(schema.Schema{Optional: true, Default: "10.244.0.0/16", ValidateFunc: validation.IsCIDRNetwork(8, 24)}),
				"service_cidr":        network(schema.Schema{Optional: true, Default: "10.96.0.0/12", ValidateFunc: validation.IsCIDRNetwork(12, 28)}),
			}},
		},
		"ovirt_cluster_id": {
			Type:        schema.TypeString,
			Optional:    true,
			ForceNew:    true,
			Description: "ID of the ovirt_cluster of the VMs, the one of the template if not set",
		},
		"ssh_authorized_keys": {
			Type:     schema.TypeList,
			Optional: true,
			MaxItems: 50,
			Elem:     &schema.Schema{Type: schema.TypeString, ValidateFunc: validation.StringIsNotWhiteSpace},
		},
		"deletion_protection": {Type: schema.TypeBool, Optional: true, Default: false},
		"tags": {
			Type:     schema.TypeMap,
			Optional: true,
			Elem:     &schema.Schema{Type: schema.TypeString},
		},
	}
}

// kubernetesClusterAttributes are what the service tells about a cluster.
func kubernetesClusterAttributes() map[string]*schema.Schema {
	return mergeFields(
		computedFields(schema.TypeString, "status", "platform_version", "endpoint", "certificate_authority_data"),
		computedFields(schema.TypeBool, "upgrade_available"),
	)
}

// kubernetesClusterResources are the objects of a cluster in other services.
func kubernetesClusterResources() map[string]*schema.Schema {
	return computedFields(schema.TypeString, "autoscaling_group_id", "load_balancer_id", "floating_ip_id", "data_disk_id")
}

func resourceOvirtKubernetesCluster(c *providerContext) *schema.Resource {
	return &schema.Resource{
		Description:          "A Kubernetes cluster of ovirt-k8s-service.",
		CreateWithoutTimeout: withContext(c.resourceOvirtKubernetesClusterCreate),
		ReadWithoutTimeout:   withContext(c.resourceOvirtKubernetesClusterRead),
		UpdateWithoutTimeout: withContext(c.resourceOvirtKubernetesClusterUpdate),
		DeleteWithoutTimeout: withContext(c.resourceOvirtKubernetesClusterDelete),
		Importer:             importWith(map[string]interface{}{"delete_volumes": false}),
		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(60 * time.Minute),
			Update: schema.DefaultTimeout(60 * time.Minute),
			Delete: schema.DefaultTimeout(60 * time.Minute),
		},
		CustomizeDiff: customdiff.Sequence(c.requireExtendedNetwork("ovirt_kubernetes_cluster"), planKubernetesCluster),
		Schema: mergeFields(kubernetesClusterFields(), kubernetesClusterAttributes(), kubernetesClusterResources(), map[string]*schema.Schema{
			"network_provider_id": networkProviderIDSchema(),
			"upgrade_trigger":     upgradeTriggerSchema("Another value replaces the control plane by one of the image the catalog has now, for example the ID of its template"),
			"delete_volumes": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Delete the persistent volumes with their data when the cluster is deleted",
			},
		}),
	}
}

func upgradeTriggerSchema(description string) *schema.Schema {
	return &schema.Schema{Type: schema.TypeString, Optional: true, Description: description}
}

// triggersUpgrade tells whether upgrade_trigger asks for another image.
func triggersUpgrade(d interface {
	Get(string) interface{}
	HasChange(string) bool
}) bool {
	return d.HasChange("upgrade_trigger") && d.Get("upgrade_trigger").(string) != ""
}

// planUpgrade shows in the plan what another image changes.
func planUpgrade(d *schema.ResourceDiff, computed ...string) error {
	for _, key := range computed {
		if err := d.SetNewComputed(key); err != nil {
			return err
		}
	}
	return nil
}

// planKubernetesCluster refuses a version the cluster cannot get. To replace the cluster for it
// would delete everything in it.
func planKubernetesCluster(_ context.Context, d *schema.ResourceDiff, meta interface{}) error {
	const key, network = "kubernetes_version", "network.0.external_network_id"
	if d.Id() == "" {
		return nil
	}
	if other, err := getsOtherNetwork(d, network, meta); err != nil {
		return err
	} else if other {
		return d.ForceNew(network)
	}
	known := d.NewValueKnown(key)
	newVersion := !known || d.HasChange(key)
	if !newVersion && d.NewValueKnown("upgrade_trigger") && !triggersUpgrade(d) {
		return nil
	}
	fields := mergeFields(kubernetesClusterFields(), map[string]*schema.Schema{"network_provider_id": networkProviderIDSchema()})
	if known && newVersion && !replaces(d, "", fields) {
		before, after := d.GetChange(key)
		switch step := kubernetesMinor(after) - kubernetesMinor(before); {
		case step < 0:
			return fmt.Errorf("%s: the cluster has %s, only the restore of a backup brings it back to %s", key, before, after)
		case step > 1:
			return fmt.Errorf("%s: the cluster has %s, take the versions up to %s one at a time", key, before, after)
		}
	}
	return planUpgrade(d, "platform_version", "upgrade_available")
}

// replaces tells whether a change of one of the fields makes a new object.
func replaces(d *schema.ResourceDiff, prefix string, fields map[string]*schema.Schema) bool {
	for key, field := range fields {
		if isBlock(field) {
			if replaces(d, prefix+key+".0.", field.Elem.(*schema.Resource).Schema) {
				return true
			}
		} else if field.ForceNew && d.HasChange(prefix+key) {
			return true
		}
	}
	return false
}

// kubernetesMinor is the 37 of 1.37.
func kubernetesMinor(version interface{}) int {
	_, text, _ := strings.Cut(version.(string), ".")
	minor, _ := strconv.Atoi(text)
	return minor
}

func (c *providerContext) resourceOvirtKubernetesClusterCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	request := configuredFields(d, kubernetesClusterFields())
	// the service knows networks by their ID in OVN
	_, providerID, external, err := c.ovnNetworkByID(ctx, meta.(*ovirtsdk4.Connection), d.Get("network.0.external_network_id").(string))
	if err != nil {
		return fmt.Errorf("external_network_id: %w", err)
	}
	if configured := d.Get("network_provider_id").(string); configured != "" && configured != providerID {
		return fmt.Errorf("external_network_id: network %s belongs to another network provider", external.Name)
	}
	request["network"].(service.Fields)["external_network_id"] = external.ID
	cluster, err := c.kubernetes.Create(ctx, request, "clusters")
	if err != nil {
		return err
	}
	d.SetId(cluster["id"].(string))
	d.Set("network_provider_id", providerID)
	if err := c.waitForKubernetesCluster(ctx, d.Id(), d.Timeout(schema.TimeoutCreate)); err != nil {
		return err
	}
	return c.resourceOvirtKubernetesClusterRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtKubernetesClusterRead(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	cluster, err := c.kubernetes.Get(ctx, "clusters", d.Id())
	if errors.Is(err, service.ErrNotFound) || err == nil && cluster["status"] == "DELETING" {
		d.SetId("")
		return nil
	}
	if err != nil {
		return err
	}
	if err := c.setEngineNetwork(ctx, d, meta.(*ovirtsdk4.Connection), cluster); err != nil {
		return err
	}
	if err := setFields(d, mergeFields(kubernetesClusterFields(), kubernetesClusterAttributes()), cluster); err != nil {
		return err
	}
	resources, _ := cluster["resources"].(map[string]interface{})
	return setFields(d, kubernetesClusterResources(), resources)
}

// setEngineNetwork replaces the ID of the external network in OVN with the one in the engine.
// If the network cannot be found any more, the one in the state stays: another one would
// replace a cluster that works.
func (c *providerContext) setEngineNetwork(ctx context.Context, d *schema.ResourceData, conn *ovirtsdk4.Connection, cluster service.Object) error {
	backend, providerID, err := c.networkBackend(ctx, conn, d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	network, _ := cluster["network"].(map[string]interface{})
	ovnID, _ := network["external_network_id"].(string)
	current := d.Get("network.0.external_network_id").(string)
	id, err := engineNetworkID(ctx, conn, backend, providerID, ovnID, current)
	if err != nil && !errors.Is(err, sdn.ErrNotFound) {
		return fmt.Errorf("external network of Kubernetes cluster %s: %w", d.Id(), err)
	}
	if id == "" {
		id = current
	}
	if network != nil {
		network["external_network_id"] = id
	}
	return d.Set("network_provider_id", providerID)
}

func (c *providerContext) resourceOvirtKubernetesClusterUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	d.Partial(true)
	changes := changedFields(d, kubernetesClusterFields())
	version, newVersion := changes["kubernetes_version"]
	delete(changes, "kubernetes_version")
	// it is the same one, in another data center
	delete(changes, "network")
	// delete_volumes alone is nothing for the service
	if len(changes) > 0 {
		if _, err := c.kubernetes.Update(ctx, changes, "clusters", d.Id()); err != nil {
			return err
		}
	}
	upgrade := newVersion || triggersUpgrade(d)
	if upgrade {
		request := service.Fields{}
		if newVersion {
			request["kubernetes_version"] = version
		}
		// without another image in the catalog, the service does nothing
		if _, err := c.kubernetes.Create(ctx, request, "clusters", d.Id(), "upgrade"); err != nil {
			return fmt.Errorf("failed to upgrade Kubernetes cluster %s: %w", d.Id(), err)
		}
	}
	// what follows is no longer about the configuration of the cluster
	d.Partial(false)
	if upgrade {
		if err := c.waitForKubernetesCluster(ctx, d.Id(), d.Timeout(schema.TimeoutUpdate)); err != nil {
			return err
		}
	}
	return c.resourceOvirtKubernetesClusterRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtKubernetesClusterDelete(ctx context.Context, d *schema.ResourceData, _ interface{}) error {
	remove := func() error {
		var query url.Values
		if d.Get("delete_volumes").(bool) {
			query = url.Values{"delete_volumes": {"true"}}
		}
		return c.kubernetes.DeleteWith(ctx, query, "clusters", d.Id())
	}
	err := remove()
	var answer *service.Error
	if errors.As(err, &answer) && answer.Status == http.StatusConflict {
		// A cluster that could not be created has nothing to protect. It is replaced as a
		// whole, so there would be no way to turn the protection off before.
		cluster, readErr := c.kubernetes.Get(ctx, "clusters", d.Id())
		if readErr == nil && cluster["status"] == "FAILED" && cluster["deletion_protection"] == true {
			if _, err := c.kubernetes.Update(ctx, service.Fields{"deletion_protection": false}, "clusters", d.Id()); err != nil {
				return err
			}
			err = remove()
		}
	}
	if errors.Is(err, service.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return c.waitUntilGone(ctx, fmt.Sprintf("Kubernetes cluster %s", d.Id()), d.Timeout(schema.TimeoutDelete), func() (bool, error) {
		_, err := c.kubernetes.Get(ctx, "clusters", d.Id())
		if errors.Is(err, service.ErrNotFound) {
			return true, nil
		}
		return false, err
	})
}

func (c *providerContext) waitForKubernetesCluster(ctx context.Context, id string, timeout time.Duration) error {
	last := ""
	wait := &retry.StateChangeConf{
		Pending: []string{"CREATING", "UPDATING"},
		Target:  []string{"ACTIVE"},
		Refresh: func() (interface{}, string, error) {
			cluster, err := c.kubernetes.Get(ctx, "clusters", id)
			if err != nil {
				return nil, "", err
			}
			last = kubernetesStep(cluster)
			status, _ := cluster["status"].(string)
			if status == "FAILED" {
				return cluster, status, fmt.Errorf("it is %s: %s", status, statusReason(cluster))
			}
			if reason, _ := cluster["status_reason"].(string); last == "" && reason != "" {
				last = ", last reason: " + reason
			}
			return cluster, status, nil
		},
		Timeout:    timeout,
		MinTimeout: 10 * time.Second,
	}
	if _, err := wait.WaitForStateContext(ctx); err != nil {
		return fmt.Errorf("error waiting for Kubernetes cluster %s: %w%s", id, err, last)
	}
	return nil
}

func statusReason(object service.Object) string {
	if reason, _ := object["status_reason"].(string); reason != "" {
		return reason
	}
	return "the service gives no reason"
}

// kubernetesStep tells what the creation of a cluster is at.
func kubernetesStep(cluster service.Object) string {
	steps, _ := cluster["progress"].([]interface{})
	for _, item := range steps {
		step, _ := item.(map[string]interface{})
		if state := step["state"]; state == "Running" || state == "Failed" {
			message, _ := step["message"].(string)
			if message != "" {
				message = ": " + message
			}
			return fmt.Sprintf(", step %v%s", step["step"], message)
		}
	}
	return ""
}
