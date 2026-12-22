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

func saBindingConfig(sa, user, role string) string {
	return fmt.Sprintf(`
resource "telescope_role_binding" "this" {
  resource_kind = "service_account"
  resource_name = %q
  subject_kind  = "user"
  subject_name  = %q
  role          = %q
}
`, sa, user, role)
}

func saResource(sa string) *telescopev1.Resource {
	return &telescopev1.Resource{Kind: telescopev1.ResourceKind_RESOURCE_KIND_SERVICE_ACCOUNT, Name: sa}
}

func userSubject(name string) *telescopev1.Subject {
	return &telescopev1.Subject{Kind: telescopev1.SubjectKind_SUBJECT_KIND_USER, Name: name}
}

func findGrant(t *testing.T, res *telescopev1.Resource, user, role string) *telescopev1.RoleBinding {
	t.Helper()
	page, err := acctest.Client(t).Access.List(context.Background(), &telescopev1.ListRoleBindingsRequest{
		Resource: res,
		Subject:  userSubject(user),
		Filter:   fmt.Sprintf("role = %q", role),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.GetRoleBindings()) != 1 {
		t.Fatalf("want one grant of %s to %s, got %d", role, user, len(page.GetRoleBindings()))
	}
	return page.GetRoleBindings()[0]
}

func TestAccRoleBinding(t *testing.T) {
	sa := makeServiceAccount(t)
	user := makeUser(t)
	other := makeUser(t)
	address := "telescope_role_binding.this"
	id := "service_account/" + sa + "/user/" + user + "/tlsc-viewer"
	c := acctest.Client(t)
	ctx := context.Background()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: saBindingConfig(sa, user, "tlsc-viewer"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", id),
					resource.TestCheckResourceAttr(address, "managed_by", acctest.ManagedBy),
				),
			},
			{
				Config:   saBindingConfig(sa, user, "tlsc-viewer"),
				PlanOnly: true,
			},
			{
				ResourceName:      address,
				ImportState:       true,
				ImportStateId:     id,
				ImportStateVerify: true,
			},
			{
				PreConfig: func() {
					b := findGrant(t, saResource(sa), user, "tlsc-viewer")
					_, err := c.Access.SetManager(ctx, &telescopev1.SetRoleBindingManagerRequest{Resource: saResource(sa), Uid: b.GetUid(), Manager: "someone-else", IgnoreManager: true})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config:      saBindingConfig(sa, user, "tlsc-viewer"),
				ExpectError: regexp.MustCompile(`Another tool manages`),
			},
			{
				PreConfig: func() {
					b := findGrant(t, saResource(sa), user, "tlsc-viewer")
					_, err := c.Access.SetManager(ctx, &telescopev1.SetRoleBindingManagerRequest{Resource: saResource(sa), Uid: b.GetUid(), Manager: "", IgnoreManager: true})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: saBindingConfig(sa, user, "tlsc-viewer"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(address, "managed_by", acctest.ManagedBy),
			},
			{
				PreConfig: func() {
					_, err := c.Access.Grant(ctx, &telescopev1.GrantRoleRequest{Resource: saResource(sa), Subject: userSubject(other), Role: "tlsc-viewer"})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config:   saBindingConfig(sa, user, "tlsc-viewer"),
				PlanOnly: true,
			},
			{
				Config: saBindingConfig(sa, user, "tlsc-viewer") + fmt.Sprintf(`
data "telescope_role_bindings" "this" {
  resource_kind = "service_account"
  resource_name = %q
  depends_on    = [telescope_role_binding.this]
}
`, sa),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckTypeSetElemNestedAttrs("data.telescope_role_bindings.this", "bindings.*", map[string]string{
						"subject_name": user, "role": "tlsc-viewer", "managed_by": acctest.ManagedBy,
					}),
					resource.TestCheckTypeSetElemNestedAttrs("data.telescope_role_bindings.this", "bindings.*", map[string]string{
						"subject_name": other, "role": "tlsc-viewer", "managed_by": "",
					}),
				),
			},
			{
				Config: saBindingConfig(sa, user, "tlsc-editor"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionDestroyBeforeCreate)},
				},
			},
		},
	})
	findGrant(t, saResource(sa), other, "tlsc-viewer")
}

func TestAccRoleBindingReplacedOutsideIsAnError(t *testing.T) {
	sa := makeServiceAccount(t)
	user := makeUser(t)
	c := acctest.Client(t)
	ctx := context.Background()
	revoke := func() {
		b := findGrant(t, saResource(sa), user, "tlsc-viewer")
		err := c.Access.Revoke(ctx, &telescopev1.RevokeRoleRequest{Resource: saResource(sa), Subject: userSubject(user), Role: "tlsc-viewer", Uid: b.GetUid(), IgnoreManager: true})
		if err != nil {
			t.Fatal(err)
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: saBindingConfig(sa, user, "tlsc-viewer")},
			{
				PreConfig: func() {
					revoke()
					if _, err := c.Access.Grant(ctx, &telescopev1.GrantRoleRequest{Resource: saResource(sa), Subject: userSubject(user), Role: "tlsc-viewer"}); err != nil {
						t.Fatal(err)
					}
				},
				Config:      saBindingConfig(sa, user, "tlsc-viewer"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`was replaced`),
			},
			{
				PreConfig: revoke,
				Config:    saBindingConfig(sa, user, "tlsc-viewer"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("telescope_role_binding.this", plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

func TestAccRoleBindingFailedCreateLeavesNothing(t *testing.T) {
	sa := makeServiceAccount(t)
	user := makeUser(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config:      saBindingConfig(sa, user, acctest.Slug("no-such-role")),
				ExpectError: regexp.MustCompile(`.`),
			},
			{
				Config: fmt.Sprintf(`
data "telescope_role_bindings" "this" {
  resource_kind = "service_account"
  resource_name = %q
}
`, sa),
				Check: resource.TestCheckNoResourceAttr("data.telescope_role_bindings.this", "bindings.1.role"),
			},
		},
	})
}

func TestAccRoleBindingNeedsANameExceptForGlobal(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: `
resource "telescope_role_binding" "this" {
  resource_kind = "connection"
  subject_kind  = "user"
  subject_name  = "nobody"
  role          = "tlsc-viewer"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`needs a name`),
			},
			{
				Config: `
resource "telescope_role_binding" "this" {
  resource_kind = "global"
  resource_name = "x"
  subject_kind  = "user"
  subject_name  = "nobody"
  role          = "tlsc-auditor"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`has no name`),
			},
		},
	})
}

func roleBindingsConfig(sa string, users ...string) string {
	list := ""
	for _, u := range users {
		list += fmt.Sprintf("    { subject_kind = \"user\", subject_name = %q, role = \"tlsc-viewer\" },\n", u)
	}
	return fmt.Sprintf(`
data "telescope_current_identity" "me" {}

resource "telescope_role_bindings" "this" {
  resource_kind = "service_account"
  resource_name = %q
  bindings = [
    { subject_kind = data.telescope_current_identity.me.kind, subject_name = data.telescope_current_identity.me.name, role = "tlsc-owner" },
%s  ]
}
`, sa, list)
}

func TestAccRoleBindings(t *testing.T) {
	sa := makeServiceAccount(t)
	a := makeUser(t)
	b := makeUser(t)
	outsider := makeUser(t)
	address := "telescope_role_bindings.this"
	id := "service_account/" + sa
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: roleBindingsConfig(sa, a, b),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", id),
					resource.TestCheckResourceAttr(address, "bindings.#", "3"),
				),
			},
			{
				Config:   roleBindingsConfig(sa, a, b),
				PlanOnly: true,
			},
			{
				ResourceName:            address,
				ImportState:             true,
				ImportStateId:           id,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"adopted_revision"},
			},
			{
				PreConfig: func() {
					_, err := acctest.Client(t).Access.Grant(context.Background(), &telescopev1.GrantRoleRequest{Resource: saResource(sa), Subject: userSubject(outsider), Role: "tlsc-editor"})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: roleBindingsConfig(sa, a, b),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(address, "bindings.#", "3"),
			},
			{
				Config: roleBindingsConfig(sa, a),
				Check:  resource.TestCheckResourceAttr(address, "bindings.#", "2"),
			},
		},
	})
}

func TestAccRoleBindingsRefusesToLockTheProviderOut(t *testing.T) {
	user := makeUser(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "telescope_role_bindings" "this" {
  resource_kind = "global"
  bindings = [
    { subject_kind = "user", subject_name = %q, role = "tlsc-auditor" },
  ]
}
`, user),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?i)access`),
			},
		},
	})
}
