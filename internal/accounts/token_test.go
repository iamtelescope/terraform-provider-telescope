package accounts_test

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/acctest"
)

func saTokenConfig(account, tokenAttrs string) string {
	return fmt.Sprintf(`
resource "telescope_service_account" "this" {
  slug = %q
}

resource "telescope_role_binding" "creator" {
  resource_kind = "global"
  subject_kind  = "service_account"
  subject_name  = telescope_service_account.this.slug
  role          = "tlsc-connection-manager"
}

resource "telescope_service_account_token" "this" {
  service_account = telescope_service_account.this.slug
  depends_on      = [telescope_role_binding.creator]
%s
}
`, account, tokenAttrs)
}

const scopedToken = `
  slug = "reader"
  name = "Reader"
  scopes = [{
    kind        = "global"
    permissions = ["global_create_connection"]
  }]
  expire_time = "2099-01-01T00:00:00Z"
`

func TestAccServiceAccountToken(t *testing.T) {
	account := acctest.Slug("sa")
	address := "telescope_service_account_token.this"
	var secret string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: saTokenConfig(account, scopedToken),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", account+"/reader"),
					resource.TestCheckResourceAttr(address, "scopes.#", "1"),
					resource.TestCheckResourceAttr(address, "scopes.0.name", ""),
					resource.TestCheckResourceAttrWith(address, "secret", func(v string) error {
						if v == "" {
							return fmt.Errorf("no secret")
						}
						secret = v
						return nil
					}),
					resource.TestCheckResourceAttrSet(address, "prefix"),
				),
			},
			{
				Config:   saTokenConfig(account, scopedToken),
				PlanOnly: true,
			},
			{
				ResourceName:            address,
				ImportState:             true,
				ImportStateId:           account + "/reader",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"secret"},
			},
			{
				PreConfig: func() {
					c := acctest.Client(t)
					if err := c.ServiceAccounts.DeleteToken(context.Background(), &telescopev1.DeleteServiceAccountTokenRequest{ServiceAccount: account, Slug: "reader"}); err != nil {
						t.Fatal(err)
					}
				},
				Config: saTokenConfig(account, scopedToken),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionCreate)},
				},
				Check: resource.TestCheckResourceAttrWith(address, "secret", func(v string) error {
					if v == "" || v == secret {
						return fmt.Errorf("the token made again has no new secret")
					}
					secret = v
					return nil
				}),
			},
			{
				Config: saTokenConfig(account, `
  slug = "reader"
  name = "Reader, renamed"
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionReplace)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "scopes.#", "0"),
					resource.TestCheckNoResourceAttr(address, "expire_time"),
				),
			},
		},
	})
}

func TestAccServiceAccountTokenRotation(t *testing.T) {
	account := acctest.Slug("sa")
	address := "telescope_service_account_token.this"
	var first string
	config := func(rotation string) string {
		return saTokenConfig(account, fmt.Sprintf(`
  slug_prefix = "deploy"
  name        = "Deploy %s"
  lifecycle {
    create_before_destroy = true
  }
`, rotation))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: config("1"),
				Check: resource.TestCheckResourceAttrWith(address, "slug", func(v string) error {
					if !regexp.MustCompile(`^deploy-[a-z0-9]{6}$`).MatchString(v) {
						return fmt.Errorf("slug %q is not deploy-<tail>", v)
					}
					first = v
					return nil
				}),
			},
			{
				Config:   config("1"),
				PlanOnly: true,
			},
			{
				Config: config("2"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrWith(address, "slug", func(v string) error {
						if v == first {
							return fmt.Errorf("the new generation kept slug %s", v)
						}
						return nil
					}),
					func(*terraform.State) error {
						for tok, err := range acctest.Client(t).ServiceAccounts.ListTokensAll(context.Background(), &telescopev1.ListServiceAccountTokensRequest{ServiceAccount: account}) {
							if err != nil {
								return err
							}
							if tok.GetSlug() == first {
								return fmt.Errorf("the old generation %s was not deleted", first)
							}
						}
						return nil
					},
				),
			},
		},
	})
}

func TestAccServiceAccountTokenNeedsOneSlug(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: saTokenConfig("unused", `
  slug        = "a"
  slug_prefix = "b"
  name        = "Both"
`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)slug.*slug_prefix`),
			},
		},
	})
}

func personTokenConfig(p *person, attrs string) string {
	return p.providerBlock() + fmt.Sprintf(`
resource "telescope_token" "this" {
%s
}
`, attrs)
}

func TestAccToken(t *testing.T) {
	needAcc(t)
	p := newPerson(t)
	address := "telescope_token.this"
	attrs := `
  slug = "laptop"
  name = "Laptop"
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: personTokenConfig(p, attrs),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", "laptop"),
					resource.TestCheckResourceAttr(address, "owner", "user/"+p.username),
					resource.TestCheckResourceAttrSet(address, "secret"),
				),
			},
			{
				Config:   personTokenConfig(p, attrs),
				PlanOnly: true,
			},
			{
				Config:                  personTokenConfig(p, attrs),
				ResourceName:            address,
				ImportState:             true,
				ImportStateId:           "laptop",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"secret"},
			},
			{
				PreConfig: func() {
					if err := p.client(t).Tokens.Delete(context.Background(), &telescopev1.DeleteTokenRequest{Slug: "laptop"}); err != nil {
						t.Fatal(err)
					}
				},
				Config: personTokenConfig(p, attrs),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionCreate)},
				},
			},
			{
				Config: personTokenConfig(p, attrs) + `
data "telescope_tokens" "mine" {
  depends_on = [telescope_token.this]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.telescope_tokens.mine", "tokens.#", "2"),
					resource.TestCheckNoResourceAttr("data.telescope_tokens.mine", "tokens.0.secret"),
				),
			},
		},
	})
}

func TestAccTokenOfAnotherOwnerIsAnError(t *testing.T) {
	needAcc(t)
	p := newPerson(t)
	attrs := `
  slug = "laptop"
  name = "Laptop"
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: personTokenConfig(p, attrs)},
			{
				Config: `
resource "telescope_token" "this" {
  slug = "laptop"
  name = "Laptop"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`belongs to someone else`),
			},
			{Config: personTokenConfig(p, attrs)},
		},
	})
}

func TestAccTokenOfServiceAccountIsRefused(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: `
resource "telescope_token" "this" {
  slug = "never"
  name = "Never"
}
`,
				ExpectError: regexp.MustCompile(`no right|manage_own_tokens`),
			},
		},
	})
}

func TestAccTokenPermissionsDataSource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: `
data "telescope_token_permissions" "all" {}

data "telescope_token_permissions" "source" {
  kind = "source"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrWith("data.telescope_token_permissions.all", "permissions.#", nonZero),
					resource.TestCheckResourceAttrWith("data.telescope_token_permissions.source", "permissions.#", nonZero),
					resource.TestCheckResourceAttr("data.telescope_token_permissions.source", "permissions.0.kind", "source"),
				),
			},
		},
	})
}

func nonZero(v string) error {
	if v == "" || v == "0" {
		return fmt.Errorf("want at least one, got %q", v)
	}
	return nil
}
