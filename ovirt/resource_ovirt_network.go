// Copyright (C) 2018 Joey Ma <majunjiev@gmail.com>
// All rights reserved.
//
// This software may be modified and distributed under the terms
// of the BSD-2 license.  See the LICENSE file for details.

package ovirt

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

func resourceOvirtNetwork(c *providerContext) *schema.Resource {
	return &schema.Resource{
		CreateWithoutTimeout: withContext(c.resourceOvirtNetworkCreate),
		ReadWithoutTimeout:   withContext(c.resourceOvirtNetworkRead),
		UpdateWithoutTimeout: withContext(c.resourceOvirtNetworkUpdate),
		DeleteWithoutTimeout: withContext(c.resourceOvirtNetworkDelete),
		Importer: &schema.ResourceImporter{
			StateContext: c.resourceOvirtNetworkImport,
		},
		CustomizeDiff: func(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
			if len(d.Get("ovn").([]interface{})) == 0 {
				return nil
			}
			if c.networks.legacy {
				return legacyNetworkError("the block ovn")
			}
			if o, n := d.GetChange("mtu"); d.Id() != "" && o.(int) != 0 && n.(int) == 0 && d.NewValueKnown("mtu") {
				return errors.New("mtu of an OVN network can be changed, but not removed")
			}
			return nil
		},

		Schema: map[string]*schema.Schema{
			"name": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: false,
			},
			"datacenter_id": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: false,
			},
			"description": {
				Type:     schema.TypeString,
				Optional: true,
				ForceNew: false,
			},
			"vlan_id": {
				Type:          schema.TypeInt,
				Optional:      true,
				ForceNew:      false,
				ConflictsWith: []string{"ovn"},
			},
			"cluster_ids": {
				Type:        schema.TypeSet,
				Optional:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Description: "Clusters the network is attached to as an optional one. Attachments to other clusters are left alone",
			},
			"ovn": ovnNetworkSchema(),
			"mtu": {
				Type:     schema.TypeInt,
				Optional: true,
				ForceNew: false,
			},
		},
	}
}

func (c *providerContext) resourceOvirtNetworkCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {

	conn := meta.(*ovirtsdk4.Connection)
	if isOVNNetwork(d) {
		return c.createOVNNetwork(ctx, d, conn)
	}
	name := d.Get("name").(string)
	datacenterID := d.Get("datacenter_id").(string)

	datacenter, err := ovirtsdk4.NewDataCenterBuilder().Id(datacenterID).Build()
	if err != nil {
		return err
	}
	//Name and datacenter_id are required when create a datacenter
	networkbuilder := ovirtsdk4.NewNetworkBuilder().Name(name).
		DataCenter(datacenter)

	if description, ok := d.GetOkExists("description"); ok {
		networkbuilder = networkbuilder.Description(description.(string))
	}

	if vlanID, ok := d.GetOkExists("vlan_id"); ok {
		vlanIDInt := vlanID.(int)
		vlan, err := ovirtsdk4.NewVlanBuilder().Id(int64(vlanIDInt)).Build()
		if err != nil {
			return err
		}
		networkbuilder = networkbuilder.Vlan(vlan)
	}

	if mtu, ok := d.GetOkExists("mtu"); ok {
		mtuInt := mtu.(int)
		networkbuilder = networkbuilder.Mtu(int64(mtuInt))
	}

	network, err := networkbuilder.Build()
	if err != nil {
		return err
	}

	addResp, err := conn.SystemService().NetworksService().Add().Network(network).Send()
	if err != nil {
		return err
	}

	d.SetId(addResp.MustNetwork().MustId())
	if err := updateNetworkClusters(conn, d); err != nil {
		return err
	}
	return c.resourceOvirtNetworkRead(ctx, d, meta)

}

func (c *providerContext) resourceOvirtNetworkUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	// If the update fails, the state keeps the old values.
	d.Partial(true)

	conn := meta.(*ovirtsdk4.Connection)
	networkService := conn.SystemService().NetworksService().NetworkService(d.Id())
	networkBuilder := ovirtsdk4.NewNetworkBuilder()

	if name, ok := d.GetOkExists("name"); ok {
		if d.HasChange("name") {
			networkBuilder.Name(name.(string))
		}
	} else {
		return fmt.Errorf("Network's name does not exist")
	}

	if datacenterID, ok := d.GetOkExists("datacenter_id"); ok {
		if d.HasChange("datacenter_id") {
			datacenter, err := ovirtsdk4.NewDataCenterBuilder().Id(datacenterID.(string)).Build()
			if err != nil {
				return err
			}
			networkBuilder.DataCenter(datacenter)
		}
	} else {
		return fmt.Errorf("Network's 'datacenter_id' does not exist")
	}

	if description, ok := d.GetOkExists("description"); ok && d.HasChange("description") {
		networkBuilder.Description(description.(string))
	}

	if vlanID, ok := d.GetOkExists("vlan_id"); ok && d.HasChange("vlan_id") {
		vlanIDInt := vlanID.(int)
		vlan, err := ovirtsdk4.NewVlanBuilder().Id(int64(vlanIDInt)).Build()
		if err != nil {
			return err
		}
		networkBuilder.Vlan(vlan)
	}

	if mtu, ok := d.GetOkExists("mtu"); ok && d.HasChange("mtu") {
		mtuInt := mtu.(int)
		networkBuilder.Mtu(int64(mtuInt))
	}

	network, err := networkBuilder.Build()
	if err != nil {
		return err
	}

	if d.HasChangesExcept("cluster_ids", "ovn") {
		// The engine refuses some changes of a network in use, so it is the first.
		if _, err = networkService.Update().Network(network).Send(); err != nil {
			return err
		}
	}
	if isOVNNetwork(d) && d.HasChangesExcept("cluster_ids") {
		if err := c.updateOVNNetwork(ctx, d, conn); err != nil {
			return err
		}
	}
	if err := updateNetworkClusters(conn, d); err != nil {
		return err
	}
	d.Partial(false)

	return c.resourceOvirtNetworkRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtNetworkRead(ctx context.Context, d *schema.ResourceData, meta interface{}) error {

	conn := meta.(*ovirtsdk4.Connection)
	getNetworkResp, err := conn.SystemService().NetworksService().
		NetworkService(d.Id()).Get().Send()
	if err != nil {
		if isNotFound(err) {
			d.SetId("")
			return nil
		}
		return err
	}

	network, ok := getNetworkResp.Network()
	if !ok {
		d.SetId("")
		return nil
	}

	d.Set("name", network.MustName())

	if datacenter, ok := network.DataCenter(); ok {
		if datacenterID, ok := datacenter.Id(); ok {
			d.Set("datacenter_id", datacenterID)
		} else {
			return fmt.Errorf("Network's datacenter_id does not exist")
		}
	}

	if vlan, ok := network.Vlan(); ok {
		d.Set("vlan_id", vlan.MustId())
	}

	if description, ok := network.Description(); ok {
		d.Set("description", description)
	}

	mtu, ok := network.Mtu()
	if ok && !isOVNNetwork(d) {
		d.Set("mtu", mtu)
	}
	if err := readNetworkClusters(conn, d); err != nil {
		return err
	}
	if isOVNNetwork(d) && !c.networks.legacy {
		return c.readOVNNetwork(ctx, d, conn)
	}
	return nil
}

func (c *providerContext) resourceOvirtNetworkDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	if isOVNNetwork(d) {
		return c.deleteOVNNetwork(ctx, d, conn)
	}
	return removeEngineNetwork(conn, d.Id())
}

func removeEngineNetwork(conn *ovirtsdk4.Connection, id string) error {
	_, err := conn.SystemService().NetworksService().NetworkService(id).Remove().Send()
	if err != nil && !isNotFound(err) {
		return err
	}
	return nil
}
