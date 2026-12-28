provider "ovirt" {
  legacy_network = false
}

variable "datacenter_id" { type = string }
variable "cluster_id" { type = string }
variable "template_id" { type = string }
variable "physical_network" { type = string }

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
    ip_address         = "10.0.0.10"
  }

  # the VM needs the addresses at its start
  depends_on = [ovirt_subnet.app]
}

resource "ovirt_network" "external" {
  name          = "external"
  datacenter_id = var.datacenter_id
  ovn {
    physical_network = var.physical_network
  }
}

resource "ovirt_subnet" "external" {
  network_id = ovirt_network.external.id
  name       = "external"
  cidr       = "192.0.2.0/24"
  gateway_ip = "192.0.2.1"
}

resource "ovirt_router" "main" {
  name                = "main"
  external_network_id = ovirt_subnet.external.network_id
}

resource "ovirt_router_interface" "app" {
  router_id = ovirt_router.main.id
  subnet_id = ovirt_subnet.app.id
}

resource "ovirt_load_balancer" "web" {
  name      = "web"
  subnet_id = ovirt_subnet.app.id
}

resource "ovirt_load_balancer_listener" "https" {
  load_balancer_id = ovirt_load_balancer.web.id
  name             = "https"
  protocol         = "tcp"
  port             = 443
  health_check {}
}

resource "ovirt_load_balancer_member" "web" {
  listener_id = ovirt_load_balancer_listener.https.id
  name        = ovirt_vm.web.name
  ip_address  = ovirt_vm.web.nics[0].ip_address
  port        = 443
}

resource "ovirt_floating_ip" "web" {
  network_id       = ovirt_router.main.external_network_id
  load_balancer_id = ovirt_load_balancer.web.id

  # the address needs the connection to the router as long as it exists
  depends_on = [ovirt_router_interface.app]
}

# what was not created here
data "ovirt_security_groups" "default" {
  name_regex = "^(?i)default$"
}

data "ovirt_network_providers" "all" {}

output "default_security_group_id" {
  value = data.ovirt_security_groups.default.security_groups[0].id
}

output "network_providers" {
  value = data.ovirt_network_providers.all.network_providers[*].name
}

output "address" {
  value = ovirt_floating_ip.web.ip_address
}
