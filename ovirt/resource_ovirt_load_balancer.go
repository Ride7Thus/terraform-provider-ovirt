package ovirt

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
)

func resourceOvirtLoadBalancer(c *providerContext) *schema.Resource {
	return &schema.Resource{
		Description:          "An address in an OVN network that distributes connections, see ovirt_load_balancer_listener.",
		CreateWithoutTimeout: withContext(c.resourceOvirtLoadBalancerCreate),
		ReadWithoutTimeout:   withContext(c.resourceOvirtLoadBalancerRead),
		UpdateWithoutTimeout: withContext(c.resourceOvirtLoadBalancerUpdate),
		DeleteWithoutTimeout: withContext(c.resourceOvirtLoadBalancerDelete),
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		CustomizeDiff: c.requireExtendedNetwork("ovirt_load_balancer"),
		Schema: map[string]*schema.Schema{
			"name": {
				Type:     schema.TypeString,
				Required: true,
			},
			"description": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"subnet_id": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "ID of the ovirt_subnet the address is in",
			},
			"ip_address": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ForceNew:     true,
				ValidateFunc: validation.IsIPAddress,
				Description:  "Any free address of the subnet if not set",
			},
			"network_provider_id": networkProviderIDSchema(),
		},
	}
}

func expandLoadBalancer(d *schema.ResourceData) sdn.LoadBalancer {
	return sdn.LoadBalancer{
		ID:          d.Id(),
		Name:        d.Get("name").(string),
		Description: d.Get("description").(string),
		SubnetID:    d.Get("subnet_id").(string),
		IP:          d.Get("ip_address").(string),
	}
}

func (c *providerContext) resourceOvirtLoadBalancerCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, providerID, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	balancer, err := backend.CreateLoadBalancer(ctx, expandLoadBalancer(d))
	if err != nil {
		return fmt.Errorf("failed to create load balancer: %w", err)
	}
	d.SetId(balancer.ID)
	d.Set("network_provider_id", providerID)
	return c.resourceOvirtLoadBalancerRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtLoadBalancerRead(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, providerID, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	balancer, err := backend.LoadBalancer(ctx, d.Id())
	if errors.Is(err, sdn.ErrNotFound) {
		d.SetId("")
		return nil
	}
	if err != nil {
		return err
	}
	d.Set("network_provider_id", providerID)
	d.Set("name", balancer.Name)
	d.Set("description", balancer.Description)
	d.Set("subnet_id", balancer.SubnetID)
	return d.Set("ip_address", balancer.IP)
}

func (c *providerContext) resourceOvirtLoadBalancerUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	d.Partial(true)
	backend, _, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	if _, err := backend.UpdateLoadBalancer(ctx, expandLoadBalancer(d)); err != nil {
		return fmt.Errorf("failed to update load balancer %s: %w", d.Id(), err)
	}
	d.Partial(false)
	return c.resourceOvirtLoadBalancerRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtLoadBalancerDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, _, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	if err := backend.DeleteLoadBalancer(ctx, d.Id()); err != nil && !errors.Is(err, sdn.ErrNotFound) {
		return fmt.Errorf("failed to delete load balancer %s: %w", d.Id(), err)
	}
	return nil
}
