// Copyright (C) 2017 Battelle Memorial Institute
// Copyright (C) 2018 Joey Ma <majunjiev@gmail.com>
// All rights reserved.
//
// This software may be modified and distributed under the terms
// of the BSD-2 license.  See the LICENSE file for details.

package ovirt

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

const (
	// BlankTemplateID indicates the ID of default blank template in oVirt
	BlankTemplateID = "00000000-0000-0000-0000-000000000000"
	// AutoPinningNone - will mean to do nothing, leaving the VM configuration
	// as is.
	AutoPinningNone = "none"
	// AutoPinningPin - will use the existing CPU topology to create a fit pinning to the host.
	AutoPinningPin = "pin"
	// AutoPinningResizeAndPin - will override the CPU and NUMA topology to fit the host,
	// including pinning them to get maximal performance.
	AutoPinningResizeAndPin = "resize_and_pin"
)

func resourceOvirtVM(c *providerContext) *schema.Resource {
	return &schema.Resource{
		CreateWithoutTimeout: withContext(c.resourceOvirtVMCreate),
		ReadWithoutTimeout:   withContext(c.resourceOvirtVMRead),
		UpdateWithoutTimeout: withContext(c.resourceOvirtVMUpdate),
		CustomizeDiff:        c.checkVMNICPorts,
		DeleteWithoutTimeout: withContext(resourceOvirtVMDelete),

		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(10 * time.Minute),
			Update: schema.DefaultTimeout(10 * time.Minute),
			Delete: schema.DefaultTimeout(10 * time.Minute),
		},

		Importer: &schema.ResourceImporter{
			State: schema.ImportStatePassthrough,
		},
		Schema: map[string]*schema.Schema{
			"name": {
				Type:     schema.TypeString,
				Required: true,
			},
			"description": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"comment": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"cluster_id": {
				Type:     schema.TypeString,
				ForceNew: false, //Becouse we can change cluster in one arch without affect on VM
				Required: true,
			},
			"status": {
				Type:     schema.TypeString,
				Optional: true,
				Computed: true,
			},
			"template_id": {
				Type:     schema.TypeString,
				Optional: true,
				ForceNew: true,
				Default:  BlankTemplateID,
			},
			"clone": {
				Type:     schema.TypeBool,
				Optional: true,
				ForceNew: true,
				Default:  false,
			},
			"high_availability": {
				Type:     schema.TypeBool,
				Optional: true,
				Default:  false,
			},
			"hostcpu_passthrough": {
				Type:          schema.TypeBool,
				Optional:      true,
				Default:       false,
				ConflictsWith: []string{"auto_pinning_policy", "type"},
			},
			"lease_domain": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"memory": {
				Type:         schema.TypeInt,
				Optional:     true,
				ValidateFunc: validation.IntAtLeast(1),
				DiffSuppressFunc: func(k, old, new string, d *schema.ResourceData) bool {
					// Suppress diff if new memory is not set
					return new == "0"
				},
				Description: "in MB",
			},
			"maximum_memory": {
				Type:         schema.TypeInt,
				Optional:     true,
				ValidateFunc: validation.IntAtLeast(1),
				DiffSuppressFunc: func(k, old, new string, d *schema.ResourceData) bool {
					// Suppress diff if new memory is not set
					return new == "0"
				},
				Description: "in MB",
			},
			"cores": {
				Type:     schema.TypeInt,
				Optional: true,
				Default:  1,
			},
			"sockets": {
				Type:     schema.TypeInt,
				Optional: true,
				Default:  1,
			},
			"threads": {
				Type:     schema.TypeInt,
				Optional: true,
				Default:  1,
			},
			"os": {
				Type:     schema.TypeList,
				Optional: true,
				Computed: true,
				MaxItems: 1,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"type": {
							Type:     schema.TypeString,
							Required: true,
						},
					},
				},
			},
			"custom_properties": {
				Type:     schema.TypeList,
				Optional: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"name": {
							Type:     schema.TypeString,
							Required: true,
						},
						"value": {
							Type:     schema.TypeString,
							Required: true,
						},
					},
				},
			},
			"nic": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"device_id": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"name": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"vnic_profile_id": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"mac": {
							Type:     schema.TypeString,
							Computed: true,
						},
					},
				},
			},
			"nics": {
				Type:     schema.TypeList,
				Optional: true,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"name": {
							Type:     schema.TypeString,
							Required: true,
							ForceNew: false,
						},
						"vnic_profile_id": {
							Type:     schema.TypeString,
							Required: true,
							ForceNew: true,
						},
						"security_group_ids":     nicSecurityGroupsSchema(),
						"ip_address":             nicIPAddressSchema(),
						"secondary_ip_addresses": nicSecondaryIPAddressesSchema(),
						"mac": {
							Type:     schema.TypeString,
							Required: false,
							Optional: true,
							ForceNew: true,
						},
					},
				},
			},
			"boot_devices": {
				Type:     schema.TypeList,
				Optional: true,
				ForceNew: true,
				Elem: &schema.Schema{
					Type: schema.TypeString,
					ValidateFunc: validation.StringInSlice(
						[]string{
							string(ovirtsdk4.BOOTDEVICE_CDROM),
							string(ovirtsdk4.BOOTDEVICE_HD),
							string(ovirtsdk4.BOOTDEVICE_NETWORK),
						}, false,
					),
				},
			},
			"root_block_device": {
				Type:     schema.TypeList,
				Optional: true,
				Computed: true,
				MaxItems: 1,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"disk_id": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"size": {
							Type:        schema.TypeInt,
							Computed:    true,
							Optional:    true,
							Description: "in GiB",
						},
						"disk_profile_id": {
							Type:     schema.TypeString,
							Computed: true,
							Optional: true,
						},
					},
				},
			},
			"block_device": {
				Type:     schema.TypeList,
				Optional: true,
				MaxItems: 1,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"disk_id": {
							Type:     schema.TypeString,
							Optional: true,
							ForceNew: false,
						},
						"size": {
							Type:        schema.TypeInt,
							Optional:    true,
							ForceNew:    false,
							Description: "in GiB",
						},
						"active": {
							Type:     schema.TypeBool,
							Optional: true,
							ForceNew: true,
							Default:  true,
						},
						"interface": {
							Type: schema.TypeString,
							ValidateFunc: validation.StringInSlice(
								[]string{
									string(ovirtsdk4.DISKINTERFACE_IDE),
									string(ovirtsdk4.DISKINTERFACE_SPAPR_VSCSI),
									string(ovirtsdk4.DISKINTERFACE_VIRTIO),
									string(ovirtsdk4.DISKINTERFACE_VIRTIO_SCSI),
								}, false,
							),
							Required: true,
							ForceNew: true,
						},
						"alias": {
							Type:     schema.TypeString,
							Optional: true,
							ForceNew: false,
						},
						"storage_domain": {
							Type:     schema.TypeString,
							Optional: true,
							ForceNew: false,
							Default:  "",
						},
						"logical_name": {
							Type:     schema.TypeString,
							Optional: true,
							ForceNew: true,
						},
						"pass_discard": {
							Type:     schema.TypeBool,
							Optional: true,
							ForceNew: true,
						},
						"read_only": {
							Type:     schema.TypeBool,
							Optional: true,
							Default:  false,
							ForceNew: true,
						},
						"use_scsi_reservation": {
							Type:     schema.TypeBool,
							Optional: true,
							Default:  false,
							ForceNew: true,
						},
						"format": {
							Type:     schema.TypeString,
							Optional: true,
							ForceNew: true,
							ValidateFunc: validation.StringInSlice(
								[]string{
									"",
									"raw",
									"cow",
								}, false,
							),
						},
						"sparse": {
							Type:     schema.TypeString,
							Optional: true,
							ForceNew: true,
							Default:  "",
							ValidateFunc: validation.StringInSlice(
								[]string{
									"", "true", "false",
								}, false,
							),
						},
					},
				},
			},
			"auto_start": {
				Type:     schema.TypeBool,
				Optional: true,
				Default:  true,
			},
			"initialization": {
				Type:     schema.TypeList,
				Optional: true,
				MaxItems: 1,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"host_name": {
							Type:     schema.TypeString,
							Optional: true,
						},
						"timezone": {
							Type:     schema.TypeString,
							Optional: true,
						},
						"user_name": {
							Type:     schema.TypeString,
							Optional: true,
						},
						"custom_script": {
							Type:     schema.TypeString,
							Optional: true,
						},
						"dns_servers": {
							Type:     schema.TypeString,
							Optional: true,
						},
						"dns_search": {
							Type:     schema.TypeString,
							Optional: true,
						},
						"nic_configuration": {
							Type:     schema.TypeList,
							Optional: true,
							Elem: &schema.Resource{
								Schema: map[string]*schema.Schema{
									"label": {
										Type:     schema.TypeString,
										Required: true,
									},
									"boot_proto": {
										Type:     schema.TypeString,
										Required: true,
										ValidateFunc: validation.StringInSlice(
											[]string{
												string(ovirtsdk4.BOOTPROTOCOL_AUTOCONF),
												string(ovirtsdk4.BOOTPROTOCOL_DHCP),
												string(ovirtsdk4.BOOTPROTOCOL_NONE),
												string(ovirtsdk4.BOOTPROTOCOL_STATIC),
											}, false,
										),
									},
									"address": {
										Type:     schema.TypeString,
										Optional: true,
									},
									"netmask": {
										Type:     schema.TypeString,
										Optional: true,
									},
									"gateway": {
										Type:     schema.TypeString,
										Optional: true,
									},
									"on_boot": {
										Type:     schema.TypeBool,
										Optional: true,
										Default:  true,
									},
								},
							},
						},
						"authorized_ssh_key": {
							Type:     schema.TypeString,
							Optional: true,
							Default:  "",
						},
					},
				},
			},
			"type": {
				Type:     schema.TypeString,
				Optional: true,
				Description: fmt.Sprintf(
					"One of %s, %s, %s",
					ovirtsdk4.VMTYPE_DESKTOP,
					ovirtsdk4.VMTYPE_SERVER,
					ovirtsdk4.VMTYPE_HIGH_PERFORMANCE,
				),
				ValidateFunc: validation.StringInSlice(
					[]string{
						string(ovirtsdk4.VMTYPE_DESKTOP),
						string(ovirtsdk4.VMTYPE_SERVER),
						string(ovirtsdk4.VMTYPE_HIGH_PERFORMANCE),
					}, false,
				),
			},
			"instance_type_id": {
				Type:     schema.TypeString,
				Optional: true,
				Description: fmt.Sprintf(
					"The ID of the Instance Type." +
						" Checkout the IDs by requesting ovirt-engine/api/instancetypes" +
						" from APIs or the WebAdmin portal",
				),
			},
			"auto_pinning_policy": {
				Type:     schema.TypeString,
				Optional: true,
				Description: fmt.Sprintf(
					"The Auto Pinning Policy. One of %s, %s, %s, %s, %s, %s",
					ovirtsdk4.AUTOPINNINGPOLICY_DISABLED,
					ovirtsdk4.AUTOPINNINGPOLICY_EXISTING,
					ovirtsdk4.AUTOPINNINGPOLICY_ADJUST,
					AutoPinningNone,
					AutoPinningPin,
					AutoPinningResizeAndPin,
				),
				ValidateFunc: validation.StringInSlice(
					[]string{
						string(ovirtsdk4.AUTOPINNINGPOLICY_DISABLED),
						string(ovirtsdk4.AUTOPINNINGPOLICY_EXISTING),
						string(ovirtsdk4.AUTOPINNINGPOLICY_ADJUST),
						AutoPinningNone,
						AutoPinningPin,
						AutoPinningResizeAndPin,
					}, false,
				),
			},
			"affinity_groups": {
				Type:        schema.TypeSet,
				Optional:    true,
				Description: "The name of the Affinity Groups that the VM will join",
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"hugepages": {
				Type:        schema.TypeInt,
				Optional:    true,
				Description: "The size of hugepage to use in KiB, One of 2048 or 1048576",
				ValidateFunc: validation.IntInSlice(
					[]int{
						2048,
						1048576,
					},
				),
			},
		},
	}
}

type PowerSeq []string

var vmGaranteeShutdown PowerSeq = []string{"check_down", "shutdown", "check_down", "stop", "check_down", "exit"}
var vmOnlyShutdown = []string{"check_down", "shutdown", "check_down", "exit"}
var vmForcePoweroff = []string{"check_down", "stop", "check_down", "exit"}
var vmStart = []string{"check_up", "start", "check_up", "exit"}

func vmPowerSeqStart(ctx context.Context, conn *ovirtsdk4.Connection, vmID string, seq PowerSeq, timeout time.Duration) (err error) {
	var Vm *ovirtsdk4.Vm
	vmService := conn.SystemService().VmsService().VmService(vmID)

	downStateConf := &retry.StateChangeConf{
		Target:     []string{string(ovirtsdk4.VMSTATUS_DOWN)},
		Timeout:    timeout,
		Delay:      10 * time.Second,
		MinTimeout: 3 * time.Second,
	}

	upStateConf := &retry.StateChangeConf{
		Target:     []string{string(ovirtsdk4.VMSTATUS_UP)},
		Refresh:    VMStateRefreshFunc(conn, vmID),
		Timeout:    timeout,
		Delay:      10 * time.Second,
		MinTimeout: 3 * time.Second,
	}

	if getVMResp, err := vmService.Get().Send(); err != nil {
		return fmt.Errorf("Error getting VM (%s): %w", vmID, err)
	} else if vm, ok := getVMResp.Vm(); !ok {
		return fmt.Errorf("VM (%s) not found", vmID)
	} else {
		Vm = vm
	}

loop:
	for i, t := range seq {
		switch t {
		case "check_down":
			if i == 0 {
				if Vm.MustStatus() == ovirtsdk4.VMSTATUS_DOWN {
					break loop
				}
			} else if err == nil {
				if seq[i-1] == "shutdown" {
					downStateConf.Refresh = vmShutdownRefreshFunc(conn, vmID)
				} else {
					downStateConf.Refresh = VMStateRefreshFunc(conn, vmID)
				}
				if _, err = downStateConf.WaitForStateContext(ctx); err == nil {
					break loop
				} else {
					log.Printf("[DEBUG] Failed to wait for VM (%s) to become down after %s: %s", vmID, seq[i-1], err)
					if ctx.Err() != nil {
						// interrupted by the user, that is no reason to power the VM off
						return fmt.Errorf("stopped waiting for VM (%s) to be down: %w", vmID, ctx.Err())
					}
				}
			} else {
				err = fmt.Errorf("error %s VM (%s) before action: %w", seq[i-1], vmID, err)
				break loop
			}
		case "check_up":
			if i == 0 {
				if Vm.MustStatus() == ovirtsdk4.VMSTATUS_UP {
					break loop
				}
			} else if err == nil {
				if _, err = upStateConf.WaitForStateContext(ctx); err == nil {
					break loop
				} else {
					log.Printf("[DEBUG] Failed to wait for VM (%s) to become up after %s: %s", vmID, seq[i-1], err)
					if ctx.Err() != nil {
						return fmt.Errorf("stopped waiting for VM (%s) to be up: %w", vmID, ctx.Err())
					}
				}
			} else {
				err = fmt.Errorf("error %s VM (%s) before action: %w", seq[i-1], vmID, err)
				break loop
			}
		case "start":
			_, err = vmService.Start().Send()
		case "shutdown":
			_, err = vmService.Shutdown().Send()
		case "stop":
			_, err = vmService.Stop().Send()
		case "exit":
			err = fmt.Errorf("error waiting for VM (%s) to be %s: %w", vmID, seq[0], err)
		}
	}
	return err
}

// vmShutdownRefreshFunc watches a VM that was asked to shut down. A guest that is
// still booting misses the request. The engine gives up after a while and returns
// the VM to "up", then the guest is asked again.
func vmShutdownRefreshFunc(conn *ovirtsdk4.Connection, vmID string) retry.StateRefreshFunc {
	refresh := VMStateRefreshFunc(conn, vmID)
	return func() (interface{}, string, error) {
		vm, status, err := refresh()
		if err == nil && status == string(ovirtsdk4.VMSTATUS_UP) {
			log.Printf("[DEBUG] VM (%s) is still up, ask it to shut down again", vmID)
			// The VM can go down meanwhile, so an error is not fatal.
			if _, e := conn.SystemService().VmsService().VmService(vmID).Shutdown().Send(); e != nil {
				log.Printf("[WARN] Failed to ask VM (%s) to shut down again: %s", vmID, e)
			}
		}
		return vm, status, err
	}
}

func AnyTrue(array []bool) bool {
	for _, b := range array {
		if b {
			return true
		}
	}
	return false
}

func (c *providerContext) resourceOvirtVMCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)

	// template with disks attached is conflicted with block_device
	templateID, templateIDOK := d.GetOk("template_id")
	blockDevice, blockDeviceOk := d.GetOk("block_device")

	if !templateIDOK && !blockDeviceOk {
		return fmt.Errorf("one of template_id or block_device must be assigned")
	}

	if templateIDOK {
		tds, err := getTemplateDiskAttachments(templateID.(string), meta)
		if err != nil {
			return err
		}
		if len(tds) > 0 && blockDeviceOk {
			device := blockDevice.([]interface{})
			// check if a disk id was passed to block_device, fail if so.
			if diskID, _ := device[0].(map[string]interface{})["disk_id"].(string); diskID != "" {
				return fmt.Errorf("template_id with disks attached is conflict with block_device")
			}
		}
		if len(tds) == 0 && !blockDeviceOk {
			return fmt.Errorf("template has no disks attached, so block_device must be assigned")
		}
	}

	vmBuilder := ovirtsdk4.NewVmBuilder().
		Name(d.Get("name").(string))

	if comment, ok := d.GetOk("comment"); ok {
		vmBuilder.Comment(comment.(string))
	}

	if description, ok := d.GetOk("description"); ok {
		vmBuilder.Description(description.(string))
	}

	if memory, ok := d.GetOk("memory"); ok {
		// memory is specified in MB
		vmBuilder.Memory(int64(memory.(int)) * int64(math.Pow(2, 20)))
	}

	memoryPolicyBuilder := ovirtsdk4.NewMemoryPolicyBuilder()
	if maximumMemory, ok := d.GetOk("maximum_memory"); ok {
		// memory is specified in MB
		memoryPolicyBuilder.Max(int64(maximumMemory.(int)) * int64(math.Pow(2, 20)))
	}

	clusterId := d.Get("cluster_id").(string)
	cluster, err := ovirtsdk4.NewClusterBuilder().
		Id(clusterId).Build()
	if err != nil {
		return err
	}
	vmBuilder.Cluster(cluster)

	template, err := ovirtsdk4.NewTemplateBuilder().
		Id(templateID.(string)).Build()
	if err != nil {
		return err
	}
	vmBuilder.Template(template)

	if ha, ok := d.GetOkExists("high_availability"); ok {
		highAvailability, err := ovirtsdk4.NewHighAvailabilityBuilder().
			Enabled(ha.(bool)).Build()

		if err != nil {
			return err
		}
		vmBuilder.HighAvailability(highAvailability)

		if leaseDomain, ok := d.GetOkExists("lease_domain"); ok {
			sdsService := conn.SystemService().StorageDomainsService()
			sdsResp, err := sdsService.List().Search("name=" + leaseDomain.(string)).Send()
			if err != nil {
				return fmt.Errorf("failed to search storage domains, reason: %v", err)
			}
			storageDomains := sdsResp.MustStorageDomains()
			if len(storageDomains.Slice()) == 0 {
				return fmt.Errorf("failed to find storage domain with name=%s", leaseDomain.(string))
			}
			sd := storageDomains.Slice()[0]

			lease, err := ovirtsdk4.NewStorageDomainLeaseBuilder().StorageDomain(sd).Build()
			if err != nil {
				return err
			}

			vmBuilder.Lease(lease)
		}
	}

	cpuTopo := ovirtsdk4.NewCpuTopologyBuilder().
		Cores(int64(d.Get("cores").(int))).
		Threads(int64(d.Get("threads").(int))).
		Sockets(int64(d.Get("sockets").(int))).
		MustBuild()

	cpu, err := ovirtsdk4.NewCpuBuilder().
		Topology(cpuTopo).
		Build()
	if err != nil {
		return err
	}

	if hostCPUPassThrough, ok := d.GetOkExists("hostcpu_passthrough"); ok {
		if hostCPUPassThrough.(bool) {
			cpu.SetMode(ovirtsdk4.CPUMODE_HOST_PASSTHROUGH)
			hostsInCluster, err := ovirtGetHostsInCluster(cluster, meta)
			if err != nil {
				return err
			}
			placementPolicyBuilder := ovirtsdk4.NewVmPlacementPolicyBuilder()
			placementPolicy, err := placementPolicyBuilder.Hosts(hostsInCluster).Build()
			if err != nil {
				return fmt.Errorf("failed to build the placement policy of the vm: %v", err)
			}
			vmBuilder.PlacementPolicy(placementPolicy)
		} else {
			cpu.SetMode(ovirtsdk4.CPUMODE_HOST_MODEL)
		}
	}
	vmBuilder.Cpu(cpu)

	if blockDeviceOk {
		log.Println("[DEBUG] VM creation: Found a block device block...")
		if storage_domain, _ := blockDevice.([]interface{})[0].(map[string]interface{})["storage_domain"]; storage_domain != "" && templateIDOK {
			log.Println("[DEBUG] VM creation: Setting storage domain disks...")

			// Get the reference to the service that manages the storage domains
			sdsService := conn.SystemService().StorageDomainsService()

			var storageDomain *ovirtsdk4.StorageDomain
			// Find the storage domain we want to be used for virtual machine disks
			if regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$").MatchString(storage_domain.(string)) {
				sdsResp, err := sdsService.StorageDomainService(storage_domain.(string)).Get().Send()
				if err != nil {
					return fmt.Errorf("failed to find storage domains, reason: %v", err)
				}
				storageDomain, _ = sdsResp.StorageDomain()
			} else {
				sdsResp, err := sdsService.List().Search("name=" + storage_domain.(string)).Send()
				if err != nil {
					return fmt.Errorf("failed to search storage domains, reason: %v", err)
				}
				storageDomains, ok := sdsResp.StorageDomains()
				if ok {
					slice := storageDomains.Slice()
					if len(slice) == 0 {
						return fmt.Errorf("Failed to find storage domain with name %s", storage_domain.(string))
					}
					storageDomain = slice[0]
				}
			}

			tds, err := getTemplateDiskAttachments(templateID.(string), meta)
			if err != nil {
				return fmt.Errorf("failed to get Template disks attachments: %v", err)
			}

			if storageDomain != nil {
				log.Println("[DEBUG] VM creation: Updating storage domain disks...")

				for i, v := range tds {
					log.Printf("[DEBUG] VM creation: Disk %d...", i)
					diskIndex := i + 1
					disk := v.MustDisk()
					disk.SetStorageDomain(storageDomain)

					// Gett full information about disk
					diskService := conn.SystemService().DisksService().DiskService(disk.MustId())
					fullDiskInfo := diskService.Get().MustSend().MustDisk()
					diskFormat := fullDiskInfo.MustFormat()
					for k, v2 := range blockDevice.([]interface{})[0].(map[string]interface{}) {
						log.Printf("[DEBUG] %v=%v", k, v2)
					}
					if format, ok := blockDevice.([]interface{})[0].(map[string]interface{})["format"]; ok && format != "" {
						diskFormat = ovirtsdk4.DiskFormat(format.(string))
					}

					diskBuilder := ovirtsdk4.NewDiskBuilder().
						Id(disk.MustId()).
						Format(diskFormat).
						StorageDomainsOfAny(
							ovirtsdk4.NewStorageDomainBuilder().
								Id(storageDomain.MustId()).
								MustBuild(),
						)
					log.Printf("Sparse: %s", blockDevice.([]interface{})[0].(map[string]interface{})["sparse"])
					if sparse, ok := blockDevice.([]interface{})[0].(map[string]interface{})["sparse"]; ok {
						if sparse == "true" {
							diskBuilder = diskBuilder.Sparse(true)
						} else if sparse == "false" {
							diskBuilder = diskBuilder.Sparse(false)
						}
					}

					diskattachment := ovirtsdk4.NewDiskAttachmentBuilder().
						Disk(diskBuilder.MustBuild()).
						MustBuild()

					// Define basic disk aliases only if attribute alias defined
					if alias, _ := blockDevice.([]interface{})[0].(map[string]interface{})["alias"]; alias != "" {
						_, diskBotable := disk.Bootable()
						switch diskBotable {
						case true:
							disk.SetAlias(alias.(string))
						case false:
							disk.SetAlias(fmt.Sprintf("%s_Disk%v", d.Get("name").(string), diskIndex))
						}

						var newdiskattachment = diskattachment.MustDisk()
						newdiskattachment.SetAlias(disk.MustAlias())
					}
					vmBuilder.DiskAttachmentsOfAny(diskattachment)
				}
			}
		}
	}
	if cp, ok := d.GetOkExists("custom_properties"); ok {
		customProperties, err := expandOvirtCustomProperties(cp.([]interface{}))
		if err != nil {
			return err
		}
		if len(customProperties) > 0 {
			vmBuilder.CustomPropertiesOfAny(customProperties...)
		}
	}

	os, err := expandOS(d)
	if err != nil {
		return err
	}
	if os != nil {
		vmBuilder.Os(os)
	}

	if v, ok := d.GetOk("initialization"); ok {
		initialization, err := expandOvirtVMInitialization(v.([]interface{}))
		if err != nil {
			return err
		}
		if initialization != nil {
			vmBuilder.Initialization(initialization)
		}
	}

	isHighPerformance := false
	if v, ok := d.GetOk("type"); ok {
		vmType := ovirtsdk4.VmType(fmt.Sprint(v))
		vmBuilder.Type(vmType)
		if vmType == ovirtsdk4.VMTYPE_HIGH_PERFORMANCE {
			isHighPerformance = true

			// disable ballooning
			memoryPolicyBuilder.Ballooning(false)

			// set cpu host-passthrough
			cpu.SetMode(ovirtsdk4.CPUMODE_HOST_PASSTHROUGH)
			vmBuilder.Cpu(cpu)

			// enable serial console
			console, err := ovirtsdk4.NewConsoleBuilder().
				Enabled(true).Build()
			if err != nil {
				return err
			}
			vmBuilder.Console(console)
		}
	}

	isAutoPinning := false
	// TODO: remove the version check when everyone uses engine 4.4.5
	engineVer := ovirtGetEngineVersion(meta)
	versionCompareResult, err := versionCompare(
		engineVer, ovirtsdk4.NewVersionBuilder().
			Major(4).
			Minor(4).
			Build_(5).
			Revision(0).
			MustBuild(),
	)
	if err != nil {
		return err
	}
	if v, ok := d.GetOk("auto_pinning_policy"); ok {
		if versionCompareResult < 0 {
			log.Printf(
				"[WARN] The engine version %d.%d.%d does not support the auto pinning feature. "+
					"Please update to 4.4.5 or later.",
				engineVer.MustMajor(),
				engineVer.MustMinor(),
				engineVer.MustBuild(),
			)
		} else {
			autoPinningPolicy := mapAutoPinningPolicy(fmt.Sprint(v))
			// if we have a policy, we need to set the pinning to all the hosts in the cluster.
			if autoPinningPolicy != ovirtsdk4.AUTOPINNINGPOLICY_DISABLED {
				isAutoPinning = true
				hostsInCluster, err := ovirtGetHostsInCluster(cluster, meta)
				if err != nil {
					return err
				}
				placementPolicyBuilder := ovirtsdk4.NewVmPlacementPolicyBuilder()
				placementPolicy, err := placementPolicyBuilder.Hosts(hostsInCluster).
					Affinity(ovirtsdk4.VMAFFINITY_MIGRATABLE).Build()
				if err != nil {
					return fmt.Errorf("failed to build the placement policy of the vm: %v", err)
				}
				vmBuilder.PlacementPolicy(placementPolicy)
			}
		}
	}

	if v, ok := d.GetOk("hugepages"); ok {
		customProp, err := ovirtsdk4.NewCustomPropertyBuilder().
			Name("hugepages").
			Value(fmt.Sprint(v)).
			Build()
		if err != nil {
			return err
		}
		vmBuilder.CustomPropertiesOfAny(customProp)
	}

	if v, ok := d.GetOk("instance_type_id"); ok {
		vmBuilder.InstanceTypeBuilder(
			ovirtsdk4.NewInstanceTypeBuilder().Id(v.(string)),
		)
	}

	memoryPolicy, err := memoryPolicyBuilder.Build()
	if err != nil {
		return err
	}
	vmBuilder.MemoryPolicy(memoryPolicy)

	vm, err := vmBuilder.Build()
	if err != nil {
		return err
	}

	resp, err := conn.SystemService().
		VmsService().
		Add().
		Vm(vm).
		Clone(d.Get("clone").(bool)).
		Send()

	if err != nil {
		log.Printf("[DEBUG] Error creating the VM (%s)", d.Get("name").(string))
		return err
	}

	newVM, ok := resp.Vm()
	if !ok {
		d.SetId("")
		return nil
	}
	d.SetId(newVM.MustId())

	log.Printf("[DEBUG] VM (%s) is created and wait for ready (status is down)", d.Id())
	downStateConf := &retry.StateChangeConf{
		Target:     []string{string(ovirtsdk4.VMSTATUS_DOWN)},
		Refresh:    VMStateRefreshFunc(conn, d.Id()),
		Timeout:    d.Timeout(schema.TimeoutCreate),
		Delay:      10 * time.Second,
		MinTimeout: 3 * time.Second,
	}
	_, err = downStateConf.WaitForStateContext(ctx)
	if err != nil {
		log.Printf("[DEBUG] Failed to wait for VM (%s) to become down: %s", d.Id(), err)
		return err
	}
	log.Printf("[DEBUG] Newly created VM (%s) is ready (status is down)", d.Id())
	vmService := conn.SystemService().VmsService().VmService(d.Id())

	// Do attach nics
	nics, nicsOk := d.GetOk("nics")
	if nicsOk {
		log.Printf("[DEBUG] Attach nics to VM (%s)", d.Id())
		err = ovirtAttachNics(nics.([]interface{}), d.Id(), meta)
		if err != nil {
			return err
		}
		if err := c.updateVMNICPorts(ctx, conn, d); err != nil {
			return err
		}
	}

	// remove graphic devices for high performance VM
	if isHighPerformance {
		log.Printf("[DEBUG] High Performance VM (%s) Removing Graphic consoles", d.Id())
		err := ovirtRemoveGraphicsConsoles(d.Id(), meta)
		if err != nil {
			log.Printf("[DEBUG] Error removing graphical devices")
		}
	}

	// update the VM with the auto pinning
	if isAutoPinning {
		autoPinningPolicy := mapAutoPinningPolicy(fmt.Sprint(d.Get("auto_pinning_policy")))
		if autoPinningPolicy != ovirtsdk4.AUTOPINNINGPOLICY_DISABLED {
			log.Printf("[DEBUG] Setting Auto Pinning Policy to VM (%s).", d.Id())
			err := ovirtSetAutoPinningPolicy(d.Id(), autoPinningPolicy, meta)
			if err != nil {
				return fmt.Errorf("updating the VM (%s) with auto pinning policy failed! %v", d.Id(), err)
			}
		}
	}

	// Do attach disks
	if blockDeviceOk {
		log.Printf("[DEBUG] Attach disk specified by block_device to VM (%s)", d.Id())
		err = ovirtAttachDisks(ctx, blockDevice.([]interface{}), d.Id(), meta)
		if err != nil {
			return err
		}
	}

	affinityGroups, affinityGroupsOk := d.GetOk("affinity_groups")
	if affinityGroupsOk {
		agStr, err := convInterfaceArrToStringArr(affinityGroups.(*schema.Set).List())
		if err != nil {
			return err
		}
		ag, err := getAffinityGroups(conn, clusterId, agStr)
		if err != nil {
			return err
		}
		err = c.addVmToAffinityGroups(ctx, conn, newVM, clusterId, ag)
		if err != nil {
			return err
		}
	}

	if _, rootblockDeviceOk := d.GetOk("root_block_device"); rootblockDeviceOk {
		log.Printf("[DEBUG] Update root disk params")
		err = ovirtModifyRootDevice(ctx, d, meta)
		if err != nil {
			return err
		}
	}

	autoStart := d.Get("auto_start").(bool)
	if autoStart {
		// Try to start VM
		log.Printf("[DEBUG] Try to start VM (%s)", d.Id())

		_, initialize := d.GetOk("initialization")
		_, err = vmService.Start().UseInitialization(initialize).Send()
		if err != nil {
			return err
		}
		// Wait until vm is up
		log.Printf("[DEBUG] Wait for VM (%s) status to become up", d.Id())

		upStateConf := &retry.StateChangeConf{
			Target:     []string{string(ovirtsdk4.VMSTATUS_UP)},
			Refresh:    VMStateRefreshFunc(conn, d.Id()),
			Timeout:    d.Timeout(schema.TimeoutCreate),
			Delay:      10 * time.Second,
			MinTimeout: 3 * time.Second,
		}
		_, err = upStateConf.WaitForStateContext(ctx)
		if err != nil {
			log.Printf("[DEBUG] Error waiting for VM (%s) to become up: %s", d.Id(), err)
			return err
		}

		log.Printf("[DEBUG] VM (%s) status has became to up", d.Id())
	}

	return c.resourceOvirtVMRead(ctx, d, meta)
}

func ovirtRemoveGraphicsConsoles(vmID string, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	vmGraphicConsoleService := conn.SystemService().VmsService().VmService(vmID).GraphicsConsolesService()

	graphics, err := vmGraphicConsoleService.List().Send()
	if err != nil {
		if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
			return nil
		}
		return fmt.Errorf("error getting VM (%s) graphic consoles before deleting: %s", vmID, err)
	}

	for _, device := range graphics.MustConsoles().Slice() {
		_, err = vmGraphicConsoleService.
			ConsoleService(device.MustId()).
			Remove().
			Send()
		if err != nil {
			if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
				// Wait until NotFoundError raises
				return nil
			}
		}
	}
	return nil
}

func ovirtSetAutoPinningPolicy(vmID string, autoPinningPolicy ovirtsdk4.AutoPinningPolicy, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	vmService := conn.SystemService().VmsService().VmService(vmID)
	optimizeCpuSettings := !(autoPinningPolicy == ovirtsdk4.AUTOPINNINGPOLICY_EXISTING)
	_, err := vmService.AutoPinCpuAndNumaNodes().OptimizeCpuSettings(optimizeCpuSettings).Send()
	if err != nil {
		return fmt.Errorf("failed to set the auto pinning policy on the VM!, %v", err)
	}
	return nil
}

func ovirtGetHostsInCluster(cluster *ovirtsdk4.Cluster, meta interface{}) (*ovirtsdk4.HostSlice, error) {
	conn := meta.(*ovirtsdk4.Connection)
	clusterService := conn.SystemService().ClustersService().ClusterService(cluster.MustId())
	clusterGet, err := clusterService.Get().Send()
	if err != nil {
		return nil, fmt.Errorf("failed to get the cluster: %v", err)
	}
	clusterName := clusterGet.MustCluster().MustName()
	hostsInCluster, err := conn.SystemService().HostsService().List().Search(
		fmt.Sprintf("cluster=%s", clusterName),
	).Send()
	if err != nil {
		return nil, fmt.Errorf("failed to get the list of hosts in the cluster: %v", err)
	}
	return hostsInCluster.MustHosts(), nil
}

func ovirtGetEngineVersion(meta interface{}) *ovirtsdk4.Version {
	conn := meta.(*ovirtsdk4.Connection)
	engineVersion := conn.SystemService().Get().MustSend().MustApi().MustProductInfo().MustVersion()
	return engineVersion
}

func versionCompare(v *ovirtsdk4.Version, other *ovirtsdk4.Version) (int64, error) {
	if v == nil || other == nil {
		return 5, fmt.Errorf("can't compare nil objects")
	}
	if v == other {
		return 0, nil
	}
	result := v.MustMajor() - other.MustMajor()
	if result == 0 {
		result = v.MustMinor() - other.MustMinor()
		if result == 0 {
			result = v.MustBuild() - other.MustBuild()
			if result == 0 {
				result = v.MustRevision() - other.MustRevision()
			}
		}
	}
	return result, nil
}

func (c *providerContext) resourceOvirtVMUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	// If the update fails or is interrupted, the state keeps the old values.
	d.Partial(true)
	conn := meta.(*ovirtsdk4.Connection)
	vmService := conn.SystemService().VmsService().VmService(d.Id())
	vmBuilder := ovirtsdk4.NewVmBuilder()
	attributeUpdated := false
	attributeNeedReboot := AnyTrue([]bool{
		d.HasChange("cores"),
		d.HasChange("threads"),
		d.HasChange("sockets"),
		d.HasChange("memory"),
		d.HasChange("hostcpu_passthrough"),
	})

	// A VM that is down stays down.
	startAfterUpdate := false
	if attributeNeedReboot {
		getVMResp, err := vmService.Get().Send()
		if err != nil {
			return fmt.Errorf("error getting VM %s before update: %w", d.Id(), err)
		}
		if getVMResp.MustVm().MustStatus() != ovirtsdk4.VMSTATUS_DOWN {
			startAfterUpdate = true
			if err := vmPowerSeqStart(ctx, conn, d.Id(), vmOnlyShutdown, d.Timeout(schema.TimeoutUpdate)); err != nil {
				return fmt.Errorf("error to shutdown VM %s for apply changes: %w", d.Id(), err)
			}
		}
	}

	// Block that update VM Basic parameters:
	// Name, Memory, Cluster, CPU params
	if name, ok := d.GetOk("name"); ok {
		vmBuilder.Name(name.(string))
	}

	if d.HasChange("comment") {
		vmBuilder.Comment(d.Get("comment").(string))
	}

	if d.HasChange("description") {
		vmBuilder.Description(d.Get("description").(string))
	}

	if d.HasChange("cluster_id") {
		cluster, err := ovirtsdk4.NewClusterBuilder().
			Id(d.Get("cluster_id").(string)).Build()
		if err != nil {
			return err
		}
		vmBuilder.Cluster(cluster)
	}

	if d.HasChanges("memory", "maximum_memory") {
		memoryPolicyBuilder := ovirtsdk4.NewMemoryPolicyBuilder()
		oldValue, newValue := d.GetChange("memory")
		oldMemory, newMemory := oldValue.(int), newValue.(int)
		if newMemory != oldMemory {
			// memory is specified in MB
			vmBuilder.Memory(int64(newMemory) * int64(math.Pow(2, 20)))
		}
		if newMemory < oldMemory {
			memoryPolicyBuilder.Guaranteed(int64(newMemory) * int64(math.Pow(2, 20)))
		}
		// the maximum can not be less than the memory
		maximumMemory := max(d.Get("maximum_memory").(int), newMemory)
		memoryPolicyBuilder.Max(int64(maximumMemory) * int64(math.Pow(2, 20)))
		memoryPolicy, err := memoryPolicyBuilder.Build()
		if err != nil {
			return err
		}
		vmBuilder.MemoryPolicy(memoryPolicy)
	}

	if ha, ok := d.GetOkExists("high_availability"); ok {
		highAvailability, err := ovirtsdk4.NewHighAvailabilityBuilder().
			Enabled(ha.(bool)).Build()
		if err != nil {
			return err
		}
		vmBuilder.HighAvailability(highAvailability)

		if leaseDomain, ok := d.GetOkExists("lease_domain"); ok {
			sdsService := conn.SystemService().StorageDomainsService()
			sdsResp, err := sdsService.List().Search("name=" + leaseDomain.(string)).Send()
			if err != nil {
				return fmt.Errorf("failed to search storage domains, reason: %v", err)
			}
			storageDomains := sdsResp.MustStorageDomains()
			if len(storageDomains.Slice()) == 0 {
				return fmt.Errorf("failed to find storage domain with name=%s", leaseDomain.(string))
			}
			sd := storageDomains.Slice()[0]

			lease, err := ovirtsdk4.NewStorageDomainLeaseBuilder().StorageDomain(sd).Build()
			if err != nil {
				return err
			}

			vmBuilder.Lease(lease)
		}
	}

	cpuTopo := ovirtsdk4.NewCpuTopologyBuilder().
		Cores(int64(d.Get("cores").(int))).
		Threads(int64(d.Get("threads").(int))).
		Sockets(int64(d.Get("sockets").(int))).
		MustBuild()

	cpu, err := ovirtsdk4.NewCpuBuilder().
		Topology(cpuTopo).
		Build()
	if err != nil {
		return err
	}
	if d.HasChange("hostcpu_passthrough") {
		if hostCPUPassThrough, ok := d.GetOkExists("hostcpu_passthrough"); ok {
			if hostCPUPassThrough.(bool) {
				cpu.SetMode(ovirtsdk4.CPUMODE_HOST_PASSTHROUGH)
			} else {
				cpu.SetMode(ovirtsdk4.CPUMODE_HOST_MODEL)
			}
		}
	}
	vmBuilder.Cpu(cpu)

	if cp, ok := d.GetOkExists("custom_properties"); ok {
		customProperties, err := expandOvirtCustomProperties(cp.([]interface{}))
		if err != nil {
			return err
		}
		if len(customProperties) > 0 {
			vmBuilder.CustomPropertiesOfAny(customProperties...)
		}
	}

	//paramVM.Initialization(initialization)
	if v, ok := d.GetOk("initialization"); ok {
		initialization, err := expandOvirtVMInitialization(v.([]interface{}))
		if err != nil {
			return err
		}
		if initialization != nil {
			vmBuilder.Initialization(initialization)
		}
	}

	if os_data, ok := d.GetOk("os"); ok {
		source := os_data.([]interface{})[0].(map[string]interface{})
		if v, ok := source["type"]; ok {
			os := ovirtsdk4.NewOperatingSystemBuilder().
				Type(v.(string)).
				MustBuild()
			vmBuilder.Os(os)
		}
	}

	_, err = vmService.Update().Vm(vmBuilder.MustBuild()).Send()
	if err != nil {
		log.Printf("[DEBUG] Error updating the VM (%s)", d.Get("name").(string))
		return err
	}

	if d.HasChange("nics") {
		if err := renameNics(vmService, d); err != nil {
			return err
		}
		if err := c.updateVMNICPorts(ctx, conn, d); err != nil {
			return err
		}
	}

	if d.HasChange("root_block_device.0") && !d.IsNewResource() {
		log.Printf("[DEBUG] Update root disk params")
		err = ovirtModifyRootDevice(ctx, d, meta)
		if err != nil {
			return err
		}
	}

	// Check status and Start/Stop VM
	status, statusOK := d.GetOk("status")

	if d.HasChange("status") && statusOK {
		// Try to start VM
		log.Printf("[DEBUG] Try to update runing status for VM (%s)", d.Id())
		var vm_status ovirtsdk4.VmStatus

		switch status {
		case "up":
			vm_status = ovirtsdk4.VMSTATUS_UP
			_, err = vmService.Start().Send()
		case "down":
			vm_status = ovirtsdk4.VMSTATUS_DOWN
			_, err = vmService.Stop().Send()
		}
		if err != nil {
			log.Printf("[DEBUG] Failed to change status for VM (%s)", d.Id())
			return err
		}

		// Wait until vm is update status
		log.Printf("[DEBUG] Wait for VM (%s) status to become %s", d.Id(), vm_status)

		desiredStateConf := &retry.StateChangeConf{
			Target:     []string{string(vm_status)},
			Refresh:    VMStateRefreshFunc(conn, d.Id()),
			Timeout:    d.Timeout(schema.TimeoutCreate),
			Delay:      10 * time.Second,
			MinTimeout: 3 * time.Second,
		}
		_, err = desiredStateConf.WaitForStateContext(ctx)
		if err != nil {
			log.Printf("[DEBUG] Error waiting for VM (%s) to become %s: %s", d.Id(), vm_status, err)
			return err
		}

		log.Printf("[DEBUG] VM (%s) status has became to %s", d.Id(), vm_status)
	}

	// Update VM initialization parameters
	d.Partial(true)
	// initialization is a built-in attribute of VM that could be changed
	// at any conditions.
	if d.HasChange("initialization") {
		if v, ok := d.GetOk("initialization"); ok {
			initialization, err := expandOvirtVMInitialization(v.([]interface{}))
			if err != nil {
				return err
			}
			vmBuilder.Initialization(initialization)
		}
		attributeUpdated = true
	}
	if d.HasChange("instance_type_id") {
		if v, ok := d.GetOk("instance_type_id"); ok {
			vmBuilder.InstanceTypeBuilder(
				ovirtsdk4.NewInstanceTypeBuilder().Id(v.(string)),
			)
		}
		attributeUpdated = true
	}

	if attributeUpdated {
		_, err := vmService.Update().Vm(vmBuilder.MustBuild()).Send()
		if err != nil {
			return err
		}
	}

	d.Partial(false)
	if startAfterUpdate && !(d.HasChange("status") && status == "down") {
		if err := vmPowerSeqStart(ctx, conn, d.Id(), vmStart, d.Timeout(schema.TimeoutUpdate)); err != nil {
			return fmt.Errorf("error to up VM %s after apply changes: %w", d.Id(), err)
		}
	}
	return c.resourceOvirtVMRead(ctx, d, meta)
}

func (c *providerContext) resourceOvirtVMRead(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	if err := readOvirtVM(d, meta); err != nil {
		return err
	}
	return c.readVMNICPorts(ctx, meta.(*ovirtsdk4.Connection), d)
}

func readOvirtVM(d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)

	getVmresp, err := conn.SystemService().VmsService().
		VmService(d.Id()).Get().Send()
	if err != nil {
		if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
			d.SetId("")
			return nil
		}
		return err
	}

	vm, ok := getVmresp.Vm()

	if !ok {
		d.SetId("")
		return nil
	}
	d.Set("name", vm.MustName())
	d.Set("comment", vm.MustComment())
	d.Set("description", vm.MustDescription())
	// memory is specified in MB
	d.Set("memory", vm.MustMemory()/int64(math.Pow(2, 20)))
	d.Set("status", vm.MustStatus())
	d.Set("cores", vm.MustCpu().MustTopology().MustCores())
	d.Set("sockets", vm.MustCpu().MustTopology().MustSockets())
	d.Set("threads", vm.MustCpu().MustTopology().MustThreads())
	d.Set("cluster_id", vm.MustCluster().MustId())
	d.Set("maximum_memory", vm.MustMemoryPolicy().MustMax()/int64(math.Pow(2, 20)))

	if it, ok := vm.InstanceType(); ok {
		d.Set("instance_type_id", it.MustId())
	}

	if mode, ok := vm.MustCpu().Mode(); ok {
		d.Set("hostcpu_passthrough", (mode == ovirtsdk4.CPUMODE_HOST_PASSTHROUGH))
	}

	err = d.Set(
		"os", []map[string]interface{}{
			{"type": vm.MustOs().MustType()},
		},
	)
	if err != nil {
		return fmt.Errorf("error setting os type: %s", err)
	}

	if len(d.Get("boot_devices").([]interface{})) != 0 {
		os, err := convertOS(vm.MustOs())
		if err != nil {
			return fmt.Errorf("error setting operating system: %s", err)
		}

		d.Set("boot_devices", os[0]["boot"].(map[string]interface{})["devices"])
	}

	// If the virtual machine is cloned from a template or another virtual machine,
	// the template links to the Blank template, and the original_template is used to track history.
	// Otherwise the template and original_template are the same.
	originalTemplate, originalTemplateOk := vm.OriginalTemplate()
	templateCloned := originalTemplateOk &&
		vm.MustTemplate().MustId() != originalTemplate.MustId() &&
		vm.MustTemplate().MustId() == BlankTemplateID
	if templateCloned {
		d.Set("template_id", originalTemplate.MustId())
	} else {
		d.Set("template_id", vm.MustTemplate().MustId())
	}
	d.Set("clone", templateCloned)

	if v, ok := vm.Initialization(); ok {
		if err = d.Set("initialization", flattenOvirtVMInitialization(v)); err != nil {
			return fmt.Errorf("error setting initialization: %s", err)
		}
	}

	vmService := conn.SystemService().VmsService().VmService(d.Id())
	rootDevice, err := readRootDevice(conn, vmService)
	if err != nil {
		return fmt.Errorf("error reading the root disk of VM %s: %w", d.Id(), err)
	}
	// Computed blocks are set even if they are empty: an unset one is unknown in
	// every plan.
	rootDevices := []map[string]interface{}{}
	if rootDevice != nil {
		rootDevices = append(rootDevices, rootDevice)
	}
	d.Set("root_block_device", rootDevices)

	nics, err := findOvirtVMNicAttachments(vmService)
	if err != nil {
		return fmt.Errorf("error reading the NICs of VM %s: %w", d.Id(), err)
	}
	if len(nics) > 0 {
		d.Set("nic", nics[:1])
		if configured, ok := d.GetOk("nics"); ok {
			d.Set("nics", mergeNics(configured.([]interface{}), nics))
		} else {
			d.Set("nics", []map[string]interface{}{
				{"vnic_profile_id": nics[0]["vnic_profile_id"]},
			})
		}
	} else {
		d.Set("nic", []map[string]interface{}{})
		d.Set("nics", []map[string]interface{}{})
	}

	return nil
}

// readRootDevice describes the boot disk of a VM, nil if it has none.
func readRootDevice(conn *ovirtsdk4.Connection, vmService *ovirtsdk4.VmService) (map[string]interface{}, error) {
	diskID, err := findVMBootDiskAttachmentID(vmService)
	if err != nil {
		if errors.Is(err, errNoBootDisk) {
			return nil, nil
		}
		return nil, err
	}
	getDiskResp, err := conn.SystemService().DisksService().DiskService(diskID).Get().Send()
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	disk := getDiskResp.MustDisk()
	device := map[string]interface{}{"disk_id": diskID}
	if size, ok := disk.ProvisionedSize(); ok {
		device["size"] = size / bytesInGiB
	}
	if profile, ok := disk.DiskProfile(); ok {
		if id, ok := profile.Id(); ok {
			device["disk_profile_id"] = id
		}
	}
	return device, nil
}

// mergeNics updates the configured nics from the ones of the engine. NICs are
// matched by name: the engine does not keep the order of the configuration, and
// a VM can have more of them, added as ovirt_vnic. The rest, renamed outside of
// Terraform, is matched by position. Attributes that are not configured stay
// empty.
func mergeNics(configured []interface{}, actual []map[string]interface{}) []map[string]interface{} {
	matched := make([]map[string]interface{}, len(configured))
	used := make([]bool, len(actual))
	for i, c := range configured {
		for j, a := range actual {
			if !used[j] && c.(map[string]interface{})["name"] == a["name"] {
				matched[i], used[j] = a, true
				break
			}
		}
	}
	result := make([]map[string]interface{}, 0, len(configured))
	next := 0
	for i, c := range configured {
		if matched[i] == nil {
			for next < len(actual) && used[next] {
				next++
			}
			if next == len(actual) {
				continue
			}
			matched[i], used[next] = actual[next], true
		}
		nic := make(map[string]interface{}, 3)
		for _, key := range []string{"name", "vnic_profile_id", "mac"} {
			nic[key] = c.(map[string]interface{})[key]
			if nic[key] != "" {
				nic[key] = matched[i][key]
			}
		}
		for _, key := range []string{"security_group_ids", "ip_address", "secondary_ip_addresses"} {
			if value, ok := c.(map[string]interface{})[key]; ok {
				nic[key] = value
			}
		}
		result = append(result, nic)
	}
	return result
}

// renameNics applies changes of names, any other change of nics replaces the VM.
func renameNics(vmService *ovirtsdk4.VmService, d *schema.ResourceData) error {
	o, n := d.GetChange("nics")
	actual, err := findOvirtVMNicAttachments(vmService)
	if err != nil {
		return err
	}
	for _, r := range planNicRenames(o.([]interface{}), n.([]interface{}), actual) {
		_, err := vmService.NicsService().NicService(r.id).Update().
			Nic(ovirtsdk4.NewNicBuilder().Name(r.to).MustBuild()).
			Send()
		if err != nil {
			return fmt.Errorf("failed to rename NIC %s of VM %s to %s: %w", r.from, d.Id(), r.to, err)
		}
	}
	return nil
}

type nicRename struct {
	id, from, to string
}

// planNicRenames orders the renames so that every name is free when it is taken:
// the engine does not allow two NICs with one name, not even for a moment. NICs
// that exchange their names go through a temporary one.
func planNicRenames(oldNics, newNics []interface{}, actual []map[string]interface{}) []nicRename {
	ids := make(map[string]string, len(actual))
	for _, nic := range actual {
		ids[nic["name"].(string)] = nic["device_id"].(string)
	}
	var pending []nicRename
	leaving := map[string]bool{}
	for i := 0; i < len(oldNics) && i < len(newNics); i++ {
		from := oldNics[i].(map[string]interface{})["name"].(string)
		to := newNics[i].(map[string]interface{})["name"].(string)
		if id, ok := ids[from]; ok && from != to {
			pending = append(pending, nicRename{id, from, to})
			leaving[from] = true
		}
	}
	// A name can belong to a NIC that keeps it: older versions of the provider took
	// a NIC of the template for the configured one and saved its name. Then there is
	// nothing to rename, and the old name stays taken as well.
	for dropped := true; dropped; {
		dropped = false
		for i, r := range pending {
			if _, taken := ids[r.to]; taken && !leaving[r.to] {
				delete(leaving, r.from)
				pending = append(pending[:i], pending[i+1:]...)
				dropped = true
				break
			}
		}
	}

	var steps []nicRename
	apply := func(r nicRename) {
		steps = append(steps, r)
		delete(ids, r.from)
		ids[r.to] = r.id
	}
	for len(pending) > 0 {
		next := -1
		for i, r := range pending {
			if _, taken := ids[r.to]; !taken {
				next = i
				break
			}
		}
		if next >= 0 {
			apply(pending[next])
			pending = append(pending[:next], pending[next+1:]...)
			continue
		}
		// only cycles are left
		first := &pending[0]
		temporary := "tmp-" + first.id
		apply(nicRename{first.id, first.from, temporary})
		first.from = temporary
	}
	return steps
}

func convertOS(os *ovirtsdk4.OperatingSystem) ([]map[string]interface{}, error) {
	boot := os.MustBoot()
	devices := boot.MustDevices()
	operatingSystems := make([]map[string]interface{}, 1)
	operatingSystem := make(map[string]interface{})
	operatingSystem["boot"] = make(map[string]interface{})
	outBoot := operatingSystem["boot"].(map[string]interface{})
	outBoot["devices"] = devices

	operatingSystems[0] = operatingSystem

	return operatingSystems, nil
}

func resourceOvirtVMDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)

	vmService := conn.SystemService().VmsService().VmService(d.Id())

	getVMResp, err := vmService.Get().Send()
	if err != nil {
		if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
			return nil
		}
		return fmt.Errorf("Error getting VM (%s) before deleting: %s", d.Id(), err)
	}

	vm, ok := getVMResp.Vm()
	if !ok {
		d.SetId("")
		return nil
	}

	if err = vmPowerSeqStart(ctx, conn, d.Id(), vmGaranteeShutdown, d.Timeout(schema.TimeoutDelete)); err != nil {
		return fmt.Errorf("error power off VM %s for destroy: %s", d.Id(), err)
	}

	if vm.MustDeleteProtected() {
		log.Printf("[DEBUG] VM (%s) is set as delete_protected and unset it first", d.Id())
		vm.SetDeleteProtected(false)
		_, err := vmService.Update().
			Vm(
				ovirtsdk4.NewVmBuilder().
					DeleteProtected(false).
					MustBuild(),
			).
			Send()
		if err != nil {
			return fmt.Errorf("Error unsetting delete_protected for VM (%s): %s", d.Id(), err)
		}
	}

	// VM created by Template must be remove with detachOnly=false
	detachOnly := true
	log.Printf("[DEBUG] Determine the detachOnly flag before removing VM (%s)", d.Id())
	if vm.MustTemplate().MustId() != BlankTemplateID || d.Get("clone").(bool) {
		log.Printf(
			"[DEBUG] Set detachOnly flag to false since VM (%s) is based on template (%s) or is a clone",
			d.Id(), vm.MustTemplate().MustId(),
		)
		detachOnly = false

		if vmDiskAttachments, err := getVMDiskAttachments(vmService); err != nil {
			return fmt.Errorf("can't get disk attachments for vm (%s)", d.Id())
		} else {
			for _, vmDiskAttachment := range vmDiskAttachments {
				if !vmDiskAttachment.MustBootable() {
					log.Printf(
						"[DEBUG] Try to deatach from VM (%s) not template (%s) disk %s",
						d.Id(), vm.MustTemplate().MustId(), vmDiskAttachment.MustDisk().MustId(),
					)
					if err = ovirtDiskAttachmentDelete(ctx, d.Id(), vmDiskAttachment.MustDisk().MustId(), conn); err != nil {
						return err
					}
				}
			}
		}
	}

	return retry.RetryContext(ctx,
		3*time.Minute, func() *retry.RetryError {
			log.Printf("[DEBUG] Now to remove VM (%s)", d.Id())
			_, err = vmService.Remove().
				DetachOnly(detachOnly).
				Send()
			if err != nil {
				if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
					// Wait until NotFoundError raises
					log.Printf("[DEBUG] VM (%s) has been removed", d.Id())
					return nil
				}
				return retry.RetryableError(
					fmt.Errorf(
						"Error removing VM (%s): %s",
						vm.MustTemplate().MustId(),
						err,
					),
				)
			}
			return retry.RetryableError(fmt.Errorf("VM (%s) is still being removed", vm.MustTemplate().MustId()))
		},
	)
}

// VMStateRefreshFunc returns a retry.StateRefreshFunc that is used to watch
// an oVirt VM.
func VMStateRefreshFunc(conn *ovirtsdk4.Connection, vmID string) retry.StateRefreshFunc {
	return func() (interface{}, string, error) {
		r, err := conn.SystemService().
			VmsService().
			VmService(vmID).
			Get().
			Send()
		if err != nil {
			if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
				// Sometimes oVirt has consistency issues and doesn't see
				// newly created VM instance. Return an empty state.
				return nil, "", nil
			}
			return nil, "", err
		}

		return r.MustVm(), string(r.MustVm().MustStatus()), nil
	}
}

func expandOS(d *schema.ResourceData) (*ovirtsdk4.OperatingSystem, error) {
	osBuilder := ovirtsdk4.NewOperatingSystemBuilder()

	devicesExists := d.Get("boot_devices").([]interface{})
	if devicesExists != nil {
		devices, err := expandOvirtBootDevices(devicesExists)
		if err != nil {
			return nil, err
		}
		boot, err := ovirtsdk4.NewBootBuilder().
			Devices(devices).
			Build()
		if err != nil {
			return nil, err
		}

		osBuilder.Boot(boot)
	}

	v, ok := d.GetOk("os")
	if ok {
		source := v.([]interface{})[0].(map[string]interface{})
		if v, ok := source["type"]; ok {
			osBuilder.Type(v.(string))
		}
	}

	return osBuilder.Build()
}

func expandOvirtVMInitialization(l []interface{}) (*ovirtsdk4.Initialization, error) {
	if len(l) == 0 {
		return nil, nil
	}
	s := l[0].(map[string]interface{})
	initializationBuilder := ovirtsdk4.NewInitializationBuilder()
	if v, ok := s["host_name"]; ok {
		initializationBuilder.HostName(v.(string))
	}
	if v, ok := s["timezone"]; ok {
		initializationBuilder.Timezone(v.(string))
	}
	if v, ok := s["user_name"]; ok {
		initializationBuilder.UserName(v.(string))
	}
	if v, ok := s["custom_script"]; ok {
		initializationBuilder.CustomScript(v.(string))
	}
	if v, ok := s["authorized_ssh_key"]; ok {
		initializationBuilder.AuthorizedSshKeys(v.(string))
	}
	if v, ok := s["dns_servers"]; ok {
		initializationBuilder.DnsServers(v.(string))
	}
	if v, ok := s["dns_search"]; ok {
		initializationBuilder.DnsSearch(v.(string))
	}
	if v, ok := s["nic_configuration"]; ok {
		ncs, err := expandOvirtVMNicConfigurations(v.([]interface{}))
		if err != nil {
			return nil, err
		}
		if len(ncs) > 0 {
			initializationBuilder.NicConfigurationsOfAny(ncs...)
		}
	}
	return initializationBuilder.Build()
}

func expandOvirtBootDevices(l []interface{}) ([]ovirtsdk4.BootDevice, error) {
	devices := make([]ovirtsdk4.BootDevice, len(l))
	for i, v := range l {
		devices[i] = ovirtsdk4.BootDevice(v.(string))
	}

	return devices, nil
}

func expandOvirtCustomProperties(l []interface{}) ([]*ovirtsdk4.CustomProperty, error) {
	customProperties := make([]*ovirtsdk4.CustomProperty, len(l))
	for i, v := range l {
		vmap := v.(map[string]interface{})
		customPropBuilder := ovirtsdk4.NewCustomPropertyBuilder()
		customPropBuilder.Name(vmap["name"].(string))
		customPropBuilder.Value(vmap["value"].(string))
		customProp, err := customPropBuilder.Build()
		if err != nil {
			return nil, err
		}

		customProperties[i] = customProp
	}
	return customProperties, nil
}

func expandOvirtVMNicConfigurations(l []interface{}) ([]*ovirtsdk4.NicConfiguration, error) {
	nicConfs := make([]*ovirtsdk4.NicConfiguration, len(l))
	for i, v := range l {
		vmap := v.(map[string]interface{})
		ncbuilder := ovirtsdk4.NewNicConfigurationBuilder()
		ncbuilder.Name(vmap["label"].(string))
		ncbuilder.BootProtocol(ovirtsdk4.BootProtocol(vmap["boot_proto"].(string)))
		if v, ok := vmap["on_boot"]; ok {
			ncbuilder.OnBoot(v.(bool))
		}
		address, addressOK := vmap["address"]
		netmask, netmaskOK := vmap["netmask"]
		gateway, gatewayOK := vmap["gateway"]
		if addressOK || netmaskOK || gatewayOK {
			ipBuilder := ovirtsdk4.NewIpBuilder()
			if addressOK {
				ipBuilder.Address(address.(string))
			}
			if netmaskOK {
				ipBuilder.Netmask(netmask.(string))
			}
			if gatewayOK {
				ipBuilder.Gateway(gateway.(string))
			}
			ncbuilder.IpBuilder(ipBuilder)
		}
		nc, err := ncbuilder.Build()
		if err != nil {
			return nil, err
		}
		nicConfs[i] = nc
	}
	return nicConfs, nil
}

func expandOvirtVMDiskAttachment(d interface{}, disk *ovirtsdk4.Disk) (*ovirtsdk4.DiskAttachment, error) {
	dmap := d.(map[string]interface{})
	builder := ovirtsdk4.NewDiskAttachmentBuilder()
	// block_device only support bootable disk
	builder.Bootable(true)
	if disk != nil {
		builder.Disk(disk)
		if v, ok := dmap["size"]; ok {
			if v != 0 {
				newSize := int64(v.(int)) * int64(math.Pow(2, 30))
				disk.SetProvisionedSize(newSize)
			}
		}
		if v, ok := dmap["alias"]; ok {
			if v != "" {
				disk.SetAlias(v.(string))
			}
		}
		if v, ok := dmap["sparse"]; ok {
			if v.(string) == "true" {
				disk.SetSparse(true)
			} else if v.(string) == "false" {
				disk.SetSparse(false)
			}
		}
		if v, ok := dmap["format"]; ok && v != "" {
			disk.SetFormat(ovirtsdk4.DiskFormat(v.(string)))
		}
	}
	if v, ok := dmap["interface"]; ok {
		builder.Interface(ovirtsdk4.DiskInterface(v.(string)))
	}
	if v, ok := dmap["active"]; ok {
		builder.Active(v.(bool))
	}
	if v, ok := dmap["logical_name"]; ok {
		builder.LogicalName(v.(string))
	}
	if v, ok := dmap["pass_discard"]; ok {
		builder.PassDiscard(v.(bool))
	}
	if v, ok := dmap["read_only"]; ok {
		builder.ReadOnly(v.(bool))
	}
	if v, ok := dmap["use_scsi_reservation"]; ok {
		builder.UsesScsiReservation(v.(bool))
	}

	return builder.Build()
}

func ovirtAttachNics(n []interface{}, vmID string, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	vmService := conn.SystemService().VmsService().VmService(vmID)
	for _, v := range n {
		nic := v.(map[string]interface{})
		mac := &ovirtsdk4.Mac{}
		if len(nic["mac"].(string)) != 0 {
			mac.SetAddress(nic["mac"].(string))
		}
		resp, err := vmService.NicsService().Add().Nic(
			ovirtsdk4.NewNicBuilder().
				Name(nic["name"].(string)).
				Mac(mac).
				VnicProfile(
					ovirtsdk4.NewVnicProfileBuilder().
						Id(nic["vnic_profile_id"].(string)).
						MustBuild(),
				).
				MustBuild(),
		).Send()
		if err != nil {
			return err
		}
		_, ok := resp.Nic()
		if !ok {
			return fmt.Errorf("failed to add nic: response does not contain the nic")
		}
	}
	return nil
}

func ovirtAttachDisks(ctx context.Context, s []interface{}, vmID string, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	vmService := conn.SystemService().VmsService().VmService(vmID)
	for _, v := range s {
		blockDeviceElement, ok := v.(map[string]interface{})
		if !ok {
			return fmt.Errorf("failed getting block_device content %v", blockDeviceElement)
		}
		// try the passed disk_id, if not, detect boot disk
		diskID, ok := blockDeviceElement["disk_id"].(string)
		attachmentExists := false
		if !ok || diskID == "" {
			findID, err := findVMBootDiskAttachmentID(vmService)
			if err != nil {
				return err
			}
			diskID = findID
			attachmentExists = true
		}
		diskService := conn.SystemService().DisksService().
			DiskService(diskID)
		var disk *ovirtsdk4.Disk
		err := retry.RetryContext(ctx,
			30*time.Second, func() *retry.RetryError {
				getDiskResp, err := diskService.Get().Send()
				if err != nil {
					return retry.RetryableError(err)
				}
				disk = getDiskResp.MustDisk()
				if disk.MustStatus() == ovirtsdk4.DISKSTATUS_LOCKED {
					return retry.RetryableError(fmt.Errorf("disk is locked, wait for next check"))
				}
				return nil
			},
		)
		if err != nil {
			return err
		}

		da, err := expandOvirtVMDiskAttachment(v, disk)
		if err != nil {
			return err
		}

		attachment, err := attachDisk(vmService.DiskAttachmentsService(), da, attachmentExists)
		if err != nil {
			return fmt.Errorf("failed to attach disk: %s", err)
		}
		err = waitForDiskOK(ctx, conn, attachment.MustId(), 20*time.Minute)
		if err != nil {
			return err
		}
		return nil
	}
	return nil
}

func ovirtModifyRootDevice(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	diskID, err := findVMBootDiskAttachmentID(conn.SystemService().VmsService().VmService(d.Id()))
	if err != nil {
		if errors.Is(err, errNoBootDisk) {
			return nil
		}
		return err
	}
	diskService := conn.SystemService().DisksService().DiskService(diskID)
	getDiskResp, err := diskService.Get().Send()
	if err != nil {
		return fmt.Errorf("failed to get the root disk of VM %s: %w", d.Id(), err)
	}

	paramDisk := ovirtsdk4.NewDiskBuilder()
	if d.IsNewResource() {
		paramDisk.Alias(fmt.Sprintf("%s_root", d.Get("name")))
	}
	if size, ok := d.GetOk("root_block_device.0.size"); ok {
		newSize, err := extendedDiskSize(getDiskResp.MustDisk().MustProvisionedSize(), size.(int))
		if err != nil {
			return fmt.Errorf("root_block_device of VM %s: %w", d.Id(), err)
		}
		paramDisk.ProvisionedSize(newSize)
	}
	if id, ok := d.GetOk("root_block_device.0.disk_profile_id"); ok {
		paramDisk.DiskProfile(ovirtsdk4.NewDiskProfileBuilder().
			Id(id.(string)).
			MustBuild())
	}
	if _, err := diskService.Update().Disk(paramDisk.MustBuild()).Send(); err != nil {
		return fmt.Errorf("failed to update the root disk of VM %s: %w", d.Id(), err)
	}

	log.Printf("[DEBUG] Disk (%s) is updated and wait for ready (status is OK)", diskID)
	okStateConf := &retry.StateChangeConf{
		Target:     []string{string(ovirtsdk4.DISKSTATUS_OK)},
		Refresh:    DiskStateRefreshFunc(conn, diskID),
		Timeout:    *resourceOvirtDisk().Timeouts.Update,
		Delay:      10 * time.Second,
		MinTimeout: 3 * time.Second,
	}
	if _, err := okStateConf.WaitForStateContext(ctx); err != nil {
		return fmt.Errorf("failed to wait for the root disk of VM %s to become OK: %w", d.Id(), err)
	}
	log.Printf("[DEBUG] Disk (%s) has been successfully updated", diskID)
	return nil
}

const bytesInGiB = int64(1) << 30

// extendedDiskSize returns the size in bytes for a disk that has current bytes and
// has to have size GiB. Sizes are read in whole GiB, so a disk of 2.5 GiB matches
// a size of 2 and stays as it is.
func extendedDiskSize(current int64, size int) (int64, error) {
	switch currentGiB := current / bytesInGiB; {
	case int64(size) == currentGiB:
		return current, nil
	case int64(size) < currentGiB:
		return 0, fmt.Errorf("only size extension is supported: the disk has %d GiB, %d GiB are requested", currentGiB, size)
	default:
		return int64(size) * bytesInGiB, nil
	}
}

// attachDisk will attach a disk to vm or update an existing one. Returns the
// new attachment or error.
func attachDisk(
	service *ovirtsdk4.DiskAttachmentsService,
	attachment *ovirtsdk4.DiskAttachment,
	update bool,
) (*ovirtsdk4.DiskAttachment, error) {
	if update {
		r, err := service.
			AttachmentService(attachment.MustDisk().MustId()).
			Update().
			DiskAttachment(attachment).
			Send()
		if err != nil {
			return nil, err
		}
		return r.MustDiskAttachment(), nil
	}
	r, err := service.
		Add().
		Attachment(attachment).
		Send()
	if err != nil {
		return nil, err
	}
	return r.MustAttachment(), nil
}

var errNoBootDisk = errors.New("no bootable disk for the VM")

// findVMBootDiskAttachmentID returns the disk attachment id of
// the bootable disk of a VM
func findVMBootDiskAttachmentID(vmService *ovirtsdk4.VmService) (string, error) {
	vmDiskAttachments, err := getVMDiskAttachments(vmService)
	if err != nil {
		return "", err
	}

	for _, attachment := range vmDiskAttachments {
		bootable, ok := attachment.Bootable()
		if ok && bootable {
			return attachment.MustId(), nil
		}
	}

	return "", errNoBootDisk
}

func getVMDiskAttachments(vmService *ovirtsdk4.VmService) ([]*ovirtsdk4.DiskAttachment, error) {
	r, err := vmService.DiskAttachmentsService().List().Send()
	if err != nil {
		return nil, err
	}

	return r.MustAttachments().Slice(), nil
}

func findOvirtVMNicAttachments(vmService *ovirtsdk4.VmService) ([]map[string]interface{}, error) {
	resp, err := vmService.NicsService().List().Send()
	if err != nil {
		return nil, err
	}
	nics, ok := resp.Nics()
	if !ok {
		return nil, nil
	}
	var result []map[string]interface{}
	for _, nic := range nics.Slice() {
		data := map[string]interface{}{
			"device_id":       nic.MustId(),
			"name":            nic.MustName(),
			"vnic_profile_id": "",
			"mac":             "",
		}
		// a NIC without a network has no profile
		if profile, ok := nic.VnicProfile(); ok {
			if id, ok := profile.Id(); ok {
				data["vnic_profile_id"] = id
			}
		}
		if mac, ok := nic.Mac(); ok {
			if address, ok := mac.Address(); ok {
				data["mac"] = address
			}
		}
		result = append(result, data)
	}
	return result, nil
}

func flattenOvirtVMDiskAttachments(configured []*ovirtsdk4.DiskAttachment) []map[string]interface{} {
	diskAttachments := make([]map[string]interface{}, len(configured))
	for i, v := range configured {
		attrs := make(map[string]interface{})
		attrs["disk_attachment_id"] = v.MustId()
		attrs["disk_id"] = v.MustDisk().MustId()
		attrs["interface"] = v.MustInterface()

		if vi, ok := v.Active(); ok {
			attrs["active"] = vi
		}
		if vi, ok := v.Bootable(); ok {
			attrs["bootable"] = vi
		}
		if vi, ok := v.LogicalName(); ok {
			attrs["logical_name"] = vi
		}
		if vi, ok := v.PassDiscard(); ok {
			attrs["pass_discard"] = vi
		}
		if vi, ok := v.ReadOnly(); ok {
			attrs["read_only"] = vi
		}
		if vi, ok := v.UsesScsiReservation(); ok {
			attrs["use_scsi_reservation"] = vi
		}
		diskAttachments[i] = attrs
	}
	return diskAttachments
}

func flattenOvirtVMInitialization(configured *ovirtsdk4.Initialization) []map[string]interface{} {
	if configured == nil {
		initializations := make([]map[string]interface{}, 0)
		return initializations
	}
	initializations := make([]map[string]interface{}, 1)
	initialization := make(map[string]interface{})

	if v, ok := configured.HostName(); ok {
		initialization["host_name"] = v
	}
	if v, ok := configured.Timezone(); ok {
		initialization["timezone"] = v
	}
	if v, ok := configured.UserName(); ok {
		initialization["user_name"] = v
	}
	if v, ok := configured.CustomScript(); ok {
		initialization["custom_script"] = strings.ReplaceAll(v, "&#10;", "\n")
	}
	if v, ok := configured.DnsServers(); ok {
		initialization["dns_servers"] = v
	}
	if v, ok := configured.DnsSearch(); ok {
		initialization["dns_search"] = v
	}
	if v, ok := configured.AuthorizedSshKeys(); ok {
		initialization["authorized_ssh_key"] = strings.ReplaceAll(v, "&#10;", "\n")
	}
	if v, ok := configured.NicConfigurations(); ok {
		initialization["nic_configuration"] = flattenOvirtVMInitializationNicConfigurations(v.Slice())
	}
	initializations[0] = initialization
	return initializations
}

func flattenOvirtVMInitializationNicConfigurations(configured []*ovirtsdk4.NicConfiguration) []map[string]interface{} {
	ncs := make([]map[string]interface{}, len(configured))
	for i, v := range configured {
		attrs := make(map[string]interface{})
		if name, ok := v.Name(); ok {
			attrs["label"] = name
		}
		attrs["on_boot"] = v.MustOnBoot()
		attrs["boot_proto"] = v.MustBootProtocol()
		if ipAttrs, ok := v.Ip(); ok {
			if ipAddr, ok := ipAttrs.Address(); ok {
				attrs["address"] = ipAddr
			}
			if netmask, ok := ipAttrs.Netmask(); ok {
				attrs["netmask"] = netmask
			}
			if gateway, ok := ipAttrs.Gateway(); ok {
				attrs["gateway"] = gateway
			}
		}
		ncs[i] = attrs
	}
	return ncs
}

func getTemplateDiskAttachments(templateID string, meta interface{}) ([]*ovirtsdk4.DiskAttachment, error) {
	conn := meta.(*ovirtsdk4.Connection)
	getTemplateDiskResp, err := conn.SystemService().
		TemplatesService().
		TemplateService(templateID).
		DiskAttachmentsService().
		List().
		Send()
	if err != nil {
		return nil, err
	}
	if vs, ok := getTemplateDiskResp.Attachments(); ok {
		return vs.Slice(), nil
	}
	return nil, nil
}

func ovirtDiskAttachmentDelete(ctx context.Context, vmID string, diskID string, conn *ovirtsdk4.Connection) error {

	diskAttachmentService := conn.SystemService().
		VmsService().
		VmService(vmID).
		DiskAttachmentsService().
		AttachmentService(diskID)

	// Ensure the disk attachment is not active
	getResp, err := diskAttachmentService.Get().Send()
	if err != nil {
		log.Printf("[DEBUG] Failed to get DiskAttachment (%s:%s): %s", vmID, diskID, err)
		return err
	}
	// If it's active, deactivate first
	if getResp.MustAttachment().MustActive() {
		log.Printf("[DEBUG] Now to deactivate DiskAttachment (%s:%s)", vmID, diskID)
		_, err = diskAttachmentService.Update().
			DiskAttachment(
				ovirtsdk4.NewDiskAttachmentBuilder().
					Active(false).
					MustBuild()).
			Send()
		if err != nil {
			log.Printf("[DEBUG] Failed to deactivate DiskAttachment (%s:%s): %s", vmID, diskID, err)
			return err
		}

		log.Printf("[DEBUG] DiskAttachment (%s:%s) is updated and wait for inactive", vmID, diskID)
		inactiveStateConf := &retry.StateChangeConf{
			Target:     []string{"inactive"},
			Refresh:    DiskAttachmentStateRefreshFunc(conn, vmID, diskID),
			Timeout:    time.Duration(10 * time.Minute),
			Delay:      10 * time.Second,
			MinTimeout: 3 * time.Second,
		}

		_, err = inactiveStateConf.WaitForStateContext(ctx)
		if err != nil {
			log.Printf("[DEBUG] Failed to wait for DiskAttachment (%s:%s) to become inactive: %s", vmID, diskID, err)
			return err
		}
		log.Printf("[DEBUG] Disk (%s:%s) has became inactive", vmID, diskID)
	}

	_, err = diskAttachmentService.Remove().Send()
	if err != nil {
		log.Printf("[DEBUG] Failed to remove DiskAttachment (%s:%s): %s", vmID, diskID, err)
		return err
	}
	return nil
}

func getAffinityGroups(conn *ovirtsdk4.Connection, cID string, agNames []string) (
	ag []*ovirtsdk4.AffinityGroup,
	err error,
) {
	var ags []*ovirtsdk4.AffinityGroup
	var notFoundAGs []string

	res, err := conn.SystemService().ClustersService().
		ClusterService(cID).AffinityGroupsService().
		List().Send()
	if err != nil {
		return nil, err
	}
	agNamesMap := make(map[string]*ovirtsdk4.AffinityGroup)
	for _, af := range res.MustGroups().Slice() {
		agNamesMap[af.MustName()] = af
	}
	for _, agName := range agNames {
		if _, ok := agNamesMap[agName]; !ok {
			notFoundAGs = append(notFoundAGs, agName)
		} else {
			ags = append(ags, agNamesMap[agName])
		}
	}
	if len(notFoundAGs) > 0 {
		return nil, fmt.Errorf("affinity groups %v were not found on cluster %s", notFoundAGs, cID)
	}
	return ags, nil
}

func (c *providerContext) addVmToAffinityGroups(
	ctx context.Context,
	conn *ovirtsdk4.Connection,
	vm *ovirtsdk4.Vm,
	cID string,
	ags []*ovirtsdk4.AffinityGroup,
) error {
	// TODO: Remove lock once BZ#1950767 is resolved
	if err := c.semaphores.Lock(ctx, "vm-ag", 1); err != nil {
		return err
	}
	defer c.semaphores.Unlock("vm-ag")

	for _, ag := range ags {
		log.Printf("Adding machine %s to affinity group %s", vm.MustName(), ag.MustName())
		_, err := conn.SystemService().ClustersService().
			ClusterService(cID).AffinityGroupsService().
			GroupService(ag.MustId()).VmsService().Add().Vm(vm).Send()
		// TODO: Remove error handling workaround when BZ#1931932 is resolved and backported
		if err != nil && !errors.Is(err, ovirtsdk4.XMLTagNotMatchError{ActualTag: "action", ExpectedTag: "vm"}) {
			return fmt.Errorf(
				"failed to add VM %s to AffinityGroup %s, error: %v",
				vm.MustName(),
				ag.MustName(),
				err,
			)
		}
	}
	return nil
}

func mapAutoPinningPolicy(policy string) ovirtsdk4.AutoPinningPolicy {
	switch policy {
	case AutoPinningNone:
		return ovirtsdk4.AUTOPINNINGPOLICY_DISABLED
	case AutoPinningPin:
		return ovirtsdk4.AUTOPINNINGPOLICY_EXISTING
	case AutoPinningResizeAndPin:
		return ovirtsdk4.AUTOPINNINGPOLICY_ADJUST
	default:
		return ovirtsdk4.AutoPinningPolicy(policy)
	}
}
