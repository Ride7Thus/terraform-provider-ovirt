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

variable "debian_template_id" { type = string }
variable "ubuntu_template_id" { type = string }

resource "ovirt_kubernetes_version" "v1_37" {
  version    = "1.37"
  default_os = "debian-13"

  images {
    os          = "debian-13"
    patch       = "1.37.5"
    template_id = var.debian_template_id
  }
  images {
    os          = "ubuntu-24.04"
    patch       = "1.37.5"
    template_id = var.ubuntu_template_id
  }
}

locals {
  templates = { for i in ovirt_kubernetes_version.v1_37.images : i.os => i.template_id }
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
  kubernetes_version = ovirt_kubernetes_version.v1_37.version
  # another template in the catalog replaces the control plane, before the nodes
  upgrade_trigger = local.templates["debian-13"]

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
  autoscaling           = true
  cpu                   = 4
  memory_gb             = 8
  disk_size_gb          = 60
  # another template in the catalog replaces the nodes
  upgrade_trigger = local.templates["debian-13"]
}

resource "ovirt_kubernetes_node_group" "db" {
  kubernetes_cluster_id = ovirt_kubernetes_cluster.prod.id
  name                  = "db"
  os                    = "ubuntu-24.04"
  min_size              = 1
  max_size              = 3
  cpu                   = 8
  memory_gb             = 32
  disk_size_gb          = 100
  labels                = { pool = "db" }

  taints {
    key    = "dedicated"
    value  = "db"
    effect = "NoSchedule"
  }
}

output "endpoint" {
  value = ovirt_kubernetes_cluster.prod.endpoint
}
