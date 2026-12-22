package access

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type groupResource struct {
	data *shared.Data
}

type groupModel struct {
	ID          types.String `tfsdk:"id"`
	Slug        types.String `tfsdk:"slug"`
	Name        types.String `tfsdk:"name"`
	OIDCManaged types.Bool   `tfsdk:"oidc_managed"`
	ManagedBy   types.String `tfsdk:"managed_by"`
}

var (
	_ resource.ResourceWithConfigure   = (*groupResource)(nil)
	_ resource.ResourceWithImportState = (*groupResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*groupResource)(nil)
)

func NewGroupResource() resource.Resource {
	return &groupResource{}
}

func (r *groupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group"
}

func (r *groupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A group of people and service accounts. A role granted to the group is held by every member. Manage the members with `telescope_group_member` (one at a time) or `telescope_group_members` (the whole list), never both on one group.",
		Attributes: map[string]schema.Attribute{
			"id": shared.IDSchema("The slug of the group, the import ID."),
			"slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The address of the group. A change makes a new group.",
				Validators:          shared.SlugValidators(),
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The name people see, up to 64 characters.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 64), shared.Trimmed()},
			},
			"oidc_managed": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "The `group_mapping` of an OIDC provider names the group, so every sign-in through that provider sets the membership of the person. `telescope_group_members` refuses the group; `telescope_group_member` can add service accounts and people who sign in another way.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			shared.ManagedByAttribute: shared.ManagedBySchema(),
		},
	}
}

func (r *groupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (r *groupResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	shared.PlanManagedBy(ctx, r.data, &resp.Plan, &resp.Diagnostics)
}

func (r *groupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan groupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.data.Client.Groups.Create(ctx, &telescopev1.CreateGroupRequest{Group: &telescopev1.Group{
		Slug:    plan.Slug.ValueString(),
		Name:    plan.Name.ValueString(),
		Manager: r.data.Label(),
	}})
	if err != nil {
		plainFields.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "create group "+plan.Slug.ValueString(), err)
		return
	}
	saveGroup(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *groupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state groupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.data.Client.Groups.Get(ctx, &telescopev1.GetGroupRequest{Slug: state.Slug.ValueString()})
	if shared.Gone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read group "+state.Slug.ValueString(), err)
		return
	}
	if !shared.SameObject(ctx, req.Private, "Group "+out.GetSlug(), out.GetUid(), &resp.Diagnostics) {
		return
	}
	saveGroup(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *groupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan groupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.data.Client.Groups.Update(ctx, &telescopev1.UpdateGroupRequest{
		Group: &telescopev1.Group{
			Slug:    plan.Slug.ValueString(),
			Name:    plan.Name.ValueString(),
			Etag:    shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics),
			Manager: r.data.Label(),
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name", "manager"}},
	})
	if err != nil {
		plainFields.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "update group "+plan.Slug.ValueString(), err)
		return
	}
	saveGroup(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *groupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state groupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.data.Client.Groups.Delete(ctx, &telescopev1.DeleteGroupRequest{
		Slug:          state.Slug.ValueString(),
		Etag:          shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics),
		IgnoreManager: r.data.Owns(state.ManagedBy),
	})
	if err != nil && !shared.Gone(err) {
		shared.AddError(&resp.Diagnostics, "delete group "+state.Slug.ValueString(), err)
	}
}

func (r *groupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), req.ID)...)
}

func saveGroup(ctx context.Context, out *telescopev1.Group, state shared.StateSetter, private shared.PrivateWriter, diags *diag.Diagnostics) {
	m := groupModel{
		ID:          types.StringValue(out.GetSlug()),
		Slug:        types.StringValue(out.GetSlug()),
		Name:        types.StringValue(out.GetName()),
		OIDCManaged: types.BoolValue(out.GetOidcManaged()),
		ManagedBy:   shared.Manager(out.Manager),
	}
	diags.Append(state.Set(ctx, &m)...)
	shared.Remember(ctx, private, out.GetEtag(), out.GetUid(), diags)
}
