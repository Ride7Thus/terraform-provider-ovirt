provider "ovirt" {
  legacy_network = false
}

variable "datacenter_id" { type = string }
variable "ovirt_cluster_id" { type = string }
variable "router_id" { type = string }
variable "external_network_id" {
  type        = string
  description = "The external network of the router"
}

data "ovirt_kubernetes_versions" "all" {}

locals {
  available = [for v in data.ovirt_kubernetes_versions.all.kubernetes_versions : v.version if v.status == "available"]
}

resource "ovirt_network" "nodes" {
  name          = "k8s-nodes"
  datacenter_id = var.datacenter_id
  cluster_ids   = [var.ovirt_cluster_id]
  mtu           = 1400

  ovn {}
}

resource "ovirt_subnet" "nodes" {
  network_id  = ovirt_network.nodes.id
  name        = "k8s-nodes"
  cidr        = "10.0.0.0/24"
  gateway_ip  = "10.0.0.1"
  dns_servers = ["1.1.1.1"]
}

resource "ovirt_router_interface" "nodes" {
  router_id = var.router_id
  subnet_id = ovirt_subnet.nodes.id
}

resource "ovirt_vnic_profile" "nodes" {
  name       = "k8s-nodes"
  network_id = ovirt_network.nodes.id
}

resource "ovirt_kubernetes_cluster" "prod" {
  name               = "prod"
  kubernetes_version = local.available[0]

  network {
    vnic_profile_id     = ovirt_vnic_profile.nodes.id
    subnet_id           = ovirt_router_interface.nodes.subnet_id
    external_network_id = var.external_network_id
  }
}

resource "ovirt_kubernetes_node_group" "default" {
  kubernetes_cluster_id = ovirt_kubernetes_cluster.prod.id
  name                  = "default"
  min_size              = 2
  max_size              = 5
  cpu                   = 4
  memory_gb             = 8
  disk_size_gb          = 60
}

output "endpoint" {
  value = ovirt_kubernetes_cluster.prod.endpoint
}
