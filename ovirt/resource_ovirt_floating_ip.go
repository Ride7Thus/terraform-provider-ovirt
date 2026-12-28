package ovirt

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/customdiff"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
)

func resourceOvirtFloatingIP(c *providerContext) *schema.Resource {
	return &schema.Resource{
		Description:          "An address of an external network for a vNIC or a load balancer in an OVN network behind an ovirt_router.",
		CreateWithoutTimeout: withContext(c.resourceOvirtFloatingIPCreate),
		ReadWithoutTimeout:   withContext(c.resourceOvirtFloatingIPRead),
		UpdateWithoutTimeout: withContext(c.resourceOvirtFloatingIPUpdate),
		DeleteWithoutTimeout: withContext(c.resourceOvirtFloatingIPDelete),
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		CustomizeDiff: customdiff.All(
			c.requireExtendedNetwork("ovirt_floating_ip"),
			ifOtherNetwork("network_id", func(d *schema.ResourceDiff) error { return d.ForceNew("network_id") }),
		),
		Schema: map[string]*schema.Schema{
			"network_id": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "ID of the external ovirt_network, the one of external_network_id of the router",
			},
			"ip_address": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ForceNew:     true,
				ValidateFunc: validation.IsIPv4Address,
				Description:  "Any free address of the network if not set",
			},
			"description": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"vm_id": {
				Type:         schema.TypeString,
				Optional:     true,
				RequiredWith: []string{"nic_name"},
				Description:  "ID of the VM that gets the address, it is reserved if not set",
			},
			"nic_name": {
				Type:         schema.TypeString,
				Optional:     true,
				RequiredWith: []string{"vm_id"},
				Description:  "Name of the vNIC of the VM",
			},
			"nic_ip_address": {
				Type:         schema.TypeString,
				Optional:     true,
				RequiredWith: []string{"vm_id"},
				ValidateFunc: validation.IsIPv4Address,
				Description:  "Address of the vNIC, ip_address or one of secondary_ip_addresses, the first one if not set",
			},
			"load_balancer_id": {
				Type:          schema.TypeString,
				Optional:      true,
				ConflictsWith: []string{"vm_id"},
				Description:   "ID of the ovirt_load_balancer that gets the address",
			},
			"network_provider_id": {
				Type:     schema.TypeString,
				Computed: true,
			},
		},
	}
}

// floatingIPTarget returns the port of the configured target and its address. No port is
// an empty ID, the address is needed only if the port has several. A vNIC that was never
// in use gets its port now, the engine takes it at the start of the VM.
func (c *providerContext) floatingIPTarget(ctx context.Context, conn *ovirtsdk4.Connection, d *schema.ResourceData, providerID string) (portID, ip string, err error) {
	if id := d.Get("load_balancer_id").(string); id != "" {
		backend, _, err := c.networkBackend(ctx, conn, providerID)
		if err != nil {
			return "", "", err
		}
		balancer, err := backend.LoadBalancer(ctx, id)
		if err != nil {
			return "", "", fmt.Errorf("load balancer %s: %w", id, err)
		}
		return balancer.PortID, "", nil
	}
	vmID, name := d.Get("vm_id").(string), d.Get("nic_name").(string)
	if vmID == "" {
		return "", "", nil
	}
	ids, err := vmNICIDs(conn, vmID)
	if err != nil {
		return "", "", err
	}
	id, ok := ids[name]
	if !ok {
		return "", "", fmt.Errorf("VM %s has no vNIC %s", vmID, name)
	}
	n, err := c.findOVNNIC(ctx, conn, vmID, id)
	if err != nil {
		return "", "", err
	}
	if n.providerID != providerID {
		return "", "", fmt.Errorf("vNIC %s and the floating IP belong to different network providers", name)
	}
	port, err := n.backend.PortOfNIC(ctx, id)
	if errors.Is(err, sdn.ErrNotFound) {
		port, err = n.createPort(ctx, portSettings{})
	}
	if err != nil {
		return "", "", err
	}
	ip, err = addressForFloatingIP(port, d.Get("nic_ip_address").(string))
	if err != nil {
		return "", "", fmt.Errorf("vNIC %s: %w", name, err)
	}
	return port.ID, ip, nil
}

// addressForFloatingIP selects the first address by default. It is empty if there is no
// choice, versions of ovirt-provider-ovn before 1.5.0 refuse a selection.
func addressForFloatingIP(port *sdn.Port, configured string) (string, error) {
	switch {
	case configured != "" && configured != port.IP && !slices.Contains(port.SecondaryIPs, configured):
		return "", fmt.Errorf("it does not have the address %s", configured)
	case len(port.SecondaryIPs) == 0:
		return "", nil
	case configured == "":
		return port.IP, nil
	}
	return configured, nil
}

func (c *providerContext) resourceOvirtFloatingIPCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	backend, providerID, network, err := c.ovnNetworkByID(ctx, conn, d.Get("network_id").(string))
	if err != nil {
		return err
	}
	portID, portIP, err := c.floatingIPTarget(ctx, conn, d, providerID)
	if err != nil {
		return err
	}
	floatingIP, err := backend.CreateFloatingIP(ctx, sdn.FloatingIP{
		NetworkID:   network.ID,
		Description: d.Get("description").(string),
		IP:          d.Get("ip_address").(string),
		PortID:      portID,
		PortIP:      portIP,
	})
	if err != nil {
		return fmt.Errorf("failed to create a floating IP in network %s: %w", network.Name, err)
	}
	d.SetId(floatingIP.ID)
	d.Set("network_provider_id", providerID)
	return c.resourceOvirtFloatingIPRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtFloatingIPRead(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	backend, providerID, err := c.networkBackend(ctx, conn, d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	floatingIP, err := backend.FloatingIP(ctx, d.Id())
	if errors.Is(err, sdn.ErrNotFound) {
		d.SetId("")
		return nil
	}
	if err != nil {
		return err
	}
	networkID, err := engineNetworkID(ctx, conn, backend, providerID, floatingIP.NetworkID, d.Get("network_id").(string))
	if err != nil {
		return fmt.Errorf("network of floating IP %s: %w", floatingIP.IP, err)
	}
	if err := readFloatingIPTarget(ctx, conn, d, backend, floatingIP); err != nil {
		return err
	}
	d.Set("network_provider_id", providerID)
	d.Set("network_id", networkID)
	d.Set("ip_address", floatingIP.IP)
	return d.Set("description", floatingIP.Description)
}

// readFloatingIPTarget clears what does not have the address any more. The VM of another
// vNIC is not known: a port has only the ID of the vNIC.
func readFloatingIPTarget(ctx context.Context, conn *ovirtsdk4.Connection, d *schema.ResourceData, backend sdn.Backend, floatingIP *sdn.FloatingIP) error {
	vmID, balancerID := d.Get("vm_id").(string), d.Get("load_balancer_id").(string)
	if vmID == "" && balancerID == "" {
		return nil
	}
	attached := false
	switch {
	case floatingIP.PortID == "":
	case balancerID != "":
		balancer, err := backend.LoadBalancer(ctx, balancerID)
		if err != nil && !errors.Is(err, sdn.ErrNotFound) {
			return err
		}
		attached = err == nil && balancer.PortID == floatingIP.PortID
	default:
		ids, err := vmNICIDs(conn, vmID)
		if err != nil && !isNotFound(err) {
			return err
		}
		port, err := backend.PortOfNIC(ctx, ids[d.Get("nic_name").(string)])
		if err != nil && !errors.Is(err, sdn.ErrNotFound) {
			return err
		}
		if attached = err == nil && port.ID == floatingIP.PortID; attached {
			// the first address does not have to be configured
			if d.Get("nic_ip_address").(string) != "" || floatingIP.PortIP != port.IP {
				d.Set("nic_ip_address", floatingIP.PortIP)
			}
		}
	}
	if !attached {
		for _, key := range []string{"vm_id", "nic_name", "nic_ip_address", "load_balancer_id"} {
			d.Set(key, "")
		}
	}
	return nil
}

func (c *providerContext) resourceOvirtFloatingIPUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	d.Partial(true)
	conn := meta.(*ovirtsdk4.Connection)
	backend, providerID, err := c.networkBackend(ctx, conn, d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	portID, portIP, err := c.floatingIPTarget(ctx, conn, d, providerID)
	if err != nil {
		return err
	}
	if _, err := backend.UpdateFloatingIP(ctx, sdn.FloatingIP{ID: d.Id(), Description: d.Get("description").(string), PortID: portID, PortIP: portIP}); err != nil {
		return fmt.Errorf("failed to update floating IP %s: %w", d.Get("ip_address"), err)
	}
	d.Partial(false)
	return c.resourceOvirtFloatingIPRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtFloatingIPDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, _, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	if err := backend.DeleteFloatingIP(ctx, d.Id()); err != nil && !errors.Is(err, sdn.ErrNotFound) {
		return fmt.Errorf("failed to delete floating IP %s: %w", d.Get("ip_address"), err)
	}
	return nil
}
