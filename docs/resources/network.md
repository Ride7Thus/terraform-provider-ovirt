# ovirt\_network

Manages a network resource within oVirt.

## Example Usage

```hcl
resource "ovirt_network" "network" {
  name          = "mynetwork"
  description   = "my new network"
  datacenter_id = "00bfb5f6-1641-4fe5-b634-9f53c36f753b"
  vlan_id       = 488
  mtu           = 0
}
```

An OVN network, needs `legacy_network = false` in the [provider configuration](../index.md#legacy_network):

```hcl
resource "ovirt_network" "app" {
  name          = "app"
  datacenter_id = ovirt_datacenter.dc.id
  cluster_ids   = [ovirt_cluster.c.id]
  ovn {}
}
```

## Argument Reference

The following arguments are supported:

* `name` - (Required) A unique name for the network. Changing this updates the network's name.
* `description` - (Optional) A description of the network. Changing this updates the network's description.
* `datacenter_id` - (Required) The ID of datacenter the network belongs to. Changing this updates the network's datacenter_id.
* `vlan_id` - (Optional) The vlan tag of the network. Changing this updates the network's vlan_id.
* `mtu` - (Optional) A mtu of the network. Changing this updates the network's mtu. It cannot be removed from an OVN network.
* `cluster_ids` - (Optional) The clusters to attach the network to, VMs of a cluster can use only attached networks. The network is not a required one there. Attachments to clusters that are not listed are left alone: the engine attaches OVN networks to clusters by itself.
* `ovn` - (Optional) Creates the network in OVN, not on the interfaces of the hosts. Conflicts with `vlan_id`. Adding or removing it creates a new network.

The engine imports OVN networks into all data centers with clusters whose default network provider is OVN. A deletion removes these
copies as well, and fails if one of them is in use.

The `ovn` block supports:

* `port_security` - (Optional) Apply security groups and drop traffic with foreign MAC addresses. IP addresses are not checked. Default is `true`.
* `metadata` - (Optional) The metadata service at 169.254.169.254, needs `ovirt-ovn-metadata-agent` on the hosts. Default is `false`. Not possible with `physical_network`.
* `physical_network` - (Optional) The physical network to connect this network to, as it is named in the configuration of the hosts.
* `vlan_id` - (Optional) The VLAN in the physical network.
* `network_provider_id` - (Optional) The ID of the external network provider in the engine, needed only if there are several. Changing this creates a new network.

## Attributes Reference

In addition to all arguments above, the following attributes are exported:

* `id` - The ID for oVirt Network
* `ovn.0.id` - The ID of the network in OVN

## Import

Networks can be imported using the `id`, e.g.

```
$ terraform import ovirt_network.network 381e3d4f-dc1e-427d-9e07-9ce72a188304
```