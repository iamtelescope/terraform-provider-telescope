package views

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"
)

func TestSameTimePoint(t *testing.T) {
	same := [][2]string{
		{"now-15m", "now-15m"},
		{"2025-01-01T10:00:00+02:00", "2025-01-01T08:00:00Z"},
		{"2025-01-01T08:00:00.000Z", "2025-01-01T08:00:00Z"},
		{"2025-01-01T08:00:00.1234Z", "2025-01-01T08:00:00.123Z"},
	}
	for _, c := range same {
		if !sameTimePoint(c[0], c[1]) {
			t.Errorf("%q and %q are the same moment", c[0], c[1])
		}
	}
	differ := [][2]string{
		{"now-15m", "now-1h"},
		{"2025-01-01T08:00:00Z", "2025-01-01T08:00:01Z"},
		{"now", "2025-01-01T08:00:00Z"},
	}
	for _, c := range differ {
		if sameTimePoint(c[0], c[1]) {
			t.Errorf("%q and %q differ", c[0], c[1])
		}
	}
}

func TestValidTimePoint(t *testing.T) {
	for _, ok := range []string{"now", "now-15m", "now-7d", "2025-01-01T08:00:00Z", "2025-01-01T08:00:00.5+02:00"} {
		if !validTimePoint(ok) {
			t.Errorf("%q is valid", ok)
		}
	}
	for _, bad := range []string{"", "now-15", "now+1h", "yesterday", "2025-01-01", "now-1w"} {
		if validTimePoint(bad) {
			t.Errorf("%q is not valid", bad)
		}
	}
}

func TestAttributeOf(t *testing.T) {
	cases := map[string]string{
		"query":          "query",
		"columns":        "columns",
		"query.columns":  "columns",
		"group_column":   "graph_group_column",
		"raw_query":      "raw_query",
		"columns.0.name": "columns",
		"something_else": "query",
	}
	for field, want := range cases {
		if got := attributeOf(field); got != want {
			t.Errorf("%q: got %q, want %q", field, got, want)
		}
	}
}

func TestReportSplitsErrorsAndWarnings(t *testing.T) {
	var diags diag.Diagnostics
	report([]*telescopev1.QueryDiagnostic{
		{Field: "query", Message: "unknown column x", Severity: telescopev1.QueryDiagnosticSeverity_QUERY_DIAGNOSTIC_SEVERITY_ERROR, Range: &telescopev1.TextRange{Start: 0, End: 1}},
		{Field: "columns", Message: "slow", Severity: telescopev1.QueryDiagnosticSeverity_QUERY_DIAGNOSTIC_SEVERITY_WARNING},
	}, false, &diags)
	if diags.ErrorsCount() != 1 || diags.WarningsCount() != 1 {
		t.Fatalf("got %v", diags)
	}
}

func TestModelRoundTrip(t *testing.T) {
	ctx := context.Background()
	cols, group, show := "body", "level", true
	out := &telescopev1.SavedView{
		Slug: "errors", Name: "Errors", Scope: telescopev1.SavedViewScope_SAVED_VIEW_SCOPE_SOURCE,
		Columns: &cols, Query: "level = error", Start: "now-1h", End: "2025-01-01T08:00:00Z",
		Limit: 50, GraphGroupColumn: &group, ShowGraph: &show,
		ContextColumns: map[string]string{"pod": "api"},
		Owner:          "alice",
	}
	var diags diag.Diagnostics
	m := modelOf(ctx, "logs", out, &diags)
	if m.ID.ValueString() != "logs/errors" || m.Scope.ValueString() != "source" || m.Start.ValueString() != "now-1h" {
		t.Fatalf("model: %+v", m)
	}
	back := toProto(ctx, m, &diags)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if back.GetScope() != out.GetScope() || back.GetColumns() != cols || back.GetGraphGroupColumn() != group || !back.GetShowGraph() ||
		back.GetContextColumns()["pod"] != "api" || back.GetEnd() != out.GetEnd() || back.GetLimit() != 50 {
		t.Fatalf("round trip: %+v", back)
	}

	empty := modelOf(ctx, "logs", &telescopev1.SavedView{Slug: "x", Scope: telescopev1.SavedViewScope_SAVED_VIEW_SCOPE_PERSONAL}, &diags)
	if !empty.Columns.IsNull() || !empty.Start.IsNull() || !empty.ContextColumns.IsNull() || !empty.ShowGraph.IsNull() {
		t.Fatalf("unset values must be null: %+v", empty)
	}
	if empty.Description != types.StringValue("") || empty.Limit.ValueInt64() != 0 {
		t.Fatalf("defaults: %+v", empty)
	}
	p := toProto(ctx, empty, &diags)
	if p.Columns != nil || p.ShowGraph != nil || p.ContextColumns != nil {
		t.Fatalf("null values must not be sent: %+v", p)
	}
}
