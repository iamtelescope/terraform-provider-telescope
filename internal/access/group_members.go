package access

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type groupMembersResource struct {
	data *shared.Data
}

type groupMembersModel struct {
	ID      types.String `tfsdk:"id"`
	Group   types.String `tfsdk:"group"`
	Members types.Set    `tfsdk:"members"`
	Adopted types.String `tfsdk:"adopted_revision"`
}

var (
	_ resource.ResourceWithConfigure   = (*groupMembersResource)(nil)
	_ resource.ResourceWithImportState = (*groupMembersResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*groupMembersResource)(nil)
)

func NewGroupMembersResource() resource.Resource {
	return &groupMembersResource{}
}

func (r *groupMembersResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group_members"
}

func memberNestedSchema() schema.NestedAttributeObject {
	return schema.NestedAttributeObject{
		Attributes: map[string]schema.Attribute{
			"kind": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "`user` or `service_account`.",
				Validators:          []validator.String{stringvalidator.OneOf(memberKinds...)},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The username of a person, or the slug of a service account.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (r *groupMembersResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Every member of one group. A member added outside Terraform shows in the plan, and apply removes it. The whole list changes in one transaction, and only when nobody changed it after the plan.\n\n" +
			"Telescope refuses a group that the `group_mapping` of an OIDC provider names, and a list that would take from the provider's own token the right to change the members. " +
			"Destroy removes every member except the provider's own identity. Do not use it together with `telescope_group_member` on the same group.",
		Attributes: map[string]schema.Attribute{
			"id": shared.IDSchema("The slug of the group, the import ID."),
			"group": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The slug of the group. A change moves the list to another group.",
				Validators:          shared.SlugValidators(),
				PlanModifiers:       replaceString(),
			},
			"members": schema.SetNestedAttribute{
				Required:            true,
				MarkdownDescription: "All the members the group is to have, at most 10000.",
				NestedObject:        memberNestedSchema(),
			},
			shared.AdoptedRevisionAttribute: shared.AdoptedRevisionSchema(),
		},
	}
}

func (r *groupMembersResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (m groupMembersModel) label() string {
	return "the members of group " + m.Group.ValueString()
}

func (r *groupMembersResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if r.data == nil {
		return
	}
	if req.Plan.Raw.IsNull() {
		r.warnDestroy(ctx, req.State, &resp.Diagnostics)
		return
	}
	if !req.State.Raw.IsNull() && req.Plan.Raw.Equal(req.State.Raw) {
		return
	}
	var plan groupMembersModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !shared.Known(plan.Group) {
		return
	}
	fresh := req.State.Raw.IsNull()
	if !fresh {
		var state groupMembersModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		fresh = state.Group.ValueString() != plan.Group.ValueString()
		if fresh {
			r.warnDestroy(ctx, req.State, &resp.Diagnostics)
		}
	}
	revision := shared.GetPrivate(ctx, req.Private, shared.KeyRevision, &resp.Diagnostics)
	if fresh {
		_, current, err := listMembers(ctx, r.data.Client, plan.Group.ValueString(), "")
		if err != nil {
			if !shared.Gone(err) {
				resp.Diagnostics.AddWarning("Cannot check "+plan.label()+" in the plan", err.Error())
			}
			return
		}
		revision = current
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(shared.AdoptedRevisionAttribute), types.StringValue(current))...)
	}
	if plan.Members.IsUnknown() || unknownEntries(plan.Members) {
		return
	}
	warnForeignGroup(ctx, r.data, plan.Group.ValueString(), &resp.Diagnostics)
	members := memberSubjects(ctx, plan.Members, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.data.Client.Groups.SetMembers(ctx, &telescopev1.SetGroupMembersRequest{
		Group:         plan.Group.ValueString(),
		Members:       members,
		Revision:      revision,
		ValidateOnly:  true,
		IgnoreManager: true,
	})
	if err != nil {
		reportPlanCheck(ctx, &resp.Diagnostics, membersFields(members), req.Plan.Schema, "set "+plan.label(), err)
		return
	}
	if fresh && len(out.GetRemoved()) > 0 {
		var gone []string
		for _, m := range out.GetRemoved() {
			gone = append(gone, subjectText(m.GetSubject()))
		}
		resp.Diagnostics.AddWarning("Apply removes members that are not in the configuration", "Group "+plan.Group.ValueString()+" now has members that the configuration does not list, and apply removes them: "+shorten(gone)+".")
	}
	shared.SetPrivate(ctx, resp.Private, shared.KeyRevision, out.GetRevision(), &resp.Diagnostics)
}

func (r *groupMembersResource) warnDestroy(ctx context.Context, from tfsdk.State, diags *diag.Diagnostics) {
	var state groupMembersModel
	diags.Append(from.Get(ctx, &state)...)
	if diags.HasError() {
		return
	}
	me, err := caller(ctx, r.data.Client)
	if err != nil {
		shared.AddError(diags, "find who the provider works as", err)
		return
	}
	var gone []string
	for _, m := range memberSubjects(ctx, state.Members, diags) {
		if !sameSubject(m, me) {
			gone = append(gone, subjectText(m))
		}
	}
	if len(gone) == 0 {
		return
	}
	diags.AddWarning("Destroy removes the members of the group", "Destroy of "+state.label()+" removes "+shorten(gone)+".")
	warnForeignGroup(ctx, r.data, state.Group.ValueString(), diags)
}

func (r *groupMembersResource) apply(ctx context.Context, plan groupMembersModel, revision string, state shared.StateSetter, schema shared.SchemaTypes, out shared.PrivateWriter, diags *diag.Diagnostics) {
	members := memberSubjects(ctx, plan.Members, diags)
	if diags.HasError() {
		return
	}
	res, err := r.data.Client.Groups.SetMembers(ctx, &telescopev1.SetGroupMembersRequest{
		Group:         plan.Group.ValueString(),
		Members:       members,
		Revision:      revision,
		IgnoreManager: true,
	})
	if err != nil {
		membersFields(members).AddError(ctx, diags, schema, "set "+plan.label(), err)
		return
	}
	saveMembers(ctx, plan, res.GetGroupMembers(), res.GetRevision(), state, out, diags)
}

func (r *groupMembersResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan groupMembersModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.Adopted = shared.KnownOr(plan.Adopted, "")
	r.apply(ctx, plan, plan.Adopted.ValueString(), &resp.State, req.Plan.Schema, resp.Private, &resp.Diagnostics)
}

func (r *groupMembersResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan groupMembersModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, plan, shared.GetPrivate(ctx, req.Private, shared.KeyRevision, &resp.Diagnostics), &resp.State, req.Plan.Schema, resp.Private, &resp.Diagnostics)
}

func (r *groupMembersResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state groupMembersModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	list, revision, err := listMembers(ctx, r.data.Client, state.Group.ValueString(), "")
	if shared.Gone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read "+state.label(), err)
		return
	}
	saveMembers(ctx, state, list, revision, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *groupMembersResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state groupMembersModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	me, err := caller(ctx, r.data.Client)
	if err != nil {
		shared.AddError(&resp.Diagnostics, "find who the provider works as", err)
		return
	}
	list, current, err := listMembers(ctx, r.data.Client, state.Group.ValueString(), "")
	if shared.Gone(err) {
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read "+state.label(), err)
		return
	}
	var keep []*telescopev1.Subject
	for _, m := range list {
		if sameSubject(m.GetSubject(), me) {
			keep = append(keep, m.GetSubject())
		}
	}
	if len(keep) == len(list) {
		return
	}
	revision := shared.GetPrivate(ctx, req.Private, shared.KeyRevision, &resp.Diagnostics)
	if revision == "" {
		revision = current
	}
	_, err = r.data.Client.Groups.SetMembers(ctx, &telescopev1.SetGroupMembersRequest{
		Group:         state.Group.ValueString(),
		Members:       keep,
		Revision:      revision,
		IgnoreManager: true,
	})
	if err != nil && !shared.Gone(err) {
		shared.AddError(&resp.Diagnostics, "remove "+state.label(), err)
	}
}

func (r *groupMembersResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("group"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(shared.AdoptedRevisionAttribute), "")...)
}

func saveMembers(ctx context.Context, from groupMembersModel, list []*telescopev1.GroupMember, revision string, state shared.StateSetter, private shared.PrivateWriter, diags *diag.Diagnostics) {
	m := groupMembersModel{
		ID:      types.StringValue(from.Group.ValueString()),
		Group:   from.Group,
		Members: memberSet(ctx, list, diags),
		Adopted: shared.KnownOr(from.Adopted, ""),
	}
	diags.Append(state.Set(ctx, &m)...)
	shared.SetPrivate(ctx, private, shared.KeyRevision, revision, diags)
}
