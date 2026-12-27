package ovirt

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
)

func resourceOvirtRouterInterface(c *providerContext) *schema.Resource {
	return &schema.Resource{
		Description:          "Makes an ovirt_router the gateway of an ovirt_subnet.",
		CreateWithoutTimeout: withContext(c.resourceOvirtRouterInterfaceCreate),
		ReadWithoutTimeout:   withContext(c.resourceOvirtRouterInterfaceRead),
		DeleteWithoutTimeout: withContext(c.resourceOvirtRouterInterfaceDelete),
		Importer: &schema.ResourceImporter{
			StateContext: func(_ context.Context, d *schema.ResourceData, _ interface{}) ([]*schema.ResourceData, error) {
				parts, err := parseResourceID(d.Id(), 2)
				if err != nil {
					return nil, fmt.Errorf("the ID must be <router id>:<subnet id>: %w", err)
				}
				d.Set("router_id", parts[0])
				return []*schema.ResourceData{d}, d.Set("subnet_id", parts[1])
			},
		},
		CustomizeDiff: c.requireExtendedNetwork("ovirt_router_interface"),
		Schema: map[string]*schema.Schema{
			"router_id": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"subnet_id": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "ID of the ovirt_subnet, the router takes the address gateway_ip there",
			},
			"ip_address": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"network_provider_id": networkProviderIDSchema(),
		},
	}
}

func (c *providerContext) resourceOvirtRouterInterfaceCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, providerID, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	routerID, subnetID := d.Get("router_id").(string), d.Get("subnet_id").(string)
	if _, err := backend.AddRouterInterface(ctx, routerID, subnetID); err != nil {
		return fmt.Errorf("failed to connect subnet %s to router %s: %w", subnetID, routerID, err)
	}
	d.SetId(routerID + ":" + subnetID)
	d.Set("network_provider_id", providerID)
	return c.resourceOvirtRouterInterfaceRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtRouterInterfaceRead(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, providerID, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	found, err := backend.RouterInterface(ctx, d.Get("router_id").(string), d.Get("subnet_id").(string))
	if errors.Is(err, sdn.ErrNotFound) {
		d.SetId("")
		return nil
	}
	if err != nil {
		return err
	}
	d.Set("network_provider_id", providerID)
	return d.Set("ip_address", found.IP)
}

func (c *providerContext) resourceOvirtRouterInterfaceDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, _, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	err = backend.RemoveRouterInterface(ctx, d.Get("router_id").(string), d.Get("subnet_id").(string))
	if err != nil && !errors.Is(err, sdn.ErrNotFound) {
		return fmt.Errorf("failed to disconnect subnet %s from router %s: %w", d.Get("subnet_id"), d.Get("router_id"), err)
	}
	return nil
}
