package ovirt

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
)

func resourceOvirtSecurityGroupRule(c *providerContext) *schema.Resource {
	return &schema.Resource{
		Description:          "Allows traffic in a security group. What no rule allows is dropped.",
		CreateWithoutTimeout: withContext(c.resourceOvirtSecurityGroupRuleCreate),
		ReadWithoutTimeout:   withContext(c.resourceOvirtSecurityGroupRuleRead),
		DeleteWithoutTimeout: withContext(c.resourceOvirtSecurityGroupRuleDelete),
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		CustomizeDiff: c.requireExtendedNetwork("ovirt_security_group_rule"),
		Schema: map[string]*schema.Schema{
			"security_group_id": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"direction": {
				Type:         schema.TypeString,
				Required:     true,
				ForceNew:     true,
				ValidateFunc: validation.StringInSlice([]string{"ingress", "egress"}, false),
			},
			"ip_version": {
				Type:         schema.TypeInt,
				Optional:     true,
				Default:      4,
				ForceNew:     true,
				ValidateFunc: validation.IntInSlice([]int{4, 6}),
			},
			"protocol": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Description: "Such as tcp, udp or icmp, every protocol if not set",
			},
			"port_min": {
				Type:         schema.TypeInt,
				Optional:     true,
				ForceNew:     true,
				RequiredWith: []string{"port_max", "protocol"},
				ValidateFunc: validation.IsPortNumber,
			},
			"port_max": {
				Type:         schema.TypeInt,
				Optional:     true,
				ForceNew:     true,
				RequiredWith: []string{"port_min", "protocol"},
				ValidateFunc: validation.IsPortNumber,
			},
			"remote_cidr": {
				Type:          schema.TypeString,
				Optional:      true,
				ForceNew:      true,
				ConflictsWith: []string{"remote_group_id"},
				ValidateFunc:  validation.IsCIDRNetwork(0, 128),
			},
			"remote_group_id": {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Description: "Security group of the vNICs at the other end",
			},
			"description": {
				Type:     schema.TypeString,
				Optional: true,
				ForceNew: true,
			},
			"network_provider_id": networkProviderIDSchema(),
		},
	}
}

func (c *providerContext) resourceOvirtSecurityGroupRuleCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, providerID, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	request := sdn.SecurityGroupRule{
		SecurityGroupID: d.Get("security_group_id").(string),
		Description:     d.Get("description").(string),
		Ingress:         d.Get("direction").(string) == "ingress",
		IPv6:            d.Get("ip_version").(int) == 6,
		Protocol:        d.Get("protocol").(string),
		RemoteCIDR:      d.Get("remote_cidr").(string),
		RemoteGroupID:   d.Get("remote_group_id").(string),
	}
	if port, ok := d.GetOk("port_min"); ok {
		number := port.(int)
		request.PortMin = &number
	}
	if port, ok := d.GetOk("port_max"); ok {
		number := port.(int)
		request.PortMax = &number
	}
	rule, err := backend.CreateSecurityGroupRule(ctx, request)
	if err != nil {
		return fmt.Errorf("failed to create a rule in security group %s: %w", request.SecurityGroupID, err)
	}
	d.SetId(rule.ID)
	d.Set("network_provider_id", providerID)
	return c.resourceOvirtSecurityGroupRuleRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtSecurityGroupRuleRead(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, providerID, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	rule, err := backend.SecurityGroupRule(ctx, d.Id())
	if errors.Is(err, sdn.ErrNotFound) {
		d.SetId("")
		return nil
	}
	if err != nil {
		return err
	}
	direction, version := "egress", 4
	if rule.Ingress {
		direction = "ingress"
	}
	if rule.IPv6 {
		version = 6
	}
	d.Set("network_provider_id", providerID)
	d.Set("security_group_id", rule.SecurityGroupID)
	d.Set("direction", direction)
	d.Set("ip_version", version)
	d.Set("protocol", rule.Protocol)
	d.Set("port_min", rule.PortMin)
	d.Set("port_max", rule.PortMax)
	d.Set("remote_cidr", rule.RemoteCIDR)
	d.Set("remote_group_id", rule.RemoteGroupID)
	d.Set("description", rule.Description)
	return nil
}

func (c *providerContext) resourceOvirtSecurityGroupRuleDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	backend, _, err := c.networkBackend(ctx, meta.(*ovirtsdk4.Connection), d.Get("network_provider_id").(string))
	if err != nil {
		return err
	}
	if err := backend.DeleteSecurityGroupRule(ctx, d.Id()); err != nil && !errors.Is(err, sdn.ErrNotFound) {
		return fmt.Errorf("failed to delete security group rule %s: %w", d.Id(), err)
	}
	return nil
}
