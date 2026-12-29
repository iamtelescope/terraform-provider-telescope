package sources

import (
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type sourceModel struct {
	ID                 types.String     `tfsdk:"id"`
	Slug               types.String     `tfsdk:"slug"`
	Name               types.String     `tfsdk:"name"`
	Description        types.String     `tfsdk:"description"`
	Connection         types.String     `tfsdk:"connection_slug"`
	Type               types.String     `tfsdk:"type"`
	ExecuteQueryOnOpen types.Bool       `tfsdk:"execute_query_on_open"`
	ManagedBy          types.String     `tfsdk:"managed_by"`
	ClickHouse         *clickhouseModel `tfsdk:"clickhouse"`
	StarRocks          *starrocksModel  `tfsdk:"starrocks"`
	Docker             *dockerModel     `tfsdk:"docker"`
	Kubernetes         *kubernetesModel `tfsdk:"kubernetes"`
}

type clickhouseModel struct {
	Database             types.String           `tfsdk:"database"`
	Table                types.String           `tfsdk:"table"`
	Settings             types.String           `tfsdk:"settings"`
	OrderBy              types.String           `tfsdk:"order_by"`
	RowFilter            types.String           `tfsdk:"row_filter"`
	TimeColumn           types.String           `tfsdk:"time_column"`
	DateColumn           types.String           `tfsdk:"date_column"`
	SeverityColumn       types.String           `tfsdk:"severity_column"`
	Columns              map[string]columnModel `tfsdk:"columns"`
	DefaultChosenColumns types.List             `tfsdk:"default_chosen_columns"`
	Scope                []scopeModel           `tfsdk:"scope"`
	GraphWindow          shared.SemanticValue   `tfsdk:"graph_window"`
	GraphParallelQueries types.Int64            `tfsdk:"graph_parallel_queries"`
}

type starrocksModel struct {
	Catalog              types.String           `tfsdk:"catalog"`
	Database             types.String           `tfsdk:"database"`
	Table                types.String           `tfsdk:"table"`
	Settings             types.String           `tfsdk:"settings"`
	OrderBy              types.String           `tfsdk:"order_by"`
	RowFilter            types.String           `tfsdk:"row_filter"`
	TimeColumn           types.String           `tfsdk:"time_column"`
	DateColumn           types.String           `tfsdk:"date_column"`
	SeverityColumn       types.String           `tfsdk:"severity_column"`
	Columns              map[string]columnModel `tfsdk:"columns"`
	DefaultChosenColumns types.List             `tfsdk:"default_chosen_columns"`
	Scope                []scopeModel           `tfsdk:"scope"`
	GraphWindow          shared.SemanticValue   `tfsdk:"graph_window"`
	GraphParallelQueries types.Int64            `tfsdk:"graph_parallel_queries"`
}

type sqlModel struct {
	Catalog              types.String
	Database             types.String
	Table                types.String
	Settings             types.String
	OrderBy              types.String
	RowFilter            types.String
	TimeColumn           types.String
	DateColumn           types.String
	SeverityColumn       types.String
	Columns              map[string]columnModel
	DefaultChosenColumns types.List
	Scope                []scopeModel
	GraphWindow          shared.SemanticValue
	GraphParallelQueries types.Int64
}

func (m *clickhouseModel) sql() *sqlModel {
	if m == nil {
		return nil
	}
	return &sqlModel{
		Database: m.Database, Table: m.Table, Settings: m.Settings, OrderBy: m.OrderBy, RowFilter: m.RowFilter,
		TimeColumn: m.TimeColumn, DateColumn: m.DateColumn, SeverityColumn: m.SeverityColumn,
		Columns: m.Columns, DefaultChosenColumns: m.DefaultChosenColumns, Scope: m.Scope,
		GraphWindow: m.GraphWindow, GraphParallelQueries: m.GraphParallelQueries,
	}
}

func (m *starrocksModel) sql() *sqlModel {
	if m == nil {
		return nil
	}
	return &sqlModel{
		Catalog: m.Catalog, Database: m.Database, Table: m.Table, Settings: m.Settings, OrderBy: m.OrderBy, RowFilter: m.RowFilter,
		TimeColumn: m.TimeColumn, DateColumn: m.DateColumn, SeverityColumn: m.SeverityColumn,
		Columns: m.Columns, DefaultChosenColumns: m.DefaultChosenColumns, Scope: m.Scope,
		GraphWindow: m.GraphWindow, GraphParallelQueries: m.GraphParallelQueries,
	}
}

func (s *sqlModel) clickhouse() *clickhouseModel {
	return &clickhouseModel{
		Database: s.Database, Table: s.Table, Settings: s.Settings, OrderBy: s.OrderBy, RowFilter: s.RowFilter,
		TimeColumn: s.TimeColumn, DateColumn: s.DateColumn, SeverityColumn: s.SeverityColumn,
		Columns: s.Columns, DefaultChosenColumns: s.DefaultChosenColumns, Scope: s.Scope,
		GraphWindow: s.GraphWindow, GraphParallelQueries: s.GraphParallelQueries,
	}
}

func (s *sqlModel) starrocks() *starrocksModel {
	return &starrocksModel{
		Catalog: s.Catalog, Database: s.Database, Table: s.Table, Settings: s.Settings, OrderBy: s.OrderBy, RowFilter: s.RowFilter,
		TimeColumn: s.TimeColumn, DateColumn: s.DateColumn, SeverityColumn: s.SeverityColumn,
		Columns: s.Columns, DefaultChosenColumns: s.DefaultChosenColumns, Scope: s.Scope,
		GraphWindow: s.GraphWindow, GraphParallelQueries: s.GraphParallelQueries,
	}
}

type columnModel struct {
	DisplayName  types.String `tfsdk:"display_name"`
	Type         types.String `tfsdk:"type"`
	Description  types.String `tfsdk:"description"`
	Autocomplete types.Bool   `tfsdk:"autocomplete"`
	Suggest      types.Bool   `tfsdk:"suggest"`
	JSONString   types.Bool   `tfsdk:"json_string"`
	GroupBy      types.Bool   `tfsdk:"group_by"`
	Facet        types.Bool   `tfsdk:"facet"`
	Values       types.List   `tfsdk:"values"`
}

type scopeModel struct {
	Column           types.String      `tfsdk:"column"`
	Required         types.Bool        `tfsdk:"required"`
	DependsOn        types.String      `tfsdk:"depends_on"`
	AllowOtherValues types.Bool        `tfsdk:"allow_other_values"`
	List             types.List        `tfsdk:"list"`
	Source           *scopeSourceModel `tfsdk:"source"`
}

type scopeSourceModel struct {
	Source     types.String `tfsdk:"source"`
	Column     types.String `tfsdk:"column"`
	Filter     types.String `tfsdk:"filter"`
	LetterCase types.String `tfsdk:"letter_case"`
}

type severityRulesModel struct {
	Extract []extractModel `tfsdk:"extract"`
	Remap   []remapModel   `tfsdk:"remap"`
}

type extractModel struct {
	Type            types.String `tfsdk:"type"`
	Path            types.List   `tfsdk:"path"`
	Pattern         types.String `tfsdk:"pattern"`
	Group           types.Int64  `tfsdk:"group"`
	CaseInsensitive types.Bool   `tfsdk:"case_insensitive"`
}

type remapModel struct {
	Pattern         types.String `tfsdk:"pattern"`
	Value           types.String `tfsdk:"value"`
	CaseInsensitive types.Bool   `tfsdk:"case_insensitive"`
}

type dockerModel struct {
	RowFilter            types.String        `tfsdk:"row_filter"`
	DefaultChosenColumns types.List          `tfsdk:"default_chosen_columns"`
	SeverityRules        *severityRulesModel `tfsdk:"severity_rules"`
	ColumnDescriptions   types.Map           `tfsdk:"column_descriptions"`
}

type kubernetesModel struct {
	Namespace              types.String        `tfsdk:"namespace"`
	NamespaceLabelSelector types.String        `tfsdk:"namespace_label_selector"`
	NamespaceFieldSelector types.String        `tfsdk:"namespace_field_selector"`
	PodLabelSelector       types.String        `tfsdk:"pod_label_selector"`
	PodFieldSelector       types.String        `tfsdk:"pod_field_selector"`
	MaxStreams             types.Int64         `tfsdk:"max_streams"`
	RowFilter              types.String        `tfsdk:"row_filter"`
	DefaultChosenColumns   types.List          `tfsdk:"default_chosen_columns"`
	SeverityRules          *severityRulesModel `tfsdk:"severity_rules"`
	ColumnDescriptions     types.Map           `tfsdk:"column_descriptions"`
}

func (m sourceModel) kind() string {
	switch {
	case m.ClickHouse != nil:
		return "clickhouse"
	case m.StarRocks != nil:
		return "starrocks"
	case m.Docker != nil:
		return "docker"
	case m.Kubernetes != nil:
		return "kubernetes"
	}
	return ""
}

func (m sourceModel) descriptions() types.Map {
	switch {
	case m.Docker != nil:
		return m.Docker.ColumnDescriptions
	case m.Kubernetes != nil:
		return m.Kubernetes.ColumnDescriptions
	}
	return types.MapNull(types.StringType)
}

func (m sourceModel) sql() *sqlModel {
	if m.ClickHouse != nil {
		return m.ClickHouse.sql()
	}
	return m.StarRocks.sql()
}
