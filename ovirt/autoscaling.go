package ovirt

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/ovirt/terraform-provider-ovirt/internal/service"
)

// The resources of ovirt-autoscaling and ovirt-k8s-service have the fields of their APIs. So
// their schemas also describe the requests: toAPI and fromAPI convert the values.

// autoscalingNames are the fields that are called differently here.
var autoscalingNames = map[string]string{
	"cluster_profile_id":  "cluster_configuration_profile_id",
	"version_description": "description",
	"vm_id":               "instance_id",
}

func apiName(key string) string {
	if name, ok := autoscalingNames[key]; ok {
		return name
	}
	return key
}

// apiValue returns the value of a field in an answer. An object may have the name that is
// used here as well.
func apiValue(object service.Object, key string) (interface{}, bool) {
	value, ok := object[key]
	if !ok {
		value, ok = object[apiName(key)]
	}
	return value, ok
}

// isBlock tells that the field is an object in the API and not a list of them.
func isBlock(s *schema.Schema) bool {
	_, ok := s.Elem.(*schema.Resource)
	return ok && s.MaxItems == 1
}

// toAPI returns the value for a request, nil if it is not configured.
func toAPI(s *schema.Schema, value interface{}) interface{} {
	switch s.Type {
	case schema.TypeString:
		if value == "" {
			return nil
		}
	case schema.TypeInt:
		if value == 0 && s.Optional && !s.Computed && s.Default == nil {
			return nil
		}
	case schema.TypeMap:
		if len(value.(map[string]interface{})) == 0 {
			return nil
		}
	case schema.TypeList, schema.TypeSet:
		if set, ok := value.(*schema.Set); ok {
			value = set.List()
		}
		list := value.([]interface{})
		if len(list) == 0 {
			return nil
		}
		elem, ok := s.Elem.(*schema.Resource)
		if !ok {
			return list
		}
		objects := make([]interface{}, len(list))
		for i, item := range list {
			// the item of an empty block is nil
			values, _ := item.(map[string]interface{})
			objects[i] = objectToAPI(elem.Schema, values)
		}
		if isBlock(s) {
			return objects[0]
		}
		return objects
	}
	return value
}

// objectToAPI leaves out what is not configured: the service has defaults for it.
func objectToAPI(fields map[string]*schema.Schema, values map[string]interface{}) service.Fields {
	result := service.Fields{}
	for key, field := range fields {
		if value, ok := values[key]; ok {
			if value = toAPI(field, value); value != nil {
				result[apiName(key)] = value
			}
		}
	}
	return result
}

// configuredFields are the fields for a new object.
func configuredFields(d *schema.ResourceData, fields map[string]*schema.Schema) service.Fields {
	values := map[string]interface{}{}
	for key := range fields {
		values[key] = d.Get(key)
	}
	return objectToAPI(fields, values)
}

// hasChange compares the values. HasChange of the SDK takes a block with a set in it for
// changed at any time.
func hasChange(d interface {
	GetChange(string) (interface{}, interface{})
}, key string, field *schema.Schema) bool {
	before, after := d.GetChange(key)
	return !reflect.DeepEqual(toAPI(field, before), toAPI(field, after))
}

// changedFields are the fields for an update. The service ignores null for lists and maps.
func changedFields(d *schema.ResourceData, fields map[string]*schema.Schema) service.Fields {
	result := service.Fields{}
	for key, field := range fields {
		if !hasChange(d, key, field) {
			continue
		}
		value := toAPI(field, d.Get(key))
		if value == nil {
			switch {
			case field.Type == schema.TypeMap:
				value = map[string]interface{}{}
			case (field.Type == schema.TypeList || field.Type == schema.TypeSet) && !isBlock(field):
				value = []interface{}{}
			case field.Sensitive:
				// null keeps a secret
				value = ""
			}
		}
		result[apiName(key)] = value
	}
	return result
}

// importWith imports by ID. The arguments that only the provider knows get their defaults.
func importWith(defaults map[string]interface{}) *schema.ResourceImporter {
	return &schema.ResourceImporter{
		StateContext: func(_ context.Context, d *schema.ResourceData, _ interface{}) ([]*schema.ResourceData, error) {
			for key, value := range defaults {
				if err := d.Set(key, value); err != nil {
					return nil, err
				}
			}
			return []*schema.ResourceData{d}, nil
		},
	}
}

// fromAPI returns the value for the state.
func fromAPI(s *schema.Schema, value interface{}) interface{} {
	if value == nil {
		return s.Default
	}
	elem, ok := s.Elem.(*schema.Resource)
	if !ok {
		return value
	}
	if isBlock(s) {
		value = []interface{}{value}
	}
	list, _ := value.([]interface{})
	objects := make([]interface{}, 0, len(list))
	for _, item := range list {
		object, _ := item.(map[string]interface{})
		values := map[string]interface{}{}
		for key, field := range elem.Schema {
			member, _ := apiValue(object, key)
			values[key] = fromAPI(field, member)
		}
		objects = append(objects, values)
	}
	return objects
}

// setFields writes the fields of an object to the state, except those the service does
// not return, like a secret.
func setFields(d *schema.ResourceData, fields map[string]*schema.Schema, object service.Object) error {
	for key, field := range fields {
		value, ok := apiValue(object, key)
		if !ok {
			continue
		}
		if err := d.Set(key, fromAPI(field, value)); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
	}
	return nil
}

// autoscalingObject is a kind of objects of ovirt-autoscaling that have nothing special.
type autoscalingObject struct {
	description string
	// collection is the path of the objects.
	collection string
	// ofGroup is the path for new ones below their group, empty if they have none.
	ofGroup string
	fields  map[string]*schema.Schema
}

func autoscalingGroupIDSchema() *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeString,
		Required:    true,
		ForceNew:    true,
		Description: "ID of the ovirt_autoscaling_group",
	}
}

func (o autoscalingObject) resource(c *providerContext) *schema.Resource {
	all := map[string]*schema.Schema{}
	for key, field := range o.fields {
		all[key] = field
	}
	if o.ofGroup != "" {
		all["autoscaling_group_id"] = autoscalingGroupIDSchema()
	}
	read := func(ctx context.Context, d *schema.ResourceData, _ interface{}) error {
		object, err := c.autoscaling.Get(ctx, o.collection, d.Id())
		if errors.Is(err, service.ErrNotFound) {
			d.SetId("")
			return nil
		}
		if err != nil {
			return err
		}
		return setFields(d, all, object)
	}
	return &schema.Resource{
		Description: o.description,
		CreateWithoutTimeout: withContext(func(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
			path := []string{o.collection}
			if o.ofGroup != "" {
				path = []string{"groups", d.Get("autoscaling_group_id").(string), o.ofGroup}
			}
			object, err := c.autoscaling.Create(ctx, configuredFields(d, o.fields), path...)
			if err != nil {
				return err
			}
			d.SetId(object["id"].(string))
			return read(ctx, d, meta)
		}),
		ReadWithoutTimeout: withContext(read),
		UpdateWithoutTimeout: withContext(func(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
			d.Partial(true)
			if _, err := c.autoscaling.Update(ctx, changedFields(d, o.fields), o.collection, d.Id()); err != nil {
				return err
			}
			d.Partial(false)
			return read(ctx, d, meta)
		}),
		DeleteWithoutTimeout: withContext(func(ctx context.Context, d *schema.ResourceData, _ interface{}) error {
			err := c.autoscaling.Delete(ctx, o.collection, d.Id())
			if errors.Is(err, service.ErrNotFound) {
				return nil
			}
			return err
		}),
		Importer: &schema.ResourceImporter{StateContext: schema.ImportStatePassthroughContext},
		Schema:   all,
	}
}
