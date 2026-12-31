## Unreleased

- Kubernetes clusters of `ovirt-k8s-service`, see [docs](docs/index.md#kubernetes):
  - New resources `ovirt_kubernetes_cluster`, `ovirt_kubernetes_node_group` and `ovirt_kubernetes_version`
  - New data sources `ovirt_kubernetes_backups`, `ovirt_kubernetes_clusters`, `ovirt_kubernetes_nodes` and
    `ovirt_kubernetes_versions`
  - New ephemeral resource `ovirt_kubernetes_kubeconfig`, for Terraform 1.10 or OpenTofu 1.11 and later
  - Provider option `kubernetes_url`, needed only if the service is not at the engine

## v5.2.0 (2026-12-28)

- Provider option `legacy_network`, `true` by default: nothing changes. `false` adds the functions of ovirt-provider-ovn,
  see [docs](docs/index.md#legacy_network):
  - `ovirt_network`: block `ovn` for OVN networks
  - New resources `ovirt_subnet`, `ovirt_security_group`, `ovirt_security_group_rule`, `ovirt_router`,
    `ovirt_router_interface`, `ovirt_floating_ip`, `ovirt_load_balancer`, `ovirt_load_balancer_listener` and
    `ovirt_load_balancer_member`
  - `ip_address` and `secondary_ip_addresses` of a single vNIC (`nics` of `ovirt_vm`, `ovirt_vnic`), the latter needs
    ovirt-provider-ovn 1.5.0
  - `security_group_ids` of a single vNIC (`nics` of `ovirt_vm`, `ovirt_vnic`) and of `ovirt_vnic_profile`
  - New data sources `ovirt_subnets`, `ovirt_security_groups`, `ovirt_routers`, `ovirt_floating_ips` and `ovirt_load_balancers`
- Groups of VMs of `ovirt-autoscaling`, see [docs](docs/index.md#autoscaling):
  - New resources `ovirt_launch_template`, `ovirt_autoscaling_group`, `ovirt_autoscaling_cluster_profile`, `ovirt_autoscaling_policy`,
    `ovirt_autoscaling_lifecycle_hook`, `ovirt_autoscaling_notification_target`, `ovirt_autoscaling_notification` and
    `ovirt_autoscaling_load_balancer_attachment`
  - New data sources `ovirt_autoscaling_groups`, `ovirt_autoscaling_instances`, `ovirt_autoscaling_notification_targets` and
    `ovirt_launch_templates`
  - Provider option `autoscaling_url`, needed only if the service is not at the engine
- New data source `ovirt_network_providers`, and `network_provider_id` in `ovirt_networks`
- `ovirt_cluster`: `network_provider_id`, the default network provider. If it is not set, it stays as it is
- `ovirt_network`: `cluster_ids` attaches the network to clusters
- `ovirt_vnic_profile`: profiles of OVN networks have no network filter. With the default one of the engine, no VM started
- `ovirt_vnic_profile`: `pass_through`, `network_filter`, `qos_id` and `custom_properties`
- `ovirt_vm`: a start that fails ends at once with the reason the engine gives, not after the timeout without one

## v5.1.0 (2026-12-27)

- Acceptance tests run on any engine: they create what they change and take the rest from `OVIRT_TEST_*`, see README
- `make testacc` runs them in the image of Terraform or OpenTofu
- The `id` of a data source is the same as long as its arguments are, so an output with the whole data source no longer
  changes in every plan (PRV-3). It changes once after the upgrade
- `ovirt_vm`: `nics` can exchange their names (VM-15)
- Ctrl-C interrupts the waits: the operation stops with an error and what was created stays in the state. A VM that is
  being shut down is not powered off then, and an image transfer is canceled (PRV-2)
- `ovirt_vm`: a failed update does not save the new values in the state
- `ovirt_affinity_group` does not write attributes that are not in its schema (AG-2)

## v5.0.0 (2026-12-27)

The classic provider on current libraries. Resources, data sources and their arguments are unchanged.

- terraform-plugin-sdk v1.8.0 -> v2.41.1, tests on terraform-plugin-testing; Go 1.27
- go-ovirt 2021-03 -> v4 from github.com/Ride7Thus/go-ovirt
- Checked with Terraform 1.17.3 and OpenTofu 1.13.13
- Terraform 0.11 and older are not supported any more
- Provider address `ride7thus/ovirt`, see README on moving a state
- Builds and checks run in containers, GitHub Actions instead of Travis CI

**Changed behaviour:**

- Certificates of ovirt-imageio are verified in `ovirt_image_transfer` with `cafile` or `ca_bundle` of the provider.
  They were never verified before; `insecure = true` still turns the check off
- `ovirt_vm`: an update that needs a restart leaves a VM down if it was down before
- `ovirt_vm`: a root disk larger than `root_block_device.size` is an error, not a silent no-op
- `ovirt_template`: the source VM is asked to shut down before it is powered off
- `ovirt_affinity_group` is imported as `<cluster id>:<affinity group id>`
- Attributes the engine fills in (`os` of a VM, `alias` of a disk, several ones of a cluster) no longer give a change in
  every plan. Removing them from a configuration keeps the current value

**Fixed bugs**, the numbers are from [BACKLOG.md](BACKLOG.md):

- `ovirt_vm`: resize of the root disk, change of `cluster_id`, `maximum_memory`, `instance_type_id` and names of `nics`,
  clearing of `comment` and `description`, crashes on NICs without a profile, lost requests to shut down (VM-1 - VM-14)
- `ovirt_template`: update and `nics` (TPL-1 - TPL-3)
- `ovirt_image_transfer`: raw images, `file://`, failed downloads and uploads, endless waits (IMG-1 - IMG-8)
- `ovirt_disk` can be updated while it is not attached (DSK-2 - DSK-4)
- Attachments and networks removed outside of Terraform are created again (DSK-1, NET-1)
- `ovirt_tag`, `ovirt_snapshot`, `ovirt_datacenter`, `ovirt_cluster`: lost errors and changes (TAG, SNP, DC, CL)

## v4.4.5-r.0

This version is a feature release and **breaks backwards compatibility**. It contains two changes:

- [251: Introduce auto-pinning policy](https://github.com/oVirt/terraform-provider-ovirt/pull/251)
- [254: Add certificate verification](https://github.com/oVirt/terraform-provider-ovirt/pull/253)

Please check the above links for details on these changes. *This release is the first that matches the oVirt version it is built for.*

## v0.99.0

Dear community,

We are in the process of catching up on open pull requests. In order to make that happen we are now tagging the version before merging PR's as 0.99.

After this release we will be switching to a versioning system that aligns with the oVirt release it supports. If you have any questions please feel free to raise them as a GitHub issue.

## [v0.5.0](https://github.com/oVirt/terraform-provider-ovirt/tree/v0.5.0) (2021-01-07)

[Full Changelog](https://github.com/oVirt/terraform-provider-ovirt/compare/v0.4.2...v0.5.0)

**Implemented enhancements:**

- Request for New Data Source: ovirt\_template  [\#182](https://github.com/oVirt/terraform-provider-ovirt/issues/182)
- Get IP address of the new VM [\#172](https://github.com/oVirt/terraform-provider-ovirt/issues/172)
- Feature request: support for sysprep to initialize windows VMs [\#158](https://github.com/oVirt/terraform-provider-ovirt/issues/158)
- Drop vendor dir [\#148](https://github.com/oVirt/terraform-provider-ovirt/issues/148)
- Request for New Resource: ovirt\_domain [\#94](https://github.com/oVirt/terraform-provider-ovirt/issues/94)

**Fixed bugs:**

- Update for libgo.so.11-\>libgo.so.13? [\#125](https://github.com/oVirt/terraform-provider-ovirt/issues/125)

**Closed issues:**

- VM resource delete leaving disks [\#223](https://github.com/oVirt/terraform-provider-ovirt/issues/223)
- Could not locate Gemfile during `make website` [\#211](https://github.com/oVirt/terraform-provider-ovirt/issues/211)
- Cannot use ovirt\_image\_transfer with FCOS image [\#197](https://github.com/oVirt/terraform-provider-ovirt/issues/197)
- Support OS property on VM [\#191](https://github.com/oVirt/terraform-provider-ovirt/issues/191)
- vm boot devices [\#189](https://github.com/oVirt/terraform-provider-ovirt/issues/189)
- ovirt\_image\_transfer: The string '' isnt a valid value for the DiskFormat  [\#187](https://github.com/oVirt/terraform-provider-ovirt/issues/187)
- RESTEASY002010: Failed to execute: javax.ws.rs.WebApplicationException: HTTP 404 Not Found [\#180](https://github.com/oVirt/terraform-provider-ovirt/issues/180)
- Unable to set network on RHEV VM [\#179](https://github.com/oVirt/terraform-provider-ovirt/issues/179)

**Merged pull requests:**

- WIP: Add priority to affinity group resource [\#240](https://github.com/oVirt/terraform-provider-ovirt/pull/240) ([Gal-Zaidman](https://github.com/Gal-Zaidman))
- Fix throwing a 404 error if we cannot find a disk by ID [\#238](https://github.com/oVirt/terraform-provider-ovirt/pull/238) ([jake2184](https://github.com/jake2184))
- Add 'latest' as a flag to data\_source\_template [\#237](https://github.com/oVirt/terraform-provider-ovirt/pull/237) ([jake2184](https://github.com/jake2184))
- Revert "increase template and image transfer timeout" [\#234](https://github.com/oVirt/terraform-provider-ovirt/pull/234) ([emesika](https://github.com/emesika))
- increase template and image transfer timeout [\#233](https://github.com/oVirt/terraform-provider-ovirt/pull/233) ([Gal-Zaidman](https://github.com/Gal-Zaidman))
- moving docs into the new location the registry prefers [\#232](https://github.com/oVirt/terraform-provider-ovirt/pull/232) ([attachmentgenie](https://github.com/attachmentgenie))
- import of release workflow from provider scafolding [\#231](https://github.com/oVirt/terraform-provider-ovirt/pull/231) ([attachmentgenie](https://github.com/attachmentgenie))
- Add auto\_start flag to ovirt\_vm resource [\#227](https://github.com/oVirt/terraform-provider-ovirt/pull/227) ([Gal-Zaidman](https://github.com/Gal-Zaidman))
- Add Affinity Group resource [\#225](https://github.com/oVirt/terraform-provider-ovirt/pull/225) ([jake2184](https://github.com/jake2184))
- Set detachOnly to false when deleting template clones [\#224](https://github.com/oVirt/terraform-provider-ovirt/pull/224) ([jake2184](https://github.com/jake2184))
- Added static hardware address configuration for vm nics [\#221](https://github.com/oVirt/terraform-provider-ovirt/pull/221) ([s-all-kin](https://github.com/s-all-kin))
- Allow OS to be updated rather than recreating VM [\#219](https://github.com/oVirt/terraform-provider-ovirt/pull/219) ([jake2184](https://github.com/jake2184))
- Added option storage\_domain parameter. Related only for build VM from… [\#216](https://github.com/oVirt/terraform-provider-ovirt/pull/216) ([pavel-z1](https://github.com/pavel-z1))
- Disk Alias configuration during deploy VM from Template [\#214](https://github.com/oVirt/terraform-provider-ovirt/pull/214) ([pavel-z1](https://github.com/pavel-z1))
- image\_transfer: failed OPTIONS request will panic [\#206](https://github.com/oVirt/terraform-provider-ovirt/pull/206) ([rgolangh](https://github.com/rgolangh))
- Handle empty instance type Creating a Vm with empty instance type is allowed, and the resource read need to handle a case where its missing. [\#203](https://github.com/oVirt/terraform-provider-ovirt/pull/203) ([rgolangh](https://github.com/rgolangh))
- Additions to VM resource [\#202](https://github.com/oVirt/terraform-provider-ovirt/pull/202) ([rgolangh](https://github.com/rgolangh))
- Override disk attachment on VM resource create [\#201](https://github.com/oVirt/terraform-provider-ovirt/pull/201) ([rgolangh](https://github.com/rgolangh))
- Initialization additions to VM [\#200](https://github.com/oVirt/terraform-provider-ovirt/pull/200) ([rgolangh](https://github.com/rgolangh))
- Update VM parameters feature and VM running Status [\#198](https://github.com/oVirt/terraform-provider-ovirt/pull/198) ([pavel-z1](https://github.com/pavel-z1))
- Fix immediate EOF on reads for image transfers via http\(s\) [\#195](https://github.com/oVirt/terraform-provider-ovirt/pull/195) ([r0ci](https://github.com/r0ci))
- implement boot devices for vms [\#194](https://github.com/oVirt/terraform-provider-ovirt/pull/194) ([mathianasj](https://github.com/mathianasj))
- Update go-ovirt dependency to v4.4.1 [\#190](https://github.com/oVirt/terraform-provider-ovirt/pull/190) ([imjoey](https://github.com/imjoey))
- Migrate to terraform-plugin-sdk [\#188](https://github.com/oVirt/terraform-provider-ovirt/pull/188) ([LorbusChris](https://github.com/LorbusChris))
- Update main.tf [\#185](https://github.com/oVirt/terraform-provider-ovirt/pull/185) ([Oddly](https://github.com/Oddly))
- Add Image Transfer resources [\#184](https://github.com/oVirt/terraform-provider-ovirt/pull/184) ([rgolangh](https://github.com/rgolangh))
- Add support for data source ovirt\_template [\#183](https://github.com/oVirt/terraform-provider-ovirt/pull/183) ([imjoey](https://github.com/imjoey))
- doc: Improve the expressions [\#181](https://github.com/oVirt/terraform-provider-ovirt/pull/181) ([imjoey](https://github.com/imjoey))
- docs: Update to using go version 1.12+ [\#178](https://github.com/oVirt/terraform-provider-ovirt/pull/178) ([imjoey](https://github.com/imjoey))
- Replaces apache thrift module source [\#177](https://github.com/oVirt/terraform-provider-ovirt/pull/177) ([beremtl](https://github.com/beremtl))

## 0.4.2 (Sep 10, 2019)

FEATURES:

* **New Data Source:** `ovirt_nics` ([#173](https://github.com/oVirt/terraform-provider-ovirt/pull/173))

IMPROVEMENTS:

* resource/ovirt_datacenter: Make the status field exportable ([#170](https://github.com/oVirt/terraform-provider-ovirt/pull/170))
* data/ovirt_vms: Export IP configurations of VM ([#174](https://github.com/oVirt/terraform-provider-ovirt/pull/174))

## 0.4.1 (Jul 31, 2019)

BUG FIXES:

* resource/ovirt_vm: Do not try to start a VM after updating attributes ([#167](https://github.com/oVirt/terraform-provider-ovirt/pull/167))
* resource/ovirt_disk_attachment: Fix failed to check if a disk attachment exists ([#162](https://github.com/oVirt/terraform-provider-ovirt/pull/162))

FEATURES:

* **New Resource:** `ovirt_snapshot` ([#157](https://github.com/oVirt/terraform-provider-ovirt/pull/157))

IMPROVEMENTS:

* doc: Format inline HCL codes in docs ([#164](https://github.com/oVirt/terraform-provider-ovirt/pull/164))
* provider: Add more general method for parsing composite resource ID ([#163](https://github.com/oVirt/terraform-provider-ovirt/pull/163))
* provider: Format the HCL codes definied in acceptance tests ([#160](https://github.com/oVirt/terraform-provider-ovirt/pull/160))

## 0.4.0 (Jul 8, 2019)

BACKWARDS INCOMPATIBILITIES / NOTES:

* provider: This is the first release since it has been transferred to oVirt community under incubation. Please access to the provider with the new ([oVirt/terraform-provider-ovirt](https://github.com/oVirt/terraform-provider-ovirt)).

IMPROVEMENTS:

* provider: Update to Terraform v0.12.2 ([#145](https://github.com/oVirt/terraform-provider-ovirt/pull/145))
* provider: Remove serveral unnecessary scripts in CI process ([#153](https://github.com/oVirt/terraform-provider-ovirt/pull/153))
* provider: Set `GOFLAGS` in CI environment to force `go mod` to use packages under vendor directory ([#155](https://github.com/oVirt/terraform-provider-ovirt/pull/155))

## 0.3.1 (Jun 10, 2019)

BUG FIXES:

* resource/ovirt_vm: Prevent reading VM failure in case of the `original_template` attribute is unavaliable ([#140](https://github.com/imjoey/terraform-provider-ovirt/pull/140))

FEATURES:

* **New Data Source:** `ovirt_hosts` ([#138](https://github.com/imjoey/terraform-provider-ovirt/pull/138))

IMPROVEMENTS:

* provider: Update to Terraform v0.12.1 ([#141](https://github.com/imjoey/terraform-provider-ovirt/pull/141))

## 0.3.0 (May 29, 2019)

BACKWARDS INCOMPATIBILITIES / NOTES:

* provider: This release contains only a Terraform SDK upgrade for compatibility with Terraform v0.12. The provider should remains backwards compatible with Terraform v0.11. This update should have no significant changes in behavior for the provider. Please report any unexpected behavior in new GitHub issues (Terraform oVirt Provider: https://github.com/imjoey/terraform-provider-ovirt/issues) ([#133](https://github.com/imjoey/terraform-provider-ovirt/pull/133))

## 0.2.2 (May 27, 2019)

BUG FIXES:

* resource/ovirt_vm: Prevent creating VM failure and mistaken state diffs due to `memory` attribute

## 0.2.1 (May 22, 2019)

FEATURES:

* **New Resource:** `ovirt_storage_domain` ([#92](https://github.com/imjoey/terraform-provider-ovirt/pull/92))
* **New Resource:** `ovirt_user` ([#98](https://github.com/imjoey/terraform-provider-ovirt/pull/98))
* **New Resource:** `ovirt_cluster` ([#103](https://github.com/imjoey/terraform-provider-ovirt/pull/103))
* **New Resource:** `ovirt_mac_pool` ([#107](https://github.com/imjoey/terraform-provider-ovirt/pull/107))
* **New Resource:** `ovirt_tag` ([#107](https://github.com/imjoey/terraform-provider-ovirt/pull/114))
* **New Resource:** `ovirt_host` ([#121](https://github.com/imjoey/terraform-provider-ovirt/pull/121))
* **New Data Source:** `ovirt_authzs` ([#97](https://github.com/imjoey/terraform-provider-ovirt/pull/97))
* **New Data Source:** `ovirt_users` ([#102](https://github.com/imjoey/terraform-provider-ovirt/pull/102))
* **New Data Source:** `ovirt_mac_pools` ([#109](https://github.com/imjoey/terraform-provider-ovirt/pull/109))
* **New Data Source:** `ovirt_vms` ([#118](https://github.com/imjoey/terraform-provider-ovirt/pull/118))

IMPROVEMENTS:

* provider: Add `header` params support for connection settings ([#72](https://github.com/imjoey/terraform-provider-ovirt/pull/72))
* resource/ovirt_disk: Add `quota_id` attribute support ([#80](https://github.com/imjoey/terraform-provider-ovirt/pull/80))
* doc: Add webswebsite infrastructure and provider documantations ([#81](https://github.com/imjoey/terraform-provider-ovirt/pull/81))
* resource/ovirt_vnic: Add acceptance tests ([#90](https://github.com/imjoey/terraform-provider-ovirt/pull/90))
* resource/ovirt_network: Add acceptance tests ([#91](https://github.com/imjoey/terraform-provider-ovirt/pull/91))
* resource/ovirt_vm: Add `clone` support ([#131](https://github.com/imjoey/terraform-provider-ovirt/pull/131))

## 0.2.0 (September 26, 2018)

BACKWARDS INCOMPATIBILITIES / NOTES:

* provider: All the new or existing resources and data sources have been refactored with the [oVirt Go SDK](https://github.com/imjoey/go-ovirt) to access the oVirt engine API

FEATURES:

* **New Resource:** `ovirt_disk_attachment` ([#1](https://github.com/imjoey/terraform-provider-ovirt/pull/1))
* **New Resource:** `ovirt_datacenter` ([#3](https://github.com/imjoey/terraform-provider-ovirt/pull/3))
* **New Resource:** `ovirt_network` ([#6](https://github.com/imjoey/terraform-provider-ovirt/pull/6))
* **New Resource:** `ovirt_vnic_profile` ([#41](https://github.com/imjoey/terraform-provider-ovirt/pull/41))
* **New Resource:** `ovirt_vnic` ([#56](https://github.com/imjoey/terraform-provider-ovirt/pull/56))
* **New Data Source:** `ovirt_datacenters` ([#4](https://github.com/imjoey/terraform-provider-ovirt/pull/4))
* **New Data Source:** `ovirt_networks` ([#13](https://github.com/imjoey/terraform-provider-ovirt/pull/13))
* **New Data Source:** `ovirt_clusters` ([#26](https://github.com/imjoey/terraform-provider-ovirt/pull/26))
* **New Data Source:** `ovirt_storagedomains` ([#27](https://github.com/imjoey/terraform-provider-ovirt/pull/27))
* **New Data Source:** `ovirt_vnic_profiles` ([#51](https://github.com/imjoey/terraform-provider-ovirt/pull/51))

IMPROVEMENTS:

* provider: Add GNU make integration: ([#15](https://github.com/imjoey/terraform-provider-ovirt/pull/15))
* provider: Add acceptance tests for provider ([#8](https://github.com/imjoey/terraform-provider-ovirt/pull/8))
* provider: Add acceptance tests for all the resources and data sources
* provider: Add travis CI support ([#47](https://github.com/imjoey/terraform-provider-ovirt/pull/47))
* provider: Add missing attributes and processing logic for the existing `ovirt_vm`, `ovirt_disk` resources and `ovirt_disk` data source defined in v0.1.0

## 0.1.0 (March 13, 2018)

BACKWARDS INCOMPATIBILITIES / NOTES:

* Release by [EMSL-MSC](https://github.com/EMSL-MSC/terraform-provider-ovirt/commits) Orgnization, please see [here](https://github.com/EMSL-MSC/terraform-provider-ovirt/releases/tag/0.1.0) for details.

FEATURES:

* **New Resource:** `ovirt_vm`
* **New Resource:** `ovirt_disk`
* **New Data Source:** `ovirt_disk`
