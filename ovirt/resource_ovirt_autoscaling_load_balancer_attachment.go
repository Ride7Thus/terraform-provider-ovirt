package ovirt

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/autoscaling"
	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
)

func resourceOvirtAutoscalingLoadBalancerAttachment(c *providerContext) *schema.Resource {
	return &schema.Resource{
		Description:          "Makes the instances of an ovirt_autoscaling_group members of an ovirt_load_balancer_listener.",
		CreateWithoutTimeout: c.resourceOvirtAutoscalingLoadBalancerAttachmentCreate,
		ReadWithoutTimeout:   withContext(c.resourceOvirtAutoscalingLoadBalancerAttachmentRead),
		UpdateWithoutTimeout: withContext(c.resourceOvirtAutoscalingLoadBalancerAttachmentUpdate),
		DeleteWithoutTimeout: withContext(c.resourceOvirtAutoscalingLoadBalancerAttachmentDelete),
		Importer:             &schema.ResourceImporter{StateContext: c.importAutoscalingLoadBalancerAttachment},
		Timeouts: &schema.ResourceTimeout{
			Delete: schema.DefaultTimeout(90 * time.Minute),
		},
		CustomizeDiff: c.requireExtendedNetwork("ovirt_autoscaling_load_balancer_attachment"),
		Schema: map[string]*schema.Schema{
			"autoscaling_group_id": autoscalingGroupIDSchema(),
			"listener_id": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "ID of the ovirt_load_balancer_listener",
			},
			"port": {
				Type:         schema.TypeInt,
				Required:     true,
				ForceNew:     true,
				ValidateFunc: validation.IsPortNumber,
				Description:  "Port of the instances",
			},
			"subnet_id": {
				Type:        schema.TypeString,
				Optional:    true,
				Computed:    true,
				ForceNew:    true,
				Description: "ID of the ovirt_subnet of the instances, the one of the load balancer if not set",
			},
			"deregistration_delay": {
				Type:         schema.TypeInt,
				Optional:     true,
				Default:      300,
				ValidateFunc: validation.IntBetween(0, 3600),
				Description:  "Seconds a leaving instance gets no new connections before it is removed",
			},
			"network_provider_id": networkProviderIDSchema(),
		},
	}
}

func (c *providerContext) resourceOvirtAutoscalingLoadBalancerAttachmentCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	backend, providerID, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return diag.FromErr(err)
	}
	pool, err := backend.PoolID(ctx, d.Get("listener_id").(string))
	if err != nil {
		return diag.FromErr(err)
	}
	request := autoscaling.Fields{
		"pool_id":              pool,
		"protocol_port":        d.Get("port"),
		"deregistration_delay": d.Get("deregistration_delay"),
	}
	if subnet := d.Get("subnet_id").(string); subnet != "" {
		request["subnet_id"] = subnet
	}
	attachment, err := c.autoscaling.Create(ctx, request, "groups", d.Get("autoscaling_group_id").(string), "load-balancers")
	if err != nil {
		return diag.FromErr(err)
	}
	d.SetId(attachment["id"].(string))
	d.Set("network_provider_id", providerID)
	return append(serviceWarnings(attachment["warnings"]),
		diag.FromErr(c.resourceOvirtAutoscalingLoadBalancerAttachmentRead(ctx, d, meta))...)
}

// groupAttachment returns nil if the group does not have it, or does not exist.
func (c *providerContext) groupAttachment(ctx context.Context, groupID string, match func(attachment autoscaling.Object) bool) (autoscaling.Object, error) {
	attachments, err := c.autoscaling.List(ctx, "groups", groupID, "load-balancers")
	if err != nil && !errors.Is(err, autoscaling.ErrNotFound) {
		return nil, err
	}
	for _, attachment := range attachments {
		if match(attachment) {
			return attachment, nil
		}
	}
	return nil, nil
}

func (c *providerContext) resourceOvirtAutoscalingLoadBalancerAttachmentRead(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, providerID, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	attachment, err := c.groupAttachment(ctx, d.Get("autoscaling_group_id").(string), func(attachment autoscaling.Object) bool {
		return attachment["id"] == d.Id() && attachment["state"] != "Removing"
	})
	if err != nil {
		return err
	}
	if attachment == nil {
		d.SetId("")
		return nil
	}
	pool, err := backend.PoolID(ctx, d.Get("listener_id").(string))
	if err != nil && !errors.Is(err, sdn.ErrNotFound) {
		return err
	}
	if pool != attachment["pool_id"] {
		// the listener is gone, or is another one now
		d.Set("listener_id", "")
	}
	d.Set("network_provider_id", providerID)
	d.Set("port", attachment["protocol_port"])
	d.Set("subnet_id", attachment["subnet_id"])
	d.Set("deregistration_delay", attachment["deregistration_delay"])
	return nil
}

func (c *providerContext) resourceOvirtAutoscalingLoadBalancerAttachmentUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	d.Partial(true)
	_, err := c.autoscaling.Update(ctx, autoscaling.Fields{"deregistration_delay": d.Get("deregistration_delay")},
		"load-balancer-attachments", d.Id())
	if err != nil {
		return err
	}
	d.Partial(false)
	return c.resourceOvirtAutoscalingLoadBalancerAttachmentRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtAutoscalingLoadBalancerAttachmentDelete(ctx context.Context, d *schema.ResourceData, _ interface{}) error {
	err := c.autoscaling.Delete(ctx, "load-balancer-attachments", d.Id())
	if errors.Is(err, autoscaling.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	// Open connections go on for deregistration_delay. The listener must not be deleted
	// before that.
	return c.waitUntilGone(ctx, fmt.Sprintf("load balancer attachment %s", d.Id()), d.Timeout(schema.TimeoutDelete), func() (bool, error) {
		attachment, err := c.groupAttachment(ctx, d.Get("autoscaling_group_id").(string), func(attachment autoscaling.Object) bool {
			return attachment["id"] == d.Id()
		})
		return attachment == nil && err == nil, err
	})
}

// importAutoscalingLoadBalancerAttachment takes <group id>:<listener id>:<port>, the ID in
// the service is hardly known to anybody.
func (c *providerContext) importAutoscalingLoadBalancerAttachment(ctx context.Context, d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
	parts, err := parseResourceID(d.Id(), 3)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(parts[2])
	if err != nil {
		return nil, fmt.Errorf("invalid port in %s", d.Id())
	}
	backend, _, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), "")
	if err != nil {
		return nil, err
	}
	pool, err := backend.PoolID(ctx, parts[1])
	if err != nil {
		return nil, err
	}
	attachment, err := c.groupAttachment(ctx, parts[0], func(attachment autoscaling.Object) bool {
		return attachment["pool_id"] == pool && attachment["protocol_port"] == float64(port)
	})
	if err != nil {
		return nil, err
	}
	if attachment == nil {
		return nil, fmt.Errorf("autoscaling group %s has no attachment to port %d of listener %s", parts[0], port, parts[1])
	}
	d.SetId(attachment["id"].(string))
	d.Set("autoscaling_group_id", parts[0])
	d.Set("listener_id", parts[1])
	return []*schema.ResourceData{d}, nil
}
