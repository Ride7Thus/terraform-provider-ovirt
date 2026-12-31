package ovirt

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

// Acceptance tests create everything they change. What they only use is given by
// its ID in these variables, the rest is found from there.
const (
	// a cluster with a host that is up
	envTestCluster = "OVIRT_TEST_CLUSTER_ID"
	// an active data domain in the data center of the cluster
	envTestStorageDomain = "OVIRT_TEST_STORAGE_DOMAIN_ID"
	// a template with a bootable disk and a guest that reacts to ACPI
	envTestTemplate = "OVIRT_TEST_TEMPLATE_ID"
	// a vNIC profile of a network of the cluster
	envTestVnicProfile = "OVIRT_TEST_VNIC_PROFILE_ID"

	// Tests that need these ones are skipped without them.

	// <address>:/<path> of an empty NFS export for a new data domain
	envTestNFS = "OVIRT_TEST_NFS"
	// a machine that can be added to the cluster as a host
	envTestHostAddress  = "OVIRT_TEST_HOST_ADDRESS"
	envTestHostPassword = "OVIRT_TEST_HOST_PASSWORD"
	// 1 if the engine has ovirt-provider-ovn and the tests can reach its API
	envTestOVN = "OVIRT_TEST_OVN"
	// a network provider that allows several addresses per vNIC, ovirt-provider-ovn 1.5.0
	envTestOVNSecondaryIPs = "OVIRT_TEST_OVN_SECONDARY_IPS"
	// 1 if ovirt-autoscaling runs next to the engine, the template needs a guest agent
	envTestAutoscaling = "OVIRT_TEST_AUTOSCALING"
	// a subnet with a router to the external network, for a cluster of ovirt-k8s-service. The
	// vNIC profile is one of the network of the subnet
	envTestKubernetesSubnet   = "OVIRT_TEST_KUBERNETES_SUBNET_ID"
	envTestKubernetesExternal = "OVIRT_TEST_KUBERNETES_EXTERNAL_NETWORK_ID"
	// <release>=<template ID>,<release>=<template ID>: two images of nodes of a minor version
	// that is not in the catalog of ovirt-k8s-service
	envTestKubernetesImages = "OVIRT_TEST_KUBERNETES_IMAGES"
	// <name>@<authz> of a directory user that is not in the engine yet
	envTestUser = "OVIRT_TEST_USER"
)

// testAccObjects are the objects of the engine the tests use but do not change.
type testAccObjects struct {
	clusterID, clusterName string
	// the latest compatibility version of the engine, new data centers have it
	latestVersion                string
	cpuType, cpuArch             string
	datacenterID, datacenterName string
	hostID, hostName             string
	storageDomainID, storageName string
	templateID, templateName     string
	templateDiskGiB              int
	vnicProfileID                string
	networkName                  string
}

func testAccSkipUnlessSet(t *testing.T, names ...string) []string {
	t.Helper()
	values := make([]string, 0, len(names))
	for _, name := range names {
		value := os.Getenv(name)
		if value == "" {
			t.Skipf("%s is not set", name)
		}
		values = append(values, value)
	}
	return values
}

// testAccName returns a unique name. The prefix is the same for all objects of the
// tests, so leftovers are easy to find.
func testAccName(kind string) string {
	return fmt.Sprintf("tfacc-%s-%06x", kind, rand.IntN(1<<24))
}

func testAccConnection(t *testing.T) *ovirtsdk4.Connection {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests run only with TF_ACC")
	}
	testAccPreCheck(t)
	diags := testAccProvider.Configure(context.Background(), terraform.NewResourceConfigRaw(nil))
	if diags.HasError() {
		t.Fatalf("failed to connect to the engine: %v", diags)
	}
	return testAccProvider.Meta().(*ovirtsdk4.Connection)
}

func testAccFindObjects(t *testing.T) *testAccObjects {
	t.Helper()
	system := testAccConnection(t).SystemService()
	o := &testAccObjects{
		clusterID:       os.Getenv(envTestCluster),
		storageDomainID: os.Getenv(envTestStorageDomain),
		templateID:      os.Getenv(envTestTemplate),
		vnicProfileID:   os.Getenv(envTestVnicProfile),
	}
	for name, value := range map[string]string{
		envTestCluster:       o.clusterID,
		envTestStorageDomain: o.storageDomainID,
		envTestTemplate:      o.templateID,
		envTestVnicProfile:   o.vnicProfileID,
	} {
		if value == "" {
			t.Fatalf("%s must be set for acceptance tests", name)
		}
	}

	clusterResp, err := system.ClustersService().ClusterService(o.clusterID).Get().Send()
	if err != nil {
		t.Fatalf("%s: %s", envTestCluster, err)
	}
	cluster := clusterResp.MustCluster()
	o.clusterName = cluster.MustName()
	o.cpuType = cluster.MustCpu().MustType()
	o.cpuArch = string(cluster.MustCpu().MustArchitecture())
	o.datacenterID = cluster.MustDataCenter().MustId()

	levelsResp, err := system.ClusterLevelsService().List().Send()
	if err != nil {
		t.Fatalf("compatibility versions of the engine: %s", err)
	}
	latest := 0
	for _, level := range levelsResp.MustLevels().Slice() {
		var major, minor int
		if _, err := fmt.Sscanf(level.MustId(), "%d.%d", &major, &minor); err == nil && major*100+minor > latest {
			latest, o.latestVersion = major*100+minor, level.MustId()
		}
	}

	datacenterResp, err := system.DataCentersService().DataCenterService(o.datacenterID).Get().Send()
	if err != nil {
		t.Fatalf("data center of the cluster: %s", err)
	}
	o.datacenterName = datacenterResp.MustDataCenter().MustName()

	hostsResp, err := system.HostsService().List().
		Search(fmt.Sprintf("cluster = %s and status = up", o.clusterName)).Send()
	if err != nil {
		t.Fatalf("hosts of the cluster: %s", err)
	}
	if hosts := hostsResp.MustHosts().Slice(); len(hosts) > 0 {
		o.hostID, o.hostName = hosts[0].MustId(), hosts[0].MustName()
	} else {
		t.Fatalf("cluster %s has no host that is up", o.clusterName)
	}

	storageResp, err := system.StorageDomainsService().StorageDomainService(o.storageDomainID).Get().Send()
	if err != nil {
		t.Fatalf("%s: %s", envTestStorageDomain, err)
	}
	o.storageName = storageResp.MustStorageDomain().MustName()

	templateService := system.TemplatesService().TemplateService(o.templateID)
	templateResp, err := templateService.Get().Send()
	if err != nil {
		t.Fatalf("%s: %s", envTestTemplate, err)
	}
	o.templateName = templateResp.MustTemplate().MustName()
	attachmentsResp, err := templateService.DiskAttachmentsService().List().Send()
	if err != nil {
		t.Fatalf("disks of template %s: %s", o.templateName, err)
	}
	for _, attachment := range attachmentsResp.MustAttachments().Slice() {
		if attachment.MustBootable() {
			diskResp, err := system.DisksService().DiskService(attachment.MustId()).Get().Send()
			if err != nil {
				t.Fatalf("boot disk of template %s: %s", o.templateName, err)
			}
			o.templateDiskGiB = int(diskResp.MustDisk().MustProvisionedSize() / bytesInGiB)
		}
	}
	if o.templateDiskGiB == 0 {
		t.Fatalf("template %s has no bootable disk", o.templateName)
	}

	profileResp, err := system.VnicProfilesService().ProfileService(o.vnicProfileID).Get().Send()
	if err != nil {
		t.Fatalf("%s: %s", envTestVnicProfile, err)
	}
	networkResp, err := system.NetworksService().
		NetworkService(profileResp.MustProfile().MustNetwork().MustId()).Get().Send()
	if err != nil {
		t.Fatalf("network of the vNIC profile: %s", err)
	}
	o.networkName = networkResp.MustNetwork().MustName()
	return o
}

// vmDown is a small VM without a template that is not started. A VM like that needs
// a block_device, so it gets a disk if the blocks have none.
func (o *testAccObjects) vmDown(label, name string, blocks ...string) string {
	config, arguments := "", strings.Join(blocks, "\n")
	if !strings.Contains(arguments, "block_device") {
		config = o.disk(label+"_boot", name+"-boot", 1)
		arguments += fmt.Sprintf(`
  block_device {
    disk_id   = ovirt_disk.%s_boot.id
    interface = "virtio"
  }`, label)
	}
	return config + fmt.Sprintf(`
resource "ovirt_vm" "%s" {
  name       = "%s"
  cluster_id = "%s"
  memory     = 256
  auto_start = false
%s
}
`, label, name, o.clusterID, arguments)
}

// disk is a sparse disk of size GiB.
func (o *testAccObjects) disk(label, name string, size int) string {
	return fmt.Sprintf(`
resource "ovirt_disk" "%s" {
  name              = "%s"
  alias             = "%s"
  size              = %d
  format            = "cow"
  storage_domain_id = "%s"
  sparse            = true
}
`, label, name, name, size, o.storageDomainID)
}

func (o *testAccObjects) network(label, name string) string {
	return fmt.Sprintf(`
resource "ovirt_network" "%s" {
  name          = "%s"
  datacenter_id = "%s"
}
`, label, name, o.datacenterID)
}
