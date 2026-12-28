// Copyright (C) 2018 Joey Ma <majunjiev@gmail.com>
// All rights reserved.
//
// This software may be modified and distributed under the terms
// of the BSD-2 license.  See the LICENSE file for details.

package ovirt

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

func resourceOvirtVnicProfile(c *providerContext) *schema.Resource {
	return &schema.Resource{
		Create:               c.resourceOvirtVnicProfileCreate,
		Read:                 c.resourceOvirtVnicProfileRead,
		Update:               c.resourceOvirtVnicProfileUpdate,
		DeleteWithoutTimeout: withContext(resourceOvirtVnicProfileDelete),
		Importer: &schema.ResourceImporter{
			State: schema.ImportStatePassthrough,
		},
		CustomizeDiff: c.planVnicProfile,
		Schema: map[string]*schema.Schema{
			"security_group_ids": {
				Type:        schema.TypeSet,
				Optional:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Description: "Security groups of the vNICs, the default group if not set. Needs legacy_network = false",
			},
			"name": {
				Type:     schema.TypeString,
				Required: true,
			},
			"network_id": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"migratable": {
				Type:     schema.TypeBool,
				Optional: true,
				Default:  false,
			},
			"port_mirroring": {
				Type:     schema.TypeBool,
				Optional: true,
				Default:  false,
			},
			"pass_through": {
				Type:        schema.TypeBool,
				Optional:    true,
				Computed:    true,
				Description: "Give the VMs a virtual function of the network card of the host (SR-IOV)",
			},
			"network_filter": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ValidateFunc: validation.StringIsNotEmpty,
				Description:  "Name of the network filter, or none",
			},
			"qos_id": {
				Type:             schema.TypeString,
				Optional:         true,
				Computed:         true,
				ValidateFunc:     validation.StringIsNotEmpty,
				DiffSuppressFunc: suppressNone,
				Description:      "ID of the network QoS of the data center, or none",
			},
			"custom_properties": {
				Type:        schema.TypeSet,
				Optional:    true,
				Description: "Custom device properties, they have to be defined in the engine",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"name": {
							Type:     schema.TypeString,
							Required: true,
						},
						"value": {
							Type:     schema.TypeString,
							Required: true,
						},
					},
				},
			},
		},
	}
}

func (c *providerContext) planVnicProfile(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if c.networks.legacy && d.Get("security_group_ids").(*schema.Set).Len() > 0 {
		return legacyNetworkError("security_group_ids")
	}
	names := map[string]bool{}
	for _, property := range d.Get("custom_properties").(*schema.Set).List() {
		name := property.(map[string]interface{})["name"].(string)
		// the name can be unknown in the plan
		if name != "" && names[name] {
			return fmt.Errorf("custom_properties has %s twice", name)
		}
		names[name] = true
	}
	if names[securityGroupsProperty] && !c.networks.legacy {
		return fmt.Errorf("use security_group_ids instead of %s in custom_properties", securityGroupsProperty)
	}
	// the engine refuses a filter in passthrough profiles, so the default one goes
	config := d.GetRawConfig()
	if d.Id() != "" && d.HasChange("pass_through") && d.Get("pass_through").(bool) &&
		!config.IsNull() && config.GetAttr("network_filter").IsNull() {
		return d.SetNew("network_filter", none)
	}
	return nil
}

// vnicProfileFilter returns the filter with this name for a request, without an ID it
// removes the filter.
func vnicProfileFilter(conn *ovirtsdk4.Connection, name string) (*ovirtsdk4.NetworkFilter, error) {
	builder := ovirtsdk4.NewNetworkFilterBuilder()
	if name == "" || name == none {
		return builder.Build()
	}
	resp, err := conn.SystemService().NetworkFiltersService().List().Send()
	if err != nil {
		return nil, fmt.Errorf("failed to list the network filters: %w", err)
	}
	var names []string
	for _, filter := range resp.MustFilters().Slice() {
		if filter.MustName() == name {
			return builder.Id(filter.MustId()).Build()
		}
		names = append(names, filter.MustName())
	}
	slices.Sort(names)
	return nil, fmt.Errorf("the engine has no network filter %s, it has %s", name, strings.Join(names, ", "))
}

func vnicProfileQos(id string) *ovirtsdk4.Qos {
	builder := ovirtsdk4.NewQosBuilder()
	if id != none {
		builder.Id(id)
	}
	return builder.MustBuild()
}

func vnicProfilePassThrough(enabled bool) *ovirtsdk4.VnicPassThrough {
	mode := ovirtsdk4.VNICPASSTHROUGHMODE_DISABLED
	if enabled {
		mode = ovirtsdk4.VNICPASSTHROUGHMODE_ENABLED
	}
	return ovirtsdk4.NewVnicPassThroughBuilder().Mode(mode).MustBuild()
}

func expandProperties(set interface{}) map[string]string {
	properties := map[string]string{}
	for _, property := range set.(*schema.Set).List() {
		m := property.(map[string]interface{})
		properties[m["name"].(string)] = m["value"].(string)
	}
	return properties
}

// withProperties replaces the properties that were or are configured. Others are not
// managed here and stay.
func withProperties(properties []*ovirtsdk4.CustomProperty, before, after map[string]string) []*ovirtsdk4.CustomProperty {
	var result []*ovirtsdk4.CustomProperty
	for _, property := range properties {
		name, _ := property.Name()
		_, was := before[name]
		_, is := after[name]
		if !was && !is {
			result = append(result, property)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(after)) {
		result = append(result, ovirtsdk4.NewCustomPropertyBuilder().Name(name).Value(after[name]).MustBuild())
	}
	return result
}

// configuredProperties returns the current values of the configured properties.
func configuredProperties(properties []*ovirtsdk4.CustomProperty, configured map[string]string) []map[string]interface{} {
	var result []map[string]interface{}
	for _, property := range properties {
		name, _ := property.Name()
		value, _ := property.Value()
		if _, ok := configured[name]; ok {
			result = append(result, map[string]interface{}{"name": name, "value": value})
		}
	}
	return result
}

func (c *providerContext) resourceOvirtVnicProfileCreate(d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)

	networkID := d.Get("network_id").(string)
	networkResp, err := conn.SystemService().NetworksService().NetworkService(networkID).Get().Send()
	if err != nil {
		return fmt.Errorf("network %s: %w", networkID, err)
	}
	builder := ovirtsdk4.NewVnicProfileBuilder()

	builder.Network(ovirtsdk4.NewNetworkBuilder().Id(networkID).MustBuild())
	// Without a filter in the request the engine takes its default one. libvirt has none
	// for Open vSwitch, no VM with the profile would start.
	if name := d.Get("network_filter").(string); name != "" || externalProviderID(networkResp.MustNetwork()) != "" {
		filter, err := vnicProfileFilter(conn, name)
		if err != nil {
			return err
		}
		builder.NetworkFilter(filter)
	}
	if d.Get("pass_through").(bool) {
		builder.PassThrough(vnicProfilePassThrough(true))
	}
	if id := d.Get("qos_id").(string); id != "" {
		builder.Qos(vnicProfileQos(id))
	}
	builder.Name(d.Get("name").(string))
	if v, ok := d.GetOk("migratable"); ok {
		builder.Migratable(v.(bool))
	}
	if v, ok := d.GetOk("port_mirroring"); ok {
		builder.PortMirroring(v.(bool))
	}

	properties := withProperties(nil, nil, expandProperties(d.Get("custom_properties")))
	if groups := expandStringSet(d, "security_group_ids"); len(groups) > 0 {
		properties = withSecurityGroups(properties, groups)
	}
	if len(properties) > 0 {
		builder.CustomPropertiesOfAny(properties...)
	}

	addResp, err := conn.SystemService().VnicProfilesService().
		Add().
		Profile(builder.MustBuild()).
		Send()
	if err != nil {
		return err
	}

	d.SetId(addResp.MustProfile().MustId())

	return c.resourceOvirtVnicProfileRead(d, meta)
}

func (c *providerContext) resourceOvirtVnicProfileRead(d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	getResp, err := conn.SystemService().VnicProfilesService().
		ProfileService(d.Id()).
		Get().
		Send()
	if err != nil {
		if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
			d.SetId("")
			return nil
		}
		return err
	}
	profile, ok := getResp.Profile()
	if !ok {
		d.SetId("")
		return nil
	}
	d.Set("name", profile.MustName())
	d.Set("network_id", profile.MustNetwork().MustId())
	if v, ok := profile.Migratable(); ok {
		d.Set("migratable", v)
	} else {
		// the engine has it only for passthrough profiles, an import needs the default
		d.Set("migratable", d.Get("migratable"))
	}
	if v, ok := profile.PortMirroring(); ok {
		d.Set("port_mirroring", v)
	}
	passThrough := false
	if v, ok := profile.PassThrough(); ok {
		mode, _ := v.Mode()
		passThrough = mode == ovirtsdk4.VNICPASSTHROUGHMODE_ENABLED
	}
	d.Set("pass_through", passThrough)
	filterName := none
	if filter, ok := profile.NetworkFilter(); ok {
		resp, err := conn.SystemService().NetworkFiltersService().NetworkFilterService(filter.MustId()).Get().Send()
		if err != nil {
			return fmt.Errorf("network filter of vNIC profile %s: %w", d.Id(), err)
		}
		filterName = resp.MustNetworkFilter().MustName()
	}
	d.Set("network_filter", filterName)
	qosID := ""
	if qos, ok := profile.Qos(); ok {
		qosID, _ = qos.Id()
	}
	d.Set("qos_id", valueOrNone(d, "qos_id", qosID))
	configured := expandProperties(d.Get("custom_properties"))
	if err := d.Set("custom_properties", configuredProperties(customPropertiesOf(profile), configured)); err != nil {
		return err
	}
	if !c.networks.legacy {
		if err := d.Set("security_group_ids", securityGroupsOf(customPropertiesOf(profile))); err != nil {
			return err
		}
	}

	return nil
}

func (c *providerContext) resourceOvirtVnicProfileUpdate(d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	profileService := conn.SystemService().VnicProfilesService().ProfileService(d.Id())

	newBuilder := ovirtsdk4.NewVnicProfileBuilder()
	if d.HasChange("name") {
		newBuilder.Name(d.Get("name").(string))
	}
	if d.HasChange("migratable") {
		newBuilder.Migratable(d.Get("migratable").(bool))
	}
	if d.HasChange("port_mirroring") {
		newBuilder.PortMirroring(d.Get("port_mirroring").(bool))
	}
	if d.HasChange("pass_through") {
		newBuilder.PassThrough(vnicProfilePassThrough(d.Get("pass_through").(bool)))
		newBuilder.Migratable(d.Get("migratable").(bool))
	}
	if d.HasChange("network_filter") {
		filter, err := vnicProfileFilter(conn, d.Get("network_filter").(string))
		if err != nil {
			return err
		}
		newBuilder.NetworkFilter(filter)
	}
	if d.HasChange("qos_id") {
		newBuilder.Qos(vnicProfileQos(d.Get("qos_id").(string)))
	}
	if d.HasChanges("security_group_ids", "custom_properties") {
		// the request replaces all custom properties
		getResp, err := profileService.Get().Send()
		if err != nil {
			return err
		}
		newBuilder.CustomProperties(&ovirtsdk4.CustomPropertySlice{})
		before, after := d.GetChange("custom_properties")
		properties := withProperties(customPropertiesOf(getResp.MustProfile()), expandProperties(before), expandProperties(after))
		if d.HasChange("security_group_ids") {
			properties = withSecurityGroups(properties, expandStringSet(d, "security_group_ids"))
		}
		newBuilder.CustomPropertiesOfAny(properties...)
	}
	_, err := profileService.Update().
		Profile(newBuilder.MustBuild()).
		Send()
	if err != nil {
		return err
	}

	return c.resourceOvirtVnicProfileRead(d, meta)
}

func resourceOvirtVnicProfileDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)

	err := retry.RetryContext(ctx, 1*time.Minute, func() *retry.RetryError {
		_, e := conn.SystemService().VnicProfilesService().
			ProfileService(d.Id()).
			Remove().
			Send()
		if e != nil {
			if _, ok := e.(*ovirtsdk4.NotFoundError); ok {
				return nil
			}
			return retry.RetryableError(fmt.Errorf("failed to delete vnicpfole: %s, wait for next run", e))
		}
		return nil
	})

	if err != nil {
		return err
	}
	return nil
}

// securityGroupsProperty is the custom property of a vNIC profile the engine takes
// the security groups of external networks from: IDs separated by commas.
const securityGroupsProperty = "SecurityGroups"

func customPropertiesOf(profile *ovirtsdk4.VnicProfile) []*ovirtsdk4.CustomProperty {
	if properties, ok := profile.CustomProperties(); ok {
		return properties.Slice()
	}
	return nil
}

func securityGroupsOf(properties []*ovirtsdk4.CustomProperty) []string {
	var groups []string
	for _, property := range properties {
		if name, _ := property.Name(); name != securityGroupsProperty {
			continue
		}
		value, _ := property.Value()
		for _, id := range strings.Split(value, ",") {
			if id = strings.TrimSpace(id); id != "" {
				groups = append(groups, id)
			}
		}
	}
	return groups
}

// withSecurityGroups returns the properties with these security groups and without
// the property if there are none: the default group applies then.
func withSecurityGroups(properties []*ovirtsdk4.CustomProperty, groups []string) []*ovirtsdk4.CustomProperty {
	var result []*ovirtsdk4.CustomProperty
	for _, property := range properties {
		if name, _ := property.Name(); name != securityGroupsProperty {
			result = append(result, property)
		}
	}
	if len(groups) > 0 {
		result = append(result, ovirtsdk4.NewCustomPropertyBuilder().
			Name(securityGroupsProperty).Value(strings.Join(groups, ",")).MustBuild())
	}
	return result
}

// hasSecurityGroupsProperty is true for an empty property too, it means no groups.
func hasSecurityGroupsProperty(properties []*ovirtsdk4.CustomProperty) bool {
	return slices.ContainsFunc(properties, func(property *ovirtsdk4.CustomProperty) bool {
		name, _ := property.Name()
		return name == securityGroupsProperty
	})
}
