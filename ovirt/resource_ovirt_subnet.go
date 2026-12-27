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

func resourceOvirtSubnet(c *providerContext) *schema.Resource {
	return &schema.Resource{
		Description:          "The addresses of an OVN network, given to the VMs by DHCP.",
		CreateWithoutTimeout: withContext(c.resourceOvirtSubnetCreate),
		ReadWithoutTimeout:   withContext(c.resourceOvirtSubnetRead),
		UpdateWithoutTimeout: withContext(c.resourceOvirtSubnetUpdate),
		DeleteWithoutTimeout: withContext(c.resourceOvirtSubnetDelete),
		Importer: &schema.ResourceImporter{
			StateContext: func(_ context.Context, d *schema.ResourceData, _ interface{}) ([]*schema.ResourceData, error) {
				parts, err := parseResourceID(d.Id(), 2)
				if err != nil {
					return nil, fmt.Errorf("the ID must be <network id>:<subnet id>: %w", err)
				}
				d.SetId(parts[1])
				return []*schema.ResourceData{d}, d.Set("network_id", parts[0])
			},
		},
		CustomizeDiff: customdiff.All(
			c.requireExtendedNetwork("ovirt_subnet"),
			// OVN ignores a request to remove these.
			customdiff.ForceNewIfChange("gateway_ip", func(_ context.Context, o, n, _ interface{}) bool {
				return o.(string) != "" && n.(string) == ""
			}),
			customdiff.ForceNewIfChange("dns_servers", func(_ context.Context, o, n, _ interface{}) bool {
				return len(o.([]interface{})) > 0 && len(n.([]interface{})) == 0
			}),
		),
		Schema: map[string]*schema.Schema{
			"network_id": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "ID of the ovirt_network, an OVN network has at most one subnet",
			},
			"name": {
				Type:     schema.TypeString,
				Required: true,
			},
			"description": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"cidr": {
				Type:         schema.TypeString,
				Required:     true,
				ForceNew:     true,
				ValidateFunc: validation.IsCIDRNetwork(0, 128),
			},
			"gateway_ip": {
				Type:         schema.TypeString,
				Optional:     true,
				ValidateFunc: validation.IsIPAddress,
				Description:  "Default gateway of the VMs, none if not set",
			},
			"dns_servers": {
				Type:     schema.TypeList,
				Optional: true,
				Elem:     &schema.Schema{Type: schema.TypeString, ValidateFunc: validation.IsIPAddress},
			},
			"network_provider_id": {
				Type:     schema.TypeString,
				Computed: true,
			},
		},
	}
}

func expandSubnet(d *schema.ResourceData) sdn.Subnet {
	subnet := sdn.Subnet{
		ID:          d.Id(),
		Name:        d.Get("name").(string),
		Description: d.Get("description").(string),
		CIDR:        d.Get("cidr").(string),
		Gateway:     d.Get("gateway_ip").(string),
	}
	for _, server := range d.Get("dns_servers").([]interface{}) {
		subnet.DNSServers = append(subnet.DNSServers, server.(string))
	}
	return subnet
}

func (c *providerContext) resourceOvirtSubnetCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	resp, err := conn.SystemService().NetworksService().NetworkService(d.Get("network_id").(string)).Get().Send()
	if err != nil {
		return err
	}
	backend, providerID, network, err := c.ovnNetwork(ctx, conn, resp.MustNetwork())
	if err != nil {
		return err
	}
	request := expandSubnet(d)
	request.NetworkID = network.ID
	subnet, err := backend.CreateSubnet(ctx, request)
	if err != nil {
		return fmt.Errorf("failed to create subnet %s: %w", request.Name, err)
	}
	d.SetId(subnet.ID)
	d.Set("network_provider_id", providerID)
	return c.resourceOvirtSubnetRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtSubnetRead(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	providerID := d.Get("network_provider_id").(string)
	if providerID == "" {
		resp, err := conn.SystemService().NetworksService().NetworkService(d.Get("network_id").(string)).Get().Send()
		if err != nil {
			return err
		}
		if providerID = externalProviderID(resp.MustNetwork()); providerID == "" {
			return fmt.Errorf("network %s is not an OVN network", d.Get("network_id"))
		}
	}
	backend, providerID, err := c.networkBackend(ctx, conn, providerID)
	if err != nil {
		return err
	}
	subnet, err := backend.Subnet(ctx, d.Id())
	if errors.Is(err, sdn.ErrNotFound) {
		d.SetId("")
		return nil
	}
	if err != nil {
		return err
	}
	d.Set("network_provider_id", providerID)
	d.Set("name", subnet.Name)
	d.Set("description", subnet.Description)
	d.Set("cidr", subnet.CIDR)
	d.Set("gateway_ip", subnet.Gateway)
	return d.Set("dns_servers", subnet.DNSServers)
}

func (c *providerContext) resourceOvirtSubnetUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	d.Partial(true)
	backend, _, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	if _, err := backend.UpdateSubnet(ctx, expandSubnet(d)); err != nil {
		return fmt.Errorf("failed to update subnet %s: %w", d.Id(), err)
	}
	d.Partial(false)
	return c.resourceOvirtSubnetRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtSubnetDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, _, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	if err := backend.DeleteSubnet(ctx, d.Id()); err != nil && !errors.Is(err, sdn.ErrNotFound) {
		return fmt.Errorf("failed to delete subnet %s: %w", d.Id(), err)
	}
	return nil
}
