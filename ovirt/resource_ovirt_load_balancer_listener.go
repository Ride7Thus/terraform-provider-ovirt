package ovirt

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/customdiff"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
)

func resourceOvirtLoadBalancerListener(c *providerContext) *schema.Resource {
	return &schema.Resource{
		Description:          "A port of an ovirt_load_balancer, its connections go to the ovirt_load_balancer_member resources.",
		CreateWithoutTimeout: withContext(c.resourceOvirtLoadBalancerListenerCreate),
		ReadWithoutTimeout:   withContext(c.resourceOvirtLoadBalancerListenerRead),
		UpdateWithoutTimeout: withContext(c.resourceOvirtLoadBalancerListenerUpdate),
		DeleteWithoutTimeout: withContext(c.resourceOvirtLoadBalancerListenerDelete),
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		CustomizeDiff: customdiff.All(
			c.requireExtendedNetwork("ovirt_load_balancer_listener"),
			func(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
				check := expandHealthCheck(d.Get("health_check"))
				if check == nil {
					return nil
				}
				if d.Get("protocol").(string) == sdn.SCTP {
					return errors.New("a listener for sctp can not have a health_check")
				}
				if check.Timeout > check.Interval {
					return errors.New("timeout of health_check must not be greater than interval")
				}
				return nil
			},
		),
		Schema: map[string]*schema.Schema{
			"load_balancer_id": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "ID of the ovirt_load_balancer",
			},
			"name": {
				Type:     schema.TypeString,
				Required: true,
			},
			"description": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"protocol": {
				Type:         schema.TypeString,
				Required:     true,
				ForceNew:     true,
				ValidateFunc: validation.StringInSlice([]string{sdn.TCP, sdn.UDP, sdn.SCTP}, false),
			},
			"port": {
				Type:         schema.TypeInt,
				Required:     true,
				ForceNew:     true,
				ValidateFunc: validation.IsPortNumber,
			},
			"health_check": {
				Type:        schema.TypeList,
				Optional:    true,
				MaxItems:    1,
				Description: "Connect to the members, only those that answer get connections. Not for sctp",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"interval": {
							Type:         schema.TypeInt,
							Optional:     true,
							Default:      5,
							ValidateFunc: validation.IntAtLeast(1),
							Description:  "Seconds between two checks of a member",
						},
						"timeout": {
							Type:         schema.TypeInt,
							Optional:     true,
							Default:      3,
							ValidateFunc: validation.IntAtLeast(1),
							Description:  "Seconds to wait for an answer, at most interval",
						},
						"healthy_threshold": {
							Type:         schema.TypeInt,
							Optional:     true,
							Default:      2,
							ValidateFunc: validation.IntBetween(1, 10),
							Description:  "Good checks in a row until a member gets connections",
						},
						"unhealthy_threshold": {
							Type:         schema.TypeInt,
							Optional:     true,
							Default:      3,
							ValidateFunc: validation.IntBetween(1, 10),
							Description:  "Failed checks in a row until it gets none",
						},
					},
				},
			},
			"network_provider_id": networkProviderIDSchema(),
		},
	}
}

// expandHealthCheck returns nil if there is none. An empty block has the defaults.
func expandHealthCheck(value interface{}) *sdn.HealthCheck {
	list := value.([]interface{})
	if len(list) == 0 {
		return nil
	}
	check, ok := list[0].(map[string]interface{})
	if !ok {
		return nil
	}
	return &sdn.HealthCheck{
		Interval:  check["interval"].(int),
		Timeout:   check["timeout"].(int),
		Healthy:   check["healthy_threshold"].(int),
		Unhealthy: check["unhealthy_threshold"].(int),
	}
}

func flattenHealthCheck(check *sdn.HealthCheck) []map[string]interface{} {
	if check == nil {
		return nil
	}
	return []map[string]interface{}{{
		"interval":            check.Interval,
		"timeout":             check.Timeout,
		"healthy_threshold":   check.Healthy,
		"unhealthy_threshold": check.Unhealthy,
	}}
}

func expandLoadBalancerListener(d *schema.ResourceData) sdn.Listener {
	return sdn.Listener{
		ID:             d.Id(),
		LoadBalancerID: d.Get("load_balancer_id").(string),
		Name:           d.Get("name").(string),
		Description:    d.Get("description").(string),
		Protocol:       d.Get("protocol").(string),
		Port:           d.Get("port").(int),
		HealthCheck:    expandHealthCheck(d.Get("health_check")),
	}
}

func (c *providerContext) resourceOvirtLoadBalancerListenerCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, providerID, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	listener, err := backend.CreateListener(ctx, expandLoadBalancerListener(d))
	if err != nil {
		return fmt.Errorf("failed to create load balancer listener: %w", err)
	}
	d.SetId(listener.ID)
	d.Set("network_provider_id", providerID)
	return c.resourceOvirtLoadBalancerListenerRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtLoadBalancerListenerRead(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, providerID, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	listener, err := backend.Listener(ctx, d.Id())
	if errors.Is(err, sdn.ErrNotFound) {
		d.SetId("")
		return nil
	}
	if err != nil {
		return err
	}
	d.Set("network_provider_id", providerID)
	d.Set("load_balancer_id", listener.LoadBalancerID)
	d.Set("name", listener.Name)
	d.Set("description", listener.Description)
	d.Set("protocol", listener.Protocol)
	d.Set("port", listener.Port)
	return d.Set("health_check", flattenHealthCheck(listener.HealthCheck))
}

func (c *providerContext) resourceOvirtLoadBalancerListenerUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	d.Partial(true)
	backend, _, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	if _, err := backend.UpdateListener(ctx, expandLoadBalancerListener(d)); err != nil {
		return fmt.Errorf("failed to update load balancer listener %s: %w", d.Id(), err)
	}
	d.Partial(false)
	return c.resourceOvirtLoadBalancerListenerRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtLoadBalancerListenerDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, _, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	if err := backend.DeleteListener(ctx, d.Id()); err != nil && !errors.Is(err, sdn.ErrNotFound) {
		return fmt.Errorf("failed to delete load balancer listener %s: %w", d.Id(), err)
	}
	return nil
}
