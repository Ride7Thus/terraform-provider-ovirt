// Copyright (C) 2018 Joey Ma <majunjiev@gmail.com>
// All rights reserved.
//
// This software may be modified and distributed under the terms
// of the BSD-2 license.  See the LICENSE file for details.

package ovirt

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

func extractSemanticVerion(version string) (major, minor, patch string) {
	vs := strings.Split(version, ".")
	switch len(vs) {
	case 1:
		return vs[0], "", ""
	case 2:
		return vs[0], vs[1], ""
	case 3:
		return vs[0], vs[1], vs[2]
	default:
		return "", "", ""
	}
}

// macRange returns a SchemaValidateFunc which tests if the provided value
// is of type string, and in valid MAC range notation
func macRange() schema.SchemaValidateFunc {
	return func(i interface{}, k string) (s []string, es []error) {
		v, ok := i.(string)
		if !ok {
			es = append(es, fmt.Errorf("expected type of %s to be string", k))
			return
		}
		macs := strings.Split(v, ",")
		if len(macs) != 2 {
			es = append(es, fmt.Errorf(
				"expected %s to contain a valid MAC range, got: %s", k, v))
			return
		}

		mac1, err1 := net.ParseMAC(macs[0])
		mac2, err2 := net.ParseMAC(macs[1])
		if err1 != nil || err2 != nil || bytes.Compare(mac1, mac2) > 0 {
			es = append(es, fmt.Errorf(
				"expected %s to contain a valid MAC range, got: %s", k, v))
		}
		return

	}
}

func parseResourceID(id string, count int) ([]string, error) {
	parts := strings.Split(id, ":")

	if len(parts) != count {
		return nil, fmt.Errorf("Invalid Resource ID %s, expected %d parts, got %d", id, count, len(parts))
	}
	return parts, nil
}

// Converts an array of type []interface{} to []string, notice that all the interface elements needs to be strings
func convInterfaceArrToStringArr(arr []interface{}) ([]string, error) {
	var newArr []string
	for _, val := range arr {
		if s, ok := val.(string); ok {
			newArr = append(newArr, s)
		} else {
			return nil, fmt.Errorf(
				"error converting []interface{} to []string, "+
					"provided interface array %v contains non string elements %v",
				arr, val)
		}
	}
	return newArr, nil
}

// isNotFound tells that the engine does not have the object.
func isNotFound(err error) bool {
	var notFound *ovirtsdk4.NotFoundError
	return errors.As(err, &notFound)
}

// withContext adapts a function that waits for the engine. The context is canceled
// when the user interrupts Terraform. It goes to the ...WithoutTimeout fields: the
// ...Context ones limit the whole operation to the timeout of the resource, which
// here is the timeout of every single wait.
func withContext(f func(context.Context, *schema.ResourceData, interface{}) error) func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics {
	return func(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
		return diag.FromErr(f(ctx, d, meta))
	}
}

// expandStringSet returns the values of a set in a stable order.
func expandStringSet(d *schema.ResourceData, key string) []string {
	return expandSortedSet(d.Get(key))
}

// none removes what an optional argument refers to. The SDK takes an empty string for
// an argument that is not set, and then the value of the engine stays.
const none = "none"

// suppressNone is for a resource whose state says nothing, as after an import.
func suppressNone(_, before, after string, d *schema.ResourceData) bool {
	return d.Id() != "" && before == "" && after == none
}

// valueOrNone is what goes to the state: none stays if it is configured.
func valueOrNone(d *schema.ResourceData, key, value string) string {
	if value == "" && d.Get(key).(string) == none {
		return none
	}
	return value
}
