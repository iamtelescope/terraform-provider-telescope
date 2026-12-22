package accounts

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type serviceAccountTokenResource struct {
	data *shared.Data
}

type serviceAccountTokenModel struct {
	ID             types.String `tfsdk:"id"`
	ServiceAccount types.String `tfsdk:"service_account"`
	tokenFields
}

var (
	_ resource.ResourceWithConfigure        = (*serviceAccountTokenResource)(nil)
	_ resource.ResourceWithImportState      = (*serviceAccountTokenResource)(nil)
	_ resource.ResourceWithConfigValidators = (*serviceAccountTokenResource)(nil)
)

func NewServiceAccountTokenResource() resource.Resource {
	return &serviceAccountTokenResource{}
}

func (r *serviceAccountTokenResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service_account_token"
}

func (r *serviceAccountTokenResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := tokenAttributes()
	attrs["id"] = shared.IDSchema("`<service_account>/<slug>`, the import ID.")
	attrs["service_account"] = schema.StringAttribute{
		Required:            true,
		MarkdownDescription: "The slug of the service account the token belongs to. A change makes a new token.",
		Validators:          shared.SlugValidators(),
		PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "An API token of a service account. A token cannot be changed, so any change makes a new one. To rotate it, give `slug_prefix` and use `create_before_destroy`.",
		Attributes:          attrs,
	}
}

func (r *serviceAccountTokenResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return tokenConfigValidators()
}

func (r *serviceAccountTokenResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (r *serviceAccountTokenResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan serviceAccountTokenModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	slug, err := plan.newSlug()
	if err != nil {
		resp.Diagnostics.AddError("Cannot make the slug", err.Error())
		return
	}
	in := plan.toProto(ctx, slug, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	account := plan.ServiceAccount.ValueString()
	out, err := r.data.Client.ServiceAccounts.CreateToken(ctx, &telescopev1.CreateServiceAccountTokenRequest{ServiceAccount: account, Token: in})
	if err != nil {
		tokenFieldNames.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "create token "+slug+" of service account "+account, err)
		return
	}
	plan.fill(ctx, out, &resp.Diagnostics)
	plan.ID = types.StringValue(shared.JoinID(account, out.GetSlug()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	shared.Remember(ctx, resp.Private, "", out.GetUid(), &resp.Diagnostics)
}

func (r *serviceAccountTokenResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state serviceAccountTokenModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	account := state.ServiceAccount.ValueString()
	all, err := shared.Collect(r.data.Client.ServiceAccounts.ListTokensAll(ctx, &telescopev1.ListServiceAccountTokensRequest{ServiceAccount: account, Filter: slugFilter(state.Slug.ValueString())}))
	if shared.Gone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read the tokens of service account "+account, err)
		return
	}
	t := findToken(all, state.Slug.ValueString())
	if t == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	if !shared.SameObject(ctx, req.Private, "Token "+t.GetSlug(), t.GetUid(), &resp.Diagnostics) {
		return
	}
	state.fill(ctx, t, &resp.Diagnostics)
	state.ID = types.StringValue(shared.JoinID(account, t.GetSlug()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	shared.Remember(ctx, resp.Private, "", t.GetUid(), &resp.Diagnostics)
}

func (r *serviceAccountTokenResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("A token cannot be changed", "Every change of a token makes a new one. This is a bug in the provider.")
}

func (r *serviceAccountTokenResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state serviceAccountTokenModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.data.Client.ServiceAccounts.DeleteToken(ctx, &telescopev1.DeleteServiceAccountTokenRequest{
		ServiceAccount: state.ServiceAccount.ValueString(),
		Slug:           state.Slug.ValueString(),
		Uid:            shared.GetPrivate(ctx, req.Private, shared.KeyUID, &resp.Diagnostics),
	})
	if err != nil && !shared.Gone(err) {
		shared.AddError(&resp.Diagnostics, "delete token "+state.Slug.ValueString(), err)
	}
}

func (r *serviceAccountTokenResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := shared.SplitID(req.ID, "service_account", "slug")
	if err != nil {
		resp.Diagnostics.AddError("Wrong import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service_account"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), parts[1])...)
}
