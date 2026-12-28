package ovirt

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"

	"github.com/ovirt/terraform-provider-ovirt/internal/autoscaling"
)

func resourceOvirtAutoscalingClusterProfile(c *providerContext) *schema.Resource {
	return autoscalingObject{
		description: "The limit for the VMs of the autoscaling groups that use it.",
		collection:  "cluster-profiles",
		fields: map[string]*schema.Schema{
			"cpu_max": {
				Type:         schema.TypeInt,
				Required:     true,
				ValidateFunc: validation.IntAtLeast(1),
				Description:  "vCPUs",
			},
			"ram_max": {
				Type:         schema.TypeInt,
				Required:     true,
				ValidateFunc: validation.IntAtLeast(1),
				Description:  "GiB",
			},
		},
	}.resource(c)
}

func resourceOvirtAutoscalingPolicy(c *providerContext) *schema.Resource {
	return autoscalingObject{
		description: "A rule that changes the capacity of an ovirt_autoscaling_group with scaling_mode metrics.",
		collection:  "policies",
		ofGroup:     "policies",
		fields: map[string]*schema.Schema{
			"metric_name": {
				Type:         schema.TypeString,
				Required:     true,
				ValidateFunc: validation.StringInSlice([]string{"cpu", "ram"}, false),
			},
			"comparison_operator": {
				Type:         schema.TypeString,
				Required:     true,
				ValidateFunc: validation.StringInSlice([]string{">", ">=", "<", "<="}, false),
				Description:  "> and >= add instances, < and <= remove them",
			},
			"threshold": {
				Type:         schema.TypeFloat,
				Required:     true,
				ValidateFunc: validation.FloatBetween(0, 100),
				Description:  "Percent",
			},
			"evaluation_period": {
				Type:         schema.TypeInt,
				Required:     true,
				ValidateFunc: validation.IntAtLeast(1),
				Description:  "Minutes",
			},
			"adjustment_value": {
				Type:         schema.TypeInt,
				Required:     true,
				ValidateFunc: validation.IntAtLeast(1),
				Description:  "Instances to add or remove",
			},
		},
	}.resource(c)
}

func resourceOvirtAutoscalingLifecycleHook(c *providerContext) *schema.Resource {
	return autoscalingObject{
		description: "Lets new or leaving instances of an ovirt_autoscaling_group wait until something is done for them.",
		collection:  "lifecycle-hooks",
		ofGroup:     "lifecycle-hooks",
		fields: map[string]*schema.Schema{
			"name": {
				Type:     schema.TypeString,
				Required: true,
			},
			"transition": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
				ValidateFunc: validation.StringInSlice([]string{
					"autoscaling:EC2_INSTANCE_LAUNCHING", "autoscaling:EC2_INSTANCE_TERMINATING"}, false),
			},
			"default_result": {
				Type:         schema.TypeString,
				Optional:     true,
				Default:      "ABANDON",
				ValidateFunc: validation.StringInSlice([]string{"CONTINUE", "ABANDON"}, false),
				Description:  "What happens after heartbeat_timeout",
			},
			"heartbeat_timeout": {
				Type:         schema.TypeInt,
				Optional:     true,
				Default:      3600,
				ValidateFunc: validation.IntBetween(30, 7200),
				Description:  "Seconds",
			},
			"notification_target_id": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "ID of the ovirt_autoscaling_notification_target that gets a message for every instance",
			},
			"notification_metadata": {
				Type:         schema.TypeString,
				Optional:     true,
				ValidateFunc: validation.StringLenBetween(0, 1023),
				Description:  "Passed on in the message",
			},
		},
	}.resource(c)
}

func resourceOvirtAutoscalingNotificationTarget(c *providerContext) *schema.Resource {
	return autoscalingObject{
		description: "Where ovirt-autoscaling sends the messages of lifecycle hooks and groups.",
		collection:  "notification-targets",
		fields: map[string]*schema.Schema{
			"name": {
				Type:         schema.TypeString,
				Required:     true,
				ValidateFunc: validation.StringLenBetween(1, 128),
			},
			"type": {
				Type:         schema.TypeString,
				Required:     true,
				ForceNew:     true,
				ValidateFunc: validation.StringInSlice([]string{"webhook", "sns", "sqs", "amqp"}, false),
			},
			"url":           {Type: schema.TypeString, Optional: true, Description: "For webhook, sqs and amqp"},
			"topic_arn":     {Type: schema.TypeString, Optional: true, Description: "For sns"},
			"region":        {Type: schema.TypeString, Optional: true, Description: "For sns and sqs"},
			"endpoint_url":  {Type: schema.TypeString, Optional: true, Description: "For sns and sqs outside of AWS"},
			"access_key_id": {Type: schema.TypeString, Optional: true, Description: "For sns and sqs"},
			"exchange":      {Type: schema.TypeString, Optional: true, Description: "For amqp"},
			"routing_key":   {Type: schema.TypeString, Optional: true, Description: "For amqp"},
			"verify_tls":    {Type: schema.TypeBool, Optional: true, Default: true},
			"ca_file":       {Type: schema.TypeString, Optional: true, Description: "CA bundle on the host of the service"},
			"secret": {
				Type:        schema.TypeString,
				Optional:    true,
				Sensitive:   true,
				Description: "HMAC key of a webhook, secret access key of AWS or password for amqp. The service does not return it",
			},
		},
	}.resource(c)
}

var autoscalingEvents = []string{
	"autoscaling:EC2_INSTANCE_LAUNCH",
	"autoscaling:EC2_INSTANCE_LAUNCH_ERROR",
	"autoscaling:EC2_INSTANCE_TERMINATE",
	"autoscaling:EC2_INSTANCE_TERMINATE_ERROR",
	"autoscaling:EC2_INSTANCE_TERMINATION_WARNING",
	"autoscaling:EC2_INSTANCE_TERMINATION_WARNING_CANCELLED",
}

// resourceOvirtAutoscalingNotification has no ID in the service, a group can have one for
// every target.
func resourceOvirtAutoscalingNotification(c *providerContext) *schema.Resource {
	fields := map[string]*schema.Schema{
		"events": {
			Type:     schema.TypeSet,
			Required: true,
			MinItems: 1,
			Elem:     &schema.Schema{Type: schema.TypeString, ValidateFunc: validation.StringInSlice(autoscalingEvents, false)},
		},
	}
	path := func(d *schema.ResourceData) []string {
		return []string{"groups", d.Get("autoscaling_group_id").(string), "notifications", d.Get("notification_target_id").(string)}
	}
	read := func(ctx context.Context, d *schema.ResourceData, _ interface{}) error {
		ids, err := parseResourceID(d.Id(), 2)
		if err != nil {
			return err
		}
		notifications, err := c.autoscaling.List(ctx, "groups", ids[0], "notifications")
		if err != nil && !errors.Is(err, autoscaling.ErrNotFound) {
			return err
		}
		for _, notification := range notifications {
			if notification["notification_target_id"] == ids[1] {
				d.Set("autoscaling_group_id", ids[0])
				d.Set("notification_target_id", ids[1])
				return setFields(d, fields, notification)
			}
		}
		d.SetId("")
		return nil
	}
	put := func(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
		d.Partial(true)
		if _, err := c.autoscaling.Put(ctx, configuredFields(d, fields), path(d)...); err != nil {
			return err
		}
		d.Partial(false)
		d.SetId(fmt.Sprintf("%s:%s", d.Get("autoscaling_group_id"), d.Get("notification_target_id")))
		return read(ctx, d, meta)
	}
	return &schema.Resource{
		Description:          "Events of an ovirt_autoscaling_group an ovirt_autoscaling_notification_target gets messages for.",
		CreateWithoutTimeout: withContext(put),
		ReadWithoutTimeout:   withContext(read),
		UpdateWithoutTimeout: withContext(put),
		DeleteWithoutTimeout: withContext(func(ctx context.Context, d *schema.ResourceData, _ interface{}) error {
			if err := c.autoscaling.Delete(ctx, path(d)...); err != nil && !errors.Is(err, autoscaling.ErrNotFound) {
				return err
			}
			return nil
		}),
		Importer: &schema.ResourceImporter{StateContext: schema.ImportStatePassthroughContext},
		Schema: map[string]*schema.Schema{
			"autoscaling_group_id": autoscalingGroupIDSchema(),
			"notification_target_id": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "ID of the ovirt_autoscaling_notification_target",
			},
			"events": fields["events"],
		},
	}
}
