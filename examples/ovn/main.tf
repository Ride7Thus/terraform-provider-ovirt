provider "ovirt" {
  legacy_network = false
}

variable "datacenter_id" { type = string }
variable "cluster_id" { type = string }
variable "template_id" { type = string }

resource "ovirt_network" "app" {
  name          = "app"
  datacenter_id = var.datacenter_id
  cluster_ids   = [var.cluster_id]
  ovn {}
}

resource "ovirt_subnet" "app" {
  network_id  = ovirt_network.app.id
  name        = "app"
  cidr        = "10.0.0.0/24"
  gateway_ip  = "10.0.0.1"
  dns_servers = ["10.0.0.2"]
}

resource "ovirt_vnic_profile" "app" {
  name       = "app-vms"
  network_id = ovirt_network.app.id
}

resource "ovirt_security_group" "web" {
  name = "web"
}

resource "ovirt_security_group_rule" "https" {
  security_group_id = ovirt_security_group.web.id
  direction         = "ingress"
  protocol          = "tcp"
  port_min          = 443
  port_max          = 443
}

resource "ovirt_vm" "web" {
  name        = "web"
  cluster_id  = var.cluster_id
  template_id = var.template_id
  memory      = 1024

  nics {
    name               = "eth0"
    vnic_profile_id    = ovirt_vnic_profile.app.id
    security_group_ids = [ovirt_security_group.web.id]
  }

  # the VM needs the addresses at its start
  depends_on = [ovirt_subnet.app]
}
