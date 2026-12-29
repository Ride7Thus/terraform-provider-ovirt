package ovirt

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"

	"github.com/ovirt/terraform-provider-ovirt/internal/service"
)

func autoscalingGroupFields() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"name": {
			Type:         schema.TypeString,
			Required:     true,
			ValidateFunc: validation.StringLenBetween(1, 255),
		},
		"naming_template": {
			Type:         schema.TypeString,
			Required:     true,
			ValidateFunc: validation.StringIsNotEmpty,
			Description:  "The VMs are called <naming_template>-<six characters>",
		},
		"launch_template_id": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "ID of the ovirt_launch_template",
		},
		"launch_template_version": {
			Type:     schema.TypeString,
			Optional: true,
			Default:  "$Default",
			ValidateFunc: validation.StringMatch(regexp.MustCompile(`^(\$Default|\$Latest|[1-9][0-9]{0,8})$`),
				"must be a number, $Default or $Latest"),
		},
		"cluster_profile_id": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "ID of the ovirt_autoscaling_cluster_profile",
		},
		"min_size": {Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntAtLeast(0)},
		"max_size": {Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntAtLeast(0)},
		"desired_capacity": {
			Type:         schema.TypeInt,
			Optional:     true,
			Computed:     true,
			ValidateFunc: validation.IntAtLeast(0),
			Description:  "Number of instances. If it is not set, a new group has min_size, and later it stays as it is",
		},
		"scaling_mode": {
			Type:         schema.TypeString,
			Optional:     true,
			Default:      "metrics",
			ValidateFunc: validation.StringInSlice([]string{"metrics", "manual"}, false),
			Description:  "metrics: the policies change desired_capacity as well",
		},
		"soft_scale_down_enabled": {Type: schema.TypeBool, Optional: true, Default: true},
		"tags": {
			Type:     schema.TypeMap,
			Optional: true,
			Elem:     &schema.Schema{Type: schema.TypeString},
		},
		"termination_notice_seconds": {
			Type:         schema.TypeInt,
			Optional:     true,
			Default:      120,
			ValidateFunc: validation.Any(validation.IntInSlice([]int{0}), validation.IntBetween(60, 3600)),
		},
		"new_instances_protected_from_scale_in": {Type: schema.TypeBool, Optional: true, Default: false},
		"health_check_type": {
			Type:         schema.TypeString,
			Optional:     true,
			Default:      "ovirt",
			ValidateFunc: validation.StringInSlice([]string{"ovirt", "lb"}, false),
			Description:  "ovirt: the status of the VM, lb: also the health checks of the load balancers",
		},
		"health_check_grace_period": {
			Type:         schema.TypeInt,
			Optional:     true,
			Default:      300,
			ValidateFunc: validation.IntBetween(0, 7200),
			Description:  "Seconds",
		},
		"instance_maintenance_policy": {
			Type:     schema.TypeList,
			Optional: true,
			MaxItems: 1,
			Elem: &schema.Resource{Schema: map[string]*schema.Schema{
				"min_healthy_percentage": {Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntBetween(0, 100)},
				"max_healthy_percentage": {Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntBetween(100, 200)},
			}},
		},
		"max_instance_lifetime": {
			Type:         schema.TypeInt,
			Optional:     true,
			ValidateFunc: validation.Any(validation.IntInSlice([]int{0}), validation.IntBetween(86400, 31536000)),
			Description:  "Seconds until an instance is replaced",
		},
		"network_interfaces": {
			Type:     schema.TypeList,
			Optional: true,
			Elem: &schema.Resource{Schema: map[string]*schema.Schema{
				"nic":        {Type: schema.TypeString, Required: true, Description: "Name of the vNIC"},
				"network_id": {Type: schema.TypeString, Required: true, Description: "ID of the ovirt_network"},
				"security_group_ids": idSetSchema(
					"IDs of the ovirt_security_group of the vNICs, the default group if not set. Needs legacy_network = false"),
			}},
		},
	}
}

// refreshPreferences are the arguments of instance_refresh.
func refreshPreferences() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"min_healthy_percentage": {Type: schema.TypeInt, Optional: true, ValidateFunc: validation.IntBetween(0, 100)},
		"max_healthy_percentage": {Type: schema.TypeInt, Optional: true, ValidateFunc: validation.IntBetween(100, 200)},
		"instance_warmup":        {Type: schema.TypeInt, Optional: true, ValidateFunc: validation.IntBetween(0, 7200)},
		"skip_matching": {
			Type:        schema.TypeBool,
			Optional:    true,
			Default:     true,
			Description: "Keep instances that are up to date",
		},
		"checkpoint_percentages": {Type: schema.TypeList, Optional: true, Elem: &schema.Schema{Type: schema.TypeInt}},
		"checkpoint_delay": {
			Type:         schema.TypeInt,
			Optional:     true,
			Default:      3600,
			ValidateFunc: validation.IntBetween(0, 172800),
		},
		"auto_rollback": {Type: schema.TypeBool, Optional: true, Default: false},
		"scale_in_protected_instances": {
			Type:         schema.TypeString,
			Optional:     true,
			Default:      "Ignore",
			ValidateFunc: validation.StringInSlice([]string{"Refresh", "Ignore", "Wait"}, false),
		},
	}
}

func resourceOvirtAutoscalingGroup(c *providerContext) *schema.Resource {
	fields := autoscalingGroupFields()
	fields["instance_refresh"] = &schema.Schema{
		Type:        schema.TypeList,
		Optional:    true,
		MaxItems:    1,
		Description: "Replace the instances after a change of the launch template or of the networks",
		Elem:        &schema.Resource{Schema: refreshPreferences()},
	}
	fields["wait_for_instances"] = &schema.Schema{
		Type:        schema.TypeBool,
		Optional:    true,
		Default:     false,
		Description: "Wait until desired_capacity instances are in service, and for the end of an instance refresh",
	}
	return &schema.Resource{
		Description:          "VMs ovirt-autoscaling creates and removes as they are needed.",
		CreateWithoutTimeout: withContext(c.resourceOvirtAutoscalingGroupCreate),
		ReadWithoutTimeout:   withContext(c.resourceOvirtAutoscalingGroupRead),
		UpdateWithoutTimeout: withContext(c.resourceOvirtAutoscalingGroupUpdate),
		DeleteWithoutTimeout: withContext(c.resourceOvirtAutoscalingGroupDelete),
		Importer:             importWith(map[string]interface{}{"wait_for_instances": false}),
		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(30 * time.Minute),
			Update: schema.DefaultTimeout(60 * time.Minute),
			Delete: schema.DefaultTimeout(30 * time.Minute),
		},
		CustomizeDiff: c.planAutoscalingGroup,
		Schema:        fields,
	}
}

func (c *providerContext) planAutoscalingGroup(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if c.networks.legacy {
		for i := range d.Get("network_interfaces").([]interface{}) {
			if d.Get(fmt.Sprintf("network_interfaces.%d.security_group_ids", i)).(*schema.Set).Len() > 0 {
				return legacyNetworkError("security_group_ids")
			}
		}
	}
	return planSizes(d, "desired_capacity")
}

// planSizes checks the sizes of a group, without a key for the desired one only the limits.
func planSizes(d *schema.ResourceDiff, desiredKey string) error {
	if !d.NewValueKnown("min_size") || !d.NewValueKnown("max_size") {
		return nil
	}
	minSize, maxSize := d.Get("min_size").(int), d.Get("max_size").(int)
	if minSize > maxSize {
		return fmt.Errorf("min_size (%d) must not be greater than max_size (%d)", minSize, maxSize)
	}
	if desiredKey == "" {
		return nil
	}
	// the service would change it at once, and every plan would change it back
	if config := d.GetRawConfig(); !config.IsNull() && d.NewValueKnown(desiredKey) && !config.GetAttr(desiredKey).IsNull() {
		if desired := d.Get(desiredKey).(int); desired < minSize || desired > maxSize {
			return fmt.Errorf("%s (%d) must be between min_size (%d) and max_size (%d)", desiredKey, desired, minSize, maxSize)
		}
	}
	return nil
}

func (c *providerContext) resourceOvirtAutoscalingGroupCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	request := configuredFields(d, autoscalingGroupFields())
	request["desired_capacity"] = sizeInRange(d, "desired_capacity")
	group, err := c.autoscaling.Create(ctx, request, "groups")
	if err != nil {
		return err
	}
	d.SetId(group["id"].(string))
	if d.Get("wait_for_instances").(bool) {
		if err := c.waitForInstances(ctx, d.Id(), d.Timeout(schema.TimeoutCreate)); err != nil {
			return err
		}
	}
	return c.resourceOvirtAutoscalingGroupRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtAutoscalingGroupRead(ctx context.Context, d *schema.ResourceData, _ interface{}) error {
	group, err := c.autoscaling.Get(ctx, "groups", d.Id())
	if errors.Is(err, service.ErrNotFound) || err == nil && group["marked_for_deletion"] == true {
		d.SetId("")
		return nil
	}
	if err != nil {
		return err
	}
	return setFields(d, autoscalingGroupFields(), group)
}

func (c *providerContext) resourceOvirtAutoscalingGroupUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	d.Partial(true)
	changes := changedFields(d, autoscalingGroupFields())
	refresh := false
	if len(d.Get("instance_refresh").([]interface{})) > 0 {
		for _, key := range []string{"launch_template_id", "launch_template_version", "network_interfaces"} {
			_, changed := changes[key]
			refresh = refresh || changed
		}
	}
	if refresh {
		// The refresh changes the launch template of the group. So it knows the former one
		// and can go back to it.
		delete(changes, "launch_template_id")
		delete(changes, "launch_template_version")
	}
	if desired := sizeInRange(d, "desired_capacity"); desired != d.Get("desired_capacity").(int) {
		changes["desired_capacity"] = desired
	}
	if len(changes) > 0 {
		if _, err := c.autoscaling.Update(ctx, changes, "groups", d.Id()); err != nil {
			return err
		}
	}
	refreshID := ""
	if refresh {
		started, err := c.autoscaling.Create(ctx, service.Fields{
			"desired_configuration": service.Fields{
				"launch_template_id":      d.Get("launch_template_id"),
				"launch_template_version": d.Get("launch_template_version"),
			},
			"preferences": expandRefreshPreferences(d),
		}, "groups", d.Id(), "instance-refreshes")
		if err != nil {
			return fmt.Errorf("failed to start an instance refresh: %w", err)
		}
		refreshID = started["id"].(string)
	}
	// what follows is no longer about the configuration of the group
	d.Partial(false)
	if d.Get("wait_for_instances").(bool) {
		if refreshID != "" {
			if err := c.waitForRefresh(ctx, refreshID, d.Timeout(schema.TimeoutUpdate)); err != nil {
				return err
			}
		}
		if err := c.waitForInstances(ctx, d.Id(), d.Timeout(schema.TimeoutUpdate)); err != nil {
			return err
		}
	}
	return c.resourceOvirtAutoscalingGroupRead(ctx, d, meta)
}

// sizeInRange returns the desired size, or the nearest one that is allowed if it is not
// configured.
func sizeInRange(d *schema.ResourceData, desired string) int {
	return min(max(d.Get(desired).(int), d.Get("min_size").(int)), d.Get("max_size").(int))
}

func expandRefreshPreferences(d *schema.ResourceData) service.Fields {
	values, _ := d.Get("instance_refresh").([]interface{})[0].(map[string]interface{})
	preferences := objectToAPI(refreshPreferences(), values)
	// 0 is a value of these two, only the configuration tells it from none
	config := d.GetRawConfig()
	if config.IsNull() {
		return preferences
	}
	block := config.GetAttr("instance_refresh").AsValueSlice()[0]
	for _, key := range []string{"min_healthy_percentage", "instance_warmup"} {
		if !block.GetAttr(key).IsNull() {
			preferences[key] = values[key]
		}
	}
	return preferences
}

func (c *providerContext) resourceOvirtAutoscalingGroupDelete(ctx context.Context, d *schema.ResourceData, _ interface{}) error {
	err := c.autoscaling.Delete(ctx, "groups", d.Id())
	if errors.Is(err, service.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	// the service removes the VMs first
	return c.waitUntilGone(ctx, fmt.Sprintf("autoscaling group %s", d.Id()), d.Timeout(schema.TimeoutDelete), func() (bool, error) {
		_, err := c.autoscaling.Get(ctx, "groups", d.Id())
		if errors.Is(err, service.ErrNotFound) {
			return true, nil
		}
		return false, err
	})
}

// waitUntilGone waits for something the service removes in the background.
func (c *providerContext) waitUntilGone(ctx context.Context, what string, timeout time.Duration, gone func() (bool, error)) error {
	log.Printf("[DEBUG] Wait until %s is gone", what)
	wait := &retry.StateChangeConf{
		Pending: []string{"removing"},
		Target:  []string{"gone"},
		Refresh: func() (interface{}, string, error) {
			done, err := gone()
			if done {
				return what, "gone", err
			}
			return what, "removing", err
		},
		Timeout:    timeout,
		MinTimeout: 5 * time.Second,
	}
	if _, err := wait.WaitForStateContext(ctx); err != nil {
		return fmt.Errorf("error waiting until %s is gone: %w", what, err)
	}
	return nil
}

func (c *providerContext) waitForInstances(ctx context.Context, groupID string, timeout time.Duration) error {
	wait := &retry.StateChangeConf{
		Pending: []string{"starting"},
		Target:  []string{"in service"},
		Refresh: func() (interface{}, string, error) {
			group, err := c.autoscaling.Get(ctx, "groups", groupID)
			if err != nil {
				return nil, "", err
			}
			instances, err := c.autoscaling.List(ctx, "groups", groupID, "instances")
			if err != nil {
				return nil, "", err
			}
			if desired, _ := group["desired_capacity"].(float64); instancesInService(instances) < int(desired) {
				return group, "starting", nil
			}
			return group, "in service", nil
		},
		Timeout:    timeout,
		MinTimeout: 10 * time.Second,
	}
	if _, err := wait.WaitForStateContext(ctx); err != nil {
		return fmt.Errorf("error waiting for the instances of autoscaling group %s: %w%s", groupID, err, c.lastFailure(ctx, groupID))
	}
	return nil
}

func instancesInService(instances []service.Object) int {
	count := 0
	for _, instance := range instances {
		if instance["lifecycle_state"] == "InService" && instance["health_status"] == "Healthy" {
			count++
		}
	}
	return count
}

// lastFailure tells what the group has tried in vain.
func (c *providerContext) lastFailure(ctx context.Context, groupID string) string {
	activities, err := c.autoscaling.List(ctx, "groups", groupID, "activities")
	if err != nil {
		return ""
	}
	// the newest one is the first
	for _, activity := range activities {
		if activity["status"] == "Failed" {
			message, _ := activity["status_message"].(string)
			return strings.TrimSuffix(fmt.Sprintf(", last failure: %v: %s", activity["description"], message), ": ")
		}
	}
	return ""
}

func (c *providerContext) waitForRefresh(ctx context.Context, id string, timeout time.Duration) error {
	wait := &retry.StateChangeConf{
		Pending: []string{"Pending", "InProgress", "Cancelling", "RollbackInProgress"},
		Target:  []string{"Successful"},
		Refresh: func() (interface{}, string, error) {
			refresh, err := c.autoscaling.Get(ctx, "instance-refreshes", id)
			if err != nil {
				return nil, "", err
			}
			status, _ := refresh["status"].(string)
			switch status {
			case "Failed", "Cancelled", "RollbackSuccessful", "RollbackFailed":
				reason, _ := refresh["status_reason"].(string)
				return refresh, status, fmt.Errorf("it is %s: %s", status, reason)
			}
			return refresh, status, nil
		},
		Timeout:    timeout,
		MinTimeout: 10 * time.Second,
	}
	if _, err := wait.WaitForStateContext(ctx); err != nil {
		return fmt.Errorf("error waiting for instance refresh %s: %w", id, err)
	}
	return nil
}
