package access

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"google.golang.org/grpc/codes"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/iamtelescope/telescope/api/client"
	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

func TestServerFieldsPointAtAttributes(t *testing.T) {
	cases := []struct {
		resource resource.Resource
		fields   shared.Fields
		server   string
		path     string
		rest     string
	}{
		{NewRoleResource(), plainFields, "role.slug", "slug", ""},
		{NewRoleResource(), plainFields, "role.kind", "kind", ""},
		{NewRoleResource(), plainFields, "role.permissions", "permissions", ""},
		{NewRoleResource(), plainFields, "role.manager", "managed_by", ""},
		{NewRoleResource(), plainFields, "update_mask", "", "update_mask"},
		{NewGroupResource(), plainFields, "group.name", "name", ""},
		{NewRoleBindingResource(), plainFields, "resource.name", "resource_name", ""},
		{NewRoleBindingResource(), plainFields, "subject.kind", "subject_kind", ""},
		{NewRoleBindingResource(), plainFields, "subject.name", "subject_name", ""},
		{NewRoleBindingResource(), plainFields, "role", "role", ""},
		{NewRoleBindingsResource(), bindingsFields(nil), "role_bindings[1].role", "bindings", "[1].role"},
		{NewRoleBindingsResource(), bindingsFields(nil), "role_bindings", "bindings", ""},
		{NewRoleBindingsResource(), bindingsFields(nil), "resource.kind", "resource_kind", ""},
		{NewGroupMembersResource(), membersFields(nil), "members[2].name", "members", "[2].name"},
		{NewGroupMembersResource(), membersFields(nil), "group", "group", ""},
		{NewGroupMemberResource(), memberFields, "members[0].kind", "member_kind", ""},
		{NewGroupMemberResource(), memberFields, "members[0].name", "member_name", ""},
		{NewGroupMemberResource(), memberFields, "members[0]", "member_name", ""},
	}
	for _, c := range cases {
		var resp resource.SchemaResponse
		c.resource.Schema(context.Background(), resource.SchemaRequest{}, &resp)
		p, rest, found := c.fields.Locate(context.Background(), resp.Schema, c.server)
		if found != (c.path != "") || p.String() != c.path || rest != c.rest {
			t.Errorf("%s: got %q, rest %q, found %v; want %q, rest %q", c.server, p, rest, found, c.path, c.rest)
		}
	}
}

func TestAnErrorInAListNamesTheEntry(t *testing.T) {
	entries := []*telescopev1.RoleBindingEntry{
		{Subject: subjectProto("user", "alice"), Role: "tlsc-viewer"},
		{Subject: subjectProto("user", "bob"), Role: "nope"},
	}
	var schema resource.SchemaResponse
	NewRoleBindingsResource().Schema(context.Background(), resource.SchemaRequest{}, &schema)
	err := &client.Error{Code: codes.InvalidArgument, Fields: map[string]string{"role_bindings[1].role": "unknown role"}}
	list := bindingsFields(entries).Errors(context.Background(), schema.Schema, err)
	want := "Telescope refused the value. user/bob nope role: unknown role"
	if len(list) != 1 || list[0].Path.String() != "bindings" || list[0].Detail != want {
		t.Fatalf("got %+v, want %q at bindings", list, want)
	}
}

func TestAWarningNamesTheGrantsOfAnotherTool(t *testing.T) {
	r := &roleBindingsResource{data: &shared.Data{ManagedBy: "terraform"}}
	var diags diag.Diagnostics
	r.warnForeign([]*telescopev1.RoleBinding{
		{Subject: subjectProto("user", "alice"), Role: "tlsc-viewer", Manager: "terraform"},
		{Subject: subjectProto("user", "carol"), Role: "tlsc-viewer"},
	}, "Apply", &diags)
	if len(diags) != 0 {
		t.Fatalf("own and plain grants need no warning, got %v", diags)
	}
	r.warnForeign([]*telescopev1.RoleBinding{
		{Subject: subjectProto("user", "bob"), Role: "tlsc-editor", Manager: "pulumi"},
	}, "Apply", &diags)
	if diags.WarningsCount() != 1 {
		t.Fatalf("want one warning, got %v", diags)
	}
	want := "Another tool put its label on these grants, and may grant them again: user/bob tlsc-editor (managed by pulumi)."
	if got := diags[0].Detail(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestMemberFilterTakesOnlyPlainNames(t *testing.T) {
	for name, want := range map[string]string{
		"alice@example.com": `subject.name = "alice@example.com"`,
		"corp/bob":          `subject.name = "corp/bob"`,
		`a"b`:               "",
		`a\b`:               "",
		"a b":               "",
	} {
		if got := memberFilter(subjectProto("user", name)); got != want {
			t.Errorf("%q: got %q, want %q", name, got, want)
		}
	}
}
