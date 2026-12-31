package ovirt

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"sort"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"

	"github.com/ovirt/terraform-provider-ovirt/internal/service"
)

func kubernetesVersionFields() map[string]*schema.Schema {
	version := kubernetesMinorVersionSchema()
	version.ForceNew = true
	return map[string]*schema.Schema{
		"version": version,
		"default_os": {
			Type:         schema.TypeString,
			Required:     true,
			ValidateFunc: validation.StringIsNotEmpty,
			Description:  "Operating system of clusters that set none, one of the images",
		},
		"status": {
			Type:         schema.TypeString,
			Optional:     true,
			Default:      "available",
			ValidateFunc: validation.StringInSlice([]string{"available", "deprecated"}, false),
			Description:  "deprecated: no new clusters",
		},
		"images": {
			Type:        schema.TypeSet,
			Required:    true,
			MinItems:    1,
			Description: "Templates with the nodes, one of each operating system",
			Elem: &schema.Resource{Schema: map[string]*schema.Schema{
				"os": {Type: schema.TypeString, Required: true, ValidateFunc: validation.StringIsNotEmpty},
				"patch": {
					Type:     schema.TypeString,
					Required: true,
					ValidateFunc: validation.StringMatch(regexp.MustCompile(`^1\.(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})$`),
						"must be a release of Kubernetes, e.g. 1.37.5"),
				},
				"template_id": {Type: schema.TypeString, Required: true, ValidateFunc: validation.StringIsNotEmpty},
			}},
		},
	}
}

func resourceOvirtKubernetesVersion(c *providerContext) *schema.Resource {
	return &schema.Resource{
		Description:          "A Kubernetes version ovirt-k8s-service creates clusters of.",
		CreateWithoutTimeout: withContext(c.resourceOvirtKubernetesVersionCreate),
		ReadWithoutTimeout:   withContext(c.resourceOvirtKubernetesVersionRead),
		UpdateWithoutTimeout: withContext(c.resourceOvirtKubernetesVersionUpdate),
		DeleteWithoutTimeout: withContext(func(ctx context.Context, d *schema.ResourceData, _ interface{}) error {
			if err := c.kubernetes.Delete(ctx, "kubernetes-versions", d.Id()); !errors.Is(err, service.ErrNotFound) {
				return err
			}
			return nil
		}),
		Importer:      &schema.ResourceImporter{StateContext: schema.ImportStatePassthroughContext},
		CustomizeDiff: planKubernetesVersion,
		Schema:        kubernetesVersionFields(),
	}
}

func planKubernetesVersion(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if config := d.GetRawConfig(); config.IsNull() || !config.GetAttr("images").IsWhollyKnown() || !d.NewValueKnown("default_os") {
		return nil
	}
	seen := map[string]bool{}
	for _, item := range d.Get("images").(*schema.Set).List() {
		name := item.(map[string]interface{})["os"].(string)
		if seen[name] {
			return fmt.Errorf("images: %s is there twice", name)
		}
		seen[name] = true
	}
	if name := d.Get("default_os").(string); !seen[name] {
		return fmt.Errorf("default_os: there is no image of %s", name)
	}
	return nil
}

// kubernetesImages returns the images by their operating system, without it.
func kubernetesImages(value interface{}) map[string]service.Fields {
	images := map[string]service.Fields{}
	for _, item := range value.(*schema.Set).List() {
		image := item.(map[string]interface{})
		images[image["os"].(string)] = service.Fields{"patch": image["patch"], "template_id": image["template_id"]}
	}
	return images
}

func (c *providerContext) resourceOvirtKubernetesVersionCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	images, first := kubernetesImages(d.Get("images")), d.Get("default_os").(string)
	image, ok := images[first]
	if !ok {
		return fmt.Errorf("default_os: there is no image of %s", first)
	}
	version, err := c.kubernetes.Create(ctx, service.Fields{
		"version":     d.Get("version"),
		"status":      d.Get("status"),
		"os":          first,
		"patch":       image["patch"],
		"template_id": image["template_id"],
	}, "kubernetes-versions")
	if err != nil {
		return err
	}
	d.SetId(version["version"].(string))
	delete(images, first)
	if err := c.putKubernetesImages(ctx, d.Id(), nil, images); err != nil {
		return err
	}
	return c.resourceOvirtKubernetesVersionRead(ctx, d, meta)
}

// putKubernetesImages adds the images and replaces those that have changed.
func (c *providerContext) putKubernetesImages(ctx context.Context, version string, before, after map[string]service.Fields) error {
	for _, name := range sortedNames(after) {
		if reflect.DeepEqual(before[name], after[name]) {
			continue
		}
		if _, err := c.kubernetes.Put(ctx, after[name], "kubernetes-versions", version, "images", name); err != nil {
			return fmt.Errorf("image of %s: %w", name, err)
		}
	}
	return nil
}

func sortedNames(images map[string]service.Fields) []string {
	names := make([]string, 0, len(images))
	for name := range images {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (c *providerContext) resourceOvirtKubernetesVersionRead(ctx context.Context, d *schema.ResourceData, _ interface{}) error {
	version, err := c.kubernetes.Get(ctx, "kubernetes-versions", d.Id())
	if errors.Is(err, service.ErrNotFound) {
		d.SetId("")
		return nil
	}
	if err != nil {
		return err
	}
	return setFields(d, kubernetesVersionFields(), version)
}

func (c *providerContext) resourceOvirtKubernetesVersionUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	d.Partial(true)
	oldImages, newImages := d.GetChange("images")
	before, after := kubernetesImages(oldImages), kubernetesImages(newImages)
	if err := c.putKubernetesImages(ctx, d.Id(), before, after); err != nil {
		return err
	}
	// the default one has to be there before, and cannot be removed
	changes := changedFields(d, kubernetesVersionFields())
	delete(changes, "images")
	if len(changes) > 0 {
		if _, err := c.kubernetes.Update(ctx, changes, "kubernetes-versions", d.Id()); err != nil {
			return err
		}
	}
	for _, name := range sortedNames(before) {
		if _, ok := after[name]; ok {
			continue
		}
		err := c.kubernetes.Delete(ctx, "kubernetes-versions", d.Id(), "images", name)
		if err != nil && !errors.Is(err, service.ErrNotFound) {
			return fmt.Errorf("image of %s: %w", name, err)
		}
	}
	d.Partial(false)
	return c.resourceOvirtKubernetesVersionRead(ctx, d, meta)
}
