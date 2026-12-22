package sources

import (
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

const (
	minGraphWindow = time.Minute
	maxGraphWindow = 366 * 24 * time.Hour
)

type problem struct {
	path    path.Path
	summary string
	detail  string
}

func known(v types.String) (string, bool) {
	if v.IsUnknown() {
		return "", false
	}
	return v.ValueString(), true
}

func validateSource(m sourceModel) []problem {
	var out []problem
	kind := m.kind()
	if kind == "" {
		return nil
	}
	t, typeKnown := known(m.Type)
	if typeKnown && t == "" {
		t = typeLogs
	}
	if typeKnown && t == typeGeneric && (kind == kindDocker || kind == kindKubernetes) {
		out = append(out, problem{path.Root("type"), "Wrong type", "A source of the type generic is only for clickhouse and starrocks, not for " + kind + "."})
	}
	switch kind {
	case kindClickHouse, kindStarRocks:
		out = append(out, validateSQL(kind, m.sql(), t, typeKnown)...)
	case kindDocker:
		out = append(out, validateRules(path.Root(kind).AtName("severity_rules"), m.Docker.SeverityRules)...)
	case kindKubernetes:
		out = append(out, validateRules(path.Root(kind).AtName("severity_rules"), m.Kubernetes.SeverityRules)...)
	}
	return out
}

var timeoutSettings = map[string]string{kindClickHouse: "max_execution_time", kindStarRocks: "query_timeout"}

func validateSQL(kind string, s *sqlModel, sourceType string, typeKnown bool) []problem {
	var out []problem
	root := path.Root(kind)
	columnsKnown := s.Columns != nil
	has := func(name string) bool {
		_, ok := s.Columns[name]
		return ok
	}
	mustExist := func(p path.Path, v types.String, what string) {
		name, ok := known(v)
		if !ok || name == "" || !columnsKnown || has(name) {
			return
		}
		out = append(out, problem{p, "Unknown column", fmt.Sprintf("The %s %q is not in columns.", what, name)})
	}

	timeColumn, timeKnown := known(s.TimeColumn)
	dateColumn, _ := known(s.DateColumn)
	if typeKnown && sourceType == typeLogs && timeKnown && timeColumn == "" {
		out = append(out, problem{root.AtName("time_column"), "No time column", "A source of the type logs needs time_column."})
	}
	if typeKnown && sourceType == typeGeneric {
		if v, ok := known(s.SeverityColumn); ok && v != "" {
			out = append(out, problem{root.AtName("severity_column"), "Severity on a generic source", "A source of the type generic has no severity; remove severity_column."})
		}
		if len(s.Scope) > 0 {
			out = append(out, problem{root.AtName("scope"), "Scope on a generic source", "Scope is only for a source of the type logs."})
		}
	}
	mustExist(root.AtName("time_column"), s.TimeColumn, "time column")
	mustExist(root.AtName("date_column"), s.DateColumn, "date column")
	mustExist(root.AtName("severity_column"), s.SeverityColumn, "severity column")

	if shared.Known(s.DefaultChosenColumns) {
		for i, e := range s.DefaultChosenColumns.Elements() {
			if v, ok := e.(types.String); ok {
				mustExist(root.AtName("default_chosen_columns").AtListIndex(i), v, "column")
			}
		}
	}

	if timeKnown && timeColumn != "" {
		if c, ok := s.Columns[timeColumn]; ok && c.Facet.ValueBool() {
			out = append(out, problem{root.AtName("columns").AtMapKey(timeColumn).AtName("facet"), "The time column as a facet", "The time column cannot be a facet."})
		}
	}

	seen := map[string]bool{}
	unknownBefore := false
	for i, f := range s.Scope {
		p := root.AtName("scope").AtListIndex(i)
		col, ok := known(f.Column)
		if ok {
			mustExist(p.AtName("column"), f.Column, "scope column")
			if col != "" && (col == timeColumn || col == dateColumn) {
				out = append(out, problem{p.AtName("column"), "Wrong scope column", "The time or the date column cannot be a scope field."})
			}
			if seen[col] {
				out = append(out, problem{p.AtName("column"), "Scope column twice", fmt.Sprintf("The column %q is in scope more than once.", col)})
			}
		}
		if dep, ok := known(f.DependsOn); ok && dep != "" && !seen[dep] && !unknownBefore {
			out = append(out, problem{p.AtName("depends_on"), "Wrong depends_on", fmt.Sprintf("depends_on must name an earlier scope field, and %q is not one.", dep)})
		}
		if ok {
			seen[col] = true
		} else {
			unknownBefore = true
		}
		if shared.Known(f.AllowOtherValues) && f.AllowOtherValues.ValueBool() && f.List.IsNull() && f.Source == nil {
			out = append(out, problem{p.AtName("allow_other_values"), "Nothing to allow other values to", "allow_other_values needs list or source."})
		}
	}

	if shared.Known(s.GraphWindow) {
		if d, err := time.ParseDuration(s.GraphWindow.ValueString()); err == nil {
			if d%time.Second != 0 || d < minGraphWindow || d > maxGraphWindow {
				out = append(out, problem{root.AtName("graph_window"), "Wrong graph window", "graph_window must be whole seconds from 1m to 366 days."})
			}
		}
	}

	if settings, ok := known(s.Settings); ok {
		name := timeoutSettings[kind]
		if regexp.MustCompile(`(?i)(^|[\s,])` + regexp.QuoteMeta(name) + `\s*=`).MatchString(settings) {
			out = append(out, problem{root.AtName("settings"), "Timeout in settings", "settings must not set " + name + ": the query timeout comes from the guardrails of the source."})
		}
	}
	return out
}

func validateRules(root path.Path, r *severityRulesModel) []problem {
	if r == nil {
		return nil
	}
	var out []problem
	for i, e := range r.Extract {
		p := root.AtName("extract").AtListIndex(i)
		t, ok := known(e.Type)
		if !ok {
			continue
		}
		switch t {
		case "regex":
			pattern, known := known(e.Pattern)
			if !known {
				continue
			}
			if pattern == "" {
				out = append(out, problem{p.AtName("pattern"), "No pattern", "A regex rule needs pattern."})
			} else if _, err := regexp.Compile(pattern); err != nil {
				out = append(out, problem{p.AtName("pattern"), "Wrong pattern", err.Error()})
			}
		case "json":
			if e.Path.IsNull() {
				out = append(out, problem{p.AtName("path"), "No path", "A json rule needs path."})
			}
		}
	}
	for i, m := range r.Remap {
		if pattern, ok := known(m.Pattern); ok {
			if _, err := regexp.Compile(pattern); err != nil {
				out = append(out, problem{root.AtName("remap").AtListIndex(i).AtName("pattern"), "Wrong pattern", err.Error()})
			}
		}
	}
	return out
}
