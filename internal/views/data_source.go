package views

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type savedViewDataSource struct {
	data *shared.Data
}

func NewSavedViewDataSource() datasource.DataSource {
	return &savedViewDataSource{}
}

func (d *savedViewDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_saved_view"
}

func (d *savedViewDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: description}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A saved view of a source that the provider can see: a view of the source, a personal view of its own, or a shared personal view of someone else.",
		Attributes: map[string]schema.Attribute{
			"id": str("`<source>/<slug>`."),
			"source": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The slug of the source.",
			},
			"slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The slug of the view.",
			},
			"name":        str("The name people see."),
			"description": str("What the view shows."),
			"scope":       str("`personal` or `source`."),
			"shared": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether a personal view is shared with others who read the source.",
			},
			"columns":   str("The FlyQL columns expression; null when the view uses the columns of the source."),
			"query":     str("The FlyQL filter."),
			"raw_query": str("The filter in the language of the source."),
			"start": schema.StringAttribute{
				Computed:            true,
				CustomType:          timePointType{},
				MarkdownDescription: "The start of the time range: an RFC 3339 time in UTC, or a relative time such as `now-15m`.",
			},
			"end": schema.StringAttribute{
				Computed:            true,
				CustomType:          timePointType{},
				MarkdownDescription: "The end of the time range.",
			},
			"time_zone": str("The IANA time zone of the view."),
			"limit": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "The number of rows; `0` is the default of the source.",
			},
			"graph_group_column": str("The column the graph groups by."),
			"show_graph": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the graph is shown.",
			},
			"context_columns": schema.MapAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Values of the context columns, by column.",
			},
			"owner":                   str("Who made the view."),
			shared.ManagedByAttribute: shared.DataSourceManagedBySchema(),
		},
	}
}

func (d *savedViewDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (d *savedViewDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.data == nil {
		return
	}
	var cfg savedViewModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	source := cfg.Source.ValueString()
	out, err := d.data.Client.SavedViews.Get(ctx, &telescopev1.GetSavedViewRequest{Source: source, Slug: cfg.Slug.ValueString()})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read saved view "+cfg.Slug.ValueString(), err)
		return
	}
	m := modelOf(ctx, source, out, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
