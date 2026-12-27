package ovirt

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
)

// The security groups of a vNIC belong to its port in OVN. The engine creates the
// port at the first start of the VM and finds it by the ID of the vNIC. It takes a
// port that is there already, so the VM never runs with other groups.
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

func expandSortedSet(value interface{}) []string {
	set, ok := value.(*schema.Set)
	if !ok {
		return nil
	}
	values := make([]string, 0, set.Len())
	for _, v := range set.List() {
		values = append(values, v.(string))
	}
	sort.Strings(values)
	return values
}

// setNICSecurityGroups replaces the groups of a vNIC, none stands for those of the
// profile or the default one.
func (c *providerContext) setNICSecurityGroups(ctx context.Context, conn *ovirtsdk4.Connection, vmID, nicID string, groups []string) error {
	nicResp, err := conn.SystemService().VmsService().VmService(vmID).NicsService().NicService(nicID).Get().Send()
	if err != nil {
		return err
	}
	nic := nicResp.MustNic()
	profileRef, ok := nic.VnicProfile()
	if !ok {
		return fmt.Errorf("vNIC %s has no network, it can not have security groups", nic.MustName())
	}
	profileResp, err := conn.SystemService().VnicProfilesService().ProfileService(profileRef.MustId()).Get().Send()
	if err != nil {
		return err
	}
	profile := profileResp.MustProfile()
	if len(groups) > 0 && hasSecurityGroupsProperty(customPropertiesOf(profile)) {
		return fmt.Errorf("vNIC %s has security groups, and so has its vNIC profile %s: the engine would replace the groups of the "+
			"vNIC at the next start of the VM, remove them from one of both", nic.MustName(), profile.MustName())
	}
	networkResp, err := conn.SystemService().NetworksService().NetworkService(profile.MustNetwork().MustId()).Get().Send()
	if err != nil {
		return err
	}
	backend, _, network, err := c.ovnNetwork(ctx, conn, networkResp.MustNetwork())
	if err != nil {
		return fmt.Errorf("security groups of vNIC %s: %w", nic.MustName(), err)
	}

	port, err := backend.PortOfNIC(ctx, nicID)
	switch {
	case errors.Is(err, sdn.ErrNotFound) && len(groups) == 0:
		return nil
	case errors.Is(err, sdn.ErrNotFound):
		_, err = backend.CreatePort(ctx, sdn.Port{
			NetworkID:        network.ID,
			NICID:            nicID,
			Name:             nic.MustName(),
			MAC:              nic.MustMac().MustAddress(),
			SecurityGroupIDs: groups,
		})
	case err == nil:
		if len(groups) == 0 {
			groups = securityGroupsOf(customPropertiesOf(profile))
		}
		_, err = backend.SetPortSecurityGroups(ctx, port.ID, groups)
	}
	if err != nil {
		return fmt.Errorf("failed to set the security groups of vNIC %s: %w", nic.MustName(), err)
	}
	return nil
}

func (c *providerContext) checkVMNICSecurityGroups(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if !c.networks.legacy {
		return nil
	}
	for _, v := range d.Get("nics").([]interface{}) {
		if nic, ok := v.(map[string]interface{}); ok && len(expandSortedSet(nic["security_group_ids"])) > 0 {
			return legacyNetworkError("security_group_ids of nics")
		}
	}
	return nil
}

// nicSecurityGroups returns none if the vNIC has no port yet.
func (c *providerContext) nicSecurityGroups(ctx context.Context, conn *ovirtsdk4.Connection, vnicProfileID, nicID string) ([]string, error) {
	profileResp, err := conn.SystemService().VnicProfilesService().ProfileService(vnicProfileID).Get().Send()
	if err != nil {
		return nil, err
	}
	networkResp, err := conn.SystemService().NetworksService().NetworkService(profileResp.MustProfile().MustNetwork().MustId()).Get().Send()
	if err != nil {
		return nil, err
	}
	providerID := externalProviderID(networkResp.MustNetwork())
	if providerID == "" {
		return nil, nil
	}
	backend, _, err := c.networkBackend(ctx, conn, providerID)
	if err != nil {
		return nil, err
	}
	port, err := backend.PortOfNIC(ctx, nicID)
	if errors.Is(err, sdn.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return port.SecurityGroupIDs, nil
}

// updateVMNICSecurityGroups sets the groups that differ from the ones in the state,
// in a new VM all that are configured.
func (c *providerContext) updateVMNICSecurityGroups(ctx context.Context, conn *ovirtsdk4.Connection, d *schema.ResourceData) error {
	o, n := d.GetChange("nics")
	before, after := o.([]interface{}), n.([]interface{})
	var ids map[string]string
	for i, v := range after {
		nic, ok := v.(map[string]interface{})
		if !ok {
			continue
		}
		groups := expandSortedSet(nic["security_group_ids"])
		var old []string
		if i < len(before) {
			if nic, ok := before[i].(map[string]interface{}); ok {
				old = expandSortedSet(nic["security_group_ids"])
			}
		}
		if slices.Equal(old, groups) {
			continue
		}
		if ids == nil {
			var err error
			if ids, err = vmNICIDs(conn, d.Id()); err != nil {
				return err
			}
		}
		id, ok := ids[nic["name"].(string)]
		if !ok {
			return fmt.Errorf("VM %s has no vNIC %s", d.Id(), nic["name"])
		}
		if err := c.setNICSecurityGroups(ctx, conn, d.Id(), id, groups); err != nil {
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

// readVMNICSecurityGroups updates the groups of the vNICs that have some in the state.
func (c *providerContext) readVMNICSecurityGroups(ctx context.Context, conn *ovirtsdk4.Connection, d *schema.ResourceData) error {
	if c.networks.legacy || d.Id() == "" {
		return nil
	}
	nics := d.Get("nics").([]interface{})
	var ids map[string]string
	for _, v := range nics {
		nic, ok := v.(map[string]interface{})
		if !ok || len(expandSortedSet(nic["security_group_ids"])) == 0 {
			continue
		}
		if ids == nil {
			var err error
			if ids, err = vmNICIDs(conn, d.Id()); err != nil {
				return err
			}
		}
		var groups []string
		if profile, _ := nic["vnic_profile_id"].(string); profile != "" {
			var err error
			if groups, err = c.nicSecurityGroups(ctx, conn, profile, ids[nic["name"].(string)]); err != nil {
				return err
			}
		}
		nic["security_group_ids"] = groups
	}
	if ids == nil {
		return nil
	}
	return d.Set("nics", nics)
}
