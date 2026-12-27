// Copyright (C) 2018 Joey Ma <majunjiev@gmail.com>
// All rights reserved.
//
// This software may be modified and distributed under the terms
// of the BSD-2 license.  See the LICENSE file for details.

package ovirt

import (
	"context"
	"fmt"
	"log"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

func resourceOvirtVnic(c *providerContext) *schema.Resource {
	return &schema.Resource{
		CreateWithoutTimeout: withContext(c.resourceOvirtVnicCreate),
		ReadWithoutTimeout:   withContext(c.resourceOvirtVnicRead),
		UpdateWithoutTimeout: withContext(c.resourceOvirtVnicUpdate),
		Delete:               resourceOvirtVnicDelete,
		CustomizeDiff: func(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
			if !c.networks.legacy {
				return nil
			}
			return checkLegacyPortSettings(vnicPortSettings(d.Get), "")
		},
		Importer: &schema.ResourceImporter{
			State: schema.ImportStatePassthrough,
		},
		Schema: map[string]*schema.Schema{
			"security_group_ids":     nicSecurityGroupsSchema(),
			"ip_address":             nicIPAddressSchema(),
			"secondary_ip_addresses": nicSecondaryIPAddressesSchema(),
			"vm_id": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"name": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"vnic_profile_id": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
		},
	}
}

func vnicPortSettings(get func(string) interface{}) portSettings {
	return portSettings{expandSortedSet(get("security_group_ids")), get("ip_address").(string), expandSortedSet(get("secondary_ip_addresses"))}
}

func (c *providerContext) resourceOvirtVnicCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	vmService := conn.SystemService().
		VmsService().
		VmService(d.Get("vm_id").(string))

	settings := vnicPortSettings(d.Get)
	builder := ovirtsdk4.NewNicBuilder().
		Name(d.Get("name").(string)).
		VnicProfile(
			ovirtsdk4.NewVnicProfileBuilder().
				Id(d.Get("vnic_profile_id").(string)).
				MustBuild())
	if !settings.empty() {
		// a running VM must not be connected before the port is there
		builder.Plugged(false)
	}
	addVnicResp, err := vmService.NicsService().Add().Nic(builder.MustBuild()).Send()
	if err != nil {
		return err
	}
	vnic, ok := addVnicResp.Nic()
	if !ok {
		return fmt.Errorf("failed to add nic: response not contains the nic")
	}

	// The vnic could not be fetched via the vnic ID alone.
	d.SetId(d.Get("vm_id").(string) + ":" + vnic.MustId())
	if !settings.empty() {
		if err := c.updateNICPort(ctx, conn, d.Get("vm_id").(string), vnic.MustId(), portSettings{}, settings); err != nil {
			return err
		}
		if _, err := vmService.NicsService().NicService(vnic.MustId()).Activate().Send(); err != nil {
			return fmt.Errorf("failed to activate vNIC %s: %w", vnic.MustName(), err)
		}
	}
	return c.resourceOvirtVnicRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtVnicRead(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	parts, err := parseResourceID(d.Id(), 2)
	if err != nil {
		return err
	}
	vmID, vnicID := parts[0], parts[1]
	d.Set("vm_id", vmID)

	getVnicResp, err := conn.SystemService().
		VmsService().
		VmService(vmID).
		NicsService().
		NicService(vnicID).
		Get().
		Send()
	if err != nil {
		if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
			d.SetId("")
			return nil
		}
		return err
	}

	d.Set("name", getVnicResp.MustNic().MustName())
	profileID := getVnicResp.MustNic().MustVnicProfile().MustId()
	d.Set("vnic_profile_id", profileID)
	configured := vnicPortSettings(d.Get)
	if c.networks.legacy || configured.empty() {
		return nil
	}
	actual, err := c.readNICPort(ctx, conn, profileID, vnicID, configured)
	if err != nil {
		return err
	}
	d.Set("ip_address", actual.ip)
	d.Set("secondary_ip_addresses", actual.secondary)
	return d.Set("security_group_ids", actual.groups)
}

func (c *providerContext) resourceOvirtVnicUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	d.Partial(true)
	parts, err := parseResourceID(d.Id(), 2)
	if err != nil {
		return err
	}
	before := vnicPortSettings(func(key string) interface{} { old, _ := d.GetChange(key); return old })
	if err := c.updateNICPort(ctx, meta.(*ovirtsdk4.Connection), parts[0], parts[1], before, vnicPortSettings(d.Get)); err != nil {
		return err
	}
	d.Partial(false)
	return c.resourceOvirtVnicRead(ctx, d, meta)
}

func resourceOvirtVnicDelete(d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	parts, err := parseResourceID(d.Id(), 2)
	if err != nil {
		return err
	}
	vmID, vnicID := parts[0], parts[1]

	nicService := conn.SystemService().
		VmsService().
		VmService(vmID).
		NicsService().
		NicService(vnicID)

	log.Printf("[DEBUG] Deactivate nic (%s) before remove", vnicID)
	_, err = nicService.Deactivate().Send()
	if err != nil {
		if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
			return nil
		}
		return err
	}

	log.Printf("[DEBUG] Now to remove nic (%s) ", vnicID)
	_, err = nicService.Remove().Send()
	if err != nil {
		if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
			return nil
		}
		return err
	}
	return nil
}
