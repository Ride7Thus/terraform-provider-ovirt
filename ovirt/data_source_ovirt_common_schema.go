// Copyright (C) 2018 Joey Ma <majunjiev@gmail.com>
// All rights reserved.
//
// This software may be modified and distributed under the terms
// of the BSD-2 license.  See the LICENSE file for details.

package ovirt

import (
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func dataSourceSearchSchema() *schema.Schema {
	return dataSourceSearchSchemaWith("criteria", "max", "case_sensitive")
}

// dataSourceSearchSchemaWith describes a search argument that takes only some of
// the keys. All values of a map have one type, so max and case_sensitive come
// as strings and the data sources parse them.
func dataSourceSearchSchemaWith(keys ...string) *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeMap,
		Optional:    true,
		ForceNew:    true,
		Description: "Search parameters: " + strings.Join(keys, ", "),
		Elem:        &schema.Schema{Type: schema.TypeString},
	}
}
