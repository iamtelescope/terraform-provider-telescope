package accounts_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"google.golang.org/protobuf/types/known/timestamppb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/acctest"
)

func TestAccTokenOtherSpellingOfATimeIsNoChangeAfterImport(t *testing.T) {
	needAcc(t)
	c := acctest.Client(t)
	account := acctest.Slug("sa")
	ctx := context.Background()
	if _, err := c.ServiceAccounts.Create(ctx, &telescopev1.CreateServiceAccountRequest{ServiceAccount: &telescopev1.ServiceAccount{Slug: account}}); err != nil {
		t.Fatal(err)
	}
	expire := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := c.ServiceAccounts.CreateToken(ctx, &telescopev1.CreateServiceAccountTokenRequest{ServiceAccount: account, Token: &telescopev1.Token{
		Slug: "reader", Name: "Reader", Mode: telescopev1.TokenMode_TOKEN_MODE_FULL, ExpireTime: timestamppb.New(expire),
	}}); err != nil {
		t.Fatal(err)
	}
	address := "telescope_service_account_token.this"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
import {
  to = telescope_service_account_token.this
  id = "%s/reader"
}

resource "telescope_service_account_token" "this" {
  service_account = %q
  slug            = "reader"
  name            = "Reader"
  expire_time     = "2099-01-01T03:00:00+03:00"
}
`, account, account),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionNoop)},
				},
			},
		},
	})
}

func TestAccUserResetFromAnUnknownValue(t *testing.T) {
	username := acctest.Slug("user")
	address := "telescope_user.this"
	config := func(version string) string {
		return fmt.Sprintf(`
resource "terraform_data" "version" {
  input = %q
}

`, version) + userConfig(username, "  reset_version = terraform_data.version.output")
	}
	var code string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: config("1"),
				Check: resource.TestCheckResourceAttrWith(address, "invite_code", func(v string) error {
					code = v
					return nil
				}),
			},
			{
				Config: config("2"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectUnknownValue(address, tfjsonpath.New("invite_code"))},
				},
				Check: resource.TestCheckResourceAttrWith(address, "invite_code", func(v string) error {
					if v == "" || v == code {
						return fmt.Errorf("the reset made no new invite code")
					}
					return nil
				}),
			},
		},
	})
}

func TestAccUserImportOfAUsernameWithASlash(t *testing.T) {
	username := "corp/" + acctest.Slug("user")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: userConfig(username, "")},
			{
				ResourceName:            "telescope_user.this",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"invite_code"},
			},
		},
	})
}

func TestAccTokenScopeOrderHasNoMeaning(t *testing.T) {
	account, other := acctest.Slug("sa"), acctest.Slug("sa")
	address := "telescope_service_account_token.this"
	global := `{ kind = "global", permissions = ["global_create_connection"] }`
	object := `{ kind = "service_account", name = telescope_role_binding.reader.resource_name, permissions = ["read"] }`
	config := func(scopes string) string {
		return fmt.Sprintf(`
resource "telescope_service_account" "other" {
  slug = %q
}

resource "telescope_role_binding" "reader" {
  resource_kind = "service_account"
  resource_name = telescope_service_account.other.slug
  subject_kind  = "service_account"
  subject_name  = telescope_service_account.this.slug
  role          = "tlsc-viewer"
}
`, other) + saTokenConfig(account, "  slug = \"reader\"\n  name = \"Reader\"\n  scopes = ["+scopes+"]")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: config(global + ", " + object)},
			{
				Config: config(object + ", " + global),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionNoop)},
				},
			},
			{
				Config: config(global),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionReplace)},
				},
			},
		},
	})
}

func TestAccUserInviteReplacedOutsideTerraform(t *testing.T) {
	username := acctest.Slug("user")
	address := "telescope_user.this"
	config := userConfig(username, "  reset_version = \"1\"")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.TestCheckResourceAttrSet(address, "invite_code"),
			},
			{
				RefreshState: true,
				Check:        resource.TestCheckResourceAttrSet(address, "invite_code"),
			},
			{
				PreConfig: func() {
					_, err := acctest.Client(t).Users.RegenerateInvite(context.Background(), &telescopev1.RegenerateInviteRequest{Username: username, IgnoreManager: true})
					if err != nil {
						t.Fatal(err)
					}
				},
				RefreshState: true,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(address, "invite_code"),
					resource.TestCheckResourceAttrSet(address, "invite_expire_time"),
				),
			},
			{
				Config:   config,
				PlanOnly: true,
			},
			{
				Config: userConfig(username, "  reset_version = \"2\""),
				Check:  resource.TestCheckResourceAttrSet(address, "invite_code"),
			},
		},
	})
}
