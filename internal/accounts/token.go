package accounts

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type tokenResource struct {
	data *shared.Data
}

type tokenModel struct {
	ID    types.String `tfsdk:"id"`
	Owner types.String `tfsdk:"owner"`
	tokenFields
}

var (
	_ resource.ResourceWithConfigure        = (*tokenResource)(nil)
	_ resource.ResourceWithImportState      = (*tokenResource)(nil)
	_ resource.ResourceWithConfigValidators = (*tokenResource)(nil)
	_ resource.ResourceWithModifyPlan       = (*tokenResource)(nil)
)

func NewTokenResource() resource.Resource {
	return &tokenResource{}
}

func (r *tokenResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_token"
}

func (r *tokenResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := tokenAttributes()
	attrs["id"] = shared.IDSchema("The slug of the token, the import ID.")
	attrs["owner"] = schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Whose token it is: `<kind>/<name>` of the identity the provider worked as when it made the token, such as `user/alice`. If the provider later works as someone else, Terraform refuses to touch the token.",
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A personal API token of the identity the provider works as — the owner of the provider's own token. Only a person has personal tokens: a service account issues its tokens with `telescope_service_account_token`. A token cannot be changed, so any change makes a new one.",
		Attributes:          attrs,
	}
}

func (r *tokenResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return tokenConfigValidators()
}

func (r *tokenResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (r *tokenResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if r.data == nil || req.Plan.Raw.IsNull() || !req.State.Raw.IsNull() {
		return
	}
	owner, err := r.whoAmI(ctx)
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read who the provider works as", err)
		return
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("owner"), owner)...)
}

func (r *tokenResource) whoAmI(ctx context.Context) (string, error) {
	who, err := r.data.Client.Identity.WhoAmI(ctx, &telescopev1.WhoAmiRequest{})
	if err != nil {
		return "", err
	}
	return shared.JoinID(shared.EnumName(who.GetKind().String(), "SUBJECT_KIND_"), who.GetName()), nil
}

func (r *tokenResource) sameOwner(ctx context.Context, state tokenModel, diags *diag.Diagnostics) bool {
	owner, err := r.whoAmI(ctx)
	if err != nil {
		shared.AddError(diags, "read who the provider works as", err)
		return false
	}
	if shared.Known(state.Owner) && state.Owner.ValueString() != "" && state.Owner.ValueString() != owner {
		diags.AddError("The token belongs to someone else",
			"Token "+state.Slug.ValueString()+" belongs to "+state.Owner.ValueString()+", but the provider now works as "+owner+
				". A personal token can be managed only with a token of its owner. Use the owner's token, or remove the token from the state with terraform state rm.")
		return false
	}
	return true
}

func (r *tokenResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan tokenModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !r.sameOwner(ctx, plan, &resp.Diagnostics) {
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
	out, err := r.data.Client.Tokens.Create(ctx, &telescopev1.CreateTokenRequest{Token: in})
	if err != nil {
		tokenFieldNames.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "create token "+slug, err)
		return
	}
	plan.fill(ctx, out, &resp.Diagnostics)
	plan.ID = types.StringValue(out.GetSlug())
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	shared.Remember(ctx, resp.Private, "", out.GetUid(), &resp.Diagnostics)
}

func (r *tokenResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state tokenModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !r.sameOwner(ctx, state, &resp.Diagnostics) {
		return
	}
	all, err := shared.Collect(r.data.Client.Tokens.ListAll(ctx, &telescopev1.ListTokensRequest{Filter: slugFilter(state.Slug.ValueString())}))
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read token "+state.Slug.ValueString(), err)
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
	if !shared.Known(state.Owner) || state.Owner.ValueString() == "" {
		owner, err := r.whoAmI(ctx)
		if err != nil {
			shared.AddError(&resp.Diagnostics, "read who the provider works as", err)
			return
		}
		state.Owner = types.StringValue(owner)
	}
	state.fill(ctx, t, &resp.Diagnostics)
	state.ID = types.StringValue(t.GetSlug())
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	shared.Remember(ctx, resp.Private, "", t.GetUid(), &resp.Diagnostics)
}

func (r *tokenResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("A token cannot be changed", "Every change of a token makes a new one. This is a bug in the provider.")
}

func (r *tokenResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state tokenModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !r.sameOwner(ctx, state, &resp.Diagnostics) {
		return
	}
	err := r.data.Client.Tokens.Delete(ctx, &telescopev1.DeleteTokenRequest{
		Slug: state.Slug.ValueString(),
		Uid:  shared.GetPrivate(ctx, req.Private, shared.KeyUID, &resp.Diagnostics),
	})
	if err != nil && !shared.Gone(err) {
		shared.AddError(&resp.Diagnostics, "delete token "+state.Slug.ValueString(), err)
	}
}

func (r *tokenResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := shared.SplitID(req.ID, "slug")
	if err != nil {
		resp.Diagnostics.AddError("Wrong import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), parts[0])...)
}
