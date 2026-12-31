// Copyright (C) 2017 Battelle Memorial Institute
// Copyright (C) 2018 Joey Ma <majunjiev@gmail.com>
// All rights reserved.
//
// This software may be modified and distributed under the terms
// of the BSD-2 license.  See the LICENSE file for details.

package ovirt

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"

	"github.com/ovirt/terraform-provider-ovirt/internal/sdn"
	"github.com/ovirt/terraform-provider-ovirt/internal/service"
)

type providerContext struct {
	semaphores *semaphoreProvider
	// tlsConfig is for connections to ovirt-imageio, the SDK has its own
	tlsConfig *tls.Config
	networks  networkProviders
	// autoscaling connects to the service with the first request
	autoscaling *service.Client
	// kubernetes connects to ovirt-k8s-service, with the first request as well
	kubernetes *service.Client
}

func (c *providerContext) configure(d *schema.ResourceData) (interface{}, error) {
	conn, err := ConfigureProvider(d)
	if err != nil {
		return nil, err
	}
	c.tlsConfig, err = newTLSConfig(
		d.Get("insecure").(bool), d.Get("cafile").(string), d.Get("ca_bundle").(string))
	if err != nil {
		return nil, err
	}
	c.networks.mu.Lock()
	defer c.networks.mu.Unlock()
	c.networks.legacy = d.Get("legacy_network").(bool)
	c.networks.username, c.networks.password = d.Get("username").(string), d.Get("password").(string)
	c.networks.backends = map[string]sdn.Backend{}
	if c.autoscaling, err = c.newService(d, "autoscaling_url", "ovirt-autoscaling", "v2"); err != nil {
		return nil, err
	}
	if c.kubernetes, err = c.newService(d, "kubernetes_url", "ovirt-k8s-service", "v1"); err != nil {
		return nil, err
	}
	return conn, nil
}

// newService returns the client of a service next to the engine, urlKey is the argument with
// another address of it.
func (c *providerContext) newService(d *schema.ResourceData, urlKey, name, version string) (*service.Client, error) {
	address := d.Get(urlKey).(string)
	if address == "" {
		var err error
		if address, err = service.URLOfEngine(d.Get("url").(string), "/"+name+"-api"); err != nil {
			return nil, err
		}
	}
	return service.New(service.Config{
		Name:     name,
		URL:      address,
		Version:  version,
		Username: c.networks.username,
		Password: c.networks.password,
		TLS:      c.tlsConfig,
	}), nil
}

// newTLSConfig trusts the CAs of the system and the configured ones.
func newTLSConfig(insecure bool, caFile, caBundle string) (*tls.Config, error) {
	if insecure {
		return &tls.Config{InsecureSkipVerify: true}, nil
	}
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("failed to read cafile: %w", err)
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("no certificate found in cafile %s", caFile)
		}
	}
	if caBundle != "" && !pool.AppendCertsFromPEM([]byte(caBundle)) {
		return nil, errors.New("no certificate found in ca_bundle")
	}
	return &tls.Config{RootCAs: pool}, nil
}

func ProviderContext() func() *schema.Provider {
	c := &providerContext{
		semaphores: newSemaphoreProvider(),
	}
	return c.Provider
}

// Server returns the whole provider. The SDK alone has no ephemeral resources.
func Server() tfprotov5.ProviderServer {
	c := &providerContext{semaphores: newSemaphoreProvider()}
	return c.server(c.Provider())
}

// Provider returns oVirt provider configuration
func (c *providerContext) Provider() *schema.Provider {
	return &schema.Provider{
		Schema: map[string]*schema.Schema{
			"username": {
				Type:        schema.TypeString,
				Required:    true,
				DefaultFunc: schema.EnvDefaultFunc("OVIRT_USERNAME", ""),
				Description: "Login username",
			},
			"password": {
				Type:        schema.TypeString,
				Required:    true,
				DefaultFunc: schema.EnvDefaultFunc("OVIRT_PASSWORD", ""),
				Description: "Login password",
				Sensitive:   true,
			},
			"insecure": {
				Type:        schema.TypeBool,
				Required:    false,
				Optional:    true,
				DefaultFunc: schema.EnvDefaultFunc("OVIRT_INSECURE", false),
				Description: "Skip certificate verification",
				Sensitive:   false,
			},
			"cafile": {
				Type:        schema.TypeString,
				Required:    false,
				Optional:    true,
				DefaultFunc: schema.EnvDefaultFunc("OVIRT_CAFILE", ""),
				Description: "File containing the CA certificate in PEM format",
				Sensitive:   false,
			},
			"ca_bundle": {
				Type:        schema.TypeString,
				Required:    false,
				Optional:    true,
				DefaultFunc: schema.EnvDefaultFunc("OVIRT_CA_BUNDLE", ""),
				Description: "CA certificate in PEM format",
				Sensitive:   true,
			},
			"url": {
				Type:        schema.TypeString,
				Required:    true,
				DefaultFunc: schema.EnvDefaultFunc("OVIRT_URL", ""),
				Description: "Ovirt server url",
			},
			"legacy_network": {
				Type:        schema.TypeBool,
				Optional:    true,
				DefaultFunc: schema.EnvDefaultFunc("OVIRT_LEGACY_NETWORK", true),
				Description: "Manage networks only through the engine. Set to false for the functions of the external network provider (OVN)",
			},
			"autoscaling_url": {
				Type:        schema.TypeString,
				Optional:    true,
				DefaultFunc: schema.EnvDefaultFunc("OVIRT_AUTOSCALING_URL", ""),
				Description: "URL of ovirt-autoscaling, /ovirt-autoscaling-api of the engine if not set",
			},
			"kubernetes_url": {
				Type:        schema.TypeString,
				Optional:    true,
				DefaultFunc: schema.EnvDefaultFunc("OVIRT_KUBERNETES_URL", ""),
				Description: "URL of ovirt-k8s-service, /ovirt-k8s-service-api of the engine if not set",
			},
			"headers": {
				Type:        schema.TypeMap,
				Optional:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Description: "Additional headers to be added to each API call",
			},
		},
		ConfigureFunc: c.configure,
		ResourcesMap: map[string]*schema.Resource{
			"ovirt_affinity_group":                       resourceOvirtAffinityGroup(),
			"ovirt_vm":                                   resourceOvirtVM(c),
			"ovirt_template":                             resourceOvirtTemplate(),
			"ovirt_disk":                                 resourceOvirtDisk(),
			"ovirt_disk_attachment":                      resourceOvirtDiskAttachment(),
			"ovirt_datacenter":                           resourceOvirtDataCenter(),
			"ovirt_network":                              resourceOvirtNetwork(c),
			"ovirt_subnet":                               resourceOvirtSubnet(c),
			"ovirt_router":                               resourceOvirtRouter(c),
			"ovirt_router_interface":                     resourceOvirtRouterInterface(c),
			"ovirt_floating_ip":                          resourceOvirtFloatingIP(c),
			"ovirt_security_group":                       resourceOvirtSecurityGroup(c),
			"ovirt_load_balancer":                        resourceOvirtLoadBalancer(c),
			"ovirt_load_balancer_listener":               resourceOvirtLoadBalancerListener(c),
			"ovirt_load_balancer_member":                 resourceOvirtLoadBalancerMember(c),
			"ovirt_security_group_rule":                  resourceOvirtSecurityGroupRule(c),
			"ovirt_vnic":                                 resourceOvirtVnic(c),
			"ovirt_vnic_profile":                         resourceOvirtVnicProfile(c),
			"ovirt_snapshot":                             resourceOvirtSnapshot(),
			"ovirt_storage_domain":                       resourceOvirtStorageDomain(),
			"ovirt_tag":                                  resourceOvirtTag(),
			"ovirt_user":                                 resourceOvirtUser(),
			"ovirt_cluster":                              resourceOvirtCluster(),
			"ovirt_mac_pool":                             resourceOvirtMacPool(),
			"ovirt_host":                                 resourceOvirtHost(),
			"ovirt_image_transfer":                       resourceOvirtImageTransfer(c),
			"ovirt_launch_template":                      resourceOvirtLaunchTemplate(c),
			"ovirt_autoscaling_group":                    resourceOvirtAutoscalingGroup(c),
			"ovirt_autoscaling_policy":                   resourceOvirtAutoscalingPolicy(c),
			"ovirt_autoscaling_cluster_profile":          resourceOvirtAutoscalingClusterProfile(c),
			"ovirt_autoscaling_lifecycle_hook":           resourceOvirtAutoscalingLifecycleHook(c),
			"ovirt_autoscaling_notification":             resourceOvirtAutoscalingNotification(c),
			"ovirt_autoscaling_notification_target":      resourceOvirtAutoscalingNotificationTarget(c),
			"ovirt_autoscaling_load_balancer_attachment": resourceOvirtAutoscalingLoadBalancerAttachment(c),
			"ovirt_kubernetes_version":                   resourceOvirtKubernetesVersion(c),
			"ovirt_kubernetes_cluster":                   resourceOvirtKubernetesCluster(c),
			"ovirt_kubernetes_node_group":                resourceOvirtKubernetesNodeGroup(c),
		},
		DataSourcesMap: map[string]*schema.Resource{
			"ovirt_disks":                            dataSourceOvirtDisks(),
			"ovirt_datacenters":                      dataSourceOvirtDataCenters(),
			"ovirt_networks":                         dataSourceOvirtNetworks(),
			"ovirt_network_providers":                dataSourceOvirtNetworkProviders(),
			"ovirt_subnets":                          dataSourceOvirtSubnets(c),
			"ovirt_security_groups":                  dataSourceOvirtSecurityGroups(c),
			"ovirt_routers":                          dataSourceOvirtRouters(c),
			"ovirt_floating_ips":                     dataSourceOvirtFloatingIPs(c),
			"ovirt_load_balancers":                   dataSourceOvirtLoadBalancers(c),
			"ovirt_clusters":                         dataSourceOvirtClusters(),
			"ovirt_storagedomains":                   dataSourceOvirtStorageDomains(),
			"ovirt_vnic_profiles":                    dataSourceOvirtVNicProfiles(),
			"ovirt_authzs":                           dataSourceOvirtAuthzs(),
			"ovirt_users":                            dataSourceOvirtUsers(),
			"ovirt_mac_pools":                        dataSourceOvirtMacPools(),
			"ovirt_vms":                              dataSourceOvirtVMs(),
			"ovirt_hosts":                            dataSourceOvirtHosts(),
			"ovirt_nics":                             dataSourceOvirtNics(),
			"ovirt_templates":                        dataSourceOvirtTemplates(),
			"ovirt_launch_templates":                 dataSourceOvirtLaunchTemplates(c),
			"ovirt_autoscaling_groups":               dataSourceOvirtAutoscalingGroups(c),
			"ovirt_autoscaling_instances":            dataSourceOvirtAutoscalingInstances(c),
			"ovirt_autoscaling_notification_targets": dataSourceOvirtAutoscalingNotificationTargets(c),
			"ovirt_kubernetes_versions":              dataSourceOvirtKubernetesVersions(c),
			"ovirt_kubernetes_clusters":              dataSourceOvirtKubernetesClusters(c),
			"ovirt_kubernetes_backups":               dataSourceOvirtKubernetesBackups(c),
			"ovirt_kubernetes_nodes":                 dataSourceOvirtKubernetesNodes(c),
		},
	}
}

// ConfigureProvider initializes the API connection object by config items
func ConfigureProvider(d *schema.ResourceData) (interface{}, error) {
	insecure := d.Get("insecure").(bool)
	caFile := d.Get("cafile").(string)
	caCert := []byte(d.Get("ca_bundle").(string))

	if !insecure && caFile == "" && len(caCert) == 0 {
		return nil, fmt.Errorf("either insecure must be set or one of cafile and ca_bundle must be set")
	}

	connBuilder := ovirtsdk4.NewConnectionBuilder().
		URL(d.Get("url").(string)).
		Username(d.Get("username").(string)).
		Password(d.Get("password").(string)).
		CAFile(caFile).
		CACert(caCert).
		Insecure(insecure)

	// Set headers if needed
	if v, ok := d.GetOk("headers"); ok {
		headers := map[string]string{}
		for k, v := range v.(map[string]interface{}) {
			headers[k] = v.(string)
		}
		connBuilder.Headers(headers)
	}
	return connBuilder.Build()
}

func newSemaphoreProvider() *semaphoreProvider {
	return &semaphoreProvider{
		lock:       &sync.Mutex{},
		semaphores: map[string]chan struct{}{},
	}
}

type semaphoreProvider struct {
	lock       *sync.Mutex
	semaphores map[string]chan struct{}
}

// Lock waits for the semaphore until the context is done.
func (s *semaphoreProvider) Lock(ctx context.Context, semName string, capacity uint) error {
	if capacity < 1 {
		panic(fmt.Sprintf("Invalid semaphoreProvider capacity %d for sem %s", capacity, semName))
	}
	s.lock.Lock()
	sem, ok := s.semaphores[semName]
	if !ok {
		sem = make(chan struct{}, capacity)
		s.semaphores[semName] = sem
	}
	s.lock.Unlock()
	select {
	case sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *semaphoreProvider) Unlock(semName string) {
	s.lock.Lock()
	sem, ok := s.semaphores[semName]
	s.lock.Unlock()
	if !ok {
		panic(fmt.Sprintf("semaphoreProvider unlock called before lock: %s", semName))
	}
	<-sem
}
