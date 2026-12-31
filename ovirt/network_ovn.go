package ovirt

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
)

// An OVN network exists twice: at the network provider and, imported from there, in
// the engine. The ID of the resource is the one in the engine, vNIC profiles need it.
// The engine does not tell the ID at the network provider, but both have one name.

func ovnNetworkSchema() *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeList,
		Optional:    true,
		ForceNew:    true,
		MaxItems:    1,
		Description: "Creates the network in OVN, not as a network of the hosts. Needs legacy_network = false",
		Elem: &schema.Resource{
			Schema: map[string]*schema.Schema{
				"network_provider_id": networkProviderIDSchema(),
				"port_security": {
					Type:        schema.TypeBool,
					Optional:    true,
					Default:     true,
					Description: "Apply security groups and refuse foreign MAC addresses",
				},
				"metadata": {
					Type:        schema.TypeBool,
					Optional:    true,
					Default:     false,
					Description: "Metadata service at 169.254.169.254, needs ovirt-ovn-metadata-agent on the hosts",
				},
				"physical_network": {
					Type:        schema.TypeString,
					Optional:    true,
					Description: "Name of the physical network the hosts connect this network to",
				},
				"vlan_id": {
					Type:         schema.TypeInt,
					Optional:     true,
					RequiredWith: []string{"ovn.0.physical_network"},
					Description:  "VLAN in the physical network",
				},
				"id": {
					Type:        schema.TypeString,
					Computed:    true,
					Description: "ID of the network in OVN",
				},
			},
		},
	}
}

func isOVNNetwork(d *schema.ResourceData) bool {
	return len(d.Get("ovn").([]interface{})) > 0
}

func expandOVNNetwork(d *schema.ResourceData) sdn.Network {
	return sdn.Network{
		ID:              d.Get("ovn.0.id").(string),
		Name:            d.Get("name").(string),
		Description:     d.Get("description").(string),
		MTU:             d.Get("mtu").(int),
		PortSecurity:    d.Get("ovn.0.port_security").(bool),
		Metadata:        d.Get("ovn.0.metadata").(bool),
		PhysicalNetwork: d.Get("ovn.0.physical_network").(string),
		VLAN:            d.Get("ovn.0.vlan_id").(int),
	}
}

func setOVNNetwork(d *schema.ResourceData, providerID string, network *sdn.Network) error {
	return d.Set("ovn", []map[string]interface{}{{
		"network_provider_id": providerID,
		"port_security":       network.PortSecurity,
		"metadata":            network.Metadata,
		"physical_network":    network.PhysicalNetwork,
		"vlan_id":             network.VLAN,
		"id":                  network.ID,
	}})
}

func (c *providerContext) createOVNNetwork(ctx context.Context, d *schema.ResourceData, conn *ovirtsdk4.Connection) error {
	backend, providerID, err := c.networkBackend(ctx, conn, d.Get("ovn.0.network_provider_id").(string))
	if err != nil {
		return err
	}
	name, datacenterID := d.Get("name").(string), d.Get("datacenter_id").(string)

	// The name is all that connects both networks, so it has to be unique.
	existing, err := backend.NetworksByName(ctx, name)
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		return fmt.Errorf("OVN has a network %s already, import it from the engine or choose another name", name)
	}
	network, err := backend.CreateNetwork(ctx, expandOVNNetwork(d))
	if err != nil {
		return fmt.Errorf("failed to create network %s in OVN: %w", name, err)
	}

	engineNetwork, err := importOVNNetwork(ctx, conn, providerID, network, datacenterID)
	if err != nil {
		// without the network in the engine there is no ID for the state
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if cleanupErr := backend.DeleteNetwork(cleanupCtx, network.ID); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("network %s stays in OVN: %w", network.ID, cleanupErr))
		}
		return err
	}
	d.SetId(engineNetwork.MustId())
	if err := setOVNNetwork(d, providerID, network); err != nil {
		return err
	}

	// what the import does not take over
	_, err = conn.SystemService().NetworksService().NetworkService(d.Id()).Update().
		Network(ovirtsdk4.NewNetworkBuilder().
			Description(network.Description).
			Mtu(int64(network.MTU)).
			MustBuild()).
		Send()
	if err != nil {
		return fmt.Errorf("failed to update the imported network %s: %w", name, err)
	}
	if err := updateNetworkClusters(conn, d); err != nil {
		return err
	}
	return c.resourceOvirtNetworkRead(ctx, d, conn)
}

// importOVNNetwork makes the network known to the engine. The synchronization of the
// engine can do the same at any moment, then its result is taken.
func importOVNNetwork(ctx context.Context, conn *ovirtsdk4.Connection, providerID string, network *sdn.Network, datacenterID string) (*ovirtsdk4.Network, error) {
	var found *ovirtsdk4.Network
	err := retry.RetryContext(ctx, 30*time.Second, func() *retry.RetryError {
		_, importErr := conn.SystemService().OpenstackNetworkProvidersService().ProviderService(providerID).
			NetworksService().NetworkService(network.ID).Import().
			DataCenter(ovirtsdk4.NewDataCenterBuilder().Id(datacenterID).MustBuild()).
			Send()
		var err error
		found, err = findExternalNetwork(conn, providerID, network.Name, datacenterID)
		switch {
		case err != nil:
			return retry.NonRetryableError(err)
		case found != nil:
			return nil
		case importErr != nil:
			return retry.RetryableError(fmt.Errorf("failed to import network %s to the engine: %w", network.Name, importErr))
		}
		return retry.RetryableError(fmt.Errorf("network %s is not in the engine after the import", network.Name))
	})
	return found, err
}

func findExternalNetwork(conn *ovirtsdk4.Connection, providerID, name, datacenterID string) (*ovirtsdk4.Network, error) {
	resp, err := conn.SystemService().DataCentersService().DataCenterService(datacenterID).NetworksService().List().Send()
	if err != nil {
		return nil, err
	}
	for _, network := range resp.MustNetworks().Slice() {
		if network.MustName() == name && externalProviderID(network) == providerID {
			return network, nil
		}
	}
	return nil, nil
}

// externalProviderID is empty for a network of the hosts.
func externalProviderID(network *ovirtsdk4.Network) string {
	if provider, ok := network.ExternalProvider(); ok {
		id, _ := provider.Id()
		return id
	}
	return ""
}

func (c *providerContext) readOVNNetwork(ctx context.Context, d *schema.ResourceData, conn *ovirtsdk4.Connection) error {
	backend, providerID, err := c.networkBackend(ctx, conn, d.Get("ovn.0.network_provider_id").(string))
	if err != nil {
		return err
	}
	network, err := backend.Network(ctx, d.Get("ovn.0.id").(string))
	if errors.Is(err, sdn.ErrNotFound) {
		log.Printf("[WARN] Network %s is in the engine, but not in OVN any more", d.Id())
		d.SetId("")
		return nil
	}
	if err != nil {
		return err
	}
	d.Set("name", network.Name)
	d.Set("description", network.Description)
	if d.Get("mtu").(int) != 0 {
		d.Set("mtu", network.MTU)
	}
	return setOVNNetwork(d, providerID, network)
}

func (c *providerContext) updateOVNNetwork(ctx context.Context, d *schema.ResourceData, conn *ovirtsdk4.Connection) error {
	backend, _, err := c.networkBackend(ctx, conn, d.Get("ovn.0.network_provider_id").(string))
	if err != nil {
		return err
	}
	if _, err := backend.UpdateNetwork(ctx, expandOVNNetwork(d)); err != nil {
		return fmt.Errorf("failed to update network %s in OVN: %w", d.Get("name"), err)
	}
	return nil
}

// deleteOVNNetwork asks the engine first, it refuses to remove a network in use. The
// other way round it would disconnect the VMs at its next synchronization. That also
// applies to the copies the synchronization has made in other data centers.
func (c *providerContext) deleteOVNNetwork(ctx context.Context, d *schema.ResourceData, conn *ovirtsdk4.Connection) error {
	backend, providerID, err := c.networkBackend(ctx, conn, d.Get("ovn.0.network_provider_id").(string))
	if err != nil {
		return err
	}
	name := d.Get("name").(string)
	copies, err := findExternalNetworks(conn, providerID, name)
	if err != nil {
		return err
	}
	for _, id := range copies {
		if id == d.Id() {
			continue
		}
		if err := removeEngineNetwork(conn, id); err != nil {
			return fmt.Errorf("network %s is in another data center too, failed to remove it there: %w", name, err)
		}
	}
	if err := removeEngineNetwork(conn, d.Id()); err != nil {
		return err
	}
	if err := backend.DeleteNetwork(ctx, d.Get("ovn.0.id").(string)); err != nil && !errors.Is(err, sdn.ErrNotFound) {
		return fmt.Errorf("failed to delete network %s in OVN: %w", d.Get("name"), err)
	}
	return nil
}

func (c *providerContext) resourceOvirtNetworkImport(ctx context.Context, d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
	if c.networks.legacy {
		return []*schema.ResourceData{d}, nil
	}
	conn := meta.(*ovirtsdk4.Connection)
	resp, err := conn.SystemService().NetworksService().NetworkService(d.Id()).Get().Send()
	if err != nil {
		return nil, err
	}
	if externalProviderID(resp.MustNetwork()) == "" {
		return []*schema.ResourceData{d}, nil
	}
	_, providerID, network, err := c.ovnNetwork(ctx, conn, resp.MustNetwork())
	if err != nil {
		return nil, err
	}
	d.Set("mtu", network.MTU)
	return []*schema.ResourceData{d}, setOVNNetwork(d, providerID, network)
}

// ovnNetwork finds the network of the engine at its network provider.
func (c *providerContext) ovnNetwork(ctx context.Context, conn *ovirtsdk4.Connection, engineNetwork *ovirtsdk4.Network) (sdn.Backend, string, *sdn.Network, error) {
	name := engineNetwork.MustName()
	providerID := externalProviderID(engineNetwork)
	if providerID == "" {
		return nil, "", nil, fmt.Errorf("network %s is not an OVN network", name)
	}
	backend, providerID, err := c.networkBackend(ctx, conn, providerID)
	if err != nil {
		return nil, "", nil, err
	}
	networks, err := backend.NetworksByName(ctx, name)
	if err != nil {
		return nil, "", nil, err
	}
	if len(networks) != 1 {
		return nil, "", nil, fmt.Errorf("OVN has %d networks with the name %s, need exactly one", len(networks), name)
	}
	return backend, providerID, &networks[0], nil
}

// ovnNetworkByID is ovnNetwork for the ID in the engine.
func (c *providerContext) ovnNetworkByID(ctx context.Context, conn *ovirtsdk4.Connection, id string) (sdn.Backend, string, *sdn.Network, error) {
	resp, err := conn.SystemService().NetworksService().NetworkService(id).Get().Send()
	if err != nil {
		return nil, "", nil, fmt.Errorf("network %s: %w", id, err)
	}
	return c.ovnNetwork(ctx, conn, resp.MustNetwork())
}

// engineNetworkID is the way back. A network can be in several data centers, then it
// prefers the current ID. It is empty if the engine does not know the network.
func engineNetworkID(ctx context.Context, conn *ovirtsdk4.Connection, backend sdn.Backend, providerID, ovnID, current string) (string, error) {
	network, err := backend.Network(ctx, ovnID)
	if err != nil {
		return "", err
	}
	ids, err := findExternalNetworks(conn, providerID, network.Name)
	if err != nil || len(ids) == 0 {
		return "", err
	}
	if slices.Contains(ids, current) {
		return current, nil
	}
	return ids[0], nil
}

// isOtherNetwork tells if a change from one network of the engine to another one also
// changes the network in OVN. It does not between the copies in several data centers.
func isOtherNetwork(conn *ovirtsdk4.Connection, before, after string) (bool, error) {
	if before == after {
		return false, nil
	}
	if before == "" || after == "" {
		return true, nil
	}
	var networks [2]*ovirtsdk4.Network
	for i, id := range []string{before, after} {
		resp, err := conn.SystemService().NetworksService().NetworkService(id).Get().Send()
		if isNotFound(err) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		networks[i] = resp.MustNetwork()
	}
	provider := externalProviderID(networks[0])
	return provider == "" || provider != externalProviderID(networks[1]) || networks[0].MustName() != networks[1].MustName(), nil
}

// ifOtherNetwork calls f if the network in OVN changes in a resource that exists.
func ifOtherNetwork(key string, f func(d *schema.ResourceDiff) error) schema.CustomizeDiffFunc {
	return func(_ context.Context, d *schema.ResourceDiff, meta interface{}) error {
		other, err := getsOtherNetwork(d, key, meta)
		if err != nil || !other {
			return err
		}
		return f(d)
	}
}

func getsOtherNetwork(d *schema.ResourceDiff, key string, meta interface{}) (bool, error) {
	if d.Id() == "" || !d.HasChange(key) {
		return false, nil
	}
	if !d.NewValueKnown(key) {
		return true, nil
	}
	before, after := d.GetChange(key)
	return isOtherNetwork(meta.(*ovirtsdk4.Connection), before.(string), after.(string))
}

// findExternalNetworks returns the IDs of the network in all data centers.
func findExternalNetworks(conn *ovirtsdk4.Connection, providerID, name string) ([]string, error) {
	resp, err := conn.SystemService().NetworksService().List().Send()
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, network := range resp.MustNetworks().Slice() {
		if network.MustName() == name && externalProviderID(network) == providerID {
			ids = append(ids, network.MustId())
		}
	}
	return ids, nil
}

// updateNetworkClusters attaches the network to the added clusters and detaches it
// from the removed ones. Other clusters are not touched: the engine attaches OVN
// networks to clusters by itself.
func updateNetworkClusters(conn *ovirtsdk4.Connection, d *schema.ResourceData) error {
	if !d.HasChange("cluster_ids") {
		return nil
	}
	o, n := d.GetChange("cluster_ids")
	before, after := o.(*schema.Set), n.(*schema.Set)
	for _, id := range after.Difference(before).List() {
		networks := conn.SystemService().ClustersService().ClusterService(id.(string)).NetworksService()
		attached, err := clusterHasNetwork(networks, d.Id())
		if err != nil {
			return err
		}
		if attached {
			continue
		}
		_, err = networks.Add().
			Network(ovirtsdk4.NewNetworkBuilder().Id(d.Id()).Required(false).MustBuild()).
			Send()
		if err != nil {
			return fmt.Errorf("failed to attach network %s to cluster %s: %w", d.Id(), id, err)
		}
	}
	for _, id := range before.Difference(after).List() {
		_, err := conn.SystemService().ClustersService().ClusterService(id.(string)).
			NetworksService().NetworkService(d.Id()).Remove().Send()
		if err != nil && !isNotFound(err) {
			return fmt.Errorf("failed to detach network %s from cluster %s: %w", d.Id(), id, err)
		}
	}
	return nil
}

func clusterHasNetwork(networks *ovirtsdk4.ClusterNetworksService, id string) (bool, error) {
	resp, err := networks.List().Send()
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(resp.MustNetworks().Slice(), func(network *ovirtsdk4.Network) bool {
		return network.MustId() == id
	}), nil
}

func readNetworkClusters(conn *ovirtsdk4.Connection, d *schema.ResourceData) error {
	configured := expandStringSet(d, "cluster_ids")
	if len(configured) == 0 {
		return nil
	}
	var attached []string
	for _, id := range configured {
		ok, err := clusterHasNetwork(conn.SystemService().ClustersService().ClusterService(id).NetworksService(), d.Id())
		if err != nil && !isNotFound(err) {
			return err
		}
		if ok {
			attached = append(attached, id)
		}
	}
	return d.Set("cluster_ids", attached)
}
