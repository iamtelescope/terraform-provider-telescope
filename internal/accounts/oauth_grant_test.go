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

func grantConfig(p *person, slug, name, set string) string {
	return p.providerBlock() + fmt.Sprintf(`
import {
  to = telescope_oauth_grant.this
  id = %q
}

resource "telescope_oauth_grant" "this" {
  slug = %q
  name = %q
  set  = %q
}

data "telescope_oauth_grant" "this" {
  slug       = telescope_oauth_grant.this.slug
  depends_on = [telescope_oauth_grant.this]
}
`, slug, slug, name, set)
}

func TestAccOAuthGrant(t *testing.T) {
	needAcc(t)
	p := newPerson(t)
	slug := p.grant(t, "Laptop")
	address := "telescope_oauth_grant.this"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		CheckDestroy: func(*terraform.State) error {
			_, err := p.client(t).OAuthGrants.Get(context.Background(), &telescopev1.GetOAuthGrantRequest{Slug: slug})
			if !errors.Is(err, client.ErrNotFound) {
				return fmt.Errorf("grant %s: want NotFound after destroy, got %v", slug, err)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: grantConfig(p, slug, "Laptop", "full"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", slug),
					resource.TestCheckResourceAttr(address, "client_id", "telescopectl"),
					resource.TestCheckResourceAttr(address, "client_kind", "cli"),
					resource.TestCheckResourceAttrSet(address, "expire_time"),
					resource.TestCheckResourceAttr("data.telescope_oauth_grant.this", "set", "full"),
				),
			},
			{
				Config:   grantConfig(p, slug, "Laptop", "full"),
				PlanOnly: true,
			},
			{
				Config:            grantConfig(p, slug, "Laptop", "full"),
				ResourceName:      address,
				ImportState:       true,
				ImportStateId:     slug,
				ImportStateVerify: true,
			},
			{
				PreConfig: func() {
					_, err := p.client(t).OAuthGrants.Update(context.Background(), &telescopev1.UpdateOAuthGrantRequest{
						OauthGrant: &telescopev1.OAuthGrant{Slug: slug, Name: "Changed by hand"},
						UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}},
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: grantConfig(p, slug, "Laptop", "full"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(address, "name", "Laptop"),
			},
			{
				Config: grantConfig(p, slug, "Laptop", "explore"),
				Check:  resource.TestCheckResourceAttr(address, "set", "explore"),
			},
			{
				Config: p.providerBlock() + `
resource "telescope_oauth_grant" "this" {
  slug = "another"
  name = "Laptop"
  set  = "explore"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`cannot be (created|changed)`),
			},
		},
	})
}

func TestAccOAuthGrantCreateIsAnError(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: `
resource "telescope_oauth_grant" "this" {
  slug = "never"
  name = "Never"
  set  = "full"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`cannot be created`),
			},
		},
	})
}

func TestAccOAuthGrantSetRules(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: `
resource "telescope_oauth_grant" "this" {
  slug      = "never"
  name      = "Never"
  set       = "explore"
  raw_query = true
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`raw_query needs set = "manage"`),
			},
		},
	})
}
