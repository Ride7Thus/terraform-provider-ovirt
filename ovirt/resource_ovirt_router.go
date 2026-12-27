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

func resourceOvirtRouter(c *providerContext) *schema.Resource {
	return &schema.Resource{
		Description:          "Connects subnets of OVN networks with each other and with an external network, see ovirt_router_interface.",
		CreateWithoutTimeout: withContext(c.resourceOvirtRouterCreate),
		ReadWithoutTimeout:   withContext(c.resourceOvirtRouterRead),
		UpdateWithoutTimeout: withContext(c.resourceOvirtRouterUpdate),
		DeleteWithoutTimeout: withContext(c.resourceOvirtRouterDelete),
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		CustomizeDiff: customdiff.All(
			c.requireExtendedNetwork("ovirt_router"),
			// The address belongs to the network, another one has another address.
			customdiff.IfValueChange("external_network_id",
				func(_ context.Context, o, n, _ interface{}) bool { return o != n },
				func(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
					if d.Id() == "" || !d.GetRawConfig().GetAttr("external_ip_address").IsNull() {
						return nil
					}
					return d.SetNewComputed("external_ip_address")
				}),
		),
		Schema: map[string]*schema.Schema{
			"name": {
				Type:     schema.TypeString,
				Required: true,
			},
			"description": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"external_network_id": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "ID of the ovirt_network with the default gateway of the router, it needs a subnet with a gateway",
			},
			"external_ip_address": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				RequiredWith: []string{"external_network_id"},
				ValidateFunc: validation.IsIPAddress,
				Description:  "Address of the router in the external network, any free one if not set",
			},
			"snat": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     true,
				Description: "Let the VMs reach the external network with the address of the router",
			},
			"route": {
				Type:     schema.TypeSet,
				Optional: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"cidr": {
							Type:         schema.TypeString,
							Required:     true,
							ValidateFunc: validation.IsCIDRNetwork(0, 128),
						},
						"next_hop": {
							Type:         schema.TypeString,
							Required:     true,
							ValidateFunc: validation.IsIPAddress,
						},
					},
				},
			},
			"network_provider_id": networkProviderIDSchema(),
		},
	}
}

func (c *providerContext) expandRouter(ctx context.Context, conn *ovirtsdk4.Connection, d *schema.ResourceData, providerID string) (sdn.Router, error) {
	router := sdn.Router{
		ID:          d.Id(),
		Name:        d.Get("name").(string),
		Description: d.Get("description").(string),
		ExternalIP:  d.Get("external_ip_address").(string),
		SNAT:        d.Get("snat").(bool),
	}
	for _, v := range d.Get("route").(*schema.Set).List() {
		route := v.(map[string]interface{})
		router.Routes = append(router.Routes, sdn.Route{CIDR: route["cidr"].(string), NextHop: route["next_hop"].(string)})
	}
	id := d.Get("external_network_id").(string)
	if id == "" {
		return router, nil
	}
	_, networkProviderID, network, err := c.ovnNetworkByID(ctx, conn, id)
	if err != nil {
		return router, err
	}
	if networkProviderID != providerID {
		return router, fmt.Errorf("network %s belongs to another network provider than router %s", network.Name, router.Name)
	}
	router.ExternalNetworkID = network.ID
	return router, nil
}

func (c *providerContext) resourceOvirtRouterCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	backend, providerID, err := c.networkBackend(ctx, conn, d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	request, err := c.expandRouter(ctx, conn, d, providerID)
	if err != nil {
		return err
	}
	router, err := backend.CreateRouter(ctx, request)
	if err != nil {
		return fmt.Errorf("failed to create router %s: %w", request.Name, err)
	}
	d.SetId(router.ID)
	d.Set("network_provider_id", providerID)
	return c.resourceOvirtRouterRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtRouterRead(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	backend, providerID, err := c.networkBackend(ctx, conn, d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	router, err := backend.Router(ctx, d.Id())
	if errors.Is(err, sdn.ErrNotFound) {
		d.SetId("")
		return nil
	}
	if err != nil {
		return err
	}
	networkID := ""
	// without a gateway there is nothing to say about SNAT
	snat := d.Get("snat").(bool) || d.Get("name").(string) == ""
	if router.ExternalNetworkID != "" {
		snat = router.SNAT
		networkID, err = engineNetworkID(ctx, conn, backend, providerID, router.ExternalNetworkID, d.Get("external_network_id").(string))
		if err != nil {
			return fmt.Errorf("external network of router %s: %w", router.Name, err)
		}
	}
	routes := make([]map[string]interface{}, 0, len(router.Routes))
	for _, route := range router.Routes {
		routes = append(routes, map[string]interface{}{"cidr": route.CIDR, "next_hop": route.NextHop})
	}
	d.Set("network_provider_id", providerID)
	d.Set("name", router.Name)
	d.Set("description", router.Description)
	d.Set("external_network_id", networkID)
	d.Set("external_ip_address", router.ExternalIP)
	d.Set("snat", snat)
	return d.Set("route", routes)
}

func (c *providerContext) resourceOvirtRouterUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	d.Partial(true)
	conn := meta.(*ovirtsdk4.Connection)
	backend, providerID, err := c.networkBackend(ctx, conn, d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	request, err := c.expandRouter(ctx, conn, d, providerID)
	if err != nil {
		return err
	}
	if _, err := backend.UpdateRouter(ctx, request); err != nil {
		return fmt.Errorf("failed to update router %s: %w", d.Id(), err)
	}
	d.Partial(false)
	return c.resourceOvirtRouterRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtRouterDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, _, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	if err := backend.DeleteRouter(ctx, d.Id()); err != nil && !errors.Is(err, sdn.ErrNotFound) {
		return fmt.Errorf("failed to delete router %s: %w", d.Id(), err)
	}
	return nil
}
