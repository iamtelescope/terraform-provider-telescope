package sources

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

func paths(problems []problem) string {
	out := make([]string, 0, len(problems))
	for _, p := range problems {
		out = append(out, p.path.String())
	}
	return strings.Join(out, ",")
}

func TestValidateSource(t *testing.T) {
	cases := []struct {
		name   string
		change func(m *sourceModel)
		want   string
	}{
		{"valid", func(*sourceModel) {}, ""},
		{"generic docker", func(m *sourceModel) {
			m.ClickHouse = nil
			m.Docker = &dockerModel{DefaultChosenColumns: strList("body")}
			m.Type = types.StringValue(typeGeneric)
		}, "type"},
		{"generic kubernetes", func(m *sourceModel) {
			m.ClickHouse = nil
			m.Kubernetes = &kubernetesModel{}
			m.Type = types.StringValue(typeGeneric)
		}, "type"},
		{"generic with severity and scope", func(m *sourceModel) {
			m.Type = types.StringValue(typeGeneric)
		}, "clickhouse.severity_column,clickhouse.scope"},
		{"generic without time", func(m *sourceModel) {
			m.Type = types.StringValue(typeGeneric)
			m.ClickHouse.TimeColumn = types.StringValue("")
			m.ClickHouse.SeverityColumn = types.StringValue("")
			m.ClickHouse.Scope = nil
		}, ""},
		{"logs without time", func(m *sourceModel) {
			m.ClickHouse.TimeColumn = types.StringValue("")
		}, "clickhouse.time_column"},
		{"unknown type skips type checks", func(m *sourceModel) {
			m.Type = types.StringUnknown()
			m.ClickHouse.TimeColumn = types.StringValue("")
		}, ""},
		{"missing columns", func(m *sourceModel) {
			m.ClickHouse.DateColumn = types.StringValue("nope")
			m.ClickHouse.SeverityColumn = types.StringValue("lvl")
			m.ClickHouse.DefaultChosenColumns = strList("body", "msg")
		}, "clickhouse.date_column,clickhouse.severity_column,clickhouse.default_chosen_columns[1]"},
		{"unknown column value skips", func(m *sourceModel) {
			m.ClickHouse.SeverityColumn = types.StringUnknown()
		}, ""},
		{"time column as facet", func(m *sourceModel) {
			c := m.ClickHouse.Columns["ts"]
			c.Facet = types.BoolValue(true)
			m.ClickHouse.Columns["ts"] = c
		}, `clickhouse.columns["ts"].facet`},
		{"scope on time column", func(m *sourceModel) {
			m.ClickHouse.Scope[0].Column = types.StringValue("ts")
		}, "clickhouse.scope[0].column"},
		{"scope twice and bad depends_on", func(m *sourceModel) {
			second := m.ClickHouse.Scope[0]
			second.DependsOn = types.StringValue("body")
			m.ClickHouse.Scope = append(m.ClickHouse.Scope, second)
		}, "clickhouse.scope[1].column,clickhouse.scope[1].depends_on"},
		{"depends_on after an unknown column", func(m *sourceModel) {
			second := m.ClickHouse.Scope[0]
			second.DependsOn = types.StringValue("cluster")
			m.ClickHouse.Scope[0].Column = types.StringUnknown()
			m.ClickHouse.Scope = append(m.ClickHouse.Scope, second)
		}, ""},
		{"allow other with nothing", func(m *sourceModel) {
			m.ClickHouse.Scope[0].List = types.ListNull(types.StringType)
			m.ClickHouse.Scope[0].AllowOtherValues = types.BoolValue(true)
		}, "clickhouse.scope[0].allow_other_values"},
		{"short graph window", func(m *sourceModel) {
			m.ClickHouse.GraphWindow = shared.NewDuration("30s")
		}, "clickhouse.graph_window"},
		{"fractional graph window", func(m *sourceModel) {
			m.ClickHouse.GraphWindow = shared.NewDuration("90500ms")
		}, "clickhouse.graph_window"},
		{"timeout in settings", func(m *sourceModel) {
			m.ClickHouse.Settings = types.StringValue("max_threads=2, MAX_EXECUTION_TIME = 5")
		}, "clickhouse.settings"},
		{"bad severity rules", func(m *sourceModel) {
			m.ClickHouse = nil
			m.Docker = &dockerModel{SeverityRules: &severityRulesModel{
				Extract: []extractModel{
					{Type: types.StringValue("regex"), Pattern: types.StringValue("(")},
					{Type: types.StringValue("regex"), Pattern: types.StringValue("")},
					{Type: types.StringValue("json"), Path: types.ListNull(types.StringType)},
					{Type: types.StringValue("json"), Path: strList("level")},
				},
				Remap: []remapModel{{Pattern: types.StringValue("[")}},
			}}
		}, "docker.severity_rules.extract[0].pattern,docker.severity_rules.extract[1].pattern,docker.severity_rules.extract[2].path,docker.severity_rules.remap[0].pattern"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := clickhouseSource()
			tc.change(&m)
			if got := paths(validateSource(m)); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestValidateStarRocksSettings(t *testing.T) {
	m := clickhouseSource()
	s := m.ClickHouse.sql()
	s.Catalog = types.StringValue("default_catalog")
	s.Settings = types.StringValue("query_timeout=10")
	m.ClickHouse, m.StarRocks = nil, s.starrocks()
	if got := paths(validateSource(m)); got != "starrocks.settings" {
		t.Fatalf("got %q", got)
	}
}

func TestValidateNullMeansDefault(t *testing.T) {
	m := clickhouseSource()
	m.Type = types.StringNull()
	m.ClickHouse.TimeColumn = types.StringNull()
	if got := paths(validateSource(m)); got != "clickhouse.time_column" {
		t.Fatalf("got %q", got)
	}
}
