package sources

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

func sourceType(name string) telescopev1.SourceType {
	v, _ := shared.EnumValue(name, "SOURCE_TYPE_", telescopev1.SourceType_value)
	return telescopev1.SourceType(v)
}

func toProto(ctx context.Context, m sourceModel, diags *diag.Diagnostics) *telescopev1.Source {
	out := &telescopev1.Source{
		Slug:        m.Slug.ValueString(),
		Name:        m.Name.ValueString(),
		Description: m.Description.ValueString(),
		Connection:  m.Connection.ValueString(),
		Type:        sourceType(m.Type.ValueString()),
	}
	if shared.Known(m.ExecuteQueryOnOpen) {
		v := m.ExecuteQueryOnOpen.ValueBool()
		out.ExecuteQueryOnOpen = &v
	}
	switch {
	case m.ClickHouse != nil:
		s := m.ClickHouse.sql()
		out.Config = &telescopev1.Source_Clickhouse{Clickhouse: &telescopev1.ClickHouseSource{
			Database:             s.Database.ValueString(),
			Table:                s.Table.ValueString(),
			Settings:             s.Settings.ValueString(),
			OrderBy:              s.OrderBy.ValueString(),
			RowFilter:            s.RowFilter.ValueString(),
			TimeColumn:           s.TimeColumn.ValueString(),
			DateColumn:           s.DateColumn.ValueString(),
			SeverityColumn:       s.SeverityColumn.ValueString(),
			Columns:              columnsToProto(ctx, s.Columns, diags),
			DefaultChosenColumns: shared.StringList(ctx, s.DefaultChosenColumns, diags),
			Scope:                scopeToProto(ctx, s.Scope, diags),
			GraphWindow:          shared.DurationToProto(s.GraphWindow, path.Root(kindClickHouse).AtName("graph_window"), diags),
			GraphParallelQueries: int32(s.GraphParallelQueries.ValueInt64()),
		}}
	case m.StarRocks != nil:
		s := m.StarRocks.sql()
		out.Config = &telescopev1.Source_Starrocks{Starrocks: &telescopev1.StarRocksSource{
			Catalog:              s.Catalog.ValueString(),
			Database:             s.Database.ValueString(),
			Table:                s.Table.ValueString(),
			Settings:             s.Settings.ValueString(),
			OrderBy:              s.OrderBy.ValueString(),
			RowFilter:            s.RowFilter.ValueString(),
			TimeColumn:           s.TimeColumn.ValueString(),
			DateColumn:           s.DateColumn.ValueString(),
			SeverityColumn:       s.SeverityColumn.ValueString(),
			Columns:              columnsToProto(ctx, s.Columns, diags),
			DefaultChosenColumns: shared.StringList(ctx, s.DefaultChosenColumns, diags),
			Scope:                scopeToProto(ctx, s.Scope, diags),
			GraphWindow:          shared.DurationToProto(s.GraphWindow, path.Root(kindStarRocks).AtName("graph_window"), diags),
			GraphParallelQueries: int32(s.GraphParallelQueries.ValueInt64()),
		}}
	case m.Docker != nil:
		d := m.Docker
		out.Config = &telescopev1.Source_Docker{Docker: &telescopev1.DockerSource{
			RowFilter:            d.RowFilter.ValueString(),
			DefaultChosenColumns: shared.StringList(ctx, d.DefaultChosenColumns, diags),
			SeverityRules:        severityRulesToProto(ctx, d.SeverityRules, diags),
			ColumnDescriptions:   stringMap(ctx, d.ColumnDescriptions, diags),
		}}
	case m.Kubernetes != nil:
		k := m.Kubernetes
		out.Config = &telescopev1.Source_Kubernetes{Kubernetes: &telescopev1.KubernetesSource{
			Namespace:              k.Namespace.ValueString(),
			NamespaceLabelSelector: k.NamespaceLabelSelector.ValueString(),
			NamespaceFieldSelector: k.NamespaceFieldSelector.ValueString(),
			PodLabelSelector:       k.PodLabelSelector.ValueString(),
			PodFieldSelector:       k.PodFieldSelector.ValueString(),
			MaxStreams:             int32(k.MaxStreams.ValueInt64()),
			RowFilter:              k.RowFilter.ValueString(),
			DefaultChosenColumns:   shared.StringList(ctx, k.DefaultChosenColumns, diags),
			SeverityRules:          severityRulesToProto(ctx, k.SeverityRules, diags),
			ColumnDescriptions:     stringMap(ctx, k.ColumnDescriptions, diags),
		}}
	}
	return out
}

func stringMap(ctx context.Context, m types.Map, diags *diag.Diagnostics) map[string]string {
	if !shared.Known(m) {
		return map[string]string{}
	}
	out := map[string]string{}
	diags.Append(m.ElementsAs(ctx, &out, false)...)
	return out
}

func columnsToProto(ctx context.Context, cols map[string]columnModel, diags *diag.Diagnostics) []*telescopev1.Column {
	names := make([]string, 0, len(cols))
	for name := range cols {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]*telescopev1.Column, 0, len(cols))
	for _, name := range names {
		c := cols[name]
		out = append(out, &telescopev1.Column{
			Name:         name,
			DisplayName:  c.DisplayName.ValueString(),
			Type:         c.Type.ValueString(),
			Description:  c.Description.ValueString(),
			Autocomplete: c.Autocomplete.ValueBool(),
			Suggest:      c.Suggest.ValueBool(),
			JsonString:   c.JSONString.ValueBool(),
			GroupBy:      c.GroupBy.ValueBool(),
			Facet:        c.Facet.ValueBool(),
			Values:       shared.StringList(ctx, c.Values, diags),
		})
	}
	return out
}

func scopeToProto(ctx context.Context, scope []scopeModel, diags *diag.Diagnostics) []*telescopev1.ScopeField {
	out := make([]*telescopev1.ScopeField, 0, len(scope))
	for _, f := range scope {
		field := &telescopev1.ScopeField{
			Column:           f.Column.ValueString(),
			Required:         f.Required.ValueBool(),
			DependsOn:        f.DependsOn.ValueString(),
			AllowOtherValues: f.AllowOtherValues.ValueBool(),
		}
		switch {
		case shared.Known(f.List):
			field.Values = &telescopev1.ScopeField_List{List: &telescopev1.ScopeValueList{Values: shared.StringList(ctx, f.List, diags)}}
		case f.Source != nil:
			field.Values = &telescopev1.ScopeField_Source{Source: &telescopev1.ScopeValueSource{
				Source:     f.Source.Source.ValueString(),
				Column:     f.Source.Column.ValueString(),
				Filter:     f.Source.Filter.ValueString(),
				LetterCase: letterCase(f.Source.LetterCase.ValueString()),
			}}
		}
		out = append(out, field)
	}
	return out
}

func letterCase(name string) telescopev1.ScopeValueCase {
	v, _ := shared.EnumValue(name, "SCOPE_VALUE_CASE_", telescopev1.ScopeValueCase_value)
	return telescopev1.ScopeValueCase(v)
}

func severityRulesToProto(ctx context.Context, r *severityRulesModel, diags *diag.Diagnostics) *telescopev1.SeverityRules {
	if r == nil {
		return nil
	}
	out := &telescopev1.SeverityRules{}
	for _, e := range r.Extract {
		t, _ := shared.EnumValue(e.Type.ValueString(), "SEVERITY_EXTRACT_RULE_TYPE_", telescopev1.SeverityExtractRuleType_value)
		out.Extract = append(out.Extract, &telescopev1.SeverityExtractRule{
			Type:            telescopev1.SeverityExtractRuleType(t),
			Path:            shared.StringList(ctx, e.Path, diags),
			Pattern:         e.Pattern.ValueString(),
			Group:           int32(e.Group.ValueInt64()),
			CaseInsensitive: e.CaseInsensitive.ValueBool(),
		})
	}
	for _, m := range r.Remap {
		out.Remap = append(out.Remap, &telescopev1.SeverityRemapRule{
			Pattern:         m.Pattern.ValueString(),
			Value:           m.Value.ValueString(),
			CaseInsensitive: m.CaseInsensitive.ValueBool(),
		})
	}
	return out
}

func fromProto(ctx context.Context, in *telescopev1.Source, prior *sourceModel, diags *diag.Diagnostics) sourceModel {
	m := sourceModel{
		ID:                 types.StringValue(in.GetSlug()),
		Slug:               types.StringValue(in.GetSlug()),
		Name:               types.StringValue(in.GetName()),
		Description:        types.StringValue(in.GetDescription()),
		Connection:         types.StringValue(in.GetConnection()),
		Type:               types.StringValue(shared.EnumName(in.GetType().String(), "SOURCE_TYPE_")),
		ExecuteQueryOnOpen: types.BoolValue(in.GetExecuteQueryOnOpen()),
		ManagedBy:          shared.Manager(in.Manager),
	}
	if in.GetConnection() == "" && prior != nil {
		m.Connection = prior.Connection
	}
	if in.GetType() == telescopev1.SourceType_SOURCE_TYPE_UNSPECIFIED {
		m.Type = types.StringValue(typeLogs)
	}
	switch {
	case in.GetClickhouse() != nil:
		c := in.GetClickhouse()
		m.ClickHouse = (&sqlModel{
			Database:             types.StringValue(c.GetDatabase()),
			Table:                types.StringValue(c.GetTable()),
			Settings:             types.StringValue(c.GetSettings()),
			OrderBy:              types.StringValue(c.GetOrderBy()),
			RowFilter:            types.StringValue(c.GetRowFilter()),
			TimeColumn:           types.StringValue(c.GetTimeColumn()),
			DateColumn:           types.StringValue(c.GetDateColumn()),
			SeverityColumn:       types.StringValue(c.GetSeverityColumn()),
			Columns:              columnsFromProto(ctx, c.GetColumns(), diags),
			DefaultChosenColumns: shared.StringListValue(ctx, c.GetDefaultChosenColumns(), diags),
			Scope:                scopeFromProto(ctx, c.GetScope(), diags),
			GraphWindow:          shared.DurationFromProto(c.GetGraphWindow()),
			GraphParallelQueries: types.Int64Value(int64(c.GetGraphParallelQueries())),
		}).clickhouse()
	case in.GetStarrocks() != nil:
		c := in.GetStarrocks()
		m.StarRocks = (&sqlModel{
			Catalog:              types.StringValue(c.GetCatalog()),
			Database:             types.StringValue(c.GetDatabase()),
			Table:                types.StringValue(c.GetTable()),
			Settings:             types.StringValue(c.GetSettings()),
			OrderBy:              types.StringValue(c.GetOrderBy()),
			RowFilter:            types.StringValue(c.GetRowFilter()),
			TimeColumn:           types.StringValue(c.GetTimeColumn()),
			DateColumn:           types.StringValue(c.GetDateColumn()),
			SeverityColumn:       types.StringValue(c.GetSeverityColumn()),
			Columns:              columnsFromProto(ctx, c.GetColumns(), diags),
			DefaultChosenColumns: shared.StringListValue(ctx, c.GetDefaultChosenColumns(), diags),
			Scope:                scopeFromProto(ctx, c.GetScope(), diags),
			GraphWindow:          shared.DurationFromProto(c.GetGraphWindow()),
			GraphParallelQueries: types.Int64Value(int64(c.GetGraphParallelQueries())),
		}).starrocks()
	case in.GetDocker() != nil:
		d := in.GetDocker()
		var priorRules *severityRulesModel
		priorDescriptions := types.MapNull(types.StringType)
		if prior != nil && prior.Docker != nil {
			priorRules, priorDescriptions = prior.Docker.SeverityRules, prior.Docker.ColumnDescriptions
		}
		m.Docker = &dockerModel{
			RowFilter:            types.StringValue(d.GetRowFilter()),
			DefaultChosenColumns: shared.StringListValue(ctx, d.GetDefaultChosenColumns(), diags),
			SeverityRules:        severityRulesFromProto(ctx, d.GetSeverityRules(), priorRules != nil, diags),
			ColumnDescriptions:   descriptionsFromProto(ctx, d.GetColumnDescriptions(), priorDescriptions, diags),
		}
	case in.GetKubernetes() != nil:
		k := in.GetKubernetes()
		var priorRules *severityRulesModel
		priorDescriptions := types.MapNull(types.StringType)
		if prior != nil && prior.Kubernetes != nil {
			priorRules, priorDescriptions = prior.Kubernetes.SeverityRules, prior.Kubernetes.ColumnDescriptions
		}
		m.Kubernetes = &kubernetesModel{
			Namespace:              types.StringValue(k.GetNamespace()),
			NamespaceLabelSelector: types.StringValue(k.GetNamespaceLabelSelector()),
			NamespaceFieldSelector: types.StringValue(k.GetNamespaceFieldSelector()),
			PodLabelSelector:       types.StringValue(k.GetPodLabelSelector()),
			PodFieldSelector:       types.StringValue(k.GetPodFieldSelector()),
			MaxStreams:             types.Int64Value(int64(k.GetMaxStreams())),
			RowFilter:              types.StringValue(k.GetRowFilter()),
			DefaultChosenColumns:   shared.StringListValue(ctx, k.GetDefaultChosenColumns(), diags),
			SeverityRules:          severityRulesFromProto(ctx, k.GetSeverityRules(), priorRules != nil, diags),
			ColumnDescriptions:     descriptionsFromProto(ctx, k.GetColumnDescriptions(), priorDescriptions, diags),
		}
	}
	return m
}

func columnsFromProto(ctx context.Context, cols []*telescopev1.Column, diags *diag.Diagnostics) map[string]columnModel {
	out := make(map[string]columnModel, len(cols))
	for _, c := range cols {
		out[c.GetName()] = columnModel{
			DisplayName:  types.StringValue(c.GetDisplayName()),
			Type:         types.StringValue(c.GetType()),
			Description:  types.StringValue(c.GetDescription()),
			Autocomplete: types.BoolValue(c.GetAutocomplete()),
			Suggest:      types.BoolValue(c.GetSuggest()),
			JSONString:   types.BoolValue(c.GetJsonString()),
			GroupBy:      types.BoolValue(c.GetGroupBy()),
			Facet:        types.BoolValue(c.GetFacet()),
			Values:       shared.StringListValue(ctx, c.GetValues(), diags),
		}
	}
	return out
}

func scopeFromProto(ctx context.Context, scope []*telescopev1.ScopeField, diags *diag.Diagnostics) []scopeModel {
	out := make([]scopeModel, 0, len(scope))
	for _, f := range scope {
		field := scopeModel{
			Column:           types.StringValue(f.GetColumn()),
			Required:         types.BoolValue(f.GetRequired()),
			DependsOn:        types.StringValue(f.GetDependsOn()),
			AllowOtherValues: types.BoolValue(f.GetAllowOtherValues()),
			List:             types.ListNull(types.StringType),
		}
		if l := f.GetList(); l != nil {
			field.List = shared.StringListValue(ctx, l.GetValues(), diags)
		}
		if s := f.GetSource(); s != nil {
			field.Source = &scopeSourceModel{
				Source:     types.StringValue(s.GetSource()),
				Column:     types.StringValue(s.GetColumn()),
				Filter:     types.StringValue(s.GetFilter()),
				LetterCase: types.StringValue(shared.EnumName(s.GetLetterCase().String(), "SCOPE_VALUE_CASE_")),
			}
		}
		out = append(out, field)
	}
	return out
}

func severityRulesFromProto(ctx context.Context, r *telescopev1.SeverityRules, keepEmpty bool, diags *diag.Diagnostics) *severityRulesModel {
	if r == nil && !keepEmpty {
		return nil
	}
	if !keepEmpty && len(r.GetExtract()) == 0 && len(r.GetRemap()) == 0 {
		return nil
	}
	out := &severityRulesModel{Extract: []extractModel{}, Remap: []remapModel{}}
	for _, e := range r.GetExtract() {
		path := types.ListNull(types.StringType)
		if len(e.GetPath()) > 0 {
			path = shared.StringListValue(ctx, e.GetPath(), diags)
		}
		out.Extract = append(out.Extract, extractModel{
			Type:            types.StringValue(shared.EnumName(e.GetType().String(), "SEVERITY_EXTRACT_RULE_TYPE_")),
			Path:            path,
			Pattern:         types.StringValue(e.GetPattern()),
			Group:           types.Int64Value(int64(e.GetGroup())),
			CaseInsensitive: types.BoolValue(e.GetCaseInsensitive()),
		})
	}
	for _, m := range r.GetRemap() {
		out.Remap = append(out.Remap, remapModel{
			Pattern:         types.StringValue(m.GetPattern()),
			Value:           types.StringValue(m.GetValue()),
			CaseInsensitive: types.BoolValue(m.GetCaseInsensitive()),
		})
	}
	return out
}

func descriptionsFromProto(ctx context.Context, got map[string]string, prior types.Map, diags *diag.Diagnostics) types.Map {
	if !shared.Known(prior) {
		return types.MapNull(types.StringType)
	}
	out := map[string]string{}
	for key := range prior.Elements() {
		if v, ok := got[key]; ok {
			out[key] = v
		}
	}
	v, d := types.MapValueFrom(ctx, types.StringType, out)
	diags.Append(d...)
	return v
}
