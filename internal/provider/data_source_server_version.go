package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type serverVersionDataSource struct {
	data *shared.Data
}

type serverVersionModel struct {
	Version types.String `tfsdk:"version"`
	Commit  types.String `tfsdk:"commit"`
}

func newServerVersionDataSource() datasource.DataSource {
	return &serverVersionDataSource{}
}

func (d *serverVersionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_version"
}

func (d *serverVersionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The version of the Telescope server the provider works with.",
		Attributes: map[string]schema.Attribute{
			"version": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The release version, such as `1.2.0`, or `dev` for a build that is not a release.",
			},
			"commit": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The commit the server was built from.",
			},
		},
	}
}

func (d *serverVersionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (d *serverVersionDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.data == nil {
		return
	}
	m := serverVersionModel{
		Version: types.StringValue(d.data.ServerVersion),
		Commit:  types.StringValue(d.data.ServerCommit),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
