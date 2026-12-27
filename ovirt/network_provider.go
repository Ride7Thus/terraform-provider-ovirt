package ovirt

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
)

// networkProviders are the APIs of the external network providers of the engine.
// Nothing connects to them while legacy_network is on.
type networkProviders struct {
	legacy             bool
	username, password string

	mu       sync.Mutex
	backends map[string]sdn.Backend
}

func legacyNetworkError(what string) error {
	return fmt.Errorf("%s needs the extended network functions: set legacy_network = false in the provider configuration "+
		"(or OVIRT_LEGACY_NETWORK=false), the engine has to have an external network provider (ovirt-provider-ovn)", what)
}

// requireExtendedNetwork fails the plan of a resource that legacy_network does not allow.
func (c *providerContext) requireExtendedNetwork(what string) schema.CustomizeDiffFunc {
	return func(context.Context, *schema.ResourceDiff, interface{}) error {
		if c.networks.legacy {
			return legacyNetworkError(what)
		}
		return nil
	}
}

// networkBackend connects to a network provider of the engine and returns its ID as
// well. An empty ID is the only external network provider there is. The addresses
// come from the engine, the user is the one of the engine.
func (c *providerContext) networkBackend(ctx context.Context, conn *ovirtsdk4.Connection, id string) (sdn.Backend, string, error) {
	if c.networks.legacy {
		return nil, "", legacyNetworkError("this resource")
	}
	c.networks.mu.Lock()
	defer c.networks.mu.Unlock()
	if backend, ok := c.networks.backends[id]; ok && id != "" {
		return backend, id, nil
	}

	resp, err := conn.SystemService().OpenstackNetworkProvidersService().List().Send()
	if err != nil {
		return nil, "", fmt.Errorf("failed to list the network providers of the engine: %w", err)
	}
	provider, err := selectNetworkProvider(resp.MustProviders().Slice(), id)
	if err != nil {
		return nil, "", err
	}
	id = provider.MustId()
	if backend, ok := c.networks.backends[id]; ok {
		return backend, id, nil
	}
	authURL, ok := provider.AuthenticationUrl()
	if !ok || authURL == "" {
		return nil, "", fmt.Errorf("network provider %s has no authentication URL in the engine", provider.MustName())
	}
	tenant, _ := provider.TenantName()
	backend, err := sdn.NewOpenStack(ctx, sdn.OpenStackConfig{
		AuthURL:    authURL,
		Username:   c.networks.username,
		Password:   c.networks.password,
		TenantName: tenant,
		TLS:        c.tlsConfig,
	})
	if err != nil {
		return nil, "", fmt.Errorf("network provider %s: %w", provider.MustName(), err)
	}
	c.networks.backends[id] = backend
	return backend, id, nil
}

func selectNetworkProvider(providers []*ovirtsdk4.OpenStackNetworkProvider, id string) (*ovirtsdk4.OpenStackNetworkProvider, error) {
	var managed []*ovirtsdk4.OpenStackNetworkProvider
	for _, provider := range providers {
		if id != "" && provider.MustId() == id {
			return provider, nil
		}
		if unmanaged, _ := provider.Unmanaged(); !unmanaged {
			managed = append(managed, provider)
		}
	}
	switch {
	case id != "":
		return nil, fmt.Errorf("the engine has no network provider with ID %s", id)
	case len(managed) == 0:
		return nil, errors.New("the engine has no external network provider")
	case len(managed) > 1:
		return nil, errors.New("the engine has several external network providers, set network_provider_id")
	}
	return managed[0], nil
}

// networkProviderIDSchema is the argument of resources that exist only at the
// network provider.
func networkProviderIDSchema() *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeString,
		Optional:    true,
		Computed:    true,
		ForceNew:    true,
		Description: "ID of the external network provider in the engine, needed only if there are several",
	}
}
