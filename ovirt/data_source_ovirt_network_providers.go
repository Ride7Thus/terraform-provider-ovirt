package ovirt

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

// dataSourceOvirtNetworkProviders asks only the engine, it works with legacy_network too.
func dataSourceOvirtNetworkProviders() *schema.Resource {
	return &schema.Resource{
		Description:        "External network providers of the engine.",
		ReadWithoutTimeout: withContext(dataSourceOvirtNetworkProvidersRead),
		Schema: map[string]*schema.Schema{
			"name_regex": dataSourceNameRegexSchema(),
			"network_providers": computedList(map[string]*schema.Schema{
				"id":          {Type: schema.TypeString, Computed: true},
				"name":        {Type: schema.TypeString, Computed: true},
				"description": {Type: schema.TypeString, Computed: true},
				"url":         {Type: schema.TypeString, Computed: true},
				"read_only": {
					Type:        schema.TypeBool,
					Computed:    true,
					Description: "The engine does not create networks at this provider, ovirt_network with ovn does not need that",
				},
				"auto_sync": {
					Type:        schema.TypeBool,
					Computed:    true,
					Description: "The engine imports the networks of this provider by itself",
				},
			}),
		},
	}
}

func dataSourceOvirtNetworkProvidersRead(_ context.Context, d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	resp, err := conn.SystemService().OpenstackNetworkProvidersService().List().Send()
	if err != nil {
		return fmt.Errorf("failed to list the network providers of the engine: %w", err)
	}
	var found []map[string]interface{}
	matches := nameFilter(d)
	for _, provider := range resp.MustProviders().Slice() {
		if !matches(provider.MustName()) {
			continue
		}
		description, _ := provider.Description()
		url, _ := provider.Url()
		readOnly, _ := provider.ReadOnly()
		autoSync, _ := provider.AutoSync()
		found = append(found, map[string]interface{}{
			"id":          provider.MustId(),
			"name":        provider.MustName(),
			"description": description,
			"url":         url,
			"read_only":   readOnly,
			"auto_sync":   autoSync,
		})
	}
	return setDataSource(d, "network_providers", found, "name_regex")
}
