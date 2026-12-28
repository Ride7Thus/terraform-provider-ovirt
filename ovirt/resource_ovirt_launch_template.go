package ovirt

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"

	"github.com/ovirt/terraform-provider-ovirt/internal/autoscaling"
)

func idSetSchema(description string) *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeSet,
		Optional:    true,
		Elem:        &schema.Schema{Type: schema.TypeString},
		Description: description,
	}
}

func optionalCountSchema(description string, conflicts ...string) *schema.Schema {
	return &schema.Schema{
		Type:          schema.TypeInt,
		Optional:      true,
		ValidateFunc:  validation.IntAtLeast(1),
		ConflictsWith: conflicts,
		Description:   description,
	}
}

// launchTemplateFields are the ones of the launch template itself, versions do not have
// them.
func launchTemplateFields() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"name": {
			Type:         schema.TypeString,
			Required:     true,
			ValidateFunc: validation.StringLenBetween(1, 128),
		},
		"description": {
			Type:         schema.TypeString,
			Optional:     true,
			ValidateFunc: validation.StringLenBetween(0, 255),
		},
	}
}

// launchTemplateVersionFields can not change in a version, a change is a new one.
func launchTemplateVersionFields() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"version_description": {
			Type:         schema.TypeString,
			Optional:     true,
			ValidateFunc: validation.StringLenBetween(0, 255),
		},
		"template_id": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "ID of the template of the engine the VMs are cloned from",
		},
		"cluster_id": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "ID of the cluster, the one of the template if not set",
		},
		"cpu":              optionalCountSchema("vCPUs instead of those of the template"),
		"memory_gb":        optionalCountSchema("GiB instead of the memory of the template"),
		"instance_type_id": {Type: schema.TypeString, Optional: true, ConflictsWith: []string{"cpu", "memory_gb"}},
		"cpu_profile_id":   {Type: schema.TypeString, Optional: true},
		"disk_size_gb":     optionalCountSchema("GiB the boot disk is grown to"),
		"vnic_profiles": {
			Type:     schema.TypeList,
			Optional: true,
			Elem: &schema.Resource{Schema: map[string]*schema.Schema{
				"nic": {
					Type:        schema.TypeString,
					Required:    true,
					Description: "Name of the vNIC, one the template does not have is added",
				},
				"vnic_profile_id": {Type: schema.TypeString, Required: true},
			}},
		},
		"placement": {
			Type:     schema.TypeList,
			Optional: true,
			MaxItems: 1,
			Elem: &schema.Resource{Schema: map[string]*schema.Schema{
				"affinity": {
					Type:         schema.TypeString,
					Optional:     true,
					ValidateFunc: validation.StringInSlice([]string{"migratable", "user_migratable", "pinned"}, false),
				},
				"host_ids":           idSetSchema("Hosts the VMs may run on"),
				"affinity_group_ids": idSetSchema("Affinity groups for the VMs"),
				"affinity_label_ids": idSetSchema("Affinity labels for the VMs"),
			}},
		},
		"custom_properties": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem: &schema.Resource{Schema: map[string]*schema.Schema{
				"name":  {Type: schema.TypeString, Required: true},
				"value": {Type: schema.TypeString, Required: true},
			}},
		},
		"initialization": {
			Type:        schema.TypeList,
			Optional:    true,
			MaxItems:    1,
			Description: "Replaces what is set here in the initialization of the template",
			Elem: &schema.Resource{Schema: map[string]*schema.Schema{
				"custom_script": {
					Type:        schema.TypeString,
					Optional:    true,
					Description: "cloud-config, ignition config or sysprep answer file, as the operating system of the template needs it",
				},
				"user_name":           {Type: schema.TypeString, Optional: true},
				"authorized_ssh_keys": {Type: schema.TypeString, Optional: true},
				"dns_servers":         {Type: schema.TypeString, Optional: true, Description: "Separated by spaces"},
				"dns_search":          {Type: schema.TypeString, Optional: true, Description: "Separated by spaces"},
				"timezone":            {Type: schema.TypeString, Optional: true},
				"regenerate_ssh_keys": {Type: schema.TypeBool, Optional: true, Default: true},
				"nic_configurations": {
					Type:     schema.TypeList,
					Optional: true,
					Elem: &schema.Resource{Schema: map[string]*schema.Schema{
						"name": {Type: schema.TypeString, Required: true, Description: "Name in the guest"},
						"boot_protocol": {
							Type:         schema.TypeString,
							Optional:     true,
							Default:      "dhcp",
							ValidateFunc: validation.StringInSlice([]string{"dhcp", "static", "none"}, false),
						},
						"address": {Type: schema.TypeString, Optional: true},
						"netmask": {Type: schema.TypeString, Optional: true},
						"gateway": {Type: schema.TypeString, Optional: true},
						"on_boot": {Type: schema.TypeBool, Optional: true, Default: true},
					}},
				},
			}},
		},
		"tags": {
			Type:        schema.TypeMap,
			Optional:    true,
			Elem:        &schema.Schema{Type: schema.TypeString},
			Description: "Tags of the instances, those of the group win",
		},
		"lifecycle_helper": {
			Type:        schema.TypeBool,
			Optional:    true,
			Default:     true,
			Description: "Install the lifecycle helper in guests with cloud-init",
		},
	}
}

// newLaunchTemplateVersion tells that the change needs a new version. A value that is not
// known yet can be another one.
func newLaunchTemplateVersion(d interface {
	GetChange(string) (interface{}, interface{})
}, known func(key string) bool) bool {
	for key, field := range launchTemplateVersionFields() {
		if !known(key) || hasChange(d, key, field) {
			return true
		}
	}
	return false
}

func resourceOvirtLaunchTemplate(c *providerContext) *schema.Resource {
	fields := map[string]*schema.Schema{
		"update_default_version": {
			Type:        schema.TypeBool,
			Optional:    true,
			Default:     true,
			Description: "Make a new version the default one, groups with the version $Default launch it from then on",
		},
		"default_version": {Type: schema.TypeInt, Computed: true},
		"latest_version":  {Type: schema.TypeInt, Computed: true},
	}
	for _, more := range []map[string]*schema.Schema{launchTemplateFields(), launchTemplateVersionFields()} {
		for key, field := range more {
			fields[key] = field
		}
	}
	return &schema.Resource{
		Description:          "What the VMs of autoscaling groups are created with. Every change is a new version.",
		CreateWithoutTimeout: withContext(c.resourceOvirtLaunchTemplateCreate),
		ReadWithoutTimeout:   withContext(c.resourceOvirtLaunchTemplateRead),
		UpdateWithoutTimeout: c.resourceOvirtLaunchTemplateUpdate,
		DeleteWithoutTimeout: withContext(func(ctx context.Context, d *schema.ResourceData, _ interface{}) error {
			if err := c.autoscaling.Delete(ctx, "launch-templates", d.Id()); err != nil && !errors.Is(err, autoscaling.ErrNotFound) {
				return err
			}
			return nil
		}),
		Importer: importWith(map[string]interface{}{"update_default_version": true}),
		CustomizeDiff: func(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
			if d.Id() == "" {
				return nil
			}
			// what refers to the versions has to be updated in the same run
			changed := newLaunchTemplateVersion(d, d.NewValueKnown)
			if changed {
				if err := d.SetNewComputed("latest_version"); err != nil {
					return err
				}
			}
			if d.Get("update_default_version").(bool) && (changed || d.HasChange("update_default_version")) {
				return d.SetNewComputed("default_version")
			}
			return nil
		},
		Schema: fields,
	}
}

func (c *providerContext) resourceOvirtLaunchTemplateCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	request := configuredFields(d, launchTemplateFields())
	request["version"] = configuredFields(d, launchTemplateVersionFields())
	template, err := c.autoscaling.Create(ctx, request, "launch-templates")
	if err != nil {
		return err
	}
	d.SetId(template["id"].(string))
	return c.resourceOvirtLaunchTemplateRead(ctx, d, meta)
}

// versionNumber returns a number of the API as a part of a path.
func versionNumber(value interface{}) string {
	number, _ := value.(float64)
	return strconv.Itoa(int(number))
}

func (c *providerContext) resourceOvirtLaunchTemplateRead(ctx context.Context, d *schema.ResourceData, _ interface{}) error {
	template, err := c.autoscaling.Get(ctx, "launch-templates", d.Id())
	if errors.Is(err, autoscaling.ErrNotFound) {
		d.SetId("")
		return nil
	}
	if err != nil {
		return err
	}
	version, err := c.autoscaling.Get(ctx, "launch-templates", d.Id(), "versions", versionNumber(template["latest_version"]))
	if err != nil {
		return err
	}
	if err := setFields(d, launchTemplateFields(), template); err != nil {
		return err
	}
	d.Set("default_version", template["default_version"])
	d.Set("latest_version", template["latest_version"])
	return setFields(d, launchTemplateVersionFields(), version)
}

func (c *providerContext) resourceOvirtLaunchTemplateUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	d.Partial(true)
	changes := changedFields(d, launchTemplateFields())
	var warnings interface{}
	if newLaunchTemplateVersion(d, func(string) bool { return true }) {
		version, err := c.autoscaling.Create(ctx, configuredFields(d, launchTemplateVersionFields()), "launch-templates", d.Id(), "versions")
		if err != nil {
			return diag.FromErr(err)
		}
		warnings = version["warnings"]
	}
	if d.Get("update_default_version").(bool) {
		template, err := c.autoscaling.Get(ctx, "launch-templates", d.Id())
		if err != nil {
			return diag.FromErr(err)
		}
		if template["default_version"] != template["latest_version"] {
			changes["default_version"] = template["latest_version"]
		}
	}
	if len(changes) > 0 {
		if _, err := c.autoscaling.Update(ctx, changes, "launch-templates", d.Id()); err != nil {
			return append(serviceWarnings(warnings), diag.FromErr(err)...)
		}
	}
	d.Partial(false)
	return append(serviceWarnings(warnings), diag.FromErr(c.resourceOvirtLaunchTemplateRead(ctx, d, meta))...)
}

// serviceWarnings are about something the service has accepted but that may not work.
func serviceWarnings(value interface{}) diag.Diagnostics {
	var result diag.Diagnostics
	list, _ := value.([]interface{})
	for _, warning := range list {
		result = append(result, diag.Diagnostic{Severity: diag.Warning, Summary: fmt.Sprint(warning)})
	}
	return result
}
