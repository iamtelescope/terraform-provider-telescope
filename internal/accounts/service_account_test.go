package accounts_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/iamtelescope/telescope/api/client"
	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/acctest"
)

func serviceAccountConfig(slug, description string, active bool) string {
	return fmt.Sprintf(`
resource "telescope_service_account" "this" {
  slug        = %q
  description = %q
  active      = %t
}
`, slug, description, active)
}

func TestAccServiceAccount(t *testing.T) {
	slug := acctest.Slug("sa")
	address := "telescope_service_account.this"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		CheckDestroy:             serviceAccountGone(t, slug),
		Steps: []resource.TestStep{
			{
				Config: serviceAccountConfig(slug, "CI", true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", slug),
					resource.TestCheckResourceAttr(address, "active", "true"),
					resource.TestCheckResourceAttr(address, "managed_by", acctest.ManagedBy),
				),
			},
			{
				Config:   serviceAccountConfig(slug, "CI", true),
				PlanOnly: true,
			},
			{
				ResourceName:      address,
				ImportState:       true,
				ImportStateId:     slug,
				ImportStateVerify: true,
			},
			{
				PreConfig: func() {
					_, err := acctest.Client(t).ServiceAccounts.Update(context.Background(), &telescopev1.UpdateServiceAccountRequest{
						ServiceAccount: &telescopev1.ServiceAccount{Slug: slug, Description: "Changed by hand"},
						UpdateMask:     &fieldmaskpb.FieldMask{Paths: []string{"description"}},
						IgnoreManager:  true,
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: serviceAccountConfig(slug, "CI", true),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(address, "description", "CI"),
			},
			{
				Config: serviceAccountConfig(slug, "CI", false),
				Check:  resource.TestCheckResourceAttr(address, "active", "false"),
			},
		},
	})
}

func TestAccServiceAccountDisabledAtCreate(t *testing.T) {
	slug := acctest.Slug("sa")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		CheckDestroy:             serviceAccountGone(t, slug),
		Steps: []resource.TestStep{
			{
				Config: serviceAccountConfig(slug, "", false),
				Check:  resource.TestCheckResourceAttr("telescope_service_account.this", "active", "false"),
			},
			{
				Config:   serviceAccountConfig(slug, "", false),
				PlanOnly: true,
			},
		},
	})
}

func TestAccServiceAccountExistingIsAnError(t *testing.T) {
	needAcc(t)
	slug := acctest.Slug("sa")
	c := acctest.Client(t)
	if _, err := c.ServiceAccounts.Create(context.Background(), &telescopev1.CreateServiceAccountRequest{ServiceAccount: &telescopev1.ServiceAccount{Slug: slug}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.ServiceAccounts.Delete(context.Background(), &telescopev1.DeleteServiceAccountRequest{Slug: slug, IgnoreManager: true})
	})
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config:      serviceAccountConfig(slug, "", true),
				ExpectError: regexp.MustCompile(`already exists`),
			},
		},
	})
}

func TestAccServiceAccountDataSource(t *testing.T) {
	slug := acctest.Slug("sa")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: serviceAccountConfig(slug, "Read me", true) + `
resource "telescope_service_account_token" "this" {
  service_account = telescope_service_account.this.slug
  slug            = "reader"
  name            = "Reader"
}

data "telescope_service_account" "this" {
  slug       = telescope_service_account.this.slug
  depends_on = [telescope_service_account_token.this]
}

data "telescope_service_account_tokens" "this" {
  service_account = telescope_service_account.this.slug
  depends_on      = [telescope_service_account_token.this]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.telescope_service_account.this", "description", "Read me"),
					resource.TestCheckResourceAttr("data.telescope_service_account.this", "active", "true"),
					resource.TestCheckResourceAttr("data.telescope_service_account.this", "token_count", "1"),
					resource.TestCheckResourceAttr("data.telescope_service_account.this", "managed_by", acctest.ManagedBy),
					resource.TestCheckResourceAttr("data.telescope_service_account_tokens.this", "tokens.#", "1"),
					resource.TestCheckResourceAttr("data.telescope_service_account_tokens.this", "tokens.0.slug", "reader"),
					resource.TestCheckResourceAttr("data.telescope_service_account_tokens.this", "tokens.0.mode", "full"),
					resource.TestCheckNoResourceAttr("data.telescope_service_account_tokens.this", "tokens.0.secret"),
				),
			},
		},
	})
}

func serviceAccountGone(t *testing.T, slug string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		_, err := acctest.Client(t).ServiceAccounts.Get(context.Background(), &telescopev1.GetServiceAccountRequest{Slug: slug})
		if !errors.Is(err, client.ErrNotFound) {
			return fmt.Errorf("service account %s: want NotFound after destroy, got %v", slug, err)
		}
		return nil
	}
}
