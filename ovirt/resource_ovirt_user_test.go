// Copyright (C) 2018 Joey Ma <majunjiev@gmail.com>
// All rights reserved.
//
// This software may be modified and distributed under the terms
// of the BSD-2 license.  See the LICENSE file for details.

package ovirt

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

func TestAccOvirtUser_basic(t *testing.T) {
	name, authz, ok := strings.Cut(testAccSkipUnlessSet(t, envTestUser)[0], "@")
	if !ok {
		t.Fatalf("%s must be <name>@<authz>", envTestUser)
	}
	// The test removes the user, so it must not be one that is in use.
	usersResp, err := testAccConnection(t).SystemService().UsersService().List().
		Search(fmt.Sprintf("usrname = %s@%s", name, authz)).Send()
	if err != nil {
		t.Fatal(err)
	}
	if len(usersResp.MustUsers().Slice()) > 0 {
		t.Fatalf("user %s@%s of %s is in the engine already", name, authz, envTestUser)
	}

	var user ovirtsdk4.User
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      testAccCheckUserDestroy,
		IDRefreshName:     "ovirt_user.user",
		Steps: []resource.TestStep{
			{
				Config: testAccUserBasic(name, authz),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckOvirtUserExists("ovirt_user.user", &user),
					resource.TestCheckResourceAttr("ovirt_user.user", "name", name),
					resource.TestCheckResourceAttr("ovirt_user.user", "namespace", "*"),
					resource.TestCheckResourceAttr("ovirt_user.user", "authz_name", authz),
				),
			},
		},
	})
}

func testAccCheckUserDestroy(s *terraform.State) error {
	conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "ovirt_user" {
			continue
		}

		getResp, err := conn.SystemService().UsersService().
			UserService(rs.Primary.ID).
			Get().
			Send()
		if err != nil {
			if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
				continue
			}
			return err
		}
		if _, ok := getResp.User(); ok {
			return fmt.Errorf("User %s still exist", rs.Primary.ID)
		}
	}
	return nil
}

func testAccCheckOvirtUserExists(n string, v *ovirtsdk4.User) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("Not found: %s", n)
		}
		if rs.Primary.ID == "" {
			return fmt.Errorf("No User ID is set")
		}

		conn := testAccProvider.Meta().(*ovirtsdk4.Connection)
		getResp, err := conn.SystemService().UsersService().
			UserService(rs.Primary.ID).
			Get().
			Send()
		if err != nil {
			return err
		}
		user, ok := getResp.User()
		if ok {
			*v = *user
			return nil
		}
		return fmt.Errorf("User %s not exist", rs.Primary.ID)
	}
}

func testAccUserBasic(name, authz string) string {
	return fmt.Sprintf(`
resource "ovirt_user" "user" {
  name       = "%s"
  namespace  = "*"
  authz_name = "%s"
}
`, name, authz)
}
