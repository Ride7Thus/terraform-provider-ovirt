package sdn

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/gophercloud/gophercloud/v2"
	"github.com/gophercloud/gophercloud/v2/openstack"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/extensions/layer3/floatingips"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/extensions/layer3/routers"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/extensions/security/groups"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/extensions/security/rules"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/networks"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/ports"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/subnets"
	"github.com/gophercloud/gophercloud/v2/pagination"
)

// OpenStackConfig is where and how to log in to the OpenStack compatible API.
type OpenStackConfig struct {
	AuthURL            string
	Username, Password string
	TenantName         string
	TLS                *tls.Config
}

type openStack struct {
	network *gophercloud.ServiceClient
	// balancer is nil if the network provider has no load balancers.
	balancer *gophercloud.ServiceClient
}

// NewOpenStack logs in to the OpenStack compatible API of a network provider.
func NewOpenStack(ctx context.Context, config OpenStackConfig) (Backend, error) {
	client, err := openstack.NewClient(config.AuthURL)
	if err != nil {
		return nil, err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = config.TLS
	client.HTTPClient = http.Client{Transport: transport, Timeout: 2 * time.Minute}
	err = openstack.AuthenticateV2(ctx, client, gophercloud.AuthOptions{
		IdentityEndpoint: config.AuthURL,
		Username:         config.Username,
		Password:         config.Password,
		TenantName:       config.TenantName,
		AllowReauth:      true,
	}, gophercloud.EndpointOpts{})
	if err != nil {
		return nil, fmt.Errorf("failed to log in at %s: %w", config.AuthURL, err)
	}
	network, err := openstack.NewNetworkV2(client, gophercloud.EndpointOpts{})
	if err != nil {
		return nil, err
	}
	balancer, err := openstack.NewLoadBalancerV2(client, gophercloud.EndpointOpts{})
	var missing *gophercloud.ErrEndpointNotFound
	if errors.As(err, &missing) {
		balancer = nil
	} else if err != nil {
		return nil, err
	}
	return &openStack{network, balancer}, nil
}

func translate(err error) error {
	if gophercloud.ResponseCodeIs(err, http.StatusNotFound) {
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	return err
}

// body is a request with exactly these attributes. The structures of gophercloud
// leave out empty values, and they do not have the attributes that only
// ovirt-provider-ovn knows.
type body map[string]any

func (b body) in(envelope string) (map[string]any, error) {
	return map[string]any{envelope: map[string]any(b)}, nil
}

func (b body) ToNetworkCreateMap() (map[string]any, error)      { return b.in("network") }
func (u update) ToNetworkUpdateMap() (map[string]any, error)    { return u.body.in("network") }
func (b body) ToPortCreateMap() (map[string]any, error)         { return b.in("port") }
func (u update) ToPortUpdateMap() (map[string]any, error)       { return u.body.in("port") }
func (b body) ToSubnetCreateMap() (map[string]any, error)       { return b.in("subnet") }
func (u update) ToSubnetUpdateMap() (map[string]any, error)     { return u.body.in("subnet") }
func (b body) ToSecGroupCreateMap() (map[string]any, error)     { return b.in("security_group") }
func (u update) ToSecGroupUpdateMap() (map[string]any, error)   { return u.body.in("security_group") }
func (b body) ToSecGroupRuleCreateMap() (map[string]any, error) { return b.in("security_group_rule") }
func (b body) ToRouterCreateMap() (map[string]any, error)       { return b.in("router") }
func (u update) ToRouterUpdateMap() (map[string]any, error)     { return u.body.in("router") }
func (b body) ToRouterAddInterfaceMap() (map[string]any, error) { return b, nil }
func (b body) ToRouterRemoveInterfaceMap() (map[string]any, error) {
	return b, nil
}
func (b body) ToFloatingIPCreateMap() (map[string]any, error)   { return b.in("floatingip") }
func (u update) ToFloatingIPUpdateMap() (map[string]any, error) { return u.body.in("floatingip") }

// update is a body for the Update functions, which insist on a structure.
type update struct{ body body }

type wireNetwork struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	MTU             int    `json:"mtu"`
	PortSecurity    bool   `json:"port_security_enabled"`
	Metadata        bool   `json:"ovn_metadata_enabled"`
	PhysicalNetwork string `json:"provider:physical_network"`
	VLAN            int    `json:"provider:segmentation_id"`
}

func (w wireNetwork) network() Network { return Network(w) }

// networkBody has all attributes: an update without the physical network would
// disconnect it.
func networkBody(network Network) body {
	b := body{
		"name":                  network.Name,
		"description":           network.Description,
		"port_security_enabled": network.PortSecurity,
		"ovn_metadata_enabled":  network.Metadata,
	}
	if network.MTU != 0 {
		b["mtu"] = network.MTU
	}
	if network.PhysicalNetwork != "" {
		b["provider:physical_network"] = network.PhysicalNetwork
		b["provider:network_type"] = "flat"
		if network.VLAN != 0 {
			b["provider:network_type"] = "vlan"
			b["provider:segmentation_id"] = network.VLAN
		}
	}
	return b
}

// list returns the objects of all pages, label is their name in the response.
func list[W, T any](ctx context.Context, pager pagination.Pager, label string, convert func(W) T) ([]T, error) {
	page, err := pager.AllPages(ctx)
	if err != nil {
		return nil, translate(err)
	}
	var found []W
	if err := (gophercloud.Result{Body: page.GetBody()}).ExtractIntoSlicePtr(&found, label); err != nil {
		return nil, err
	}
	result := make([]T, 0, len(found))
	for _, w := range found {
		result = append(result, convert(w))
	}
	return result, nil
}

func (o *openStack) Networks(ctx context.Context) ([]Network, error) {
	return list(ctx, networks.List(o.network, networks.ListOpts{}), "networks", wireNetwork.network)
}

func (o *openStack) NetworksByName(ctx context.Context, name string) ([]Network, error) {
	found, err := list(ctx, networks.List(o.network, networks.ListOpts{Name: name}), "networks", wireNetwork.network)
	return slices.DeleteFunc(found, func(n Network) bool { return n.Name != name }), err
}

type extractor interface {
	ExtractIntoStructPtr(to any, label string) error
}

func extractNetwork(r extractor) (*Network, error) {
	var w wireNetwork
	if err := r.ExtractIntoStructPtr(&w, "network"); err != nil {
		return nil, translate(err)
	}
	network := w.network()
	return &network, nil
}

func (o *openStack) Network(ctx context.Context, id string) (*Network, error) {
	return extractNetwork(networks.Get(ctx, o.network, id))
}

func (o *openStack) CreateNetwork(ctx context.Context, network Network) (*Network, error) {
	return extractNetwork(networks.Create(ctx, o.network, networkBody(network)))
}

func (o *openStack) UpdateNetwork(ctx context.Context, network Network) (*Network, error) {
	return extractNetwork(networks.Update(ctx, o.network, network.ID, update{networkBody(network)}))
}

func (o *openStack) DeleteNetwork(ctx context.Context, id string) error {
	return translate(networks.Delete(ctx, o.network, id).ExtractErr())
}

type wireSubnet struct {
	ID          string   `json:"id"`
	NetworkID   string   `json:"network_id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	CIDR        string   `json:"cidr"`
	Gateway     string   `json:"gateway_ip"`
	DNSServers  []string `json:"dns_nameservers"`
}

func (w wireSubnet) subnet() Subnet { return Subnet(w) }

func extractSubnet(r extractor) (*Subnet, error) {
	var w wireSubnet
	if err := r.ExtractIntoStructPtr(&w, "subnet"); err != nil {
		return nil, translate(err)
	}
	subnet := w.subnet()
	return &subnet, nil
}

func subnetBody(subnet Subnet) body {
	b := body{"name": subnet.Name, "description": subnet.Description}
	if subnet.Gateway != "" {
		b["gateway_ip"] = subnet.Gateway
	}
	if len(subnet.DNSServers) > 0 {
		b["dns_nameservers"] = subnet.DNSServers
	}
	return b
}

func (o *openStack) Subnets(ctx context.Context) ([]Subnet, error) {
	return list(ctx, subnets.List(o.network, subnets.ListOpts{}), "subnets", wireSubnet.subnet)
}

func (o *openStack) Subnet(ctx context.Context, id string) (*Subnet, error) {
	return extractSubnet(subnets.Get(ctx, o.network, id))
}

func (o *openStack) CreateSubnet(ctx context.Context, subnet Subnet) (*Subnet, error) {
	prefix, err := netip.ParsePrefix(subnet.CIDR)
	if err != nil {
		return nil, err
	}
	b := subnetBody(subnet)
	b["network_id"] = subnet.NetworkID
	b["cidr"] = subnet.CIDR
	b["ip_version"] = 6
	if prefix.Addr().Is4() {
		b["ip_version"] = 4
	}
	return extractSubnet(subnets.Create(ctx, o.network, b))
}

func (o *openStack) UpdateSubnet(ctx context.Context, subnet Subnet) (*Subnet, error) {
	return extractSubnet(subnets.Update(ctx, o.network, subnet.ID, update{subnetBody(subnet)}))
}

func (o *openStack) DeleteSubnet(ctx context.Context, id string) error {
	return translate(subnets.Delete(ctx, o.network, id).ExtractErr())
}

type wireRule struct {
	ID            string  `json:"id"`
	GroupID       string  `json:"security_group_id"`
	Description   *string `json:"description"`
	Direction     string  `json:"direction"`
	EtherType     string  `json:"ethertype"`
	Protocol      *string `json:"protocol"`
	PortMin       *int    `json:"port_range_min"`
	PortMax       *int    `json:"port_range_max"`
	RemoteCIDR    *string `json:"remote_ip_prefix"`
	RemoteGroupID *string `json:"remote_group_id"`
}

func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (w wireRule) rule() SecurityGroupRule {
	return SecurityGroupRule{
		ID:              w.ID,
		SecurityGroupID: w.GroupID,
		Description:     value(w.Description),
		Ingress:         w.Direction == "ingress",
		IPv6:            w.EtherType == "IPv6",
		Protocol:        value(w.Protocol),
		PortMin:         w.PortMin,
		PortMax:         w.PortMax,
		RemoteCIDR:      value(w.RemoteCIDR),
		RemoteGroupID:   value(w.RemoteGroupID),
	}
}

type wireGroup struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description *string    `json:"description"`
	Rules       []wireRule `json:"security_group_rules"`
}

func (w wireGroup) group() SecurityGroup {
	group := SecurityGroup{ID: w.ID, Name: w.Name, Description: value(w.Description)}
	for _, rule := range w.Rules {
		group.Rules = append(group.Rules, rule.rule())
	}
	return group
}

func extractGroup(r extractor) (*SecurityGroup, error) {
	var w wireGroup
	if err := r.ExtractIntoStructPtr(&w, "security_group"); err != nil {
		return nil, translate(err)
	}
	group := w.group()
	return &group, nil
}

func groupBody(group SecurityGroup) body {
	return body{"name": group.Name, "description": group.Description}
}

func (o *openStack) SecurityGroups(ctx context.Context) ([]SecurityGroup, error) {
	return list(ctx, groups.List(o.network, groups.ListOpts{}), "security_groups", wireGroup.group)
}

func (o *openStack) SecurityGroup(ctx context.Context, id string) (*SecurityGroup, error) {
	return extractGroup(groups.Get(ctx, o.network, id))
}

func (o *openStack) CreateSecurityGroup(ctx context.Context, group SecurityGroup) (*SecurityGroup, error) {
	return extractGroup(groups.Create(ctx, o.network, groupBody(group)))
}

func (o *openStack) UpdateSecurityGroup(ctx context.Context, group SecurityGroup) (*SecurityGroup, error) {
	return extractGroup(groups.Update(ctx, o.network, group.ID, update{groupBody(group)}))
}

func (o *openStack) DeleteSecurityGroup(ctx context.Context, id string) error {
	return translate(groups.Delete(ctx, o.network, id).ExtractErr())
}

func extractRule(r extractor) (*SecurityGroupRule, error) {
	var w wireRule
	if err := r.ExtractIntoStructPtr(&w, "security_group_rule"); err != nil {
		return nil, translate(err)
	}
	rule := w.rule()
	return &rule, nil
}

func (o *openStack) SecurityGroupRule(ctx context.Context, id string) (*SecurityGroupRule, error) {
	return extractRule(rules.Get(ctx, o.network, id))
}

func (o *openStack) CreateSecurityGroupRule(ctx context.Context, rule SecurityGroupRule) (*SecurityGroupRule, error) {
	b := body{"security_group_id": rule.SecurityGroupID, "direction": "egress", "ethertype": "IPv4"}
	if rule.Ingress {
		b["direction"] = "ingress"
	}
	if rule.IPv6 {
		b["ethertype"] = "IPv6"
	}
	if rule.PortMin != nil {
		b["port_range_min"] = *rule.PortMin
	}
	if rule.PortMax != nil {
		b["port_range_max"] = *rule.PortMax
	}
	for key, value := range map[string]string{
		"description":      rule.Description,
		"protocol":         rule.Protocol,
		"remote_ip_prefix": rule.RemoteCIDR,
		"remote_group_id":  rule.RemoteGroupID,
	} {
		if value != "" {
			b[key] = value
		}
	}
	return extractRule(rules.Create(ctx, o.network, b))
}

func (o *openStack) DeleteSecurityGroupRule(ctx context.Context, id string) error {
	return translate(rules.Delete(ctx, o.network, id).ExtractErr())
}

const (
	// nicOwner is the owner the engine looks for, together with the ID of the vNIC.
	nicOwner = "oVirt"
	// interfaceOwner is the owner of the port of a router in a subnet.
	interfaceOwner = "network:router_interface"
	// defaultGroup is the default group for ports, they do not take its ID.
	defaultGroup = "Default"
)

type wirePort struct {
	ID             string   `json:"id"`
	NetworkID      string   `json:"network_id"`
	Name           string   `json:"name"`
	MAC            string   `json:"mac_address"`
	DeviceID       string   `json:"device_id"`
	DeviceOwner    string   `json:"device_owner"`
	SecurityGroups []string `json:"security_groups"`
	FixedIPs       []wireIP `json:"fixed_ips"`
}

type wireIP struct {
	SubnetID string `json:"subnet_id,omitempty"`
	IP       string `json:"ip_address,omitempty"`
}

// port replaces the name of the default group, which ports have instead of its ID.
func (o *openStack) port(ctx context.Context, w wirePort) (*Port, error) {
	port := &Port{ID: w.ID, NetworkID: w.NetworkID, NICID: w.DeviceID, Name: w.Name, MAC: w.MAC}
	if len(w.FixedIPs) > 0 {
		port.IP = w.FixedIPs[0].IP
		for _, fixed := range w.FixedIPs[1:] {
			port.SecondaryIPs = append(port.SecondaryIPs, fixed.IP)
		}
	}
	for _, id := range w.SecurityGroups {
		if strings.EqualFold(id, defaultGroup) {
			group, err := o.SecurityGroup(ctx, id)
			if err != nil {
				return nil, fmt.Errorf("failed to find the default security group: %w", err)
			}
			id = group.ID
		}
		port.SecurityGroupIDs = append(port.SecurityGroupIDs, id)
	}
	return port, nil
}

func (o *openStack) extractPort(ctx context.Context, r extractor) (*Port, error) {
	var w wirePort
	if err := r.ExtractIntoStructPtr(&w, "port"); err != nil {
		return nil, translate(err)
	}
	return o.port(ctx, w)
}

// devicePorts also filters here, the API may ignore the filter of the request.
func (o *openStack) devicePorts(ctx context.Context, deviceID, owner string) ([]wirePort, error) {
	pages, err := ports.List(o.network, ports.ListOpts{DeviceID: deviceID}).AllPages(ctx)
	if err != nil {
		return nil, translate(err)
	}
	var found []wirePort
	if err := ports.ExtractPortsInto(pages, &found); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(found, func(w wirePort) bool {
		return w.DeviceID != deviceID || w.DeviceOwner != owner
	}), nil
}

func (o *openStack) PortOfNIC(ctx context.Context, nicID string) (*Port, error) {
	var found []wirePort
	// ports of nothing would match an empty ID
	if nicID != "" {
		var err error
		if found, err = o.devicePorts(ctx, nicID, nicOwner); err != nil {
			return nil, err
		}
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("port of vNIC %s: %w", nicID, ErrNotFound)
	}
	return o.port(ctx, found[0])
}

func (o *openStack) CreatePort(ctx context.Context, port Port) (*Port, error) {
	b := body{
		"network_id":     port.NetworkID,
		"name":           port.Name,
		"mac_address":    port.MAC,
		"device_id":      port.NICID,
		"device_owner":   nicOwner,
		"admin_state_up": true,
	}
	if len(port.SecurityGroupIDs) > 0 {
		groups, err := o.portGroups(ctx, port.SecurityGroupIDs)
		if err != nil {
			return nil, err
		}
		b["security_groups"] = groups
	}
	fixed, err := o.fixedIPs(ctx, port.NetworkID, port.IP, port.SecondaryIPs)
	if err != nil {
		return nil, err
	}
	if len(fixed) > 0 {
		b["fixed_ips"] = fixed
	}
	return o.extractPort(ctx, ports.Create(ctx, o.network, b))
}

func (o *openStack) SetPortSecurityGroups(ctx context.Context, id string, groupIDs []string) (*Port, error) {
	groupIDs, err := o.portGroups(ctx, groupIDs)
	if err != nil {
		return nil, err
	}
	return o.extractPort(ctx, ports.Update(ctx, o.network, id, update{body{"security_groups": groupIDs}}))
}

// portGroups is the opposite of port: the default group gets its name, also for no groups.
func (o *openStack) portGroups(ctx context.Context, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return []string{defaultGroup}, nil
	}
	group, err := o.SecurityGroup(ctx, defaultGroup)
	if errors.Is(err, ErrNotFound) {
		return ids, nil
	}
	if err != nil {
		return nil, err
	}
	ids = slices.Clone(ids)
	for i, id := range ids {
		if id == group.ID {
			ids[i] = defaultGroup
		}
	}
	return ids, nil
}

// fixedIPs are the addresses in a request. Any free address besides given ones needs
// an entry with the subnet.
func (o *openStack) fixedIPs(ctx context.Context, networkID, ip string, secondary []string) ([]wireIP, error) {
	fixed := []wireIP{}
	switch {
	case ip != "":
		fixed = append(fixed, wireIP{IP: ip})
	case len(secondary) > 0:
		found, err := o.Subnets(ctx)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(found, func(s Subnet) bool { return s.NetworkID == networkID })
		if i < 0 {
			return nil, fmt.Errorf("network %s has no subnet for the addresses %v", networkID, secondary)
		}
		fixed = append(fixed, wireIP{SubnetID: found[i].ID})
	}
	for _, ip := range secondary {
		fixed = append(fixed, wireIP{IP: ip})
	}
	return fixed, nil
}

// SetPortIPs detaches the floating IPs of the addresses that go away for the change.
// ovirt-provider-ovn refuses it otherwise, before 1.5.0 they would lead to the old
// address.
func (o *openStack) SetPortIPs(ctx context.Context, id, ip string, secondary []string) (*Port, error) {
	before, err := o.extractPort(ctx, ports.Get(ctx, o.network, id))
	if err != nil {
		return nil, err
	}
	fixed, err := o.fixedIPs(ctx, before.NetworkID, ip, secondary)
	if err != nil {
		return nil, err
	}
	floating, err := o.floatingIPsOfPort(ctx, id)
	if err != nil {
		return nil, err
	}
	floating = slices.DeleteFunc(floating, func(f FloatingIP) bool {
		return slices.ContainsFunc(fixed, func(w wireIP) bool { return w.IP == f.PortIP })
	})

	after, err := o.changeIPs(ctx, id, fixed, floating)
	// Also after a failure or an interrupt, the port must not lose them.
	attachCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	for _, f := range floating {
		target := f
		if err == nil {
			if f.PortIP != before.IP {
				continue
			}
			target.PortIP = after.IP
		}
		port := before
		if after != nil {
			port = after
		}
		if len(port.SecondaryIPs) == 0 {
			// there is no choice, and old versions refuse the attribute
			target.PortIP = ""
		}
		if attachErr := o.attachFloatingIP(attachCtx, target); attachErr != nil {
			err = errors.Join(err, fmt.Errorf("failed to give floating IP %s back to port %s: %w", f.IP, id, attachErr))
		}
	}
	if err != nil {
		return nil, err
	}
	return after, nil
}

func (o *openStack) changeIPs(ctx context.Context, id string, fixed []wireIP, detach []FloatingIP) (*Port, error) {
	for _, f := range detach {
		if err := o.attachFloatingIP(ctx, FloatingIP{ID: f.ID}); err != nil {
			return nil, err
		}
	}
	return o.extractPort(ctx, ports.Update(ctx, o.network, id, update{body{"fixed_ips": fixed}}))
}

func (o *openStack) floatingIPsOfPort(ctx context.Context, portID string) ([]FloatingIP, error) {
	found, err := list(ctx, floatingips.List(o.network, floatingips.ListOpts{PortID: portID}), "floatingips", wireFloatingIP.floatingIP)
	return slices.DeleteFunc(found, func(f FloatingIP) bool { return f.PortID != portID }), err
}

// attachFloatingIP changes only the port and its address, no port detaches it.
func (o *openStack) attachFloatingIP(ctx context.Context, floatingIP FloatingIP) error {
	return translate(floatingips.Update(ctx, o.network, floatingIP.ID, update{floatingIPTarget(floatingIP)}).Err)
}

type wireRouter struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Gateway     *wireGateway `json:"external_gateway_info"`
	Routes      []wireRoute  `json:"routes"`
}

type wireGateway struct {
	NetworkID string   `json:"network_id"`
	SNAT      bool     `json:"enable_snat"`
	FixedIPs  []wireIP `json:"external_fixed_ips,omitempty"`
}

type wireRoute struct {
	CIDR    string `json:"destination"`
	NextHop string `json:"nexthop"`
}

func (w wireRouter) router() Router {
	router := Router{ID: w.ID, Name: w.Name, Description: w.Description}
	if w.Gateway != nil {
		router.ExternalNetworkID, router.SNAT = w.Gateway.NetworkID, w.Gateway.SNAT
		if len(w.Gateway.FixedIPs) > 0 {
			router.ExternalIP = w.Gateway.FixedIPs[0].IP
		}
	}
	for _, route := range w.Routes {
		router.Routes = append(router.Routes, Route(route))
	}
	return router
}

func extractRouter(r extractor) (*Router, error) {
	var w wireRouter
	if err := r.ExtractIntoStructPtr(&w, "router"); err != nil {
		return nil, translate(err)
	}
	router := w.router()
	return &router, nil
}

// routerBody has all attributes: without the gateway or the routes an update would
// leave them as they are.
func routerBody(router Router) body {
	routes := []wireRoute{}
	for _, route := range router.Routes {
		routes = append(routes, wireRoute(route))
	}
	b := body{"name": router.Name, "description": router.Description, "routes": routes, "external_gateway_info": nil}
	if router.ExternalNetworkID != "" {
		gateway := wireGateway{NetworkID: router.ExternalNetworkID, SNAT: router.SNAT}
		if router.ExternalIP != "" {
			gateway.FixedIPs = []wireIP{{IP: router.ExternalIP}}
		}
		b["external_gateway_info"] = gateway
	}
	return b
}

func (o *openStack) Routers(ctx context.Context) ([]Router, error) {
	return list(ctx, routers.List(o.network, routers.ListOpts{}), "routers", wireRouter.router)
}

func (o *openStack) Router(ctx context.Context, id string) (*Router, error) {
	return extractRouter(routers.Get(ctx, o.network, id))
}

func (o *openStack) CreateRouter(ctx context.Context, router Router) (*Router, error) {
	return extractRouter(routers.Create(ctx, o.network, routerBody(router)))
}

func (o *openStack) UpdateRouter(ctx context.Context, router Router) (*Router, error) {
	return extractRouter(routers.Update(ctx, o.network, router.ID, update{routerBody(router)}))
}

func (o *openStack) DeleteRouter(ctx context.Context, id string) error {
	return translate(routers.Delete(ctx, o.network, id).ExtractErr())
}

func (o *openStack) RouterInterface(ctx context.Context, routerID, subnetID string) (*RouterInterface, error) {
	found, err := o.devicePorts(ctx, routerID, interfaceOwner)
	if err != nil {
		return nil, err
	}
	for _, port := range found {
		for _, ip := range port.FixedIPs {
			if ip.SubnetID == subnetID {
				return &RouterInterface{RouterID: routerID, SubnetID: subnetID, IP: ip.IP}, nil
			}
		}
	}
	return nil, fmt.Errorf("interface of router %s in subnet %s: %w", routerID, subnetID, ErrNotFound)
}

func (o *openStack) AddRouterInterface(ctx context.Context, routerID, subnetID string) (*RouterInterface, error) {
	if err := routers.AddInterface(ctx, o.network, routerID, body{"subnet_id": subnetID}).Err; err != nil {
		return nil, translate(err)
	}
	return o.RouterInterface(ctx, routerID, subnetID)
}

func (o *openStack) RemoveRouterInterface(ctx context.Context, routerID, subnetID string) error {
	// a missing interface is a bad request for the API, not one that is not found
	if _, err := o.RouterInterface(ctx, routerID, subnetID); err != nil {
		return err
	}
	return translate(routers.RemoveInterface(ctx, o.network, routerID, body{"subnet_id": subnetID}).Err)
}

type wireFloatingIP struct {
	ID          string  `json:"id"`
	NetworkID   string  `json:"floating_network_id"`
	Description string  `json:"description"`
	IP          string  `json:"floating_ip_address"`
	PortID      *string `json:"port_id"`
	PortIP      *string `json:"fixed_ip_address"`
}

func (w wireFloatingIP) floatingIP() FloatingIP {
	return FloatingIP{ID: w.ID, NetworkID: w.NetworkID, Description: w.Description, IP: w.IP, PortID: value(w.PortID), PortIP: value(w.PortIP)}
}

func extractFloatingIP(r extractor) (*FloatingIP, error) {
	var w wireFloatingIP
	if err := r.ExtractIntoStructPtr(&w, "floatingip"); err != nil {
		return nil, translate(err)
	}
	floatingIP := w.floatingIP()
	return &floatingIP, nil
}

// floatingIPTarget has a port of null for none, without one an update would keep it.
func floatingIPTarget(floatingIP FloatingIP) body {
	b := body{"port_id": nil}
	if floatingIP.PortID != "" {
		b["port_id"] = floatingIP.PortID
		if floatingIP.PortIP != "" {
			b["fixed_ip_address"] = floatingIP.PortIP
		}
	}
	return b
}

func floatingIPBody(floatingIP FloatingIP) body {
	b := floatingIPTarget(floatingIP)
	b["description"] = floatingIP.Description
	return b
}

func (o *openStack) FloatingIPs(ctx context.Context) ([]FloatingIP, error) {
	return list(ctx, floatingips.List(o.network, floatingips.ListOpts{}), "floatingips", wireFloatingIP.floatingIP)
}

func (o *openStack) FloatingIP(ctx context.Context, id string) (*FloatingIP, error) {
	return extractFloatingIP(floatingips.Get(ctx, o.network, id))
}

func (o *openStack) CreateFloatingIP(ctx context.Context, floatingIP FloatingIP) (*FloatingIP, error) {
	b := floatingIPBody(floatingIP)
	b["floating_network_id"] = floatingIP.NetworkID
	if floatingIP.IP != "" {
		b["floating_ip_address"] = floatingIP.IP
	}
	return extractFloatingIP(floatingips.Create(ctx, o.network, b))
}

func (o *openStack) UpdateFloatingIP(ctx context.Context, floatingIP FloatingIP) (*FloatingIP, error) {
	return extractFloatingIP(floatingips.Update(ctx, o.network, floatingIP.ID, update{floatingIPBody(floatingIP)}))
}

func (o *openStack) DeleteFloatingIP(ctx context.Context, id string) error {
	return translate(floatingips.Delete(ctx, o.network, id).ExtractErr())
}
