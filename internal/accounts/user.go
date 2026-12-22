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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

const (
	localProvider  = "local"
	usernameMaxLen = 64
)

type userResource struct {
	data *shared.Data
}

type userModel struct {
	ID               types.String         `tfsdk:"id"`
	Username         types.String         `tfsdk:"username"`
	FirstName        types.String         `tfsdk:"first_name"`
	LastName         types.String         `tfsdk:"last_name"`
	Active           types.Bool           `tfsdk:"active"`
	ResetVersion     types.String         `tfsdk:"reset_version"`
	InviteCode       types.String         `tfsdk:"invite_code"`
	InviteExpireTime shared.SemanticValue `tfsdk:"invite_expire_time"`
	Provider         types.String         `tfsdk:"auth_provider"`
	ManagedBy        types.String         `tfsdk:"managed_by"`
}

var (
	_ resource.ResourceWithConfigure   = (*userResource)(nil)
	_ resource.ResourceWithImportState = (*userResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*userResource)(nil)
)

func NewUserResource() resource.Resource {
	return &userResource{}
}

func (r *userResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (r *userResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A person who signs in with a username and a password. Create makes an invite: give `invite_code` to the person, who sets a password with it. Destroy does not delete the person: it deactivates them, so they cannot sign in and their tokens stop working, and removes the `managed_by` label. People who sign in with GitHub or OIDC cannot be created; import them to manage `active`.",
		Attributes: map[string]schema.Attribute{
			"id": shared.IDSchema("The username, the import ID."),
			"username": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The name the person signs in with. A change makes a new user. Create fails when the username is taken, also by a deactivated user: import that user instead.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, usernameMaxLen), shared.Trimmed()},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"first_name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The first name. Set only at create: Telescope cannot change it later, so a change is an error in the plan. Not set: the value in Telescope stays as it is.",
				Validators:          []validator.String{shared.Trimmed()},
				PlanModifiers:       keep,
			},
			"last_name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The last name. Set only at create, like `first_name`.",
				Validators:          []validator.String{shared.Trimmed()},
				PlanModifiers:       keep,
			},
			"active": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether the person can sign in. A deactivated person's sessions end and API tokens stop working; activation makes those tokens work again. Default: `true`.",
			},
			"reset_version": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Change it to reset the person: Telescope wipes the password, deletes the sessions, OAuth requests and all API tokens of the person, and makes a new invite in `invite_code`. Only a change from one value to another resets; setting it for the first time, at create or after an import, only records it. Only for local users.",
			},
			"invite_code": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "The code of the open invite, made by create or by a reset. It leaves the state when the person sets a password, the invite expires or somebody makes a new invite outside Terraform; the last one gives a warning. Whoever reads the state can use it while it is open.",
				PlanModifiers:       keep,
			},
			"invite_expire_time": schema.StringAttribute{
				Computed:            true,
				CustomType:          shared.TimeType,
				MarkdownDescription: "When the open invite expires; empty when there is none.",
				PlanModifiers:       keep,
			},
			"auth_provider": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "How the person signs in: `local`, `github` or the name of an OIDC provider.",
				PlanModifiers:       keep,
			},
			shared.ManagedByAttribute: shared.ManagedBySchema(),
		},
	}
}

func (r *userResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func resetRequested(state, plan types.String) bool {
	return shared.Known(state) && shared.Known(plan) && state.ValueString() != plan.ValueString()
}

func resetPossible(state, plan types.String) bool {
	return shared.Known(state) && plan.IsUnknown()
}

func (r *userResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	shared.PlanManagedBy(ctx, r.data, &resp.Plan, &resp.Diagnostics)
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return
	}
	var state, plan userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	user := state.Username.ValueString()
	for _, f := range []struct {
		attr        string
		state, plan types.String
	}{
		{"first_name", state.FirstName, plan.FirstName},
		{"last_name", state.LastName, plan.LastName},
	} {
		if shared.Known(f.state) && shared.Known(f.plan) && f.state.ValueString() != f.plan.ValueString() {
			resp.Diagnostics.AddAttributeError(path.Root(f.attr), "The name of a user cannot change",
				"Telescope cannot change "+f.attr+" of user "+user+" after create. It is "+quote(f.state.ValueString())+"; set the same value, or remove the attribute.")
		}
	}
	certain := resetRequested(state.ResetVersion, plan.ResetVersion)
	if certain || resetPossible(state.ResetVersion, plan.ResetVersion) {
		if state.Provider.ValueString() != localProvider {
			resp.Diagnostics.AddAttributeError(path.Root("reset_version"), "Only a local user can be reset",
				"User "+user+" signs in with "+state.Provider.ValueString()+"; Telescope has no password or invite for that user.")
			return
		}
		summary := "The apply resets user " + user
		if !certain {
			summary = "The apply resets user " + user + " if reset_version changes"
		}
		resp.Diagnostics.AddAttributeWarning(path.Root("reset_version"), summary,
			"Telescope wipes the password, deletes the sessions, OAuth requests and all API tokens of "+user+", and makes a new invite. The tokens cannot be brought back.")
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("invite_code"), types.StringUnknown())...)
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("invite_expire_time"), shared.SemanticValue{StringValue: types.StringUnknown(), Kind: shared.KindTime})...)
	}
	if shared.Known(state.Active) && shared.Known(plan.Active) && !state.Active.ValueBool() && plan.Active.ValueBool() {
		resp.Diagnostics.AddAttributeWarning(path.Root("active"), "The apply activates user "+user,
			"The person can sign in again, and every API token of "+user+" that has not expired works again.")
	}
}

func (r *userResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan userModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	username := plan.Username.ValueString()
	out, err := r.data.Client.Users.Create(ctx, &telescopev1.CreateUserRequest{User: &telescopev1.User{
		Username:  username,
		FirstName: plan.FirstName.ValueString(),
		LastName:  plan.LastName.ValueString(),
		Manager:   r.data.Label(),
	}, Active: plan.Active.ValueBoolPointer()})
	if err != nil {
		plainFields.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "create user "+username, err)
		return
	}
	r.save(ctx, out, plan.ResetVersion, out.GetInvite().GetCode(), &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *userResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.data.Client.Users.Get(ctx, &telescopev1.GetUserRequest{Username: state.Username.ValueString()})
	if shared.Gone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read user "+state.Username.ValueString(), err)
		return
	}
	if !shared.SameObject(ctx, req.Private, "User "+out.GetUsername(), out.GetUid(), &resp.Diagnostics) {
		return
	}
	code := state.InviteCode.ValueString()
	if inviteReplaced(state, out) {
		code = ""
		resp.Diagnostics.AddAttributeWarning(path.Root("invite_code"), "The invite of user "+out.GetUsername()+" was replaced outside Terraform",
			"The code in the state no longer works, so invite_code is now empty. Telescope shows a new code only once, to whoever made it. To get a working code here, change reset_version from one value to another: that resets the user and makes a new invite.")
	}
	r.save(ctx, out, state.ResetVersion, code, &resp.State, resp.Private, &resp.Diagnostics)
}

func inviteReplaced(state userModel, out *telescopev1.User) bool {
	inv := out.GetInvite()
	if state.InviteCode.ValueString() == "" || inv == nil {
		return false
	}
	return !shared.SameMeaning(shared.KindTime, state.InviteExpireTime.ValueString(), shared.TimeFromProto(inv.GetExpireTime()).ValueString())
}

func (r *userResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	username := plan.Username.ValueString()
	label := r.data.ManagedBy
	etag := shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics)
	reset := resetRequested(state.ResetVersion, plan.ResetVersion)
	var out *telescopev1.User
	fail := func(action string, err error) {
		shared.AddError(&resp.Diagnostics, action+" user "+username, err)
		if out != nil {
			r.save(ctx, out, state.ResetVersion, state.InviteCode.ValueString(), &resp.State, resp.Private, &resp.Diagnostics)
		}
	}
	var err error
	if state.ManagedBy.ValueString() != label {
		out, err = r.data.Client.Users.SetManager(ctx, &telescopev1.SetUserManagerRequest{Username: username, Manager: label, Etag: etag})
		if err != nil {
			fail("label", err)
			return
		}
		etag = out.GetEtag()
	}
	if state.Active.ValueBool() != plan.Active.ValueBool() {
		out, err = r.data.Client.Users.SetActive(ctx, &telescopev1.SetUserActiveRequest{
			Username: username, Active: plan.Active.ValueBool(), Etag: etag, IgnoreManager: true,
		})
		if err != nil {
			fail("activate or deactivate", err)
			return
		}
		etag = out.GetEtag()
	}
	if plan.InviteCode.IsUnknown() {
		plan.InviteCode, plan.InviteExpireTime = state.InviteCode, state.InviteExpireTime
	}
	code := plan.InviteCode.ValueString()
	if reset {
		out, err = r.data.Client.Users.RegenerateInvite(ctx, &telescopev1.RegenerateInviteRequest{Username: username, Etag: etag, IgnoreManager: true})
		if err != nil {
			fail("reset", err)
			return
		}
		code = out.GetInvite().GetCode()
	}
	if out == nil {
		out, err = r.data.Client.Users.Get(ctx, &telescopev1.GetUserRequest{Username: username})
		if err != nil {
			shared.AddError(&resp.Diagnostics, "read user "+username, err)
			return
		}
	}
	m := r.model(out, plan.ResetVersion, code)
	if !reset {
		m.InviteCode = plan.InviteCode
		m.InviteExpireTime = plan.InviteExpireTime
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	shared.Remember(ctx, resp.Private, out.GetEtag(), out.GetUid(), &resp.Diagnostics)
}

func (r *userResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	username := state.Username.ValueString()
	ours := r.data.Owns(state.ManagedBy)
	etag := shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics)
	if state.Active.ValueBool() {
		out, err := r.data.Client.Users.SetActive(ctx, &telescopev1.SetUserActiveRequest{
			Username: username, Active: false, Etag: etag, IgnoreManager: ours,
		})
		if shared.Gone(err) {
			return
		}
		if err != nil {
			shared.AddError(&resp.Diagnostics, "deactivate user "+username, err)
			return
		}
		etag = out.GetEtag()
	}
	if !ours {
		return
	}
	_, err := r.data.Client.Users.SetManager(ctx, &telescopev1.SetUserManagerRequest{Username: username, Manager: "", Etag: etag, IgnoreManager: true})
	if err != nil && !shared.Gone(err) {
		shared.AddError(&resp.Diagnostics, "remove the label of user "+username, err)
	}
}

func (r *userResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := shared.SplitIDTail(req.ID, "username")
	if err != nil {
		resp.Diagnostics.AddError("Wrong import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("username"), parts[0])...)
}

func (r *userResource) model(out *telescopev1.User, resetVersion types.String, code string) userModel {
	m := userModel{
		ID:               types.StringValue(out.GetUsername()),
		Username:         types.StringValue(out.GetUsername()),
		FirstName:        types.StringValue(out.GetFirstName()),
		LastName:         types.StringValue(out.GetLastName()),
		Active:           types.BoolValue(out.GetActive()),
		ResetVersion:     resetVersion,
		InviteCode:       types.StringNull(),
		InviteExpireTime: shared.NullTime(),
		Provider:         types.StringValue(out.GetProvider()),
		ManagedBy:        shared.Manager(out.Manager),
	}
	if resetVersion.IsUnknown() {
		m.ResetVersion = types.StringNull()
	}
	if inv := out.GetInvite(); inv != nil && !inv.GetExpired() {
		m.InviteExpireTime = shared.TimeFromProto(inv.GetExpireTime())
		if code != "" {
			m.InviteCode = types.StringValue(code)
		}
	}
	return m
}

func (r *userResource) save(ctx context.Context, out *telescopev1.User, resetVersion types.String, code string, state shared.StateSetter, private shared.PrivateWriter, diags *diag.Diagnostics) {
	m := r.model(out, resetVersion, code)
	diags.Append(state.Set(ctx, &m)...)
	shared.Remember(ctx, private, out.GetEtag(), out.GetUid(), diags)
}

func quote(s string) string {
	return "\"" + s + "\""
}
