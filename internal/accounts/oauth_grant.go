package accounts

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

const (
	grantSetPrefix    = "OAUTH_GRANT_SET_"
	clientKindPrefix  = "OAUTH_CLIENT_KIND_"
	grantSetExplore   = "explore"
	grantSetManage    = "manage"
	grantSetFull      = "full"
	grantNameMaxChars = 255
)

var grantSets = []string{grantSetExplore, grantSetManage, grantSetFull}

type oauthGrantResource struct {
	data *shared.Data
}

type oauthGrantModel struct {
	ID         types.String         `tfsdk:"id"`
	Slug       types.String         `tfsdk:"slug"`
	Name       types.String         `tfsdk:"name"`
	Set        types.String         `tfsdk:"set"`
	RawQuery   types.Bool           `tfsdk:"raw_query"`
	Sources    types.Set            `tfsdk:"sources"`
	ExpireTime shared.SemanticValue `tfsdk:"expire_time"`
	ClientID   types.String         `tfsdk:"client_id"`
	ClientKind types.String         `tfsdk:"client_kind"`
}

var (
	_ resource.ResourceWithConfigure      = (*oauthGrantResource)(nil)
	_ resource.ResourceWithImportState    = (*oauthGrantResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*oauthGrantResource)(nil)
	_ resource.ResourceWithValidateConfig = (*oauthGrantResource)(nil)
)

func NewOAuthGrantResource() resource.Resource {
	return &oauthGrantResource{}
}

func (r *oauthGrantResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oauth_grant"
}

func (r *oauthGrantResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "An OAuth grant of the identity the provider works as: the access that a person gave to an OAuth client such as `telescopectl` or an MCP client. Only a person signing in through the browser makes a grant, so Terraform cannot create one: import it, then narrow it or let destroy revoke it. A grant belongs to its person: the provider must work with a token of that person.",
		Attributes: map[string]schema.Attribute{
			"id": shared.IDSchema("The slug of the grant, the import ID."),
			"slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The address of the grant.",
				Validators:          shared.SlugValidators(),
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The name people see.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, grantNameMaxChars), shared.Trimmed()},
			},
			"set": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "What the client may do: `explore` (read logs), `manage` (change objects) or `full`. A change clears `raw_query` and `sources` where the new set does not have them.",
				Validators:          []validator.String{stringvalidator.OneOf(grantSets...)},
			},
			"raw_query": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Whether the client may run raw queries. Only with `set = \"manage\"`. Default: `false`.",
			},
			"sources": schema.SetAttribute{
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
				Default:             setdefault.StaticValue(types.SetValueMust(types.StringType, nil)),
				MarkdownDescription: "The slugs of the sources the client may read; empty means all that the person may read. Only with `set = \"explore\"`.",
			},
			"expire_time": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				CustomType:          shared.TimeType,
				MarkdownDescription: "When the grant ends, in RFC 3339. It can only move earlier than the end that the person approved. Not set: it stays as it is.",
				PlanModifiers:       append([]planmodifier.String{shared.KeepKind(shared.KindTime)}, keep...),
			},
			"client_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The OAuth client the grant is for.",
				PlanModifiers:       keep,
			},
			"client_kind": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "`cli`, `local_mcp` or `mcp`.",
				PlanModifiers:       keep,
			},
		},
	}
}

func (r *oauthGrantResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m oauthGrantModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(grantConfigProblems(m.Set, m.RawQuery, m.Sources)...)
}

func grantConfigProblems(set types.String, rawQuery types.Bool, sources types.Set) diag.Diagnostics {
	var diags diag.Diagnostics
	if !shared.Known(set) {
		return diags
	}
	if shared.Known(rawQuery) && rawQuery.ValueBool() && set.ValueString() != grantSetManage {
		diags.AddAttributeError(path.Root("raw_query"), "raw_query needs set = \"manage\"",
			"Only a grant with set = \"manage\" can allow raw queries; the set is "+quote(set.ValueString())+".")
	}
	if shared.Known(sources) && len(sources.Elements()) > 0 && set.ValueString() != grantSetExplore {
		diags.AddAttributeError(path.Root("sources"), "sources needs set = \"explore\"",
			"Only a grant with set = \"explore\" can be narrowed to sources; the set is "+quote(set.ValueString())+".")
	}
	return diags
}

func (r *oauthGrantResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

const (
	grantCreateSummary = "An OAuth grant cannot be created"
	grantCreateDetail  = "A person makes an OAuth grant by signing in with an OAuth client. Import the grant with terraform import or an import block, using its slug; telescopectl grant list shows the slugs."
)

func (r *oauthGrantResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	if req.State.Raw.IsNull() {
		resp.Diagnostics.AddError(grantCreateSummary, grantCreateDetail)
		return
	}
	var before, after types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("slug"), &before)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("slug"), &after)...)
	if resp.Diagnostics.HasError() || after.IsUnknown() || before.Equal(after) {
		return
	}
	resp.Diagnostics.AddAttributeError(path.Root("slug"), "The slug of an OAuth grant cannot be changed",
		"The change from "+quote(before.ValueString())+" to "+quote(after.ValueString())+" would revoke the grant, and Terraform cannot make a new one. To manage another grant, remove this one from the state and import the other.")
}

func (r *oauthGrantResource) Create(_ context.Context, _ resource.CreateRequest, resp *resource.CreateResponse) {
	resp.Diagnostics.AddError(grantCreateSummary, grantCreateDetail)
}

func (r *oauthGrantResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state oauthGrantModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.data.Client.OAuthGrants.Get(ctx, &telescopev1.GetOAuthGrantRequest{Slug: state.Slug.ValueString()})
	if shared.Gone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read OAuth grant "+state.Slug.ValueString(), err)
		return
	}
	if !shared.SameObject(ctx, req.Private, "OAuth grant "+out.GetSlug(), out.GetUid(), &resp.Diagnostics) {
		return
	}
	r.save(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *oauthGrantResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan oauthGrantModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	set, ok := shared.EnumValue(plan.Set.ValueString(), grantSetPrefix, telescopev1.OAuthGrantSet_value)
	if !ok {
		resp.Diagnostics.AddAttributeError(path.Root("set"), "Wrong set", "Unknown set "+plan.Set.ValueString())
		return
	}
	in := &telescopev1.OAuthGrant{
		Slug:     plan.Slug.ValueString(),
		Name:     plan.Name.ValueString(),
		Set:      telescopev1.OAuthGrantSet(set),
		RawQuery: plan.RawQuery.ValueBool(),
		Sources:  shared.Strings(ctx, plan.Sources, &resp.Diagnostics),
		Etag:     shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics),
	}
	paths := []string{"name", "set", "raw_query", "sources"}
	if shared.Known(plan.ExpireTime) && !shared.SameMeaning(shared.KindTime, plan.ExpireTime.ValueString(), state.ExpireTime.ValueString()) {
		in.ExpireTime = shared.TimeToProto(plan.ExpireTime, path.Root("expire_time"), &resp.Diagnostics)
		paths = append(paths, "expire_time")
	}
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.data.Client.OAuthGrants.Update(ctx, &telescopev1.UpdateOAuthGrantRequest{
		OauthGrant: in,
		UpdateMask: &fieldmaskpb.FieldMask{Paths: paths},
	})
	if err != nil {
		plainFields.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "update OAuth grant "+plan.Slug.ValueString(), err)
		return
	}
	r.save(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *oauthGrantResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state oauthGrantModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.data.Client.OAuthGrants.Delete(ctx, &telescopev1.DeleteOAuthGrantRequest{
		Slug: state.Slug.ValueString(),
		Etag: shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics),
	})
	if err != nil && !shared.Gone(err) {
		shared.AddError(&resp.Diagnostics, "revoke OAuth grant "+state.Slug.ValueString(), err)
	}
}

func (r *oauthGrantResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := shared.SplitID(req.ID, "slug")
	if err != nil {
		resp.Diagnostics.AddError("Wrong import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), parts[0])...)
}

func (r *oauthGrantResource) save(ctx context.Context, out *telescopev1.OAuthGrant, state shared.StateSetter, private shared.PrivateWriter, diags *diag.Diagnostics) {
	m := oauthGrantModel{
		ID:         types.StringValue(out.GetSlug()),
		Slug:       types.StringValue(out.GetSlug()),
		Name:       types.StringValue(out.GetName()),
		Set:        types.StringValue(shared.EnumName(out.GetSet().String(), grantSetPrefix)),
		RawQuery:   types.BoolValue(out.GetRawQuery()),
		Sources:    shared.StringSet(ctx, out.GetSources(), diags),
		ExpireTime: shared.TimeFromProto(out.GetExpireTime()),
		ClientID:   types.StringValue(out.GetClientId()),
		ClientKind: types.StringValue(shared.EnumName(out.GetClientKind().String(), clientKindPrefix)),
	}
	diags.Append(state.Set(ctx, &m)...)
	shared.Remember(ctx, private, out.GetEtag(), out.GetUid(), diags)
}
