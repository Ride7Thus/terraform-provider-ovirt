Terraform oVirt Provider plugin
===============================

This plugin allows Terraform to work with the oVirt Virtual Machine management platform.
It requires oVirt 4.x. 


Statements
-----------

Firstly, this project is inspired by [EMSL-MSC](http://github.com/EMSL-MSC/terraform-provider-ovirt), the author [@Maigard](https://github.com/EMSL-MSC/terraform-provider-ovirt/commits?author=Maigard) surely done a outstanding work and great thanks to him.

While in the last five months, the upstream project was not actively maintained and the pull request I committed is still not reviewed. Since this project is a heavy work in progress, for intuitive and convenient usage, I replaced the references of `EMSL-MSC` with `imjoey` in `main.go`, `README` and some other CI configuration files.

If possible, I would surely be happy to contribute back to the upstream again. ^_^ .


About this fork
---------------

This is the provider with the classic resource model (`ovirt_vm` with `block_device`, `initialization`, `nics` and so on),
as it was before the rewrite of version 2, moved to the current Terraform plugin SDK. Configurations and states of the
classic provider keep working: resources, data sources and their arguments are the same.

* [terraform-plugin-sdk](https://github.com/hashicorp/terraform-plugin-sdk) v2, plugin protocol 5
* oVirt SDK: [Ride7Thus/go-ovirt](https://github.com/Ride7Thus/go-ovirt) v4, a copy of it is in `vendor/`
* checked with Terraform 1.17 and OpenTofu 1.13

Requirements
------------

-	Terraform 1.x or OpenTofu 1.x
-	docker or podman and make to build the provider; Go runs in a container

Building
--------

```sh
$ make            # list the targets
$ make check      # gofmt, go vet, unit tests, examples in Terraform and OpenTofu
$ make mirror     # provider for PLATFORMS="linux_amd64 linux_arm64 darwin_arm64" in dist/mirror
```

`vendor/` is committed, so a build needs no access to the fork of the SDK. To update dependencies, edit `go.mod` and run
`GH_TOKEN=$(gh auth token) make vendor`.

`make testacc` runs the acceptance tests against a real engine, in the image of Terraform or, with `CLI=tofu`, OpenTofu. They
create objects named `tfacc-*` and remove them. The objects they only use are given by ID:

```sh
$ export OVIRT_URL=https://ovirt/ovirt-engine/api OVIRT_USERNAME=admin@internal OVIRT_PASSWORD=... OVIRT_CAFILE=ca.pem
$ export OVIRT_TEST_CLUSTER_ID=...          # a cluster with a host that is up
$ export OVIRT_TEST_STORAGE_DOMAIN_ID=...   # an active data domain in the data center of the cluster
$ export OVIRT_TEST_TEMPLATE_ID=...         # a template with a bootable disk and a guest that reacts to ACPI
$ export OVIRT_TEST_VNIC_PROFILE_ID=...     # a vNIC profile of a network of the cluster
$ make testacc                              # all of them
$ make testacc CLI=tofu RUN='^TestAccOvirtTag'
```

The tests of OVN networks need `OVIRT_TEST_OVN=1`, an engine with `ovirt-provider-ovn` whose ports the tests can reach, and a
gateway chassis for floating IPs (`ovn-gateway-chassis` in the configuration of `ovirt-provider-ovn`). With `ovirt-provider-ovn`
1.5.0, `OVIRT_TEST_OVN_SECONDARY_IPS=1` adds the test of several addresses per vNIC.

The tests of `ovirt-autoscaling` need `OVIRT_TEST_AUTOSCALING=1`, the service next to the engine, and a guest agent in the template.

The tests of `ovirt-k8s-service` need the service with a version that is available, `OVIRT_TEST_KUBERNETES_SUBNET_ID`, a subnet of the
network of `OVIRT_TEST_VNIC_PROFILE_ID` that is connected to a router, and `OVIRT_TEST_KUBERNETES_EXTERNAL_NETWORK_ID`, the ID in the
engine of the external network of the router. `OVIRT_TEST_KUBERNETES_IMAGES=<release>=<template ID>,<release>=<template ID>` adds the
test of an upgrade to a newer image: two images of nodes, of a minor version that the service supports and that is not in the catalog.
The upgrade to the next minor version is tested if the catalog has two such versions with images of the same operating system.

Three tests are skipped unless there is something for them to add to the engine: `OVIRT_TEST_NFS` (`<address>:/<path>` of an
empty export), `OVIRT_TEST_HOST_ADDRESS` with `OVIRT_TEST_HOST_PASSWORD`, `OVIRT_TEST_USER` (`<name>@<authz>` of a directory user
that is not in the engine).

Installing
----------

The provider is not in a registry. Download the archive for your platform from
[Releases](https://github.com/Ride7Thus/terraform-provider-ovirt/releases) and put it, without unpacking, into the plugin
directory of the CLI. The name of the file has to stay as it is:

```sh
$ VERSION=5.2.0 PLATFORM=linux_amd64
$ DIR=~/.terraform.d/plugins/registry.terraform.io/ride7thus/ovirt   # Terraform
$ DIR=~/.terraform.d/plugins/registry.opentofu.org/ride7thus/ovirt   # OpenTofu
$ mkdir -p $DIR && cd $DIR
$ curl -fLO https://github.com/Ride7Thus/terraform-provider-ovirt/releases/download/v$VERSION/terraform-provider-ovirt_${VERSION}_$PLATFORM.zip
```

On Windows the plugin directory is `%APPDATA%\terraform.d\plugins`. `terraform-provider-ovirt_<version>_SHA256SUMS` of the
release has the checksums; the archives are not signed.

To install a build of your own, copy the result of `make mirror`, it is laid out for both CLIs:

```sh
$ mkdir -p ~/.terraform.d/plugins && cp -R dist/mirror/. ~/.terraform.d/plugins/
```

If the CLI itself runs in a container, mount the plugin directory:

```sh
$ docker run --rm -it -v "$HOME/.terraform.d/plugins:/root/.terraform.d/plugins:ro" -v "$PWD:/work" -w /work \
    ghcr.io/opentofu/opentofu:1.13.13 init
```

Then name the provider in the configuration:

```HCL
terraform {
  required_providers {
    ovirt = {
      source  = "ride7thus/ovirt"
      version = ">= 5.0.0"
    }
  }
}
```

A state written with another address of the provider has to be moved once. `terraform providers` shows the old address:

```sh
$ terraform state replace-provider registry.terraform.io/ovirt/ovirt registry.terraform.io/ride7thus/ovirt
$ tofu state replace-provider registry.opentofu.org/ovirt/ovirt registry.opentofu.org/ride7thus/ovirt
```

Provider Usage
--------------

* Provider Configuration
```HCL
provider "ovirt" {
  username = "username@profile"
  url      = "https://ovirt/ovirt-engine/api"
  password = "Password"
  cafile   = "/path/to/ovirt/engine/ca.pem"
}
```
  * username - (Required) The username to access the oVirt api including the profile used
  * url - (Required) The url to the api endpoint (usually the ovirt server with a path of /ovirt-engine/api)
  * password - (Required) Password to access the server
  * cafile - (Optional) Path to the oVirt engine CA certificate for TLS verification
  * ca_bundle - (Optional) The oVirt engine CA certificate for TLS verification as a string input
  * insecure - (Optional) Disables TLS certificate verification
  * legacy_network - (Optional) `false` adds OVN networks, subnets, routers, floating IPs, load balancers and security groups, see [docs](docs/index.md#legacy_network). Default is `true`
  * autoscaling_url - (Optional) The URL of `ovirt-autoscaling`, needed only if it is not at the engine, see [docs](docs/index.md#autoscaling)
* Resources
  * ovirt_affinity_group
  * ovirt_cluster
  * ovirt_datacenter
  * ovirt_disk
  * ovirt_disk_attachment
  * ovirt_floating_ip
  * ovirt_host
  * ovirt_image_transfer
  * ovirt_load_balancer
  * ovirt_load_balancer_listener
  * ovirt_load_balancer_member
  * ovirt_mac_pool
  * ovirt_network
  * ovirt_router
  * ovirt_router_interface
  * ovirt_security_group
  * ovirt_security_group_rule
  * ovirt_snapshot
  * ovirt_storage_domain
  * ovirt_subnet
  * ovirt_tag
  * ovirt_template
  * ovirt_user
  * ovirt_vm
  * ovirt_vnic
  * ovirt_vnic_profile
* Data Sources
  * ovirt_authzs
  * ovirt_clusters
  * ovirt_datacenters
  * ovirt_disks
  * ovirt_floating_ips
  * ovirt_hosts
  * ovirt_load_balancers
  * ovirt_mac_pools
  * ovirt_network_providers
  * ovirt_networks
  * ovirt_nics
  * ovirt_routers
  * ovirt_security_groups
  * ovirt_storagedomains
  * ovirt_subnets
  * ovirt_templates
  * ovirt_users
  * ovirt_vms
  * ovirt_vnic_profiles

Provider Documents
--------------

See [docs](docs/index.md) and [examples](examples).
