package sources

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"google.golang.org/protobuf/types/known/durationpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

func strList(values ...string) types.List {
	return staticStringList(values)
}

func strMap(t *testing.T, values map[string]string) types.Map {
	t.Helper()
	elems := map[string]attr.Value{}
	for k, v := range values {
		elems[k] = types.StringValue(v)
	}
	m, d := types.MapValue(types.StringType, elems)
	if d.HasError() {
		t.Fatal(d)
	}
	return m
}

func column(typ string) columnModel {
	return columnModel{
		DisplayName: types.StringValue(""), Type: types.StringValue(typ), Description: types.StringValue(""),
		Autocomplete: types.BoolValue(false), Suggest: types.BoolValue(false), JSONString: types.BoolValue(false),
		GroupBy: types.BoolValue(false), Facet: types.BoolValue(false), Values: strList(),
	}
}

func clickhouseSource() sourceModel {
	return sourceModel{
		Slug: types.StringValue("logs"), Name: types.StringValue("Logs"), Description: types.StringValue(""),
		Connection: types.StringValue("ch"), Type: types.StringValue(typeLogs), ExecuteQueryOnOpen: types.BoolValue(true),
		ClickHouse: &clickhouseModel{
			Database: types.StringValue("db"), Table: types.StringValue("t"), Settings: types.StringValue(""),
			OrderBy: types.StringValue(""), RowFilter: types.StringValue("tenant_id = 10"), TimeColumn: types.StringValue("ts"), DateColumn: types.StringValue("d"),
			SeverityColumn: types.StringValue("level"),
			Columns: map[string]columnModel{
				"ts": column("DateTime64(3)"), "d": column("Date"), "level": column("String"), "body": column("String"), "host": column("String"),
			},
			DefaultChosenColumns: strList("level", "body"),
			Scope: []scopeModel{{
				Column: types.StringValue("host"), Required: types.BoolValue(true), DependsOn: types.StringValue(""),
				AllowOtherValues: types.BoolValue(false), List: strList("a", "b"),
			}},
			GraphWindow:          shared.NewDuration("1h"),
			GraphParallelQueries: types.Int64Value(4),
		},
	}
}

func TestSchemasAreValid(t *testing.T) {
	ctx := context.Background()
	if d := resourceSchema().ValidateImplementation(ctx); d.HasError() {
		t.Fatal(d)
	}
	resp := &datasource.SchemaResponse{}
	NewSourceDataSource().Schema(ctx, datasource.SchemaRequest{}, resp)
	if d := resp.Schema.ValidateImplementation(ctx); d.HasError() {
		t.Fatal(d)
	}
}

func TestClickHouseRoundTrip(t *testing.T) {
	ctx := context.Background()
	var diags diag.Diagnostics
	in := clickhouseSource()
	p := toProto(ctx, in, &diags)
	if diags.HasError() {
		t.Fatal(diags)
	}
	ch := p.GetClickhouse()
	if got := len(ch.GetColumns()); got != 5 {
		t.Fatalf("columns = %d", got)
	}
	if ch.GetColumns()[0].GetName() != "body" {
		t.Fatalf("columns are not sorted: %v", ch.GetColumns()[0].GetName())
	}
	if ch.GetGraphWindow().AsDuration().String() != "1h0m0s" {
		t.Fatalf("graph window = %v", ch.GetGraphWindow())
	}
	if p.GetType() != telescopev1.SourceType_SOURCE_TYPE_LOGS {
		t.Fatalf("type = %v", p.GetType())
	}
	p.Uid, p.Etag, p.Kind = "u", "e", telescopev1.ConnectionKind_CONNECTION_KIND_CLICKHOUSE
	out := fromProto(ctx, p, &in, &diags)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if !out.ClickHouse.GraphWindow.Equal(shared.NewDuration("1h")) {
		t.Fatalf("graph window = %v", out.ClickHouse.GraphWindow)
	}
	if !out.ClickHouse.Scope[0].List.Equal(strList("a", "b")) || out.ClickHouse.Scope[0].Source != nil {
		t.Fatalf("scope = %+v", out.ClickHouse.Scope[0])
	}
	if !out.ClickHouse.Columns["ts"].Values.Equal(strList()) {
		t.Fatalf("values = %v", out.ClickHouse.Columns["ts"].Values)
	}
	if ch.GetRowFilter() != "tenant_id = 10" || out.ClickHouse.RowFilter.ValueString() != "tenant_id = 10" {
		t.Fatalf("row filter: sent %q, read %v", ch.GetRowFilter(), out.ClickHouse.RowFilter)
	}
	if out.Type.ValueString() != typeLogs || out.ID.ValueString() != "logs" {
		t.Fatalf("type %v id %v", out.Type, out.ID)
	}
}

func TestRowFilterRoundTripOfOtherKinds(t *testing.T) {
	ctx := context.Background()
	var diags diag.Diagnostics
	filter := types.StringValue("body = 1")
	starrocks := clickhouseSource()
	sql := starrocks.ClickHouse.sql()
	sql.RowFilter = filter
	starrocks.ClickHouse, starrocks.StarRocks = nil, sql.starrocks()
	if p := toProto(ctx, starrocks, &diags); p.GetStarrocks().GetRowFilter() != "body = 1" || !fromProto(ctx, p, nil, &diags).StarRocks.RowFilter.Equal(filter) {
		t.Errorf("starrocks: sent %q", p.GetStarrocks().GetRowFilter())
	}
	if p := toProto(ctx, sourceModel{Docker: &dockerModel{RowFilter: filter}}, &diags); p.GetDocker().GetRowFilter() != "body = 1" || !fromProto(ctx, p, nil, &diags).Docker.RowFilter.Equal(filter) {
		t.Errorf("docker: sent %q", p.GetDocker().GetRowFilter())
	}
	if p := toProto(ctx, sourceModel{Kubernetes: &kubernetesModel{RowFilter: filter}}, &diags); p.GetKubernetes().GetRowFilter() != "body = 1" || !fromProto(ctx, p, nil, &diags).Kubernetes.RowFilter.Equal(filter) {
		t.Errorf("kubernetes: sent %q", p.GetKubernetes().GetRowFilter())
	}
	if diags.HasError() {
		t.Fatal(diags)
	}
}

func TestConnectionKeptWhenHidden(t *testing.T) {
	ctx := context.Background()
	var diags diag.Diagnostics
	prior := clickhouseSource()
	out := fromProto(ctx, &telescopev1.Source{Slug: "logs", Type: telescopev1.SourceType_SOURCE_TYPE_LOGS}, &prior, &diags)
	if out.Connection.ValueString() != "ch" {
		t.Fatalf("connection = %v", out.Connection)
	}
}

func TestGraphWindowNullWhenUnset(t *testing.T) {
	var diags diag.Diagnostics
	out := fromProto(context.Background(), &telescopev1.Source{Config: &telescopev1.Source_Clickhouse{Clickhouse: &telescopev1.ClickHouseSource{}}}, nil, &diags)
	if !out.ClickHouse.GraphWindow.IsNull() {
		t.Fatalf("graph window = %v", out.ClickHouse.GraphWindow)
	}
	out = fromProto(context.Background(), &telescopev1.Source{Config: &telescopev1.Source_Clickhouse{Clickhouse: &telescopev1.ClickHouseSource{GraphWindow: durationpb.New(90e9)}}}, nil, &diags)
	if out.ClickHouse.GraphWindow.ValueString() != "90s" {
		t.Fatalf("graph window = %v", out.ClickHouse.GraphWindow)
	}
}

func TestDescriptionsKeepOnlyConfiguredKeys(t *testing.T) {
	ctx := context.Background()
	var diags diag.Diagnostics
	got := map[string]string{"body": "mine", "time": "built in", "pod": "built in"}
	if v := descriptionsFromProto(ctx, got, types.MapNull(types.StringType), &diags); !v.IsNull() {
		t.Fatalf("not configured: %v", v)
	}
	v := descriptionsFromProto(ctx, got, strMap(t, map[string]string{"body": "old"}), &diags)
	if !v.Equal(strMap(t, map[string]string{"body": "mine"})) {
		t.Fatalf("configured: %v", v)
	}
}

func TestSeverityRulesShape(t *testing.T) {
	ctx := context.Background()
	var diags diag.Diagnostics
	empty := &telescopev1.SeverityRules{}
	if severityRulesFromProto(ctx, nil, false, &diags) != nil || severityRulesFromProto(ctx, empty, false, &diags) != nil {
		t.Fatal("empty rules must stay null when not configured")
	}
	r := severityRulesFromProto(ctx, nil, true, &diags)
	if r == nil || len(r.Extract) != 0 || len(r.Remap) != 0 {
		t.Fatalf("configured empty rules = %+v", r)
	}
	r = severityRulesFromProto(ctx, &telescopev1.SeverityRules{Extract: []*telescopev1.SeverityExtractRule{
		{Type: telescopev1.SeverityExtractRuleType_SEVERITY_EXTRACT_RULE_TYPE_REGEX, Pattern: "(\\w+)", Group: 1},
	}}, false, &diags)
	if r == nil || r.Extract[0].Type.ValueString() != "regex" || !r.Extract[0].Path.IsNull() {
		t.Fatalf("outside rules = %+v", r)
	}
	back := severityRulesToProto(ctx, r, &diags)
	if back.GetExtract()[0].GetType() != telescopev1.SeverityExtractRuleType_SEVERITY_EXTRACT_RULE_TYPE_REGEX {
		t.Fatalf("type = %v", back.GetExtract()[0].GetType())
	}
}

func TestScopeSourceLetterCase(t *testing.T) {
	ctx := context.Background()
	var diags diag.Diagnostics
	in := []scopeModel{{
		Column: types.StringValue("svc"), Required: types.BoolValue(false), DependsOn: types.StringValue(""),
		AllowOtherValues: types.BoolValue(true), List: types.ListNull(types.StringType),
		Source: &scopeSourceModel{Source: types.StringValue("other"), Column: types.StringValue("name"), Filter: types.StringValue(""), LetterCase: types.StringValue("upper")},
	}}
	p := scopeToProto(ctx, in, &diags)
	if p[0].GetSource().GetLetterCase() != telescopev1.ScopeValueCase_SCOPE_VALUE_CASE_UPPER {
		t.Fatalf("case = %v", p[0].GetSource().GetLetterCase())
	}
	out := scopeFromProto(ctx, p, &diags)
	if out[0].Source.LetterCase.ValueString() != "upper" || !out[0].List.IsNull() {
		t.Fatalf("scope = %+v", out[0])
	}
	p[0].GetSource().LetterCase = telescopev1.ScopeValueCase_SCOPE_VALUE_CASE_UNSPECIFIED
	if got := scopeFromProto(ctx, p, &diags)[0].Source.LetterCase.ValueString(); got != "" {
		t.Fatalf("unspecified case = %q", got)
	}
}

func TestUpdatePaths(t *testing.T) {
	got := updatePaths(kindDocker)
	want := []string{"name", "description", "connection", "execute_query_on_open", "manager", "docker.row_filter", "docker.default_chosen_columns", "docker.severity_rules", "docker.column_descriptions"}
	if len(got) != len(want) {
		t.Fatalf("paths = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("paths = %v", got)
		}
	}
	for _, p := range updatePaths(kindStarRocks) {
		if p == "starrocks.catalog" {
			return
		}
	}
	t.Fatal("starrocks.catalog is not in the mask")
}

func TestKindAttributesMatchMask(t *testing.T) {
	s := resourceSchema()
	for _, kind := range kinds {
		attrs := s.Attributes[kind].(schema.SingleNestedAttribute).Attributes
		if len(attrs) != len(kindPaths[kind]) {
			t.Fatalf("%s: %d attributes, %d mask paths", kind, len(attrs), len(kindPaths[kind]))
		}
		for _, p := range kindPaths[kind] {
			if _, ok := attrs[p]; !ok {
				t.Fatalf("%s: mask path %s is not an attribute", kind, p)
			}
		}
	}
}

func TestModelsFitSchemas(t *testing.T) {
	ctx := context.Background()
	s := resourceSchema()
	models := map[string]sourceModel{"clickhouse": clickhouseSource()}
	docker := clickhouseSource()
	docker.ClickHouse = nil
	docker.Docker = &dockerModel{
		DefaultChosenColumns: strList("body"),
		SeverityRules:        &severityRulesModel{Extract: []extractModel{}, Remap: []remapModel{}},
		ColumnDescriptions:   types.MapNull(types.StringType),
	}
	models["docker"] = docker
	k8s := clickhouseSource()
	k8s.ClickHouse = nil
	k8s.Kubernetes = &kubernetesModel{DefaultChosenColumns: strList("pod"), ColumnDescriptions: types.MapNull(types.StringType)}
	models["kubernetes"] = k8s
	sr := clickhouseSource()
	srs := sr.ClickHouse.sql()
	srs.Catalog = types.StringValue("c")
	sr.ClickHouse, sr.StarRocks = nil, srs.starrocks()
	models["starrocks"] = sr
	for name, m := range models {
		state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
		if d := state.Set(ctx, &m); d.HasError() {
			t.Fatalf("%s: set: %v", name, d)
		}
		var back sourceModel
		if d := state.Get(ctx, &back); d.HasError() {
			t.Fatalf("%s: get: %v", name, d)
		}
		if back.kind() != name {
			t.Fatalf("%s: kind %q", name, back.kind())
		}
	}
	resp := &datasource.SchemaResponse{}
	NewSourceDataSource().Schema(ctx, datasource.SchemaRequest{}, resp)
	ds := tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(resp.Schema.Type().TerraformType(ctx), nil)}
	dm := sourceDataModel{DefaultChosenColumns: strList(), Columns: []dataColumnModel{{Values: strList()}}}
	if d := ds.Set(ctx, &dm); d.HasError() {
		t.Fatalf("data source: %v", d)
	}
}

func TestOwnLabel(t *testing.T) {
	data := &shared.Data{ManagedBy: "terraform"}
	if !data.Owns(types.StringValue("terraform")) {
		t.Fatal("own label not recognised")
	}
	if data.Owns(types.StringValue("pulumi")) || data.Owns(types.StringValue("")) || (*shared.Data)(nil).Owns(types.StringValue("terraform")) {
		t.Fatal("foreign label treated as own")
	}
}
