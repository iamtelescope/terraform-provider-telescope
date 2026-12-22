package connections

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

func connectionAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Required:            true,
		MarkdownDescription: "The slug of the connection.",
		Validators:          shared.SlugValidators(),
	}
}

func catalogAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Optional:            true,
		MarkdownDescription: "The catalog, for StarRocks. Not set: the default catalog.",
	}
}

func requiredName(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Required:            true,
		MarkdownDescription: description,
		Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
	}
}

type databasesDataSource struct {
	data *shared.Data
}

type databasesModel struct {
	ID         types.String `tfsdk:"id"`
	Connection types.String `tfsdk:"connection_slug"`
	Catalog    types.String `tfsdk:"catalog"`
	Databases  types.List   `tfsdk:"databases"`
}

func NewDatabasesDataSource() datasource.DataSource {
	return &databasesDataSource{}
}

func (d *databasesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_connection_databases"
}

func (d *databasesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The databases of a ClickHouse or StarRocks connection, as Telescope sees them. Telescope connects to the database to read them.",
		Attributes: map[string]schema.Attribute{
			"id":              computedString("`<connection_slug>/<catalog>`."),
			"connection_slug": connectionAttribute(),
			"catalog":         catalogAttribute(),
			"databases": schema.ListAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "The names of the databases, in the order of the server.",
			},
		},
	}
}

func (d *databasesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (d *databasesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m databasesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || d.data == nil {
		return
	}
	list, err := shared.Collect(d.data.Client.Connections.ListDatabasesAll(ctx, &telescopev1.ListConnectionDatabasesRequest{
		Connection: m.Connection.ValueString(),
		Catalog:    m.Catalog.ValueString(),
	}))
	if err != nil {
		shared.AddError(&resp.Diagnostics, "list the databases of connection "+m.Connection.ValueString(), err)
		return
	}
	names := make([]string, 0, len(list))
	for _, db := range list {
		names = append(names, db.GetName())
	}
	m.ID = types.StringValue(shared.JoinID(m.Connection.ValueString(), m.Catalog.ValueString()))
	m.Databases = shared.StringListValue(ctx, names, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type tablesDataSource struct {
	data *shared.Data
}

type tablesModel struct {
	ID         types.String `tfsdk:"id"`
	Connection types.String `tfsdk:"connection_slug"`
	Catalog    types.String `tfsdk:"catalog"`
	Database   types.String `tfsdk:"database"`
	Tables     types.List   `tfsdk:"tables"`
}

func NewTablesDataSource() datasource.DataSource {
	return &tablesDataSource{}
}

func (d *tablesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_connection_tables"
}

func (d *tablesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The tables of one database of a ClickHouse or StarRocks connection. Telescope connects to the database to read them.",
		Attributes: map[string]schema.Attribute{
			"id":              computedString("`<connection_slug>/<catalog>/<database>`."),
			"connection_slug": connectionAttribute(),
			"catalog":         catalogAttribute(),
			"database":        requiredName("The database."),
			"tables": schema.ListAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "The names of the tables, in the order of the server.",
			},
		},
	}
}

func (d *tablesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (d *tablesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m tablesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || d.data == nil {
		return
	}
	list, err := shared.Collect(d.data.Client.Connections.ListTablesAll(ctx, &telescopev1.ListConnectionTablesRequest{
		Connection: m.Connection.ValueString(),
		Catalog:    m.Catalog.ValueString(),
		Database:   m.Database.ValueString(),
	}))
	if err != nil {
		shared.AddError(&resp.Diagnostics, "list the tables of connection "+m.Connection.ValueString(), err)
		return
	}
	names := make([]string, 0, len(list))
	for _, t := range list {
		names = append(names, t.GetName())
	}
	m.ID = types.StringValue(shared.JoinID(m.Connection.ValueString(), m.Catalog.ValueString(), m.Database.ValueString()))
	m.Tables = shared.StringListValue(ctx, names, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type tableDataSource struct {
	data *shared.Data
}

type tableModel struct {
	ID         types.String `tfsdk:"id"`
	Connection types.String `tfsdk:"connection_slug"`
	Catalog    types.String `tfsdk:"catalog"`
	Database   types.String `tfsdk:"database"`
	Table      types.String `tfsdk:"table"`
	Columns    types.List   `tfsdk:"columns"`
}

type columnModel struct {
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

var columnAttrTypes = map[string]attr.Type{
	"name":         types.StringType,
	"display_name": types.StringType,
	"type":         types.StringType,
	"description":  types.StringType,
	"autocomplete": types.BoolType,
	"suggest":      types.BoolType,
	"json_string":  types.BoolType,
	"group_by":     types.BoolType,
	"facet":        types.BoolType,
	"values":       types.ListType{ElemType: types.StringType},
}

func NewTableDataSource() datasource.DataSource {
	return &tableDataSource{}
}

func (d *tableDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_connection_table"
}

func (d *tableDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One table of a ClickHouse or StarRocks connection with its columns, in the form a source takes them. Telescope connects to the database to read it.",
		Attributes: map[string]schema.Attribute{
			"id":              computedString("`<connection_slug>/<catalog>/<database>/<table>`."),
			"connection_slug": connectionAttribute(),
			"catalog":         catalogAttribute(),
			"database":        requiredName("The database."),
			"table":           requiredName("The table."),
			"columns": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The columns of the table, in the order of the table.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":         computedString("The name of the column."),
						"display_name": computedString("The name to show."),
						"type":         computedString("The type of the column in the database."),
						"description":  computedString("The comment of the column."),
						"autocomplete": computedBool("Values are offered while a query is written."),
						"suggest":      computedBool("The column is offered while a query is written."),
						"json_string":  computedBool("The column holds JSON as a string."),
						"group_by":     computedBool("The column can group the graph."),
						"facet":        computedBool("The column is shown as a facet."),
						"values": schema.ListAttribute{
							Computed:            true,
							ElementType:         types.StringType,
							MarkdownDescription: "The known values of the column.",
						},
					},
				},
			},
		},
	}
}

func (d *tableDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (d *tableDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m tableModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || d.data == nil {
		return
	}
	out, err := d.data.Client.Connections.GetTable(ctx, &telescopev1.GetConnectionTableRequest{
		Connection: m.Connection.ValueString(),
		Catalog:    m.Catalog.ValueString(),
		Database:   m.Database.ValueString(),
		Table:      m.Table.ValueString(),
	})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read table "+m.Table.ValueString()+" of connection "+m.Connection.ValueString(), err)
		return
	}
	m.ID = types.StringValue(shared.JoinID(m.Connection.ValueString(), m.Catalog.ValueString(), m.Database.ValueString(), m.Table.ValueString()))
	m.Columns = columnsValue(ctx, out.GetColumns(), &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func columnsValue(ctx context.Context, columns []*telescopev1.Column, diags *diag.Diagnostics) types.List {
	items := make([]columnModel, 0, len(columns))
	for _, c := range columns {
		items = append(items, columnModel{
			Name:         types.StringValue(c.GetName()),
			DisplayName:  types.StringValue(c.GetDisplayName()),
			Type:         types.StringValue(c.GetType()),
			Description:  types.StringValue(c.GetDescription()),
			Autocomplete: types.BoolValue(c.GetAutocomplete()),
			Suggest:      types.BoolValue(c.GetSuggest()),
			JSONString:   types.BoolValue(c.GetJsonString()),
			GroupBy:      types.BoolValue(c.GetGroupBy()),
			Facet:        types.BoolValue(c.GetFacet()),
			Values:       shared.StringListValue(ctx, c.GetValues(), diags),
		})
	}
	v, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: columnAttrTypes}, items)
	diags.Append(d...)
	return v
}
