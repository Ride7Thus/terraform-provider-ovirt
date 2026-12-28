package ovirt

import (
	"context"
	"errors"
	"regexp"
	"slices"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
)

// The data sources of what exists only at the network provider. It has no search as
// the engine does, they read everything and filter here.

func dataSourceNameRegexSchema() *schema.Schema {
	return &schema.Schema{
		Type:         schema.TypeString,
		Optional:     true,
		ValidateFunc: validation.StringIsValidRegExp,
	}
}

func dataSourceNetworkProviderIDSchema() *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeString,
		Optional:    true,
		Computed:    true,
		Description: "ID of the external network provider in the engine, needed only if there are several",
	}
}

func computedList(attributes map[string]*schema.Schema) *schema.Schema {
	return &schema.Schema{Type: schema.TypeList, Computed: true, Elem: &schema.Resource{Schema: attributes}}
}

func nameFilter(d *schema.ResourceData) func(name string) bool {
	if expression := d.Get("name_regex").(string); expression != "" {
		return regexp.MustCompile(expression).MatchString
	}
	return func(string) bool { return true }
}

// setDataSource fails without a result, as the other data sources do.
func setDataSource(d *schema.ResourceData, key string, found []map[string]interface{}, arguments ...string) error {
	if len(found) == 0 {
		return errors.New("your query returned no results, please change your search criteria and try again")
	}
	d.SetId(dataSourceID(d, arguments...))
	return d.Set(key, found)
}

// ovnSource is what the data sources read from.
type ovnSource struct {
	ctx        context.Context
	conn       *ovirtsdk4.Connection
	backend    sdn.Backend
	providerID string
}

// ovnDataSource describes a data source with one list. The function returns all objects
// that match the arguments.
func ovnDataSource(c *providerContext, name, description string, arguments, attributes map[string]*schema.Schema,
	read func(source ovnSource, d *schema.ResourceData) ([]map[string]interface{}, error)) *schema.Resource {
	keys := []string{"network_provider_id"}
	fields := map[string]*schema.Schema{
		"network_provider_id": dataSourceNetworkProviderIDSchema(),
		name:                  computedList(attributes),
	}
	for key, field := range arguments {
		keys = append(keys, key)
		fields[key] = field
	}
	return &schema.Resource{
		Description: description,
		ReadWithoutTimeout: withContext(func(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
			if c.networks.legacy {
				return legacyNetworkError("ovirt_" + name)
			}
			conn := meta.(*ovirtsdk4.Connection)
			backend, providerID, err := c.networkBackend(ctx, conn, d.Get("network_provider_id").(string))
			if err != nil {
				return err
			}
			found, err := read(ovnSource{ctx, conn, backend, providerID}, d)
			if err != nil {
				return err
			}
			if err := setDataSource(d, name, found, keys...); err != nil {
				return err
			}
			return d.Set("network_provider_id", providerID)
		}),
		Schema: fields,
	}
}

// engineNetworks returns the IDs in the engine by the ones at the network provider. A
// network can be in several data centers: preferred is taken if it is one of its IDs,
// otherwise the first one in alphabetical order. Networks the engine does not know are
// missing.
func (s ovnSource) engineNetworks(preferred string) (map[string]string, error) {
	networks, err := s.backend.Networks(s.ctx)
	if err != nil {
		return nil, err
	}
	resp, err := s.conn.SystemService().NetworksService().List().Send()
	if err != nil {
		return nil, err
	}
	return matchNetworks(networks, resp.MustNetworks().Slice(), s.providerID, preferred), nil
}

func matchNetworks(networks []sdn.Network, engineNetworks []*ovirtsdk4.Network, providerID, preferred string) map[string]string {
	byName := map[string][]string{}
	for _, network := range engineNetworks {
		if externalProviderID(network) == providerID {
			byName[network.MustName()] = append(byName[network.MustName()], network.MustId())
		}
	}
	result := map[string]string{}
	for _, network := range networks {
		ids := byName[network.Name]
		switch {
		case slices.Contains(ids, preferred):
			result[network.ID] = preferred
		case len(ids) > 0:
			result[network.ID] = slices.Min(ids)
		}
	}
	return result
}

func dataSourceOvirtSubnets(c *providerContext) *schema.Resource {
	return ovnDataSource(c, "subnets", "Subnets of OVN networks.",
		map[string]*schema.Schema{
			"name_regex": dataSourceNameRegexSchema(),
			"network_id": {Type: schema.TypeString, Optional: true, Description: "ID of the ovirt_network"},
		},
		map[string]*schema.Schema{
			"id":          {Type: schema.TypeString, Computed: true},
			"name":        {Type: schema.TypeString, Computed: true},
			"description": {Type: schema.TypeString, Computed: true},
			"network_id":  {Type: schema.TypeString, Computed: true},
			"cidr":        {Type: schema.TypeString, Computed: true},
			"gateway_ip":  {Type: schema.TypeString, Computed: true},
			"dns_servers": {Type: schema.TypeList, Computed: true, Elem: &schema.Schema{Type: schema.TypeString}},
		},
		func(source ovnSource, d *schema.ResourceData) ([]map[string]interface{}, error) {
			subnets, err := source.backend.Subnets(source.ctx)
			if err != nil {
				return nil, err
			}
			networkID, matches := d.Get("network_id").(string), nameFilter(d)
			networks, err := source.engineNetworks(networkID)
			if err != nil {
				return nil, err
			}
			var found []map[string]interface{}
			for _, subnet := range subnets {
				if !matches(subnet.Name) || networkID != "" && networks[subnet.NetworkID] != networkID {
					continue
				}
				found = append(found, map[string]interface{}{
					"id":          subnet.ID,
					"name":        subnet.Name,
					"description": subnet.Description,
					"network_id":  networks[subnet.NetworkID],
					"cidr":        subnet.CIDR,
					"gateway_ip":  subnet.Gateway,
					"dns_servers": subnet.DNSServers,
				})
			}
			return found, nil
		})
}

func dataSourceOvirtSecurityGroups(c *providerContext) *schema.Resource {
	return ovnDataSource(c, "security_groups", "Security groups of the network provider.",
		map[string]*schema.Schema{"name_regex": dataSourceNameRegexSchema()},
		map[string]*schema.Schema{
			"id":          {Type: schema.TypeString, Computed: true},
			"name":        {Type: schema.TypeString, Computed: true},
			"description": {Type: schema.TypeString, Computed: true},
		},
		func(source ovnSource, d *schema.ResourceData) ([]map[string]interface{}, error) {
			groups, err := source.backend.SecurityGroups(source.ctx)
			if err != nil {
				return nil, err
			}
			var found []map[string]interface{}
			matches := nameFilter(d)
			for _, group := range groups {
				if matches(group.Name) {
					found = append(found, map[string]interface{}{"id": group.ID, "name": group.Name, "description": group.Description})
				}
			}
			return found, nil
		})
}

func dataSourceOvirtRouters(c *providerContext) *schema.Resource {
	return ovnDataSource(c, "routers", "Routers of OVN networks.",
		map[string]*schema.Schema{"name_regex": dataSourceNameRegexSchema()},
		map[string]*schema.Schema{
			"id":                  {Type: schema.TypeString, Computed: true},
			"name":                {Type: schema.TypeString, Computed: true},
			"description":         {Type: schema.TypeString, Computed: true},
			"external_network_id": {Type: schema.TypeString, Computed: true},
			"external_ip_address": {Type: schema.TypeString, Computed: true},
			"snat":                {Type: schema.TypeBool, Computed: true},
		},
		func(source ovnSource, d *schema.ResourceData) ([]map[string]interface{}, error) {
			routers, err := source.backend.Routers(source.ctx)
			if err != nil {
				return nil, err
			}
			networks, err := source.engineNetworks("")
			if err != nil {
				return nil, err
			}
			var found []map[string]interface{}
			matches := nameFilter(d)
			for _, router := range routers {
				if !matches(router.Name) {
					continue
				}
				found = append(found, map[string]interface{}{
					"id":                  router.ID,
					"name":                router.Name,
					"description":         router.Description,
					"external_network_id": networks[router.ExternalNetworkID],
					"external_ip_address": router.ExternalIP,
					"snat":                router.SNAT,
				})
			}
			return found, nil
		})
}

func dataSourceOvirtFloatingIPs(c *providerContext) *schema.Resource {
	return ovnDataSource(c, "floating_ips", "Floating IPs of external networks.",
		map[string]*schema.Schema{
			"network_id": {Type: schema.TypeString, Optional: true, Description: "ID of the external ovirt_network"},
			"ip_address": {Type: schema.TypeString, Optional: true, ValidateFunc: validation.IsIPv4Address},
		},
		map[string]*schema.Schema{
			"id":          {Type: schema.TypeString, Computed: true},
			"network_id":  {Type: schema.TypeString, Computed: true},
			"ip_address":  {Type: schema.TypeString, Computed: true},
			"description": {Type: schema.TypeString, Computed: true},
			"attached": {
				Type:        schema.TypeBool,
				Computed:    true,
				Description: "A vNIC or a load balancer has the address",
			},
			"target_ip_address": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Address of the vNIC or the load balancer it leads to",
			},
		},
		func(source ovnSource, d *schema.ResourceData) ([]map[string]interface{}, error) {
			floatingIPs, err := source.backend.FloatingIPs(source.ctx)
			if err != nil {
				return nil, err
			}
			networkID, ip := d.Get("network_id").(string), d.Get("ip_address").(string)
			networks, err := source.engineNetworks(networkID)
			if err != nil {
				return nil, err
			}
			var found []map[string]interface{}
			for _, floatingIP := range floatingIPs {
				if networkID != "" && networks[floatingIP.NetworkID] != networkID || ip != "" && floatingIP.IP != ip {
					continue
				}
				found = append(found, map[string]interface{}{
					"id":                floatingIP.ID,
					"network_id":        networks[floatingIP.NetworkID],
					"ip_address":        floatingIP.IP,
					"description":       floatingIP.Description,
					"attached":          floatingIP.PortID != "",
					"target_ip_address": floatingIP.PortIP,
				})
			}
			return found, nil
		})
}

func dataSourceOvirtLoadBalancers(c *providerContext) *schema.Resource {
	return ovnDataSource(c, "load_balancers", "Load balancers of OVN networks.",
		map[string]*schema.Schema{"name_regex": dataSourceNameRegexSchema()},
		map[string]*schema.Schema{
			"id":          {Type: schema.TypeString, Computed: true},
			"name":        {Type: schema.TypeString, Computed: true},
			"description": {Type: schema.TypeString, Computed: true},
			"subnet_id":   {Type: schema.TypeString, Computed: true},
			"ip_address":  {Type: schema.TypeString, Computed: true},
		},
		func(source ovnSource, d *schema.ResourceData) ([]map[string]interface{}, error) {
			balancers, err := source.backend.LoadBalancers(source.ctx)
			if err != nil {
				return nil, err
			}
			var found []map[string]interface{}
			matches := nameFilter(d)
			for _, balancer := range balancers {
				if !matches(balancer.Name) {
					continue
				}
				found = append(found, map[string]interface{}{
					"id":          balancer.ID,
					"name":        balancer.Name,
					"description": balancer.Description,
					"subnet_id":   balancer.SubnetID,
					"ip_address":  balancer.IP,
				})
			}
			return found, nil
		})
}
