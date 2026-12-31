package ovirt

import (
	"context"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/ovirt/terraform-provider-ovirt/internal/service"
)

func computedFields(fieldType schema.ValueType, names ...string) map[string]*schema.Schema {
	fields := map[string]*schema.Schema{}
	for _, name := range names {
		fields[name] = &schema.Schema{Type: fieldType, Computed: true}
	}
	return fields
}

func mergeFields(all ...map[string]*schema.Schema) map[string]*schema.Schema {
	result := map[string]*schema.Schema{}
	for _, fields := range all {
		for key, field := range fields {
			result[key] = field
		}
	}
	return result
}

func autoscalingDataSource(c *providerContext, name, collection, description string, attributes map[string]*schema.Schema) *schema.Resource {
	return serviceDataSource(func() *service.Client { return c.autoscaling }, name, collection, description, attributes)
}

// serviceDataSource has all objects of a collection whose name matches name_regex. The
// client is there only once the provider is configured.
func serviceDataSource(client func() *service.Client, name, collection, description string, attributes map[string]*schema.Schema) *schema.Resource {
	return &schema.Resource{
		Description: description,
		ReadWithoutTimeout: withContext(func(ctx context.Context, d *schema.ResourceData, _ interface{}) error {
			objects, err := client().List(ctx, collection)
			if err != nil {
				return err
			}
			matches := nameFilter(d)
			var found []map[string]interface{}
			for _, object := range objects {
				if objectName, _ := object["name"].(string); matches(objectName) && object["marked_for_deletion"] != true {
					found = append(found, flattenAttributes(attributes, object))
				}
			}
			return setDataSource(d, name, found, "name_regex")
		}),
		Schema: map[string]*schema.Schema{
			"name_regex": dataSourceNameRegexSchema(),
			name:         computedList(attributes),
		},
	}
}

func flattenAttributes(attributes map[string]*schema.Schema, object map[string]interface{}) map[string]interface{} {
	values := map[string]interface{}{}
	for key, field := range attributes {
		value, _ := apiValue(object, key)
		values[key] = fromAPI(field, value)
	}
	return values
}

func dataSourceOvirtAutoscalingGroups(c *providerContext) *schema.Resource {
	return autoscalingDataSource(c, "autoscaling_groups", "groups", "Groups of ovirt-autoscaling.", mergeFields(
		computedFields(schema.TypeString, "id", "name", "naming_template", "launch_template_id", "launch_template_version",
			"cluster_profile_id", "scaling_mode"),
		computedFields(schema.TypeInt, "min_size", "max_size", "desired_capacity"),
		map[string]*schema.Schema{"tags": {Type: schema.TypeMap, Computed: true, Elem: &schema.Schema{Type: schema.TypeString}}},
	))
}

func dataSourceOvirtLaunchTemplates(c *providerContext) *schema.Resource {
	return autoscalingDataSource(c, "launch_templates", "launch-templates", "Launch templates of ovirt-autoscaling.", mergeFields(
		computedFields(schema.TypeString, "id", "name", "description"),
		computedFields(schema.TypeInt, "default_version", "latest_version"),
	))
}

func dataSourceOvirtAutoscalingNotificationTargets(c *providerContext) *schema.Resource {
	return autoscalingDataSource(c, "notification_targets", "notification-targets", "Notification targets of ovirt-autoscaling.",
		computedFields(schema.TypeString, "id", "name", "type"))
}

// dataSourceOvirtAutoscalingInstances may have an empty list: a group can have no
// instances.
func dataSourceOvirtAutoscalingInstances(c *providerContext) *schema.Resource {
	attributes := mergeFields(
		computedFields(schema.TypeString, "vm_id", "lifecycle_state", "health_status", "launch_template_id"),
		computedFields(schema.TypeInt, "launch_template_version"),
		computedFields(schema.TypeBool, "protected_from_scale_in"),
	)
	return &schema.Resource{
		Description: "The VMs of a group of ovirt-autoscaling.",
		ReadWithoutTimeout: withContext(func(ctx context.Context, d *schema.ResourceData, _ interface{}) error {
			objects, err := c.autoscaling.List(ctx, "groups", d.Get("autoscaling_group_id").(string), "instances")
			if err != nil {
				return err
			}
			found := make([]map[string]interface{}, 0, len(objects))
			for _, object := range objects {
				found = append(found, flattenAttributes(attributes, object))
			}
			d.SetId(dataSourceID(d, "autoscaling_group_id"))
			return d.Set("instances", found)
		}),
		Schema: map[string]*schema.Schema{
			"autoscaling_group_id": {Type: schema.TypeString, Required: true},
			"instances":            computedList(attributes),
		},
	}
}
