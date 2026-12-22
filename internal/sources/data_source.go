package sources

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type sourceDataSource struct {
	data *shared.Data
}

type sourceDataModel struct {
	Slug                 types.String      `tfsdk:"slug"`
	Name                 types.String      `tfsdk:"name"`
	Description          types.String      `tfsdk:"description"`
	Kind                 types.String      `tfsdk:"kind"`
	Type                 types.String      `tfsdk:"type"`
	Connection           types.String      `tfsdk:"connection_slug"`
	ExecuteQueryOnOpen   types.Bool        `tfsdk:"execute_query_on_open"`
	SupportRawQuery      types.Bool        `tfsdk:"support_raw_query"`
	ManagedBy            types.String      `tfsdk:"managed_by"`
	TimeColumn           types.String      `tfsdk:"time_column"`
	DateColumn           types.String      `tfsdk:"date_column"`
	SeverityColumn       types.String      `tfsdk:"severity_column"`
	DefaultChosenColumns types.List        `tfsdk:"default_chosen_columns"`
	Columns              []dataColumnModel `tfsdk:"columns"`
}

type dataColumnModel struct {
	Name         types.String `tfsdk:"name"`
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

var _ datasource.DataSourceWithConfigure = (*sourceDataSource)(nil)

func NewSourceDataSource() datasource.DataSource {
	return &sourceDataSource{}
}

func (d *sourceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_source"
}

func computedString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, MarkdownDescription: description}
}

func computedBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{Computed: true, MarkdownDescription: description}
}

func (d *sourceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A source that exists in Telescope, with its columns. It gives the general settings of every kind, not the settings of the kind itself.",
		Attributes: map[string]schema.Attribute{
			"slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The slug of the source.",
				Validators:          shared.SlugValidators(),
			},
			"name":                    computedString("The name people see."),
			"description":             computedString("What the source is for."),
			"kind":                    computedString("`clickhouse`, `starrocks`, `docker` or `kubernetes`."),
			"type":                    computedString("`logs` or `generic`."),
			"connection_slug":         computedString("The slug of the connection; empty when the caller cannot read it."),
			"execute_query_on_open":   computedBool("Run the query when the explorer opens."),
			"support_raw_query":       computedBool("The source accepts raw queries."),
			shared.ManagedByAttribute: shared.DataSourceManagedBySchema(),
			"time_column":             computedString("The time column."),
			"date_column":             computedString("The date column."),
			"severity_column":         computedString("The column with the severity."),
			"default_chosen_columns": schema.ListAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "The columns the explorer shows at first, in order.",
			},
			"columns": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The columns of the source, in the order of the server.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":         computedString("The name of the column."),
						"display_name": computedString("The name people see."),
						"type":         computedString("The type of the column."),
						"description":  computedString("What the column holds."),
						"autocomplete": computedBool("Values are offered in the query editor."),
						"suggest":      computedBool("The column is suggested in the query editor."),
						"json_string":  computedBool("The column holds JSON as a string."),
						"group_by":     computedBool("The graph can be grouped by the column."),
						"facet":        computedBool("The column is a facet."),
						"values": schema.ListAttribute{
							Computed:            true,
							ElementType:         types.StringType,
							MarkdownDescription: "The fixed values for the query editor.",
						},
					},
				},
			},
		},
	}
}

func (d *sourceDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (d *sourceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg sourceDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := d.data.Client.Sources.Get(ctx, &telescopev1.GetSourceRequest{Slug: cfg.Slug.ValueString()})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read source "+cfg.Slug.ValueString(), err)
		return
	}
	m := sourceDataModel{
		Slug:               types.StringValue(out.GetSlug()),
		Name:               types.StringValue(out.GetName()),
		Description:        types.StringValue(out.GetDescription()),
		Kind:               types.StringValue(shared.EnumName(out.GetKind().String(), "CONNECTION_KIND_")),
		Type:               types.StringValue(shared.EnumName(out.GetType().String(), "SOURCE_TYPE_")),
		Connection:         types.StringValue(out.GetConnection()),
		ExecuteQueryOnOpen: types.BoolValue(out.GetExecuteQueryOnOpen()),
		SupportRawQuery:    types.BoolValue(out.GetSupportRawQuery()),
		ManagedBy:          shared.Manager(out.Manager),
		Columns:            []dataColumnModel{},
	}
	var timeColumn, dateColumn, severityColumn string
	var chosen []string
	switch {
	case out.GetClickhouse() != nil:
		c := out.GetClickhouse()
		timeColumn, dateColumn, severityColumn, chosen = c.GetTimeColumn(), c.GetDateColumn(), c.GetSeverityColumn(), c.GetDefaultChosenColumns()
	case out.GetStarrocks() != nil:
		c := out.GetStarrocks()
		timeColumn, dateColumn, severityColumn, chosen = c.GetTimeColumn(), c.GetDateColumn(), c.GetSeverityColumn(), c.GetDefaultChosenColumns()
	case out.GetDocker() != nil:
		timeColumn, severityColumn, chosen = "time", "severity", out.GetDocker().GetDefaultChosenColumns()
	case out.GetKubernetes() != nil:
		timeColumn, severityColumn, chosen = "time", "severity", out.GetKubernetes().GetDefaultChosenColumns()
	}
	m.TimeColumn = types.StringValue(timeColumn)
	m.DateColumn = types.StringValue(dateColumn)
	m.SeverityColumn = types.StringValue(severityColumn)
	m.DefaultChosenColumns = shared.StringListValue(ctx, chosen, &resp.Diagnostics)
	for _, c := range out.GetColumns() {
		m.Columns = append(m.Columns, dataColumnModel{
			Name:         types.StringValue(c.GetName()),
			DisplayName:  types.StringValue(c.GetDisplayName()),
			Type:         types.StringValue(c.GetType()),
			Description:  types.StringValue(c.GetDescription()),
			Autocomplete: types.BoolValue(c.GetAutocomplete()),
			Suggest:      types.BoolValue(c.GetSuggest()),
			JSONString:   types.BoolValue(c.GetJsonString()),
			GroupBy:      types.BoolValue(c.GetGroupBy()),
			Facet:        types.BoolValue(c.GetFacet()),
			Values:       shared.StringListValue(ctx, c.GetValues(), &resp.Diagnostics),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
