package ovirt

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
)

// The security groups and the fixed address of a vNIC belong to its port in OVN. The
// engine creates the port at the first start of the VM and finds it by the ID of the
// vNIC. It takes a port that is there already, so the VM never runs without them.
//
// It leaves the groups of the port alone if the vNIC profile has none. Groups of the
// profile replace other ones at a start of the VM, but not at a migration.

func nicSecurityGroupsSchema() *schema.Schema {
	return &schema.Schema{
		Type:     schema.TypeSet,
		Optional: true,
		Elem:     &schema.Schema{Type: schema.TypeString},
		Description: "Security groups of this vNIC, those of the profile or the default group if not set. The profile must " +
			"not have groups then. Needs an OVN network and legacy_network = false",
	}
}

func nicIPAddressSchema() *schema.Schema {
	return &schema.Schema{
		Type:         schema.TypeString,
		Optional:     true,
		ValidateFunc: validation.IsIPAddress,
		Description: "Address the VM gets by DHCP, any free one of the subnet if not set. Needs an OVN network with a subnet " +
			"and legacy_network = false",
	}
}

func nicSecondaryIPAddressesSchema() *schema.Schema {
	return &schema.Schema{
		Type:     schema.TypeSet,
		Optional: true,
		Elem:     &schema.Schema{Type: schema.TypeString, ValidateFunc: validation.IsIPAddress},
		Description: "More addresses from the subnet for this vNIC. They are reserved and can have floating IPs, but have to be " +
			"configured in the VM. Needs ovirt-provider-ovn 1.5.0 and legacy_network = false",
	}
}

func expandSortedSet(value interface{}) []string {
	set, ok := value.(*schema.Set)
	if !ok {
		return nil
	}
	values := make([]string, 0, set.Len())
	for _, v := range set.List() {
		values = append(values, v.(string))
	}
	return sorted(values)
}

func sorted(values []string) []string {
	values = slices.Clone(values)
	slices.Sort(values)
	return values
}

// portSettings are the configured attributes of a port, empty ones are not configured.
type portSettings struct {
	groups    []string
	ip        string
	secondary []string
}

func (s portSettings) empty() bool { return s.equal(portSettings{}) }

func (s portSettings) equal(other portSettings) bool {
	return slices.Equal(s.groups, other.groups) && s.equalIPs(other)
}

func (s portSettings) equalIPs(other portSettings) bool {
	return s.ip == other.ip && slices.Equal(s.secondary, other.secondary)
}

// firstIP is the address to set besides the secondary ones. One that never was
// configured stays as it is, empty stands for any free one.
func (s portSettings) firstIP(before portSettings, current string) string {
	if s.ip == "" && before.ip == "" && !slices.Contains(s.secondary, current) {
		return current
	}
	return s.ip
}

// expandPortSettings takes an element of nics, or nil.
func expandPortSettings(nic interface{}) portSettings {
	m, ok := nic.(map[string]interface{})
	if !ok {
		return portSettings{}
	}
	ip, _ := m["ip_address"].(string)
	return portSettings{expandSortedSet(m["security_group_ids"]), ip, expandSortedSet(m["secondary_ip_addresses"])}
}

// ovnNIC is a vNIC and what it is connected to.
type ovnNIC struct {
	nic     *ovirtsdk4.Nic
	profile *ovirtsdk4.VnicProfile
	network *sdn.Network
	backend sdn.Backend
	// providerID is the network provider in the engine.
	providerID string
}

func (c *providerContext) findOVNNIC(ctx context.Context, conn *ovirtsdk4.Connection, vmID, nicID string) (*ovnNIC, error) {
	nicResp, err := conn.SystemService().VmsService().VmService(vmID).NicsService().NicService(nicID).Get().Send()
	if err != nil {
		return nil, err
	}
	n := &ovnNIC{nic: nicResp.MustNic()}
	profileRef, ok := n.nic.VnicProfile()
	if !ok {
		return nil, fmt.Errorf("vNIC %s has no network", n.nic.MustName())
	}
	profileResp, err := conn.SystemService().VnicProfilesService().ProfileService(profileRef.MustId()).Get().Send()
	if err != nil {
		return nil, err
	}
	n.profile = profileResp.MustProfile()
	networkResp, err := conn.SystemService().NetworksService().NetworkService(n.profile.MustNetwork().MustId()).Get().Send()
	if err != nil {
		return nil, err
	}
	if n.backend, n.providerID, n.network, err = c.ovnNetwork(ctx, conn, networkResp.MustNetwork()); err != nil {
		return nil, fmt.Errorf("vNIC %s: %w", n.nic.MustName(), err)
	}
	return n, nil
}

// createPort does what the engine would do at the first start of the VM.
func (n *ovnNIC) createPort(ctx context.Context, settings portSettings) (*sdn.Port, error) {
	groups := settings.groups
	if len(groups) == 0 {
		groups = securityGroupsOf(customPropertiesOf(n.profile))
	}
	port, err := n.backend.CreatePort(ctx, sdn.Port{
		NetworkID:        n.network.ID,
		NICID:            n.nic.MustId(),
		Name:             n.nic.MustName(),
		MAC:              n.nic.MustMac().MustAddress(),
		SecurityGroupIDs: groups,
		IP:               settings.ip,
		SecondaryIPs:     settings.secondary,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create the port of vNIC %s: %w", n.nic.MustName(), err)
	}
	return port, nil
}

// updateNICPort applies what differs between the settings. Groups that are not
// configured any more become those of the profile or the default one, an address any
// free one.
func (c *providerContext) updateNICPort(ctx context.Context, conn *ovirtsdk4.Connection, vmID, nicID string, before, after portSettings) error {
	if before.equal(after) {
		return nil
	}
	n, err := c.findOVNNIC(ctx, conn, vmID, nicID)
	if err != nil {
		return err
	}
	name := n.nic.MustName()
	if len(after.groups) > 0 && hasSecurityGroupsProperty(customPropertiesOf(n.profile)) {
		return fmt.Errorf("vNIC %s has security groups, and so has its vNIC profile %s: the engine would replace the groups of the "+
			"vNIC at the next start of the VM, remove them from one of both", name, n.profile.MustName())
	}

	port, err := n.backend.PortOfNIC(ctx, nicID)
	if errors.Is(err, sdn.ErrNotFound) {
		if after.empty() {
			return nil
		}
		_, err = n.createPort(ctx, after)
		return err
	}
	if err != nil {
		return err
	}
	if !slices.Equal(before.groups, after.groups) {
		groups := after.groups
		if len(groups) == 0 {
			groups = securityGroupsOf(customPropertiesOf(n.profile))
		}
		if _, err := n.backend.SetPortSecurityGroups(ctx, port.ID, groups); err != nil {
			return fmt.Errorf("failed to set the security groups of vNIC %s: %w", name, err)
		}
	}
	// versions before 1.5.0 refuse an address the port has already
	actual := portSettings{ip: port.IP, secondary: sorted(port.SecondaryIPs)}
	if !before.equalIPs(after) && !actual.equalIPs(after) {
		if _, err := n.backend.SetPortIPs(ctx, port.ID, after.firstIP(before, port.IP), after.secondary); err != nil {
			return fmt.Errorf("failed to set the IP addresses of vNIC %s: %w", name, err)
		}
	}
	return nil
}

func (c *providerContext) checkVMNICPorts(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if !c.networks.legacy {
		return nil
	}
	for _, nic := range d.Get("nics").([]interface{}) {
		if err := checkLegacyPortSettings(expandPortSettings(nic), " of nics"); err != nil {
			return err
		}
	}
	return nil
}

func checkLegacyPortSettings(settings portSettings, where string) error {
	if len(settings.groups) > 0 {
		return legacyNetworkError("security_group_ids" + where)
	}
	if settings.ip != "" {
		return legacyNetworkError("ip_address" + where)
	}
	if len(settings.secondary) > 0 {
		return legacyNetworkError("secondary_ip_addresses" + where)
	}
	return nil
}

// readNICPort returns the actual values of the configured settings. They are empty if
// the vNIC has no port.
func (c *providerContext) readNICPort(ctx context.Context, conn *ovirtsdk4.Connection, vnicProfileID, nicID string, configured portSettings) (portSettings, error) {
	var actual portSettings
	profileResp, err := conn.SystemService().VnicProfilesService().ProfileService(vnicProfileID).Get().Send()
	if err != nil {
		return actual, err
	}
	networkResp, err := conn.SystemService().NetworksService().NetworkService(profileResp.MustProfile().MustNetwork().MustId()).Get().Send()
	if err != nil {
		return actual, err
	}
	providerID := externalProviderID(networkResp.MustNetwork())
	if providerID == "" {
		return actual, nil
	}
	backend, _, err := c.networkBackend(ctx, conn, providerID)
	if err != nil {
		return actual, err
	}
	port, err := backend.PortOfNIC(ctx, nicID)
	if errors.Is(err, sdn.ErrNotFound) {
		return actual, nil
	}
	if err != nil {
		return actual, err
	}
	if len(configured.groups) > 0 {
		actual.groups = port.SecurityGroupIDs
	}
	if configured.ip != "" {
		actual.ip = port.IP
	}
	if len(configured.secondary) > 0 {
		actual.secondary = sorted(port.SecondaryIPs)
	}
	return actual, nil
}

// updateVMNICPorts applies the differences to the state, in a new VM everything that
// is configured.
func (c *providerContext) updateVMNICPorts(ctx context.Context, conn *ovirtsdk4.Connection, d *schema.ResourceData) error {
	o, n := d.GetChange("nics")
	before, after := o.([]interface{}), n.([]interface{})
	var ids map[string]string
	for i, nic := range after {
		var old portSettings
		if i < len(before) {
			old = expandPortSettings(before[i])
		}
		settings := expandPortSettings(nic)
		if old.equal(settings) {
			continue
		}
		if ids == nil {
			var err error
			if ids, err = vmNICIDs(conn, d.Id()); err != nil {
				return err
			}
		}
		name := nic.(map[string]interface{})["name"].(string)
		id, ok := ids[name]
		if !ok {
			return fmt.Errorf("VM %s has no vNIC %s", d.Id(), name)
		}
		if err := c.updateNICPort(ctx, conn, d.Id(), id, old, settings); err != nil {
			return err
		}
	}
	return nil
}

func vmNICIDs(conn *ovirtsdk4.Connection, vmID string) (map[string]string, error) {
	nics, err := findOvirtVMNicAttachments(conn.SystemService().VmsService().VmService(vmID))
	if err != nil {
		return nil, err
	}
	ids := make(map[string]string, len(nics))
	for _, nic := range nics {
		ids[nic["name"].(string)] = nic["device_id"].(string)
	}
	return ids, nil
}

// readVMNICPorts updates the settings of the vNICs that have some in the state.
func (c *providerContext) readVMNICPorts(ctx context.Context, conn *ovirtsdk4.Connection, d *schema.ResourceData) error {
	if c.networks.legacy || d.Id() == "" {
		return nil
	}
	nics := d.Get("nics").([]interface{})
	var ids map[string]string
	for _, v := range nics {
		configured := expandPortSettings(v)
		if configured.empty() {
			continue
		}
		if ids == nil {
			var err error
			if ids, err = vmNICIDs(conn, d.Id()); err != nil {
				return err
			}
		}
		nic := v.(map[string]interface{})
		var actual portSettings
		if profile, _ := nic["vnic_profile_id"].(string); profile != "" {
			var err error
			if actual, err = c.readNICPort(ctx, conn, profile, ids[nic["name"].(string)], configured); err != nil {
				return err
			}
		}
		nic["security_group_ids"], nic["ip_address"], nic["secondary_ip_addresses"] = actual.groups, actual.ip, actual.secondary
	}
	if ids == nil {
		return nil
	}
	return d.Set("nics", nics)
}
