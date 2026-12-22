package access

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/grpc/codes"

	"github.com/iamtelescope/telescope/api/client"
	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

const listPageSize = 200

var (
	resourceKinds = roleKinds
	subjectKinds  = []string{"user", "group", "service_account"}
	memberKinds   = []string{"user", "service_account"}
)

func subjectKind(name string) (telescopev1.SubjectKind, bool) {
	v, ok := shared.EnumValue(name, "SUBJECT_KIND_", telescopev1.SubjectKind_value)
	return telescopev1.SubjectKind(v), ok
}

func subjectKindName(k telescopev1.SubjectKind) string {
	return shared.EnumName(k.String(), "SUBJECT_KIND_")
}

func resourceKindName(k telescopev1.ResourceKind) string {
	return shared.EnumName(k.String(), "RESOURCE_KIND_")
}

func resourceID(kind, name string) string {
	if name == "" {
		return kind
	}
	return shared.JoinID(kind, name)
}

func parseResource(s string) (string, string, error) {
	kind, name, _ := strings.Cut(s, shared.IDSeparator)
	if !slices.Contains(resourceKinds, kind) {
		return "", "", fmt.Errorf("the resource %q must start with one of %s", s, strings.Join(resourceKinds, ", "))
	}
	if err := checkResourceName(kind, name); err != nil {
		return "", "", fmt.Errorf("the resource %q: %w", s, err)
	}
	return kind, name, nil
}

func checkResourceName(kind, name string) error {
	if kind == "global" && name != "" {
		return fmt.Errorf("a global resource has no name")
	}
	if kind != "global" && name == "" {
		return fmt.Errorf("a %s needs a name: its slug", kind)
	}
	return nil
}

func subjectID(kind, name string) string {
	return shared.JoinID(kind, name)
}

func parseSubject(s string, allowed []string) (string, string, error) {
	kind, name, ok := strings.Cut(s, shared.IDSeparator)
	if !ok || name == "" || !slices.Contains(allowed, kind) {
		return "", "", fmt.Errorf("the subject %q must be <kind>/<name>, with the kind one of %s", s, strings.Join(allowed, ", "))
	}
	return kind, name, nil
}

func resourceProto(kind, name string) *telescopev1.Resource {
	k, _ := roleKind(kind)
	return &telescopev1.Resource{Kind: k, Name: name}
}

func subjectProto(kind, name string) *telescopev1.Subject {
	k, _ := subjectKind(kind)
	return &telescopev1.Subject{Kind: k, Name: name}
}

func optionalName(v types.String) string {
	if v.IsNull() || v.IsUnknown() {
		return ""
	}
	return v.ValueString()
}

func nameValue(name string) types.String {
	if name == "" {
		return types.StringNull()
	}
	return types.StringValue(name)
}

func listBindings(ctx context.Context, c *client.Client, res *telescopev1.Resource, filter string) ([]*telescopev1.RoleBinding, string, error) {
	var out []*telescopev1.RoleBinding
	revision := ""
	token := ""
	for {
		page, err := c.Access.List(ctx, &telescopev1.ListRoleBindingsRequest{Resource: res, PageSize: listPageSize, PageToken: token, Filter: filter})
		if err != nil {
			return nil, "", err
		}
		if revision == "" {
			revision = page.GetRevision()
		}
		out = append(out, page.GetRoleBindings()...)
		token = page.GetNextPageToken()
		if token == "" {
			return out, revision, nil
		}
	}
}

func listMembers(ctx context.Context, c *client.Client, group, filter string) ([]*telescopev1.GroupMember, string, error) {
	var out []*telescopev1.GroupMember
	revision := ""
	token := ""
	for {
		page, err := c.Groups.ListMembers(ctx, &telescopev1.ListGroupMembersRequest{Group: group, PageSize: listPageSize, PageToken: token, Filter: filter})
		if err != nil {
			return nil, "", err
		}
		if revision == "" {
			revision = page.GetRevision()
		}
		out = append(out, page.GetGroupMembers()...)
		token = page.GetNextPageToken()
		if token == "" {
			return out, revision, nil
		}
	}
}

var plainNames = regexp.MustCompile(`^[A-Za-z0-9@._+/-]+$`)

func memberFilter(s *telescopev1.Subject) string {
	if !plainNames.MatchString(s.GetName()) {
		return ""
	}
	return "subject.name = \"" + s.GetName() + "\""
}

func warnForeignGroup(ctx context.Context, data *shared.Data, slug string, diags *diag.Diagnostics) {
	g, err := data.Client.Groups.Get(ctx, &telescopev1.GetGroupRequest{Slug: slug})
	if err != nil {
		if !shared.Gone(err) {
			diags.AddWarning("Cannot read the label of group "+slug+" in the plan", err.Error())
		}
		return
	}
	if label := g.GetManager(); label != "" && label != data.ManagedBy {
		diags.AddWarning("Another tool manages group "+slug, "The label of the group is \""+label+"\". This configuration changes its members, and the other tool may change them back.")
	}
}

const shownItems = 50

func shorten(items []string) string {
	if len(items) <= shownItems {
		return strings.Join(items, ", ")
	}
	return strings.Join(items[:shownItems], ", ") + fmt.Sprintf(" and %d more", len(items)-shownItems)
}

func subjectText(s *telescopev1.Subject) string {
	return subjectID(subjectKindName(s.GetKind()), s.GetName())
}

func bindingText(s *telescopev1.Subject, role string) string {
	return subjectText(s) + " " + role
}

var (
	plainFields  shared.Fields
	memberFields = shared.Fields{Names: map[string]string{
		"members[0].kind": "member_kind",
		"members[0].name": "member_name",
		"members[0]":      "member_name",
	}}
)

func bindingsFields(entries []*telescopev1.RoleBindingEntry) shared.Fields {
	return shared.Fields{
		Names: map[string]string{"role_bindings": "bindings"},
		Item: func(i int) string {
			if i < 0 || i >= len(entries) {
				return ""
			}
			return bindingText(entries[i].GetSubject(), entries[i].GetRole())
		},
	}
}

func membersFields(members []*telescopev1.Subject) shared.Fields {
	return shared.Fields{Item: func(i int) string {
		if i < 0 || i >= len(members) {
			return ""
		}
		return subjectText(members[i])
	}}
}

var bindingAttrTypes = map[string]attr.Type{
	"subject_kind": types.StringType,
	"subject_name": types.StringType,
	"role":         types.StringType,
}

var memberAttrTypes = map[string]attr.Type{
	"kind": types.StringType,
	"name": types.StringType,
}

type bindingEntry struct {
	SubjectKind types.String `tfsdk:"subject_kind"`
	SubjectName types.String `tfsdk:"subject_name"`
	Role        types.String `tfsdk:"role"`
}

type memberEntry struct {
	Kind types.String `tfsdk:"kind"`
	Name types.String `tfsdk:"name"`
}

func bindingSet(ctx context.Context, in []*telescopev1.RoleBinding, diags *diag.Diagnostics) types.Set {
	entries := make([]bindingEntry, 0, len(in))
	for _, b := range in {
		entries = append(entries, bindingEntry{
			SubjectKind: types.StringValue(subjectKindName(b.GetSubject().GetKind())),
			SubjectName: types.StringValue(b.GetSubject().GetName()),
			Role:        types.StringValue(b.GetRole()),
		})
	}
	s, d := types.SetValueFrom(ctx, types.ObjectType{AttrTypes: bindingAttrTypes}, entries)
	diags.Append(d...)
	return s
}

func memberSet(ctx context.Context, in []*telescopev1.GroupMember, diags *diag.Diagnostics) types.Set {
	entries := make([]memberEntry, 0, len(in))
	for _, m := range in {
		entries = append(entries, memberEntry{
			Kind: types.StringValue(subjectKindName(m.GetSubject().GetKind())),
			Name: types.StringValue(m.GetSubject().GetName()),
		})
	}
	s, d := types.SetValueFrom(ctx, types.ObjectType{AttrTypes: memberAttrTypes}, entries)
	diags.Append(d...)
	return s
}

func bindingEntries(ctx context.Context, set types.Set, diags *diag.Diagnostics) []*telescopev1.RoleBindingEntry {
	var entries []bindingEntry
	diags.Append(set.ElementsAs(ctx, &entries, false)...)
	out := make([]*telescopev1.RoleBindingEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, &telescopev1.RoleBindingEntry{
			Subject: subjectProto(e.SubjectKind.ValueString(), e.SubjectName.ValueString()),
			Role:    e.Role.ValueString(),
		})
	}
	return out
}

func memberSubjects(ctx context.Context, set types.Set, diags *diag.Diagnostics) []*telescopev1.Subject {
	var entries []memberEntry
	diags.Append(set.ElementsAs(ctx, &entries, false)...)
	out := make([]*telescopev1.Subject, 0, len(entries))
	for _, e := range entries {
		out = append(out, subjectProto(e.Kind.ValueString(), e.Name.ValueString()))
	}
	return out
}

func caller(ctx context.Context, c *client.Client) (*telescopev1.Subject, error) {
	who, err := c.Identity.WhoAmI(ctx, &telescopev1.WhoAmiRequest{})
	if err != nil {
		return nil, err
	}
	return &telescopev1.Subject{Kind: who.GetKind(), Name: who.GetName()}, nil
}

func sameSubject(a, b *telescopev1.Subject) bool {
	return a.GetKind() == b.GetKind() && a.GetName() == b.GetName()
}

func planBlocking(err error) bool {
	for _, r := range []telescopev1.ErrorReason{
		telescopev1.ErrorReason_LOSES_ACCESS,
		telescopev1.ErrorReason_OIDC_MANAGED_GROUP,
		telescopev1.ErrorReason_REVISION_MISMATCH,
	} {
		if client.IsReason(err, r) {
			return true
		}
	}
	var e *client.Error
	if !errors.As(err, &e) {
		return true
	}
	switch e.Code {
	case codes.NotFound, codes.InvalidArgument, codes.FailedPrecondition:
		return false
	}
	return true
}
