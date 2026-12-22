package access_test

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/acctest"
)

func roleConfig(slug, name string, perms ...string) string {
	list := ""
	for i, p := range perms {
		if i > 0 {
			list += ", "
		}
		list += fmt.Sprintf("%q", p)
	}
	return fmt.Sprintf(`
resource "telescope_role" "this" {
  kind        = "connection"
  slug        = %q
  name        = %q
  permissions = [%s]
}
`, slug, name, list)
}

func TestAccRole(t *testing.T) {
	slug := acctest.Slug("role")
	address := "telescope_role.this"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: roleConfig(slug, "Reader", "read"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", "connection/"+slug),
					resource.TestCheckResourceAttr(address, "description", ""),
					resource.TestCheckResourceAttr(address, "permissions.#", "1"),
					resource.TestCheckResourceAttr(address, "managed_by", acctest.ManagedBy),
				),
			},
			{
				Config:   roleConfig(slug, "Reader", "read"),
				PlanOnly: true,
			},
			{
				ResourceName:      address,
				ImportState:       true,
				ImportStateId:     "connection/" + slug,
				ImportStateVerify: true,
			},
			{
				PreConfig: func() {
					c := acctest.Client(t)
					_, err := c.Roles.Update(context.Background(), &telescopev1.UpdateRoleRequest{
						Role:          &telescopev1.Role{Kind: telescopev1.ResourceKind_RESOURCE_KIND_CONNECTION, Slug: slug, Name: "Changed by hand"},
						UpdateMask:    &fieldmaskpb.FieldMask{Paths: []string{"name"}},
						IgnoreManager: true,
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: roleConfig(slug, "Reader", "read"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
				},
			},
			{
				Config: roleConfig(slug, "Reader and user", "read", "use"),
				Check:  resource.TestCheckResourceAttr(address, "permissions.#", "2"),
			},
		},
	})
}

func TestAccRoleReplacedOutsideIsAnError(t *testing.T) {
	slug := acctest.Slug("role")
	recreate := func() {
		c := acctest.Client(t)
		ctx := context.Background()
		if err := c.Roles.Delete(ctx, &telescopev1.DeleteRoleRequest{Kind: telescopev1.ResourceKind_RESOURCE_KIND_CONNECTION, Slug: slug, IgnoreManager: true}); err != nil {
			t.Fatal(err)
		}
		_, err := c.Roles.Create(ctx, &telescopev1.CreateRoleRequest{Role: &telescopev1.Role{
			Kind: telescopev1.ResourceKind_RESOURCE_KIND_CONNECTION, Slug: slug, Name: "Reader", Permissions: []string{"read"},
		}})
		if err != nil {
			t.Fatal(err)
		}
	}
	remove := func() {
		c := acctest.Client(t)
		if err := c.Roles.Delete(context.Background(), &telescopev1.DeleteRoleRequest{Kind: telescopev1.ResourceKind_RESOURCE_KIND_CONNECTION, Slug: slug, IgnoreManager: true}); err != nil {
			t.Fatal(err)
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: roleConfig(slug, "Reader", "read")},
			{
				PreConfig:   recreate,
				Config:      roleConfig(slug, "Reader", "read"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`was replaced`),
			},
			{
				PreConfig: remove,
				Config:    roleConfig(slug, "Reader", "read"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("telescope_role.this", plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

func TestAccRoleRefusesABuiltinSlugInThePlan(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config:      roleConfig("tlsc-mine", "Mine", "read"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`tlsc-`),
			},
		},
	})
}
