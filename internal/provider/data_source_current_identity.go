package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"
)

type currentIdentityDataSource struct {
	data *shared.Data
}

type currentIdentityModel struct {
	Kind          types.String `tfsdk:"kind"`
	Name          types.String `tfsdk:"name"`
	Permissions   types.Set    `tfsdk:"permissions"`
	OAuthGrant    types.String `tfsdk:"oauth_grant"`
	OAuthGrantSet types.String `tfsdk:"oauth_grant_set"`
}

func newCurrentIdentityDataSource() datasource.DataSource {
	return &currentIdentityDataSource{}
}

func (d *currentIdentityDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_current_identity"
}

func (d *currentIdentityDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Who the provider works as: the owner of its token, and what the token may do.",
		Attributes: map[string]schema.Attribute{
			"kind": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "`user` or `service_account`.",
			},
			"name": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The username of a person, or the slug of a service account.",
			},
			"permissions": schema.SetAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "The global permissions in effect: the owner's, narrowed to the scope of the token.",
			},
			"oauth_grant": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The slug of the OAuth grant, when the token comes from a sign-in; empty otherwise.",
			},
			"oauth_grant_set": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "What the OAuth grant gives, when the token comes from a sign-in; empty otherwise.",
			},
		},
	}
}

func (d *currentIdentityDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (d *currentIdentityDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.data == nil {
		return
	}
	who, err := d.data.Client.Identity.WhoAmI(ctx, &telescopev1.WhoAmiRequest{})
	if err != nil {
		summary, detail := shared.Explain("read who the provider works as", err)
		resp.Diagnostics.AddError(summary, detail)
		return
	}
	perms, diags := types.SetValueFrom(ctx, types.StringType, who.GetPermissions())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	m := currentIdentityModel{
		Kind:          types.StringValue(shared.EnumName(who.GetKind().String(), "SUBJECT_KIND_")),
		Name:          types.StringValue(who.GetName()),
		Permissions:   perms,
		OAuthGrant:    types.StringValue(who.GetOauthGrant()),
		OAuthGrantSet: types.StringValue(shared.EnumName(who.GetOauthGrantSet().String(), "OAUTH_GRANT_SET_")),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
