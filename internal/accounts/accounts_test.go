package accounts

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/types/known/timestamppb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

var slugPattern = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)

func TestSchemasAreValid(t *testing.T) {
	ctx := context.Background()
	for _, f := range Resources() {
		r := f()
		var meta resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "telescope"}, &meta)
		var resp resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &resp)
		if d := resp.Schema.ValidateImplementation(ctx); d.HasError() {
			t.Errorf("%s: %v", meta.TypeName, d)
		}
	}
	for _, f := range DataSources() {
		ds := f()
		var meta datasource.MetadataResponse
		ds.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "telescope"}, &meta)
		var resp datasource.SchemaResponse
		ds.Schema(ctx, datasource.SchemaRequest{}, &resp)
		if d := resp.Schema.ValidateImplementation(ctx); d.HasError() {
			t.Errorf("data source %s: %v", meta.TypeName, d)
		}
	}
}

func TestSlugFromPrefix(t *testing.T) {
	seen := map[string]bool{}
	for _, prefix := range []string{"ci", "ci-", "a", "deploy-bot"} {
		for range 20 {
			got, err := slugFromPrefix(prefix)
			if err != nil {
				t.Fatal(err)
			}
			if !slugPattern.MatchString(got) {
				t.Errorf("slugFromPrefix(%q) = %q, not a slug", prefix, got)
			}
			if len(got) != len(prefix)+suffixLen+1 && len(got) != len(prefix)+suffixLen {
				t.Errorf("slugFromPrefix(%q) = %q, wrong length", prefix, got)
			}
			seen[got] = true
		}
	}
	if len(seen) < 70 {
		t.Errorf("only %d different slugs out of 80", len(seen))
	}
	longest, err := slugFromPrefix(strings.Repeat("a", 56))
	if err != nil {
		t.Fatal(err)
	}
	if len(longest) > 63 || !slugPattern.MatchString(longest) {
		t.Errorf("the longest prefix makes %q", longest)
	}
}

func TestSlugPrefixPattern(t *testing.T) {
	for in, want := range map[string]bool{
		"ci":                    true,
		"ci-":                   true,
		"a":                     true,
		"1ci":                   false,
		"Ci":                    false,
		"":                      false,
		"ci_bot":                false,
		strings.Repeat("a", 57): false,
	} {
		if got := slugPrefixPattern.MatchString(in); got != want {
			t.Errorf("slugPrefixPattern(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestResetRequested(t *testing.T) {
	for _, tc := range []struct {
		name        string
		state, plan types.String
		want        bool
	}{
		{"first value", types.StringNull(), types.StringValue("1"), false},
		{"same", types.StringValue("1"), types.StringValue("1"), false},
		{"changed", types.StringValue("1"), types.StringValue("2"), true},
		{"removed", types.StringValue("1"), types.StringNull(), false},
		{"unknown", types.StringValue("1"), types.StringUnknown(), false},
	} {
		if got := resetRequested(tc.state, tc.plan); got != tc.want {
			t.Errorf("%s: resetRequested = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestGrantConfigProblems(t *testing.T) {
	ctx := context.Background()
	var d diag.Diagnostics
	none := types.SetValueMust(types.StringType, nil)
	some := shared.StringSet(ctx, []string{"app"}, &d)
	for _, tc := range []struct {
		set     string
		raw     bool
		sources types.Set
		errors  int
	}{
		{"explore", false, some, 0},
		{"explore", true, none, 1},
		{"manage", true, none, 0},
		{"manage", false, some, 1},
		{"full", true, some, 2},
		{"full", false, none, 0},
	} {
		got := grantConfigProblems(types.StringValue(tc.set), types.BoolValue(tc.raw), tc.sources)
		if got.ErrorsCount() != tc.errors {
			t.Errorf("set %s raw %v sources %v: %d errors, want %d: %v", tc.set, tc.raw, tc.sources, got.ErrorsCount(), tc.errors, got)
		}
	}
	if got := grantConfigProblems(types.StringUnknown(), types.BoolValue(true), some); got.HasError() {
		t.Errorf("unknown set: %v", got)
	}
}

func TestTokenToProtoAndFill(t *testing.T) {
	ctx := context.Background()
	var d diag.Diagnostics
	full := tokenFields{Name: types.StringValue("CI"), ExpireTime: shared.NullTime()}
	if p := full.toProto(ctx, "ci", &d); p.GetMode() != telescopev1.TokenMode_TOKEN_MODE_FULL || len(p.GetScopes()) != 0 || p.GetExpireTime() != nil {
		t.Errorf("full token: %v", p)
	}
	scoped := tokenFields{
		Name:       types.StringValue("Reader"),
		ExpireTime: shared.NewTime("2030-01-01T00:00:00Z"),
		Scopes: []scopeModel{{
			Kind:        types.StringValue("source"),
			Name:        types.StringValue("app"),
			Permissions: shared.StringSet(ctx, []string{"read"}, &d),
		}},
	}
	p := scoped.toProto(ctx, "reader", &d)
	if d.HasError() {
		t.Fatal(d)
	}
	if p.GetMode() != telescopev1.TokenMode_TOKEN_MODE_SCOPED || len(p.GetScopes()) != 1 || p.GetScopes()[0].GetKind() != telescopev1.ResourceKind_RESOURCE_KIND_SOURCE {
		t.Errorf("scoped token: %v", p)
	}
	p.Secret = "tlsc_secret"
	p.Prefix = "tlsc_sec"
	back := tokenFields{Secret: types.StringUnknown(), SlugPrefix: types.StringUnknown()}
	back.fill(ctx, p, &d)
	if back.Secret.ValueString() != "tlsc_secret" || !back.SlugPrefix.IsNull() || back.Slug.ValueString() != "reader" {
		t.Errorf("fill after create: %+v", back)
	}
	if len(back.Scopes) != 1 || back.Scopes[0].Kind.ValueString() != "source" || back.Scopes[0].Name.ValueString() != "app" {
		t.Errorf("fill scopes: %+v", back.Scopes)
	}
	if !back.ExpireTime.Equal(scoped.ExpireTime) {
		if eq, _ := back.ExpireTime.StringSemanticEquals(ctx, scoped.ExpireTime); !eq {
			t.Errorf("expire_time %s, want %s", back.ExpireTime, scoped.ExpireTime)
		}
	}
	p.Secret = ""
	back.fill(ctx, p, &d)
	if back.Secret.ValueString() != "tlsc_secret" {
		t.Errorf("a read without a secret lost it: %v", back.Secret)
	}
	imported := tokenFields{Secret: types.StringNull()}
	imported.fill(ctx, p, &d)
	if !imported.Secret.IsNull() {
		t.Errorf("an import got a secret: %v", imported.Secret)
	}
	p.Mode = telescopev1.TokenMode_TOKEN_MODE_FULL
	p.Scopes = nil
	back.fill(ctx, p, &d)
	if back.Scopes != nil {
		t.Errorf("a full token has scopes: %v", back.Scopes)
	}
}

func TestNewSlug(t *testing.T) {
	fixed := tokenFields{Slug: types.StringValue("ci"), SlugPrefix: types.StringNull()}
	if got, err := fixed.newSlug(); err != nil || got != "ci" {
		t.Errorf("fixed slug: %q, %v", got, err)
	}
	prefixed := tokenFields{Slug: types.StringUnknown(), SlugPrefix: types.StringValue("ci")}
	got, err := prefixed.newSlug()
	if err != nil || len(got) != len("ci-")+suffixLen {
		t.Errorf("prefixed slug: %q, %v", got, err)
	}
	if _, err := (tokenFields{Slug: types.StringUnknown(), SlugPrefix: types.StringNull()}).newSlug(); err == nil {
		t.Error("no slug and no prefix: no error")
	}
}

func TestTokenPermissions(t *testing.T) {
	all := []*telescopev1.TokenPermission{
		{Kind: telescopev1.ResourceKind_RESOURCE_KIND_SOURCE, Name: "read"},
		{Kind: telescopev1.ResourceKind_RESOURCE_KIND_GLOBAL, Name: "manage_own_tokens"},
		{Kind: telescopev1.ResourceKind_RESOURCE_KIND_SOURCE, Name: "edit"},
	}
	got := tokenPermissions(all, "")
	want := []string{"global/manage_own_tokens", "source/edit", "source/read"}
	if len(got) != len(want) {
		t.Fatalf("got %d permissions", len(got))
	}
	for i, p := range got {
		if p.Kind.ValueString()+"/"+p.Name.ValueString() != want[i] {
			t.Errorf("permission %d = %s/%s, want %s", i, p.Kind.ValueString(), p.Name.ValueString(), want[i])
		}
	}
	if got := tokenPermissions(all, "source"); len(got) != 2 {
		t.Errorf("source filter: %d permissions", len(got))
	}
	if got := tokenPermissions(all, "connection"); got == nil || len(got) != 0 {
		t.Errorf("empty filter: %v", got)
	}
}

func TestUserModel(t *testing.T) {
	r := &userResource{}
	open := &telescopev1.User{Username: "alice", Active: true, Provider: "local", Invite: &telescopev1.UserInvite{Code: "", Expired: false}}
	if m := r.model(open, types.StringValue("1"), "code"); m.InviteCode.ValueString() != "code" || m.ResetVersion.ValueString() != "1" {
		t.Errorf("open invite: %+v", m)
	}
	if m := r.model(open, types.StringUnknown(), ""); !m.InviteCode.IsNull() || !m.ResetVersion.IsNull() {
		t.Errorf("open invite without a code: %+v", m)
	}
	expired := &telescopev1.User{Username: "alice", Invite: &telescopev1.UserInvite{Expired: true}}
	if m := r.model(expired, types.StringNull(), "code"); !m.InviteCode.IsNull() || !m.InviteExpireTime.IsNull() {
		t.Errorf("expired invite: %+v", m)
	}
	signedIn := &telescopev1.User{Username: "alice"}
	if m := r.model(signedIn, types.StringNull(), "code"); !m.InviteCode.IsNull() {
		t.Errorf("signed in: %+v", m)
	}
}

func TestInviteReplaced(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 600000000, time.UTC)
	invite := func(at time.Time, expired bool) *telescopev1.User {
		return &telescopev1.User{Username: "alice", Invite: &telescopev1.UserInvite{ExpireTime: timestamppb.New(at), Expired: expired}}
	}
	for name, c := range map[string]struct {
		code, expires string
		out           *telescopev1.User
		want          bool
	}{
		"same time":                     {"code", "2026-01-02T03:04:05.6Z", invite(at, false), false},
		"same moment in another format": {"code", "2026-01-02T05:04:05.600000+02:00", invite(at, false), false},
		"same invite expired":           {"code", "2026-01-02T03:04:05.6Z", invite(at, true), false},
		"new invite":                    {"code", "2026-01-02T03:04:05.6Z", invite(at.Add(time.Microsecond), false), true},
		"new invite expired too":        {"code", "2026-01-02T03:04:05.6Z", invite(at.Add(time.Hour), true), true},
		"signed in":                     {"code", "2026-01-02T03:04:05.6Z", &telescopev1.User{Username: "alice"}, false},
		"no code in the state":          {"", "2026-01-02T03:04:05.6Z", invite(at.Add(time.Hour), false), false},
	} {
		state := userModel{InviteCode: types.StringValue(c.code), InviteExpireTime: shared.NewTime(c.expires)}
		if got := inviteReplaced(state, c.out); got != c.want {
			t.Errorf("%s: %t", name, got)
		}
	}
}
