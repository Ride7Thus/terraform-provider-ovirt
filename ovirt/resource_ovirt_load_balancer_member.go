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

func resourceOvirtLoadBalancerMember(c *providerContext) *schema.Resource {
	return &schema.Resource{
		Description:          "A server that gets connections of an ovirt_load_balancer_listener.",
		CreateWithoutTimeout: withContext(c.resourceOvirtLoadBalancerMemberCreate),
		ReadWithoutTimeout:   withContext(c.resourceOvirtLoadBalancerMemberRead),
		UpdateWithoutTimeout: withContext(c.resourceOvirtLoadBalancerMemberUpdate),
		DeleteWithoutTimeout: withContext(c.resourceOvirtLoadBalancerMemberDelete),
		Importer: &schema.ResourceImporter{
			StateContext: func(_ context.Context, d *schema.ResourceData, _ interface{}) ([]*schema.ResourceData, error) {
				parts, err := parseResourceID(d.Id(), 2)
				if err != nil {
					return nil, fmt.Errorf("the ID must be <listener id>:<member id>: %w", err)
				}
				d.SetId(parts[1])
				return []*schema.ResourceData{d}, d.Set("listener_id", parts[0])
			},
		},
		CustomizeDiff: c.requireExtendedNetwork("ovirt_load_balancer_member"),
		Schema: map[string]*schema.Schema{
			"listener_id": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "ID of the ovirt_load_balancer_listener",
			},
			"name": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"ip_address": {
				Type:         schema.TypeString,
				Required:     true,
				ForceNew:     true,
				ValidateFunc: validation.IsIPAddress,
				Description:  "Address of a VM, best one that is fixed with ip_address of its vNIC",
			},
			"port": {
				Type:         schema.TypeInt,
				Required:     true,
				ForceNew:     true,
				ValidateFunc: validation.IsPortNumber,
			},
			"subnet_id": {
				Type:        schema.TypeString,
				Optional:    true,
				Computed:    true,
				ForceNew:    true,
				Description: "ID of the ovirt_subnet with the address, the first one that contains it if not set",
			},
			"enabled": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     true,
				Description: "Pass connections to the member",
			},
			"network_provider_id": networkProviderIDSchema(),
		},
	}
}

func expandLoadBalancerMember(d *schema.ResourceData) sdn.Member {
	return sdn.Member{
		ID:         d.Id(),
		ListenerID: d.Get("listener_id").(string),
		Name:       d.Get("name").(string),
		Address:    d.Get("ip_address").(string),
		Port:       d.Get("port").(int),
		SubnetID:   d.Get("subnet_id").(string),
		Enabled:    d.Get("enabled").(bool),
	}
}

func (c *providerContext) resourceOvirtLoadBalancerMemberCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, providerID, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	member, err := backend.CreateMember(ctx, expandLoadBalancerMember(d))
	if err != nil {
		return fmt.Errorf("failed to create load balancer member: %w", err)
	}
	d.SetId(member.ID)
	d.Set("network_provider_id", providerID)
	return c.resourceOvirtLoadBalancerMemberRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtLoadBalancerMemberRead(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, providerID, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	member, err := backend.Member(ctx, d.Get("listener_id").(string), d.Id())
	if errors.Is(err, sdn.ErrNotFound) {
		d.SetId("")
		return nil
	}
	if err != nil {
		return err
	}
	d.Set("network_provider_id", providerID)
	d.Set("name", member.Name)
	d.Set("ip_address", member.Address)
	d.Set("port", member.Port)
	d.Set("subnet_id", member.SubnetID)
	return d.Set("enabled", member.Enabled)
}

func (c *providerContext) resourceOvirtLoadBalancerMemberUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	d.Partial(true)
	backend, _, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	if _, err := backend.UpdateMember(ctx, expandLoadBalancerMember(d)); err != nil {
		return fmt.Errorf("failed to update load balancer member %s: %w", d.Id(), err)
	}
	d.Partial(false)
	return c.resourceOvirtLoadBalancerMemberRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtLoadBalancerMemberDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, _, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	if err := backend.DeleteMember(ctx, d.Get("listener_id").(string), d.Id()); err != nil && !errors.Is(err, sdn.ErrNotFound) {
		return fmt.Errorf("failed to delete load balancer member %s: %w", d.Id(), err)
	}
	return nil
}
