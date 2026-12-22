package limits

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/types/known/durationpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

func TestSchemasAreValid(t *testing.T) {
	ctx := context.Background()
	for _, f := range Resources() {
		var resp resource.SchemaResponse
		f().Schema(ctx, resource.SchemaRequest{}, &resp)
		resp.Diagnostics.Append(resp.Schema.ValidateImplementation(ctx)...)
		if resp.Diagnostics.HasError() {
			t.Errorf("resource schema: %v", resp.Diagnostics)
		}
	}
	for _, f := range DataSources() {
		var resp datasource.SchemaResponse
		f().Schema(ctx, datasource.SchemaRequest{}, &resp)
		resp.Diagnostics.Append(resp.Schema.ValidateImplementation(ctx)...)
		if resp.Diagnostics.HasError() {
			t.Errorf("data source schema: %v", resp.Diagnostics)
		}
	}
}

func TestRateRoundTrip(t *testing.T) {
	var diags diag.Diagnostics
	in := &rateModel{Requests: types.Int64Value(10), Period: shared.NewDuration("60s")}
	p := rateToProto(in, path.Root("rate"), &diags)
	if diags.HasError() || p.GetRequests() != 10 || p.GetPeriod().AsDuration() != time.Minute {
		t.Fatalf("rateToProto = %v, %v", p, diags)
	}
	back := rateFromProto(p)
	if back.Period.ValueString() != "1m" || !sameValue(in, back) {
		t.Fatalf("rateFromProto = %+v", back)
	}
}

func TestRateWithNoLimitHasNoPeriod(t *testing.T) {
	var diags diag.Diagnostics
	p := rateToProto(&rateModel{Requests: types.Int64Value(0), Period: shared.NullDuration()}, path.Root("rate"), &diags)
	if p.GetPeriod() != nil || p.GetRequests() != 0 {
		t.Fatalf("rateToProto = %v", p)
	}
	back := rateFromProto(&telescopev1.RateLimit{})
	if back.Requests.ValueInt64() != 0 || !back.Period.IsNull() {
		t.Fatalf("rateFromProto = %+v", back)
	}
	if rateFromProto(nil) != nil || rateToProto(nil, path.Root("rate"), &diags) != nil {
		t.Fatal("a missing rate must stay missing")
	}
}

func TestCheckRate(t *testing.T) {
	cases := []struct {
		name    string
		rate    *rateModel
		wantErr bool
	}{
		{"none", nil, false},
		{"no limit", &rateModel{Requests: types.Int64Value(0), Period: shared.NullDuration()}, false},
		{"no limit with period", &rateModel{Requests: types.Int64Value(0), Period: shared.NewDuration("1m")}, true},
		{"limit", &rateModel{Requests: types.Int64Value(5), Period: shared.NewDuration("1m")}, false},
		{"limit without period", &rateModel{Requests: types.Int64Value(5), Period: shared.NullDuration()}, true},
		{"unknown", &rateModel{Requests: types.Int64Unknown(), Period: shared.NullDuration()}, false},
	}
	for _, c := range cases {
		var diags diag.Diagnostics
		checkRate(c.rate, path.Root("rate"), &diags)
		if diags.HasError() != c.wantErr {
			t.Errorf("%s: errors = %v", c.name, diags)
		}
	}
}

func TestInt32Conversion(t *testing.T) {
	if int32Ptr(types.Int64Null()) != nil || int32Ptr(types.Int64Unknown()) != nil {
		t.Fatal("null and unknown must give nil")
	}
	if v := int32Ptr(types.Int64Value(7)); v == nil || *v != 7 {
		t.Fatalf("int32Ptr(7) = %v", v)
	}
	if !int64Of(nil).IsNull() {
		t.Fatal("nil must give null")
	}
	n := int32(0)
	if got := int64Of(&n); got.IsNull() || got.ValueInt64() != 0 {
		t.Fatalf("int64Of(0) = %v", got)
	}
}

func TestChanges(t *testing.T) {
	got := changes([]change{
		{"timeout", shared.NewDuration("1m"), shared.NewDuration("60s")},
		{"max_concurrent", types.Int64Null(), types.Int64Value(5)},
		{"max_streams", types.Int64Value(3), types.Int64Null()},
		{"rate", &rateModel{Requests: types.Int64Value(5), Period: shared.NewDuration("1m")}, &rateModel{Requests: types.Int64Value(5), Period: shared.NewDuration("60s")}},
		{"rate_per_user", (*rateModel)(nil), &rateModel{Requests: types.Int64Value(2), Period: shared.NewDuration("1h")}},
		{"mcp_access", types.StringValue("off"), types.StringValue("everyone")},
		{"max_time_range", shared.NullDuration(), shared.NullDuration()},
	})
	want := []string{
		"max_concurrent: none -> 5",
		"max_streams: 3 -> none",
		"mcp_access: off -> everyone",
		"rate_per_user: none -> 2 per 1h",
	}
	if len(got) != len(want) {
		t.Fatalf("changes = %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("changes = %q, want %q", got, want)
		}
	}
}

func TestUnknownIsAChange(t *testing.T) {
	got := changes([]change{{"max_concurrent", types.Int64Value(1), types.Int64Unknown()}})
	if len(got) != 1 || got[0] != "max_concurrent: 1 -> (known after apply)" {
		t.Fatalf("changes = %q", got)
	}
}

func TestWarnTakeover(t *testing.T) {
	var diags diag.Diagnostics
	warnTakeover(&diags, "system settings", nil)
	if len(diags) != 0 {
		t.Fatal("no change must give no warning")
	}
	warnTakeover(&diags, "system settings", []string{"mcp_access: off -> everyone"})
	if diags.WarningsCount() != 1 {
		t.Fatalf("diags = %v", diags)
	}
}

func TestParseScopeID(t *testing.T) {
	r, err := parseScopeID("source/logs")
	if err != nil || r.GetKind() != telescopev1.ResourceKind_RESOURCE_KIND_SOURCE || r.GetName() != "logs" {
		t.Fatalf("parseScopeID = %v, %v", r, err)
	}
	for _, bad := range []string{"", "source", "source/", "global/x", "source/a/b"} {
		if _, err := parseScopeID(bad); err == nil {
			t.Errorf("parseScopeID(%q) must fail", bad)
		}
	}
}

func TestParseSubjectID(t *testing.T) {
	s, err := parseSubjectID("service_account/ci")
	if err != nil || s.GetKind() != telescopev1.SubjectKind_SUBJECT_KIND_SERVICE_ACCOUNT || s.GetName() != "ci" {
		t.Fatalf("parseSubjectID = %v, %v", s, err)
	}
	for _, bad := range []string{"user", "group/x", "/x", "user/"} {
		if _, err := parseSubjectID(bad); err == nil {
			t.Errorf("parseSubjectID(%q) must fail", bad)
		}
	}
}

func TestParseOverrideID(t *testing.T) {
	r, s, err := parseOverrideID("connection/ch/user/alice")
	if err != nil || r.GetKind() != telescopev1.ResourceKind_RESOURCE_KIND_CONNECTION || r.GetName() != "ch" ||
		s.GetKind() != telescopev1.SubjectKind_SUBJECT_KIND_USER || s.GetName() != "alice" {
		t.Fatalf("parseOverrideID = %v, %v, %v", r, s, err)
	}
	if _, s, err := parseOverrideID("connection/ch/user/corp/alice"); err != nil || s.GetName() != "corp/alice" {
		t.Fatalf("a username with a slash: %v, %v", s, err)
	}
	for _, bad := range []string{"connection/ch/user", "connection/ch/user/", "global/ch/user/a", "source/s/team/a"} {
		if _, _, err := parseOverrideID(bad); err == nil {
			t.Errorf("parseOverrideID(%q) must fail", bad)
		}
	}
}

func TestOverrideIDMatchesImportID(t *testing.T) {
	m := overrideFromProto(&telescopev1.GuardrailOverride{
		Resource: &telescopev1.Resource{Kind: telescopev1.ResourceKind_RESOURCE_KIND_SOURCE, Name: "logs"},
		Subject:  &telescopev1.Subject{Kind: telescopev1.SubjectKind_SUBJECT_KIND_SERVICE_ACCOUNT, Name: "ci"},
	})
	if m.ID.ValueString() != "source/logs/service_account/ci" || m.SubjectKind.ValueString() != "service_account" || m.SubjectName.ValueString() != "ci" || m.ResourceKind.ValueString() != "source" {
		t.Fatalf("model = %+v", m)
	}
}

func TestGuardrailsProtoRoundTrip(t *testing.T) {
	five, rows := int32(5), int32(100)
	in := &telescopev1.Guardrails{
		Resource:       &telescopev1.Resource{Kind: telescopev1.ResourceKind_RESOURCE_KIND_CONNECTION, Name: "ch"},
		MaxConcurrent:  &five,
		McpLogsMaxRows: &rows,
		Timeout:        durationpb.New(30 * time.Second),
		Rate:           &telescopev1.RateLimit{Requests: 10, Period: durationpb.New(time.Minute)},
	}
	m := guardrailsFromProto(in)
	if m.ID.ValueString() != "connection/ch" || m.ResourceKind.ValueString() != "connection" || m.ResourceName.ValueString() != "ch" || !m.MaxTimeRange.IsNull() || !m.MaxStreams.IsNull() {
		t.Fatalf("model = %+v", m)
	}
	var diags diag.Diagnostics
	out := guardrailsToProto(m, &diags)
	if diags.HasError() || out.GetMaxConcurrent() != 5 || out.MaxStreams != nil || out.GetTimeout().AsDuration() != 30*time.Second || out.GetRate().GetRequests() != 10 || out.GetResource().GetName() != "ch" {
		t.Fatalf("proto = %v, %v", out, diags)
	}
}
