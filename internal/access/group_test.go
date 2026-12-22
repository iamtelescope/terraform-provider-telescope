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

func makeUser(t *testing.T) string {
	t.Helper()
	name := acctest.Slug("user")
	_, err := acctest.Client(t).Users.Create(context.Background(), &telescopev1.CreateUserRequest{User: &telescopev1.User{Username: name}})
	if err != nil {
		t.Fatal(err)
	}
	return name
}

func makeServiceAccount(t *testing.T) string {
	t.Helper()
	slug := acctest.Slug("sa")
	c := acctest.Client(t)
	_, err := c.ServiceAccounts.Create(context.Background(), &telescopev1.CreateServiceAccountRequest{ServiceAccount: &telescopev1.ServiceAccount{Slug: slug}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.ServiceAccounts.Delete(context.Background(), &telescopev1.DeleteServiceAccountRequest{Slug: slug, IgnoreManager: true})
	})
	return slug
}

func groupConfig(slug, name string) string {
	return fmt.Sprintf(`
resource "telescope_group" "this" {
  slug = %q
  name = %q
}
`, slug, name)
}

func TestAccGroup(t *testing.T) {
	slug := acctest.Slug("group")
	address := "telescope_group.this"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: groupConfig(slug, "Operators"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", slug),
					resource.TestCheckResourceAttr(address, "oidc_managed", "false"),
					resource.TestCheckResourceAttr(address, "managed_by", acctest.ManagedBy),
				),
			},
			{
				Config:   groupConfig(slug, "Operators"),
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
					_, err := acctest.Client(t).Groups.Update(context.Background(), &telescopev1.UpdateGroupRequest{
						Group:         &telescopev1.Group{Slug: slug, Name: "Changed by hand"},
						UpdateMask:    &fieldmaskpb.FieldMask{Paths: []string{"name"}},
						IgnoreManager: true,
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: groupConfig(slug, "Operators"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(address, "name", "Operators"),
			},
			{
				Config: groupConfig(slug, "Operators") + `
data "telescope_group" "this" {
  slug = telescope_group.this.slug
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.telescope_group.this", "name", "Operators"),
					resource.TestCheckResourceAttr("data.telescope_group.this", "member_count", "0"),
					resource.TestCheckResourceAttr("data.telescope_group.this", "managed_by", acctest.ManagedBy),
				),
			},
		},
	})
}

func TestAccGroupReplacedOutsideIsAnError(t *testing.T) {
	slug := acctest.Slug("group")
	recreate := func() {
		c := acctest.Client(t)
		ctx := context.Background()
		if err := c.Groups.Delete(ctx, &telescopev1.DeleteGroupRequest{Slug: slug, IgnoreManager: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Groups.Create(ctx, &telescopev1.CreateGroupRequest{Group: &telescopev1.Group{Slug: slug, Name: "Operators"}}); err != nil {
			t.Fatal(err)
		}
	}
	remove := func() {
		if err := acctest.Client(t).Groups.Delete(context.Background(), &telescopev1.DeleteGroupRequest{Slug: slug, IgnoreManager: true}); err != nil {
			t.Fatal(err)
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: groupConfig(slug, "Operators")},
			{
				PreConfig:   recreate,
				Config:      groupConfig(slug, "Operators"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`was replaced`),
			},
			{
				PreConfig: remove,
				Config:    groupConfig(slug, "Operators"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("telescope_group.this", plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

func groupMemberConfig(group, user string) string {
	return groupConfig(group, "Operators") + fmt.Sprintf(`
resource "telescope_group_member" "this" {
  group       = telescope_group.this.slug
  member_kind = "user"
  member_name = %q
}
`, user)
}

func TestAccGroupMember(t *testing.T) {
	group := acctest.Slug("group")
	user := makeUser(t)
	other := makeUser(t)
	address := "telescope_group_member.this"
	id := group + "/user/" + user
	c := acctest.Client(t)
	ctx := context.Background()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: groupMemberConfig(group, user),
				Check:  resource.TestCheckResourceAttr(address, "id", id),
			},
			{
				Config:   groupMemberConfig(group, user),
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
					_, err := c.Groups.AddMembers(ctx, &telescopev1.AddGroupMembersRequest{
						Group:         group,
						Members:       []*telescopev1.Subject{{Kind: telescopev1.SubjectKind_SUBJECT_KIND_USER, Name: other}},
						IgnoreManager: true,
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config:   groupMemberConfig(group, user),
				PlanOnly: true,
			},
			{
				PreConfig: func() {
					subject := []*telescopev1.Subject{{Kind: telescopev1.SubjectKind_SUBJECT_KIND_USER, Name: user}}
					if _, err := c.Groups.RemoveMembers(ctx, &telescopev1.RemoveGroupMembersRequest{Group: group, Members: subject, IgnoreManager: true}); err != nil {
						t.Fatal(err)
					}
					if _, err := c.Groups.AddMembers(ctx, &telescopev1.AddGroupMembersRequest{Group: group, Members: subject, IgnoreManager: true}); err != nil {
						t.Fatal(err)
					}
				},
				Config:      groupMemberConfig(group, user),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`was replaced`),
			},
			{
				PreConfig: func() {
					subject := []*telescopev1.Subject{{Kind: telescopev1.SubjectKind_SUBJECT_KIND_USER, Name: user}}
					if _, err := c.Groups.RemoveMembers(ctx, &telescopev1.RemoveGroupMembersRequest{Group: group, Members: subject, IgnoreManager: true}); err != nil {
						t.Fatal(err)
					}
				},
				Config: groupMemberConfig(group, user),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionCreate)},
				},
			},
			{
				Config: groupMemberConfig(group, user) + `
data "telescope_group_members" "this" {
  group      = telescope_group.this.slug
  depends_on = [telescope_group_member.this]
}
`,
				Check: resource.TestCheckResourceAttr("data.telescope_group_members.this", "members.#", "2"),
			},
		},
	})
}

func TestAccGroupMemberRefusesAnExistingMember(t *testing.T) {
	group := acctest.Slug("group")
	user := makeUser(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: groupConfig(group, "Operators")},
			{
				PreConfig: func() {
					_, err := acctest.Client(t).Groups.AddMembers(context.Background(), &telescopev1.AddGroupMembersRequest{
						Group:         group,
						Members:       []*telescopev1.Subject{{Kind: telescopev1.SubjectKind_SUBJECT_KIND_USER, Name: user}},
						IgnoreManager: true,
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config:      groupMemberConfig(group, user),
				ExpectError: regexp.MustCompile(`(?i)already`),
			},
		},
	})
}

func groupMembersConfig(group string, users ...string) string {
	list := ""
	for _, u := range users {
		list += fmt.Sprintf("    { kind = \"user\", name = %q },\n", u)
	}
	return groupConfig(group, "Operators") + fmt.Sprintf(`
resource "telescope_group_members" "this" {
  group   = telescope_group.this.slug
  members = [
%s  ]
}
`, list)
}

func TestAccGroupMembers(t *testing.T) {
	group := acctest.Slug("group")
	a := makeUser(t)
	b := makeUser(t)
	outsider := makeUser(t)
	address := "telescope_group_members.this"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: groupMembersConfig(group, a, b),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", group),
					resource.TestCheckResourceAttr(address, "members.#", "2"),
				),
			},
			{
				Config:   groupMembersConfig(group, a, b),
				PlanOnly: true,
			},
			{
				ResourceName:            address,
				ImportState:             true,
				ImportStateId:           group,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"adopted_revision"},
			},
			{
				PreConfig: func() {
					_, err := acctest.Client(t).Groups.AddMembers(context.Background(), &telescopev1.AddGroupMembersRequest{
						Group:         group,
						Members:       []*telescopev1.Subject{{Kind: telescopev1.SubjectKind_SUBJECT_KIND_USER, Name: outsider}},
						IgnoreManager: true,
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: groupMembersConfig(group, a, b),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(address, "members.#", "2"),
			},
			{
				Config: groupMembersConfig(group, a),
				Check:  resource.TestCheckResourceAttr(address, "members.#", "1"),
			},
		},
	})
}

func TestAccGroupMembersFailedCreateLeavesNothing(t *testing.T) {
	group := acctest.Slug("group")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config:      groupMembersConfig(group, acctest.Slug("nobody")),
				ExpectError: regexp.MustCompile(`.`),
			},
			{
				Config: groupConfig(group, "Operators") + `
data "telescope_group_members" "this" {
  group = telescope_group.this.slug
}
`,
				Check: resource.TestCheckResourceAttr("data.telescope_group_members.this", "members.#", "0"),
			},
		},
	})
}
