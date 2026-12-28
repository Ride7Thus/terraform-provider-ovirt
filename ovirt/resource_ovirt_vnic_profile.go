// Copyright (C) 2018 Joey Ma <majunjiev@gmail.com>
// All rights reserved.
//
// This software may be modified and distributed under the terms
// of the BSD-2 license.  See the LICENSE file for details.

package ovirt

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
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
		CustomizeDiff: func(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
			if c.networks.legacy && len(d.Get("security_group_ids").(*schema.Set).List()) > 0 {
				return legacyNetworkError("security_group_ids")
			}
			return nil
		},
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
		},
	}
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
	if externalProviderID(networkResp.MustNetwork()) != "" {
		// Without this the engine takes its default filter. libvirt has none for Open
		// vSwitch, no VM with the profile would start.
		builder.NetworkFilter(ovirtsdk4.NewNetworkFilterBuilder().MustBuild())
	}
	builder.Name(d.Get("name").(string))
	if v, ok := d.GetOk("migratable"); ok {
		builder.Migratable(v.(bool))
	}
	if v, ok := d.GetOk("port_mirroring"); ok {
		builder.PortMirroring(v.(bool))
	}

	if groups := expandStringSet(d, "security_group_ids"); len(groups) > 0 {
		builder.CustomPropertiesOfAny(withSecurityGroups(nil, groups)...)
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
	if d.HasChange("security_group_ids") {
		// the request replaces all custom properties
		getResp, err := profileService.Get().Send()
		if err != nil {
			return err
		}
		newBuilder.CustomProperties(&ovirtsdk4.CustomPropertySlice{})
		newBuilder.CustomPropertiesOfAny(withSecurityGroups(
			customPropertiesOf(getResp.MustProfile()), expandStringSet(d, "security_group_ids"))...)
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
