provider "ovirt" {
  legacy_network = false
}

variable "template_id" { type = string }
variable "network_id" { type = string }
variable "subnet_id" { type = string }
variable "security_group_id" { type = string }
variable "webhook_secret" {
  type      = string
  sensitive = true
}

resource "ovirt_launch_template" "web" {
  name        = "web"
  template_id = var.template_id
  cpu         = 2
  memory_gb   = 4

  initialization {
    custom_script = <<-EOT
      #cloud-config
      packages: [nginx]
    EOT
  }
}

resource "ovirt_autoscaling_cluster_profile" "small" {
  cpu_max = 16
  ram_max = 64
}

resource "ovirt_autoscaling_group" "web" {
  name                    = "web"
  naming_template         = "web"
  launch_template_id      = ovirt_launch_template.web.id
  launch_template_version = ovirt_launch_template.web.latest_version
  cluster_profile_id      = ovirt_autoscaling_cluster_profile.small.id
  min_size                = 2
  max_size                = 6
  health_check_type       = "lb"

  network_interfaces {
    nic                = "nic1"
    network_id         = var.network_id
    security_group_ids = [var.security_group_id]
  }

  # a new version of the launch template replaces the instances
  instance_refresh {
    min_healthy_percentage = 100
    max_healthy_percentage = 150
    auto_rollback          = true
  }
}

resource "ovirt_autoscaling_policy" "up" {
  autoscaling_group_id = ovirt_autoscaling_group.web.id
  metric_name          = "cpu"
  comparison_operator  = ">"
  threshold            = 70
  evaluation_period    = 5
  adjustment_value     = 1
}

resource "ovirt_autoscaling_policy" "down" {
  autoscaling_group_id = ovirt_autoscaling_group.web.id
  metric_name          = "cpu"
  comparison_operator  = "<"
  threshold            = 20
  evaluation_period    = 10
  adjustment_value     = 1
}

resource "ovirt_load_balancer" "web" {
  name      = "web"
  subnet_id = var.subnet_id
}

resource "ovirt_load_balancer_listener" "http" {
  load_balancer_id = ovirt_load_balancer.web.id
  name             = "http"
  protocol         = "tcp"
  port             = 80

  health_check {}
}

resource "ovirt_autoscaling_load_balancer_attachment" "web" {
  autoscaling_group_id = ovirt_autoscaling_group.web.id
  listener_id          = ovirt_load_balancer_listener.http.id
  port                 = 80
}

resource "ovirt_autoscaling_notification_target" "ops" {
  name   = "ops"
  type   = "webhook"
  url    = "https://ops.example.com/autoscaling"
  secret = var.webhook_secret
}

resource "ovirt_autoscaling_notification" "ops" {
  autoscaling_group_id   = ovirt_autoscaling_group.web.id
  notification_target_id = ovirt_autoscaling_notification_target.ops.id
  events                 = ["autoscaling:EC2_INSTANCE_LAUNCH_ERROR"]
}
