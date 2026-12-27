package sdn

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/gophercloud/gophercloud/v2"
	"github.com/gophercloud/gophercloud/v2/openstack"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/extensions/security/groups"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/extensions/security/rules"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/networks"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/ports"
	"github.com/gophercloud/gophercloud/v2/openstack/networking/v2/subnets"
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
	return &openStack{network: network}, nil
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

func (o *openStack) NetworksByName(ctx context.Context, name string) ([]Network, error) {
	pages, err := networks.List(o.network, networks.ListOpts{Name: name}).AllPages(ctx)
	if err != nil {
		return nil, translate(err)
	}
	var found []wireNetwork
	if err := networks.ExtractNetworksInto(pages, &found); err != nil {
		return nil, err
	}
	var result []Network
	for _, w := range found {
		if w.Name == name {
			result = append(result, w.network())
		}
	}
	return result, nil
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

func extractSubnet(r extractor) (*Subnet, error) {
	var w wireSubnet
	if err := r.ExtractIntoStructPtr(&w, "subnet"); err != nil {
		return nil, translate(err)
	}
	subnet := Subnet(w)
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

func extractGroup(r extractor) (*SecurityGroup, error) {
	var w wireGroup
	if err := r.ExtractIntoStructPtr(&w, "security_group"); err != nil {
		return nil, translate(err)
	}
	group := &SecurityGroup{ID: w.ID, Name: w.Name, Description: value(w.Description)}
	for _, rule := range w.Rules {
		group.Rules = append(group.Rules, rule.rule())
	}
	return group, nil
}

func groupBody(group SecurityGroup) body {
	return body{"name": group.Name, "description": group.Description}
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
	// defaultGroup is a name every API call takes instead of the ID.
	defaultGroup = "default"
)

type wirePort struct {
	ID             string   `json:"id"`
	NetworkID      string   `json:"network_id"`
	Name           string   `json:"name"`
	MAC            string   `json:"mac_address"`
	DeviceID       string   `json:"device_id"`
	DeviceOwner    string   `json:"device_owner"`
	SecurityGroups []string `json:"security_groups"`
}

// port replaces the name of the default group, which ports have instead of its ID.
func (o *openStack) port(ctx context.Context, w wirePort) (*Port, error) {
	port := &Port{ID: w.ID, NetworkID: w.NetworkID, NICID: w.DeviceID, Name: w.Name, MAC: w.MAC}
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

func (o *openStack) PortOfNIC(ctx context.Context, nicID string) (*Port, error) {
	pages, err := ports.List(o.network, ports.ListOpts{DeviceID: nicID}).AllPages(ctx)
	if err != nil {
		return nil, translate(err)
	}
	var found []wirePort
	if err := ports.ExtractPortsInto(pages, &found); err != nil {
		return nil, err
	}
	for _, w := range found {
		if w.DeviceID == nicID && w.DeviceOwner == nicOwner {
			return o.port(ctx, w)
		}
	}
	return nil, fmt.Errorf("port of vNIC %s: %w", nicID, ErrNotFound)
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
		b["security_groups"] = port.SecurityGroupIDs
	}
	return o.extractPort(ctx, ports.Create(ctx, o.network, b))
}

func (o *openStack) SetPortSecurityGroups(ctx context.Context, id string, groupIDs []string) (*Port, error) {
	if len(groupIDs) == 0 {
		groupIDs = []string{defaultGroup}
	}
	return o.extractPort(ctx, ports.Update(ctx, o.network, id, update{body{"security_groups": groupIDs}}))
}
