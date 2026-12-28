package ovirt

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
)

func resourceOvirtSecurityGroup(c *providerContext) *schema.Resource {
	return &schema.Resource{
		Description:          "A set of rules for the traffic of vNICs in OVN networks, see security_group_ids of ovirt_vnic_profile.",
		CreateWithoutTimeout: withContext(c.resourceOvirtSecurityGroupCreate),
		ReadWithoutTimeout:   withContext(c.resourceOvirtSecurityGroupRead),
		UpdateWithoutTimeout: withContext(c.resourceOvirtSecurityGroupUpdate),
		DeleteWithoutTimeout: withContext(c.resourceOvirtSecurityGroupDelete),
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		CustomizeDiff: c.requireExtendedNetwork("ovirt_security_group"),
		Schema: map[string]*schema.Schema{
			"name": {
				Type:     schema.TypeString,
				Required: true,
			},
			"description": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"delete_default_rules": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				ForceNew:    true,
				Description: "Delete the rules a new group has, they allow all egress traffic",
			},
			"network_provider_id": networkProviderIDSchema(),
		},
	}
}

func expandSecurityGroup(d *schema.ResourceData) sdn.SecurityGroup {
	return sdn.SecurityGroup{ID: d.Id(), Name: d.Get("name").(string), Description: d.Get("description").(string)}
}

func (c *providerContext) resourceOvirtSecurityGroupCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, providerID, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	group, err := backend.CreateSecurityGroup(ctx, expandSecurityGroup(d))
	if err != nil {
		return fmt.Errorf("failed to create security group %s: %w", d.Get("name"), err)
	}
	d.SetId(group.ID)
	d.Set("network_provider_id", providerID)
	if d.Get("delete_default_rules").(bool) {
		for _, rule := range group.Rules {
			if err := backend.DeleteSecurityGroupRule(ctx, rule.ID); err != nil && !errors.Is(err, sdn.ErrNotFound) {
				return fmt.Errorf("failed to delete default rule %s of security group %s: %w", rule.ID, group.Name, err)
			}
		}
	}
	return c.resourceOvirtSecurityGroupRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtSecurityGroupRead(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, providerID, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	group, err := backend.SecurityGroup(ctx, d.Id())
	if errors.Is(err, sdn.ErrNotFound) {
		d.SetId("")
		return nil
	}
	if err != nil {
		return err
	}
	d.Set("network_provider_id", providerID)
	d.Set("name", group.Name)
	d.Set("description", group.Description)
	return nil
}

func (c *providerContext) resourceOvirtSecurityGroupUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	d.Partial(true)
	backend, _, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	if _, err := backend.UpdateSecurityGroup(ctx, expandSecurityGroup(d)); err != nil {
		return fmt.Errorf("failed to update security group %s: %w", d.Id(), err)
	}
	d.Partial(false)
	return c.resourceOvirtSecurityGroupRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtSecurityGroupDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, _, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	if err := backend.DeleteSecurityGroup(ctx, d.Id()); err != nil && !errors.Is(err, sdn.ErrNotFound) {
		return fmt.Errorf("failed to delete security group %s: %w", d.Id(), err)
	}
	return nil
}
