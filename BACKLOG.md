# Backlog

Known problems of the provider. Most of them come from the classic code base, a few from later local changes.

* **Severity**: *high* breaks a documented feature, loses the state or crashes; *medium* hides an error or ignores
  a change; *low* is an inconvenience or a debt.
* **Status**: *open*, or *fixed* together with the way the fix was checked: *engine* on oVirt 4.5.7, *unit* by a unit
  test, *review* by reading the code only.

## Virtual machines

| ID | Severity | Status | Problem |
|---|---|---|---|
| VM-1 | high | fixed, engine | `root_block_device.size` of an existing VM cannot be changed: `ovirtModifyRootDevice` takes the size of the disk in bytes for GiB and multiplies it by 2^30 again, which overflows: the apply reports success and the disk keeps its size. The branches for a new and an existing VM are swapped. |
| VM-2 | medium | fixed, engine | `root_block_device.size` smaller than the disk of the template is sent to the engine as is, instead of a clear error. |
| VM-3 | high | fixed, engine | A change of `cluster_id` is accepted and ignored, the plan never becomes empty. |
| VM-4 | medium | fixed, engine | `maximum_memory` is applied only together with a change of `memory`. |
| VM-5 | medium | fixed, engine | `comment` and `description` cannot be cleared, and errors of their update are dropped. |
| VM-6 | medium | fixed, engine | A change of CPU or memory starts the VM afterwards even if it was down before, for example with `auto_start = false`. |
| VM-7 | medium | fixed, engine | The reason of a failed shutdown or start during an update is not in the error message. |
| VM-8 | medium | fixed, engine | A change of `instance_type_id` is sent as the name of an instance type, not as its ID. |
| VM-9 | high | fixed, review | Reading a VM crashes the provider if a NIC has no vNIC profile, or if the boot disk has no disk profile or disappears meanwhile (`Must*` accessors). |
| VM-10 | medium | fixed, engine | A change of `nics[*].name` is accepted and ignored. |
| VM-11 | low | fixed, review | The wait for status `up` after an update uses the timeout of `delete`. |
| VM-12 | medium | fixed, engine | `nics` are compared with the NICs of the engine by position. A NIC of the template or an `ovirt_vnic` gets into the place of the configured one, and the plan never becomes empty. |
| VM-13 | low | fixed, engine | A VM without `os`, NICs or a boot disk shows a change of `os`, `nic` or `root_block_device` in every plan. |
| VM-14 | medium | fixed, engine | A guest that is still booting misses the request to shut down. The engine gives up after five minutes, the provider waits for the whole timeout and fails. |
| VM-15 | low | fixed, engine | Two `nics` of a VM cannot exchange their names, the change is skipped silently. |
| VM-16 | medium | fixed, engine | If the start of a VM fails, the provider waits for the whole timeout and does not tell the reason. The engine has it in its events. |

## Templates

| ID | Severity | Status | Problem |
|---|---|---|---|
| TPL-1 | high | fixed, engine | An update of `ovirt_template` reads the result as a VM with the ID of the template, gets "not found" and drops the template from the state. |
| TPL-2 | high | fixed, engine | `nics` of `ovirt_template` are added to a VM with the ID of the template, so the creation fails after the template exists. |
| TPL-3 | medium | fixed, engine | The source VM is powered off, not shut down, and stays down. |

## Disks, attachments and images

| ID | Severity | Status | Problem |
|---|---|---|---|
| DSK-1 | high | fixed, engine | `ovirt_disk_attachment`: if the attachment or the VM was removed outside, every plan and destroy fails with "not found" instead of dropping it from the state. |
| DSK-2 | medium | fixed, engine | `ovirt_disk` can be updated only while it is attached to a VM. |
| DSK-3 | medium | fixed, review | `ovirt_disk`: an error of the search for its VMs is dropped and reported as "Only the disks attached to VMs can be updated". |
| DSK-4 | low | fixed, engine | `ovirt_disk` without `alias` shows a change in every plan. |
| IMG-1 | high | fixed, engine | `ovirt_image_transfer` of a raw image creates a disk of size 0: the size is taken from a QCOW header only. |
| IMG-2 | high | fixed, engine | `source_url` with `file://` is opened as a path together with the scheme and fails. |
| IMG-3 | high | fixed, engine | An error status of the download (404 and so on) is ignored and the error page is uploaded as the image. Errors of writing the temporary file are dropped too. |
| IMG-4 | high | fixed, review | An upload refused by imageio is canceled, but then finalized as if it had succeeded. |
| IMG-5 | high | fixed, review | The waits for the disk and for the transfer have no timeout and crash the provider if a request fails. |
| IMG-6 | medium | fixed, unit | The downloaded image stays in `/tmp` for ever. |
| IMG-7 | medium | fixed, unit | If neither the host nor the proxy answers with 200, the upload goes to an empty URL. |
| IMG-8 | medium | fixed, unit | TLS certificates of imageio are never verified, even with `cafile` or `ca_bundle` of the provider. |

## Other resources

| ID | Severity | Status | Problem |
|---|---|---|---|
| SNP-1 | high | fixed, engine | `ovirt_snapshot`: an error of the creation is dropped, Terraform reports a bug of the provider instead of the reason. |
| NET-1 | high | fixed, engine | `ovirt_network` removed outside makes every plan and destroy fail with "not found". |
| TAG-1 | high | fixed, review | `ovirt_tag`: any error but "not found" crashes the provider on read. |
| TAG-2 | medium | fixed, engine | `ovirt_tag`: when the last VM or host loses the tag outside, the state keeps the old list. |
| TAG-3 | low | fixed, engine | `ovirt_tag` without `parent_id` shows a change in every plan: the engine puts the tag under the root one. |
| DC-1 | low | fixed, engine | `ovirt_datacenter`: `description` cannot be cleared. |
| CL-1 | low | fixed, engine | `ovirt_cluster` shows a change of the attributes that are not configured in every plan. |
| CL-2 | medium | fixed, engine | A change of `memory_policy_over_commit_percent` alone is refused with "KSM or ballooning must be enabled". |
| AG-1 | medium | fixed, engine | `ovirt_affinity_group` cannot be imported: the read needs `cluster_id`, the ID of the resource does not have it. |
| AG-2 | low | fixed, engine | `ovirt_affinity_group` writes `host_enabled` and `vm_enabled` to the state, which are not in the schema. The SDK only logs the error, but panics in acceptance tests. |

## Provider

| ID | Severity | Status | Problem |
|---|---|---|---|
| PRV-1 | medium | fixed, review | `semaphoreProvider` reads its map outside the lock: a data race when several VMs join affinity groups. |
| PRV-2 | low | fixed, engine | Resources use the CRUD functions without a context, so Ctrl-C does not interrupt the waits. |
| PRV-3 | low | fixed, engine | Data sources get a new random `id` on every read. An output with the whole data source always shows a change. |
| PRV-4 | medium | fixed, engine | Most acceptance tests expect objects with fixed UUIDs of somebody's engine and cannot run elsewhere. The tests of `ovirt_host`, `ovirt_storage_domain` and `ovirt_user` are rewritten, but have not run yet. |
| DOC-1 | low | fixed, review | `root_block_device`, `nic`, `hostcpu_passthrough`, `comment`, `description` of a VM and `disk_profile_id` of a disk are not documented. |

## OVN functions

What `legacy_network = false` is to offer. The resources know only `internal/sdn`. The OpenStack compatible API of
ovirt-provider-ovn behind it is temporary and is to be replaced by an own API, without changes of configurations and states.

| ID | Status | Function |
|---|---|---|
| OVN-1 | done, engine | Networks (`ovn` of `ovirt_network`), `ovirt_subnet`, attachment to clusters |
| OVN-2 | done, engine | `ovirt_security_group`, `ovirt_security_group_rule`, groups of vNICs and of vNIC profiles |
| OVN-3 | done, engine | Fixed IP addresses of vNICs |
| OVN-4 | done, engine | `ovirt_router` with interfaces, routes and an external gateway |
| OVN-5 | done, engine | `ovirt_floating_ip`, given to a vNIC |
| OVN-6 | done, engine | `ovirt_load_balancer` with listeners, members and health checks, floating IPs for it |
| OVN-7 | done, engine | Data sources of the objects above and of the network providers. Not for listeners and members of load balancers |
| OVN-8 | done, engine | Default network provider of `ovirt_cluster` |
| OVN-9 | done, engine | Secondary IP addresses of vNICs, floating IPs for them. Needs ovirt-provider-ovn 1.5.0 |

## Autoscaling

Groups of VMs of `ovirt-autoscaling`. The resources use its own API, `internal/service` is the client.

| ID | Status | Function |
|---|---|---|
| ASG-1 | done, engine | `ovirt_launch_template` with its versions, `ovirt_autoscaling_group`, `ovirt_autoscaling_cluster_profile`, `ovirt_autoscaling_policy` |
| ASG-2 | done, engine | `ovirt_autoscaling_lifecycle_hook`, `ovirt_autoscaling_notification_target`, `ovirt_autoscaling_notification` |
| ASG-3 | done, engine | `ovirt_autoscaling_load_balancer_attachment`, networks and security groups of a group |
| ASG-4 | done, engine | Instance refresh after a change of the launch template or of the networks |
| ASG-5 | done, engine | Data sources of groups, instances, launch templates and notification targets |

## Kubernetes

Clusters of `ovirt-k8s-service`, with `internal/service` as the client. *mock* is the mock backend of its UI, which checks every request
against the API.

| ID | Status | Function |
|---|---|---|
| K8S-1 | done, engine | `ovirt_kubernetes_cluster`, `ovirt_kubernetes_node_group` |
| K8S-2 | done, engine | Data sources of clusters, nodes, versions and backups |
| K8S-3 | done, engine | Ephemeral resource `ovirt_kubernetes_kubeconfig` |
| K8S-4 | done, engine | Upgrade of a cluster and its node groups to the next version of Kubernetes; autoscaling of a node group |
| K8S-5 | done, mock | `ovirt_kubernetes_version`; upgrade to another image of the same version; a node group with an operating system of its own. The first two change the catalog of the service, so their tests need one that nobody shares |
