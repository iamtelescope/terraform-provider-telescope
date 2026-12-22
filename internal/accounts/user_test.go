package accounts_test

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/acctest"
)

func userConfig(username, attrs string) string {
	return fmt.Sprintf(`
resource "telescope_user" "this" {
  username = %q
%s
}
`, username, attrs)
}

func TestAccUser(t *testing.T) {
	username := acctest.Slug("user")
	address := "telescope_user.this"
	attrs := func(active bool, reset string) string {
		return fmt.Sprintf("  first_name = \"Ada\"\n  last_name = \"Lovelace\"\n  active = %t\n  reset_version = %q\n", active, reset)
	}
	var code string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		CheckDestroy:             userDeactivated(t, username),
		Steps: []resource.TestStep{
			{
				Config: userConfig(username, attrs(true, "1")),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", username),
					resource.TestCheckResourceAttr(address, "auth_provider", "local"),
					resource.TestCheckResourceAttr(address, "managed_by", acctest.ManagedBy),
					resource.TestCheckResourceAttrSet(address, "invite_expire_time"),
					resource.TestCheckResourceAttrWith(address, "invite_code", func(v string) error {
						if v == "" {
							return fmt.Errorf("no invite code")
						}
						code = v
						return nil
					}),
				),
			},
			{
				Config:   userConfig(username, attrs(true, "1")),
				PlanOnly: true,
			},
			{
				ResourceName:            address,
				ImportState:             true,
				ImportStateId:           username,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"invite_code", "reset_version"},
			},
			{
				PreConfig: func() {
					_, err := acctest.Client(t).Users.SetActive(context.Background(), &telescopev1.SetUserActiveRequest{Username: username, Active: false, IgnoreManager: true})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: userConfig(username, attrs(true, "1")),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(address, "active", "true"),
			},
			{
				Config: userConfig(username, attrs(true, "2")),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate),
						plancheck.ExpectUnknownValue(address, tfjsonpath.New("invite_code")),
					},
				},
				Check: resource.TestCheckResourceAttrWith(address, "invite_code", func(v string) error {
					if v == "" || v == code {
						return fmt.Errorf("the reset made no new invite code")
					}
					return nil
				}),
			},
			{
				Config: userConfig(username, attrs(false, "2")),
				Check:  resource.TestCheckResourceAttr(address, "active", "false"),
			},
		},
	})
}

func TestAccUserInviteLeavesStateAfterSignIn(t *testing.T) {
	username := acctest.Slug("user")
	address := "telescope_user.this"
	var code string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: userConfig(username, ""),
				Check: resource.TestCheckResourceAttrWith(address, "invite_code", func(v string) error {
					code = v
					return nil
				}),
			},
			{
				PreConfig: func() {
					p := &person{username: username}
					p.init(t)
					p.setPassword(t, code)
				},
				Config:   userConfig(username, ""),
				PlanOnly: true,
			},
			{
				Config: userConfig(username, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(address, "invite_code"),
					resource.TestCheckNoResourceAttr(address, "invite_expire_time"),
				),
			},
		},
	})
}

func TestAccUserNameChangeIsAPlanError(t *testing.T) {
	username := acctest.Slug("user")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: userConfig(username, `  first_name = "Ada"`)},
			{
				Config:      userConfig(username, `  first_name = "Grace"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`cannot change`),
			},
			{
				Config:   userConfig(username, ""),
				PlanOnly: true,
			},
		},
	})
}

func TestAccUserResetIsOnlyFromAKnownValue(t *testing.T) {
	username := acctest.Slug("user")
	address := "telescope_user.this"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: userConfig(username, "")},
			{
				Config: userConfig(username, `  reset_version = "1"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectKnownValue(address, tfjsonpath.New("invite_code"), knownvalue.NotNull())},
				},
			},
		},
	})
}

func TestAccUserCreatedInactive(t *testing.T) {
	username := acctest.Slug("user")
	address := "telescope_user.this"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		CheckDestroy:             userDeactivated(t, username),
		Steps: []resource.TestStep{
			{
				Config: userConfig(username, "  active = false"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "active", "false"),
					resource.TestCheckResourceAttrSet(address, "invite_code"),
				),
			},
			{Config: userConfig(username, "  active = false"), PlanOnly: true},
		},
	})
}

func TestAccUserExistingIsAnError(t *testing.T) {
	needAcc(t)
	username := acctest.Slug("user")
	c := acctest.Client(t)
	if _, err := c.Users.Create(context.Background(), &telescopev1.CreateUserRequest{User: &telescopev1.User{Username: username}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Users.SetActive(context.Background(), &telescopev1.SetUserActiveRequest{Username: username, Active: false}); err != nil {
		t.Fatal(err)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config:      userConfig(username, ""),
				ExpectError: regexp.MustCompile(`already exists`),
			},
		},
	})
}

func TestAccUserDataSource(t *testing.T) {
	username := acctest.Slug("user")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: userConfig(username, `  first_name = "Ada"`) + `
data "telescope_user" "this" {
  username = telescope_user.this.username
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.telescope_user.this", "first_name", "Ada"),
					resource.TestCheckResourceAttr("data.telescope_user.this", "invite_pending", "true"),
					resource.TestCheckResourceAttr("data.telescope_user.this", "auth_provider", "local"),
					resource.TestCheckNoResourceAttr("data.telescope_user.this", "invite_code"),
				),
			},
		},
	})
}

func userDeactivated(t *testing.T, username string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		u, err := acctest.Client(t).Users.Get(context.Background(), &telescopev1.GetUserRequest{Username: username})
		if err != nil {
			return err
		}
		if u.GetActive() || u.GetManager() != "" {
			return fmt.Errorf("user %s after destroy: active %v, label %q", username, u.GetActive(), u.GetManager())
		}
		return nil
	}
}
