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
}

// Backend is the API of a network provider. Create and Update methods return the
// object as it is afterwards.
type Backend interface {
	NetworksByName(ctx context.Context, name string) ([]Network, error)
	Network(ctx context.Context, id string) (*Network, error)
	CreateNetwork(ctx context.Context, network Network) (*Network, error)
	UpdateNetwork(ctx context.Context, network Network) (*Network, error)
	DeleteNetwork(ctx context.Context, id string) error

	Subnet(ctx context.Context, id string) (*Subnet, error)
	CreateSubnet(ctx context.Context, subnet Subnet) (*Subnet, error)
	// UpdateSubnet can not clear the gateway and the DNS servers.
	UpdateSubnet(ctx context.Context, subnet Subnet) (*Subnet, error)
	DeleteSubnet(ctx context.Context, id string) error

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
}
