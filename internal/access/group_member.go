package access

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type groupMemberResource struct {
	data *shared.Data
}

type groupMemberModel struct {
	ID         types.String `tfsdk:"id"`
	Group      types.String `tfsdk:"group"`
	MemberKind types.String `tfsdk:"member_kind"`
	MemberName types.String `tfsdk:"member_name"`
}

var (
	_ resource.ResourceWithConfigure   = (*groupMemberResource)(nil)
	_ resource.ResourceWithImportState = (*groupMemberResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*groupMemberResource)(nil)
)

func NewGroupMemberResource() resource.Resource {
	return &groupMemberResource{}
}

func (r *groupMemberResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group_member"
}

func (r *groupMemberResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One member of a group. It touches only its own membership: members added elsewhere stay and are not shown. To own the whole list, use `telescope_group_members` instead, never both on one group.\n\n" +
			"Adding a member that is already in the group fails: import it. A member removed and added again outside Terraform is another membership, and refresh fails until it is imported again. " +
			"In a group that the `group_mapping` of an OIDC provider names, the membership of a person who signs in through that provider cannot be changed; service accounts and other people can be added.",
		Attributes: map[string]schema.Attribute{
			"id": shared.IDSchema("`<group>/<member_kind>/<member_name>`, the import ID, such as `ops/user/alice`."),
			"group": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The slug of the group. A change makes a new membership.",
				Validators:          shared.SlugValidators(),
				PlanModifiers:       replaceString(),
			},
			"member_kind": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "`user` or `service_account`. A change makes a new membership.",
				Validators:          []validator.String{stringvalidator.OneOf(memberKinds...)},
				PlanModifiers:       replaceString(),
			},
			"member_name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The username of a person, or the slug of a service account. A change makes a new membership.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers:       replaceString(),
			},
		},
	}
}

func (r *groupMemberResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (m groupMemberModel) subject() *telescopev1.Subject {
	return subjectProto(m.MemberKind.ValueString(), m.MemberName.ValueString())
}

func (m groupMemberModel) label() string {
	return m.MemberKind.ValueString() + " " + m.MemberName.ValueString() + " in group " + m.Group.ValueString()
}

func (r *groupMemberResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if r.data == nil || (!req.State.Raw.IsNull() && req.Plan.Raw.Equal(req.State.Raw)) {
		return
	}
	var m groupMemberModel
	if req.Plan.Raw.IsNull() {
		resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	} else {
		resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	}
	if !resp.Diagnostics.HasError() && shared.Known(m.Group) {
		warnForeignGroup(ctx, r.data, m.Group.ValueString(), &resp.Diagnostics)
	}
}

func (r *groupMemberResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan groupMemberModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.data.Client.Groups.AddMembers(ctx, &telescopev1.AddGroupMembersRequest{
		Group:         plan.Group.ValueString(),
		Members:       []*telescopev1.Subject{plan.subject()},
		RequireNew:    true,
		IgnoreManager: true,
	})
	if err != nil {
		memberFields.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "add "+plan.label(), err)
		return
	}
	var member *telescopev1.GroupMember
	for _, m := range out.GetGroupMembers() {
		if sameSubject(m.GetSubject(), plan.subject()) {
			member = m
		}
	}
	if member == nil {
		resp.Diagnostics.AddError("Cannot add "+plan.label(), "Telescope did not return the new membership.")
		return
	}
	saveMember(ctx, plan, member, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *groupMemberResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state groupMemberModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	list, _, err := listMembers(ctx, r.data.Client, state.Group.ValueString(), memberFilter(state.subject()))
	if shared.Gone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read "+state.label(), err)
		return
	}
	var member *telescopev1.GroupMember
	for _, m := range list {
		if sameSubject(m.GetSubject(), state.subject()) {
			member = m
		}
	}
	if member == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	if !shared.SameObject(ctx, req.Private, "The membership of "+state.label(), member.GetUid(), &resp.Diagnostics) {
		return
	}
	saveMember(ctx, state, member, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *groupMemberResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Nothing to update", "Every attribute of a membership makes a new one. This is a bug in the provider.")
}

func (r *groupMemberResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state groupMemberModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	uid := shared.GetPrivate(ctx, req.Private, shared.KeyUID, &resp.Diagnostics)
	if uid == "" {
		resp.Diagnostics.AddError("Cannot remove "+state.label(), "The state has no uid of the membership, so the provider cannot tell it from one made again elsewhere. Run terraform apply -refresh-only, then destroy again.")
		return
	}
	_, err := r.data.Client.Groups.RemoveMembers(ctx, &telescopev1.RemoveGroupMembersRequest{
		Group:         state.Group.ValueString(),
		Members:       []*telescopev1.Subject{state.subject()},
		Uids:          []string{uid},
		IgnoreManager: true,
	})
	if err != nil && !shared.Gone(err) {
		shared.AddError(&resp.Diagnostics, "remove "+state.label(), err)
	}
}

func (r *groupMemberResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := shared.SplitIDTail(req.ID, "group", "member")
	if err != nil {
		resp.Diagnostics.AddError("Wrong import ID", err.Error())
		return
	}
	kind, name, err := parseSubject(parts[1], memberKinds)
	if err != nil {
		resp.Diagnostics.AddError("Wrong import ID", err.Error())
		return
	}
	m := groupMemberModel{
		ID:         types.StringValue(req.ID),
		Group:      types.StringValue(parts[0]),
		MemberKind: types.StringValue(kind),
		MemberName: types.StringValue(name),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func saveMember(ctx context.Context, from groupMemberModel, member *telescopev1.GroupMember, state shared.StateSetter, private shared.PrivateWriter, diags *diag.Diagnostics) {
	kind := subjectKindName(member.GetSubject().GetKind())
	name := member.GetSubject().GetName()
	m := groupMemberModel{
		ID:         types.StringValue(shared.JoinID(from.Group.ValueString(), subjectID(kind, name))),
		Group:      from.Group,
		MemberKind: types.StringValue(kind),
		MemberName: types.StringValue(name),
	}
	diags.Append(state.Set(ctx, &m)...)
	shared.Remember(ctx, private, "", member.GetUid(), diags)
}
