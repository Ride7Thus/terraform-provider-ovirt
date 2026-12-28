// Package sdn is the boundary between the resources of the provider and the API
// of the software defined network (OVN) of oVirt.
//
// The resources use only the types of this file. What is behind Backend can be
// replaced, now it is the OpenStack compatible API of ovirt-provider-ovn. Do not
// let names or concepts of that API in here: they would get into the schema and
// the states of the users.
package sdn

import (
	"context"
	"errors"
)

// ErrNotFound is returned, wrapped, for an object that does not exist.
var ErrNotFound = errors.New("not found")

type Network struct {
	ID          string
	Name        string
	Description string
	// MTU of 0 leaves the choice to the network provider.
	MTU          int
	PortSecurity bool
	// Metadata is the metadata service at 169.254.169.254.
	Metadata bool
	// PhysicalNetwork connects the network to a physical one, VLAN of 0 is no VLAN.
	PhysicalNetwork string
	VLAN            int
}

type Subnet struct {
	ID          string
	NetworkID   string
	Name        string
	Description string
	CIDR        string
	Gateway     string
	DNSServers  []string
}

type SecurityGroup struct {
	ID          string
	Name        string
	Description string
	Rules       []SecurityGroupRule
}

// SecurityGroupRule allows traffic. Empty fields do not restrict it.
type SecurityGroupRule struct {
	ID              string
	SecurityGroupID string
	Description     string
	Ingress         bool
	IPv6            bool
	Protocol        string
	// PortMin and PortMax are nil for all ports.
	PortMin, PortMax *int
	RemoteCIDR       string
	RemoteGroupID    string
}

// Port connects a vNIC of a VM to a network.
type Port struct {
	ID        string
	NetworkID string
	// NICID is the ID of the vNIC in the engine.
	NICID            string
	Name             string
	MAC              string
	SecurityGroupIDs []string
	// IP is the address the VM gets by DHCP, empty in a request for any free one.
	IP string
	// SecondaryIPs have to be configured in the VM.
	SecondaryIPs []string
}

// Router connects subnets with each other and with an external network.
type Router struct {
	ID          string
	Name        string
	Description string
	// ExternalNetworkID is empty without an external gateway.
	ExternalNetworkID string
	// ExternalIP is empty in a request for the current or any free address.
	ExternalIP string
	// SNAT hides the addresses of the subnets behind ExternalIP.
	SNAT   bool
	Routes []Route
}

type Route struct {
	CIDR, NextHop string
}

// RouterInterface is a router as the gateway of a subnet.
type RouterInterface struct {
	RouterID, SubnetID string
	IP                 string
}

// FloatingIP is an address of an external network for a port in another one.
type FloatingIP struct {
	ID          string
	NetworkID   string
	Description string
	// IP is empty in a request for any free address.
	IP string
	// PortID is empty while nothing has the address.
	PortID string
	// PortIP is the address of the port it leads to. A request needs it only for a port
	// with several addresses.
	PortIP string
}

// LoadBalancer is an address whose listeners distribute connections.
type LoadBalancer struct {
	ID          string
	Name        string
	Description string
	SubnetID    string
	// IP is empty in a request for any free address.
	IP string
	// PortID is for floating IPs.
	PortID string
}

// Protocols of listeners.
const (
	TCP  = "tcp"
	UDP  = "udp"
	SCTP = "sctp"
)

// Listener distributes the connections to one port of a load balancer to its members.
type Listener struct {
	ID             string
	LoadBalancerID string
	Name           string
	Description    string
	Protocol       string
	Port           int
	// HealthCheck is nil if all members get connections, whatever their state is.
	HealthCheck *HealthCheck
}

// HealthCheck connects to the members, times are in seconds.
type HealthCheck struct {
	Interval, Timeout int
	// Healthy and Unhealthy are the numbers of results in a row that change the state.
	Healthy, Unhealthy int
}

type Member struct {
	ID         string
	ListenerID string
	Name       string
	Address    string
	Port       int
	// SubnetID is empty in a request for the subnet that contains the address.
	SubnetID string
	// Enabled members get connections.
	Enabled bool
}

// Backend is the API of a network provider. Create and Update methods return the
// object as it is afterwards.
type Backend interface {
	Networks(ctx context.Context) ([]Network, error)
	NetworksByName(ctx context.Context, name string) ([]Network, error)
	Network(ctx context.Context, id string) (*Network, error)
	CreateNetwork(ctx context.Context, network Network) (*Network, error)
	UpdateNetwork(ctx context.Context, network Network) (*Network, error)
	DeleteNetwork(ctx context.Context, id string) error

	Subnets(ctx context.Context) ([]Subnet, error)
	Subnet(ctx context.Context, id string) (*Subnet, error)
	CreateSubnet(ctx context.Context, subnet Subnet) (*Subnet, error)
	// UpdateSubnet can not clear the gateway and the DNS servers.
	UpdateSubnet(ctx context.Context, subnet Subnet) (*Subnet, error)
	DeleteSubnet(ctx context.Context, id string) error

	SecurityGroups(ctx context.Context) ([]SecurityGroup, error)
	SecurityGroup(ctx context.Context, id string) (*SecurityGroup, error)
	// CreateSecurityGroup returns a group that may have rules already.
	CreateSecurityGroup(ctx context.Context, group SecurityGroup) (*SecurityGroup, error)
	UpdateSecurityGroup(ctx context.Context, group SecurityGroup) (*SecurityGroup, error)
	DeleteSecurityGroup(ctx context.Context, id string) error

	SecurityGroupRule(ctx context.Context, id string) (*SecurityGroupRule, error)
	CreateSecurityGroupRule(ctx context.Context, rule SecurityGroupRule) (*SecurityGroupRule, error)
	DeleteSecurityGroupRule(ctx context.Context, id string) error

	// PortOfNIC finds the port of a vNIC. The engine creates it when the VM starts for
	// the first time, or takes the one that is there already.
	PortOfNIC(ctx context.Context, nicID string) (*Port, error)
	CreatePort(ctx context.Context, port Port) (*Port, error)
	// SetPortSecurityGroups replaces the groups, none stands for the default group.
	SetPortSecurityGroups(ctx context.Context, id string, groupIDs []string) (*Port, error)
	// SetPortIPs replaces all addresses, an empty ip stands for any free one. A floating
	// IP follows the first address, it is detached from a secondary one that is removed.
	SetPortIPs(ctx context.Context, id, ip string, secondary []string) (*Port, error)

	Routers(ctx context.Context) ([]Router, error)
	Router(ctx context.Context, id string) (*Router, error)
	CreateRouter(ctx context.Context, router Router) (*Router, error)
	UpdateRouter(ctx context.Context, router Router) (*Router, error)
	DeleteRouter(ctx context.Context, id string) error

	RouterInterface(ctx context.Context, routerID, subnetID string) (*RouterInterface, error)
	AddRouterInterface(ctx context.Context, routerID, subnetID string) (*RouterInterface, error)
	RemoveRouterInterface(ctx context.Context, routerID, subnetID string) error

	FloatingIPs(ctx context.Context) ([]FloatingIP, error)
	FloatingIP(ctx context.Context, id string) (*FloatingIP, error)
	CreateFloatingIP(ctx context.Context, floatingIP FloatingIP) (*FloatingIP, error)
	// UpdateFloatingIP can change the description and the port.
	UpdateFloatingIP(ctx context.Context, floatingIP FloatingIP) (*FloatingIP, error)
	DeleteFloatingIP(ctx context.Context, id string) error

	LoadBalancers(ctx context.Context) ([]LoadBalancer, error)
	LoadBalancer(ctx context.Context, id string) (*LoadBalancer, error)
	CreateLoadBalancer(ctx context.Context, balancer LoadBalancer) (*LoadBalancer, error)
	// UpdateLoadBalancer can change the name and the description.
	UpdateLoadBalancer(ctx context.Context, balancer LoadBalancer) (*LoadBalancer, error)
	DeleteLoadBalancer(ctx context.Context, id string) error

	Listener(ctx context.Context, id string) (*Listener, error)
	CreateListener(ctx context.Context, listener Listener) (*Listener, error)
	// UpdateListener can change the name, the description and the health check.
	UpdateListener(ctx context.Context, listener Listener) (*Listener, error)
	DeleteListener(ctx context.Context, id string) error
	// PoolID returns the ID of the members of a listener as a whole. Services that manage
	// members by themselves need it.
	PoolID(ctx context.Context, listenerID string) (string, error)

	Member(ctx context.Context, listenerID, id string) (*Member, error)
	CreateMember(ctx context.Context, member Member) (*Member, error)
	// UpdateMember can change the name and Enabled.
	UpdateMember(ctx context.Context, member Member) (*Member, error)
	DeleteMember(ctx context.Context, listenerID, id string) error
}
