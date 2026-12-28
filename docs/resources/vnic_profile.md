# ovirt\_vnic\_profile

Manages a vNIC profile resource within oVirt.

## Example Usage

```hcl
resource "ovirt_vnic_profile" "vnicprofile" {
  name           = "myvnicprofile"
  migratable     = false
  network_id     = "43631f2d-2558-4a42-adaa-2e9807144dc8"
  port_mirroring = false
  network_filter = "clean-traffic"
}
```

## Argument Reference

The following arguments are supported:

* `name` - (Required) A unique name of the vNIC profile. Changing this updates the vNIC profile's name.
* `network_id` - (Required) The ID of network the vNIC profile applies to. Changing this creates a new vNIC profile.
* `migratable` - (Optional) A flag to indicate whether `pass_through` vNIC is migratable. Default is `false`. Changing this updates the vNIC profile's migratable.
* `port_mirroring` - (Optional) A flag to indicate whether port mirroring is enabled. Default is `false`. Changing this updates the vNIC profile's port mirroring. Not possible for OVN networks.
* `pass_through` - (Optional) Give the VMs a virtual function of the network card of the host (SR-IOV). Not together with `port_mirroring`, `qos_id` and a `network_filter`: the default filter is removed. If not set, it stays as it is in the engine, `false` for a new profile. No change is possible while VMs use the profile.
* `network_filter` - (Optional) The name of the network filter, for example `clean-traffic`, or `none`. If not set, it stays as it is in the engine. A new profile gets the default filter of the engine, or none if its network is an OVN network: VMs do not start with a filter there.
* `qos_id` - (Optional) The ID of a network QoS of the data center, or `none`. If not set, it stays as it is in the engine.
* `custom_properties` - (Optional) A custom device property, can be repeated. The engine has to know it, see `CustomDeviceProperties` of `engine-config`. Properties that are not configured here stay as they are, an import does not read them.
    * `name` - (Required) The name. With `legacy_network = false`, use `security_group_ids` instead of `SecurityGroups`.
    * `value` - (Required) The value.
* `security_group_ids` - (Optional) The [security groups](security_group.md) of all vNICs with this profile, the default group if not set. A VM gets a change at its next start. Needs an OVN network and `legacy_network = false`.

## Attributes Reference

In addition to all arguments above, the following attributes are exported:

* `id` - The ID of oVirt vNIC Profile

## Import

vNIC profiles can be imported using the `id`, e.g.

```
$ terraform import ovirt_vnic_profile.vnicprofile fe98758d-60f8-4206-8ffc-f772e906d752
```