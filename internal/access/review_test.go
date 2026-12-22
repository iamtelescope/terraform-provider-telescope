package access_test

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/acctest"
)

type betweenPlanAndApply func()

func (f betweenPlanAndApply) CheckPlan(context.Context, plancheck.CheckPlanRequest, *plancheck.CheckPlanResponse) {
	f()
}

func TestAccRoleBindingsCreateRefusesAListChangedAfterThePlan(t *testing.T) {
	sa := makeServiceAccount(t)
	a := makeUser(t)
	late := makeUser(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: roleBindingsConfig(sa, a),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{betweenPlanAndApply(func() {
						_, err := acctest.Client(t).Access.Grant(context.Background(), &telescopev1.GrantRoleRequest{Resource: saResource(sa), Subject: userSubject(late), Role: "tlsc-viewer"})
						if err != nil {
							t.Error(err)
						}
					})},
				},
				ExpectError: regexp.MustCompile(`(?s)inconsistent\s+final\s+plan.*adopted_revision`),
			},
		},
	})
}

func TestAccGroupMembersCreateRefusesAListChangedAfterThePlan(t *testing.T) {
	group := acctest.Slug("grp")
	a := makeUser(t)
	late := makeUser(t)
	c := acctest.Client(t)
	if _, err := c.Groups.Create(context.Background(), &telescopev1.CreateGroupRequest{Group: &telescopev1.Group{Slug: group, Name: group}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.Groups.Delete(context.Background(), &telescopev1.DeleteGroupRequest{Slug: group, IgnoreManager: true})
	})
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "telescope_group_members" "this" {
  group   = %q
  members = [{ kind = "user", name = %q }]
}
`, group, a),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{betweenPlanAndApply(func() {
						_, err := c.Groups.AddMembers(context.Background(), &telescopev1.AddGroupMembersRequest{Group: group, Members: []*telescopev1.Subject{userSubject(late)}})
						if err != nil {
							t.Error(err)
						}
					})},
				},
				ExpectError: regexp.MustCompile(`(?s)inconsistent\s+final\s+plan.*adopted_revision`),
			},
		},
	})
}

func TestAccRoleBindingsWithAnUnknownList(t *testing.T) {
	sa := makeServiceAccount(t)
	a := makeUser(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "telescope_current_identity" "me" {}

resource "terraform_data" "entries" {
  input = [
    { subject_kind = data.telescope_current_identity.me.kind, subject_name = data.telescope_current_identity.me.name, role = "tlsc-owner" },
    { subject_kind = "user", subject_name = %q, role = "tlsc-viewer" },
  ]
}

resource "telescope_role_bindings" "this" {
  resource_kind = "service_account"
  resource_name = %q
  bindings      = terraform_data.entries.output
}
`, a, sa),
				Check: resource.TestCheckResourceAttr("telescope_role_bindings.this", "bindings.#", "2"),
			},
		},
	})
}

func TestAccMembershipAndGrantOfAUsernameWithASlash(t *testing.T) {
	c := acctest.Client(t)
	name := "corp/" + acctest.Slug("user")
	if _, err := c.Users.Create(context.Background(), &telescopev1.CreateUserRequest{User: &telescopev1.User{Username: name}}); err != nil {
		t.Fatal(err)
	}
	sa := makeServiceAccount(t)
	group := acctest.Slug("grp")
	config := fmt.Sprintf(`
resource "telescope_group" "this" {
  slug = %q
  name = "Slash"
}

resource "telescope_group_member" "this" {
  group       = telescope_group.this.slug
  member_kind = "user"
  member_name = %q
}

resource "telescope_role_binding" "this" {
  resource_kind = "service_account"
  resource_name = %q
  subject_kind  = "user"
  subject_name  = %q
  role          = "tlsc-viewer"
}
`, group, name, sa, name)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: config},
			{
				ResourceName:      "telescope_group_member.this",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "telescope_role_binding.this",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccRoleBindingsDestroyRefusesAListChangedAfterThePlan(t *testing.T) {
	sa := makeServiceAccount(t)
	a := makeUser(t)
	late := makeUser(t)
	c := acctest.Client(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: roleBindingsConfig(sa, a)},
			{
				Config:  roleBindingsConfig(sa, a),
				Destroy: true,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{betweenPlanAndApply(func() {
						_, err := c.Access.Grant(context.Background(), &telescopev1.GrantRoleRequest{Resource: saResource(sa), Subject: userSubject(late), Role: "tlsc-viewer"})
						if err != nil {
							t.Error(err)
						}
					})},
				},
				ExpectError: regexp.MustCompile(`(?s)changed\s+in\s+Telescope\s+after\s+the\s+plan`),
			},
			{Config: roleBindingsConfig(sa, a)},
		},
	})
}

func TestAccGroupMembersDestroyRefusesAListChangedAfterThePlan(t *testing.T) {
	group := acctest.Slug("grp")
	a := makeUser(t)
	late := makeUser(t)
	c := acctest.Client(t)
	if _, err := c.Groups.Create(context.Background(), &telescopev1.CreateGroupRequest{Group: &telescopev1.Group{Slug: group, Name: group}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.Groups.Delete(context.Background(), &telescopev1.DeleteGroupRequest{Slug: group, IgnoreManager: true})
	})
	config := fmt.Sprintf(`
resource "telescope_group_members" "this" {
  group   = %q
  members = [{ kind = "user", name = %q }]
}
`, group, a)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: config},
			{
				Config:  config,
				Destroy: true,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{betweenPlanAndApply(func() {
						_, err := c.Groups.AddMembers(context.Background(), &telescopev1.AddGroupMembersRequest{Group: group, Members: []*telescopev1.Subject{userSubject(late)}})
						if err != nil {
							t.Error(err)
						}
					})},
				},
				ExpectError: regexp.MustCompile(`(?s)changed\s+in\s+Telescope\s+after\s+the\s+plan`),
			},
			{Config: config},
		},
	})
}

func TestAccAServerErrorPointsAtTheAttribute(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
resource "telescope_role" "this" {
  kind        = "source"
  slug        = %q
  name        = "Wrong"
  permissions = ["no_such_permission"]
}
`, acctest.Slug("role")),
			ExpectError: regexp.MustCompile(`(?s)in resource "telescope_role" "this":\s+\d+:\s+permissions = .*Telescope\s+refused\s+the\s+value`),
		}},
	})
}
