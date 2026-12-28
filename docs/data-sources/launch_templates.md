# Data Source: ovirt\_launch\_templates

The [launch templates](../resources/launch_template.md).

Needs `ovirt-autoscaling` on the host of the engine, see the [provider configuration](../index.md#autoscaling).

## Example Usage

```hcl
data "ovirt_launch_templates" "web" {
  name_regex = "^web$"
}
```

## Argument Reference

* `name_regex` - (Optional) A regular expression for the name.

It is an error if nothing matches.

## Attributes Reference

`launch_templates` is a list of the found objects with these attributes:

* `id` - The ID of the launch template
* `name` - The name
* `description` - The description
* `default_version` - The number of the version for `$Default`
* `latest_version` - The number of the latest version
