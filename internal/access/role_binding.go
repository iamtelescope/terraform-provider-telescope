package access

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type roleBindingResource struct {
	data *shared.Data
}

type roleBindingModel struct {
	ID           types.String `tfsdk:"id"`
	ResourceKind types.String `tfsdk:"resource_kind"`
	ResourceName types.String `tfsdk:"resource_name"`
	SubjectKind  types.String `tfsdk:"subject_kind"`
	SubjectName  types.String `tfsdk:"subject_name"`
	Role         types.String `tfsdk:"role"`
	ManagedBy    types.String `tfsdk:"managed_by"`
}

var (
	_ resource.ResourceWithConfigure      = (*roleBindingResource)(nil)
	_ resource.ResourceWithImportState    = (*roleBindingResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*roleBindingResource)(nil)
	_ resource.ResourceWithValidateConfig = (*roleBindingResource)(nil)
)

func NewRoleBindingResource() resource.Resource {
	return &roleBindingResource{}
}

func (r *roleBindingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role_binding"
}

func replaceString() []planmodifier.String {
	return []planmodifier.String{stringplanmodifier.RequiresReplace()}
}

func resourceKindSchema() schema.StringAttribute {
	return schema.StringAttribute{
		Required:            true,
		MarkdownDescription: "The kind of resource: `global`, `connection`, `source` or `service_account`. A change makes a new grant.",
		Validators:          []validator.String{stringvalidator.OneOf(resourceKinds...)},
		PlanModifiers:       replaceString(),
	}
}

func resourceNameSchema() schema.StringAttribute {
	return schema.StringAttribute{
		Optional:            true,
		MarkdownDescription: "The slug of the connection, source or service account; left out for `global`. A change makes a new grant.",
		PlanModifiers:       replaceString(),
	}
}

func (r *roleBindingResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One role held by one subject on one resource. It touches only its own grant: grants made elsewhere stay and are not shown. To own every grant on a resource, use `telescope_role_bindings` instead, never both on one resource.\n\n" +
			"Creating a grant that already exists fails: import it. A grant revoked and made again outside Terraform is another grant, and refresh fails until it is imported again.",
		Attributes: map[string]schema.Attribute{
			"id":            shared.IDSchema("`<resource_kind>/<resource_name>/<subject_kind>/<subject_name>/<role>`, the import ID, such as `connection/prod/user/alice/tlsc-viewer`; a global grant has no resource name: `global/group/ops/tlsc-auditor`."),
			"resource_kind": resourceKindSchema(),
			"resource_name": resourceNameSchema(),
			"subject_kind": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Who holds the role: `user`, `group` or `service_account`. A change makes a new grant.",
				Validators:          []validator.String{stringvalidator.OneOf(subjectKinds...)},
				PlanModifiers:       replaceString(),
			},
			"subject_name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The username of a person, or the slug of a group or a service account. A change makes a new grant.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers:       replaceString(),
			},
			"role": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The slug of the role; built-in roles start with `tlsc-`. It must exist for the kind of resource. A change makes a new grant.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers:       replaceString(),
			},
			shared.ManagedByAttribute: shared.ManagedBySchema(),
		},
	}
}

func (r *roleBindingResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (r *roleBindingResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m roleBindingModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	validateResourceName(m.ResourceKind, m.ResourceName, &resp.Diagnostics)
}

func validateResourceName(kind, name types.String, diags *diag.Diagnostics) {
	if kind.IsUnknown() || kind.IsNull() || name.IsUnknown() {
		return
	}
	if err := checkResourceName(kind.ValueString(), optionalName(name)); err != nil {
		diags.AddAttributeError(path.Root("resource_name"), "Wrong resource", err.Error())
	}
}

func (r *roleBindingResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	shared.PlanManagedBy(ctx, r.data, &resp.Plan, &resp.Diagnostics)
}

func (m roleBindingModel) resource() *telescopev1.Resource {
	return resourceProto(m.ResourceKind.ValueString(), optionalName(m.ResourceName))
}

func (m roleBindingModel) subject() *telescopev1.Subject {
	return subjectProto(m.SubjectKind.ValueString(), m.SubjectName.ValueString())
}

func (m roleBindingModel) label() string {
	return fmt.Sprintf("role %s of %s %s on %s", m.Role.ValueString(), m.SubjectKind.ValueString(), m.SubjectName.ValueString(),
		resourceID(m.ResourceKind.ValueString(), optionalName(m.ResourceName)))
}

func (r *roleBindingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan roleBindingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.data.Client.Access.Grant(ctx, &telescopev1.GrantRoleRequest{
		Resource:   plan.resource(),
		Subject:    plan.subject(),
		Role:       plan.Role.ValueString(),
		RequireNew: true,
		Manager:    r.data.ManagedBy,
	})
	if err != nil {
		plainFields.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "grant "+plan.label(), err)
		return
	}
	saveBinding(ctx, plan, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func findBinding(ctx context.Context, r *roleBindingResource, m roleBindingModel) (*telescopev1.RoleBinding, error) {
	page, err := r.data.Client.Access.List(ctx, &telescopev1.ListRoleBindingsRequest{
		Resource: m.resource(),
		Subject:  m.subject(),
		Filter:   fmt.Sprintf("role = %q", m.Role.ValueString()),
		PageSize: listPageSize,
	})
	if err != nil {
		return nil, err
	}
	for _, b := range page.GetRoleBindings() {
		if b.GetRole() == m.Role.ValueString() && sameSubject(b.GetSubject(), m.subject()) {
			return b, nil
		}
	}
	return nil, nil
}

func (r *roleBindingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state roleBindingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	b, err := findBinding(ctx, r, state)
	if shared.Gone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read "+state.label(), err)
		return
	}
	if b == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	if !shared.SameObject(ctx, req.Private, "The grant of "+state.label(), b.GetUid(), &resp.Diagnostics) {
		return
	}
	saveBinding(ctx, state, b, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *roleBindingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan roleBindingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	uid := shared.GetPrivate(ctx, req.Private, shared.KeyUID, &resp.Diagnostics)
	out, err := r.data.Client.Access.SetManager(ctx, &telescopev1.SetRoleBindingManagerRequest{
		Resource: plan.resource(),
		Uid:      uid,
		Manager:  r.data.ManagedBy,
	})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "label "+plan.label(), err)
		return
	}
	saveBinding(ctx, plan, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *roleBindingResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state roleBindingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	uid := shared.GetPrivate(ctx, req.Private, shared.KeyUID, &resp.Diagnostics)
	if uid == "" {
		resp.Diagnostics.AddError("Cannot revoke "+state.label(), "The state has no uid of the grant, so the provider cannot tell it from a grant made again elsewhere. Run terraform apply -refresh-only, then destroy again.")
		return
	}
	err := r.data.Client.Access.Revoke(ctx, &telescopev1.RevokeRoleRequest{
		Resource:      state.resource(),
		Subject:       state.subject(),
		Role:          state.Role.ValueString(),
		Uid:           uid,
		IgnoreManager: r.data.Owns(state.ManagedBy),
	})
	if err != nil && !shared.Gone(err) {
		shared.AddError(&resp.Diagnostics, "revoke "+state.label(), err)
	}
}

func (r *roleBindingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	m, err := parseBindingID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Wrong import ID", err.Error())
		return
	}
	m.ManagedBy = types.StringNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func parseBindingID(id string) (roleBindingModel, error) {
	bad := fmt.Errorf("the import ID %q must have the form <resource_kind>/<resource_name>/<subject_kind>/<subject_name>/<role>, without the resource name for global", id)
	resourceParts := 2
	if strings.HasPrefix(id, "global"+shared.IDSeparator) {
		resourceParts = 1
	}
	parts := strings.SplitN(id, shared.IDSeparator, resourceParts+1)
	if len(parts) != resourceParts+1 {
		return roleBindingModel{}, bad
	}
	rest := parts[resourceParts]
	cut := strings.LastIndex(rest, shared.IDSeparator)
	if cut < 0 || cut == len(rest)-1 {
		return roleBindingModel{}, bad
	}
	role := rest[cut+1:]
	rk, rn, err := parseResource(shared.JoinID(parts[:resourceParts]...))
	if err != nil {
		return roleBindingModel{}, err
	}
	sk, sn, err := parseSubject(rest[:cut], subjectKinds)
	if err != nil {
		return roleBindingModel{}, err
	}
	return roleBindingModel{
		ID:           types.StringValue(id),
		ResourceKind: types.StringValue(rk),
		ResourceName: nameValue(rn),
		SubjectKind:  types.StringValue(sk),
		SubjectName:  types.StringValue(sn),
		Role:         types.StringValue(role),
	}, nil
}

func bindingID(rk, rn, sk, sn, role string) string {
	return shared.JoinID(resourceID(rk, rn), subjectID(sk, sn), role)
}

func saveBinding(ctx context.Context, from roleBindingModel, b *telescopev1.RoleBinding, state shared.StateSetter, private shared.PrivateWriter, diags *diag.Diagnostics) {
	rk := from.ResourceKind.ValueString()
	rn := optionalName(from.ResourceName)
	sk := subjectKindName(b.GetSubject().GetKind())
	sn := b.GetSubject().GetName()
	m := roleBindingModel{
		ID:           types.StringValue(bindingID(rk, rn, sk, sn, b.GetRole())),
		ResourceKind: types.StringValue(rk),
		ResourceName: from.ResourceName,
		SubjectKind:  types.StringValue(sk),
		SubjectName:  types.StringValue(sn),
		Role:         types.StringValue(b.GetRole()),
		ManagedBy:    types.StringValue(b.GetManager()),
	}
	if m.ResourceName.IsUnknown() {
		m.ResourceName = nameValue(rn)
	}
	diags.Append(state.Set(ctx, &m)...)
	shared.Remember(ctx, private, "", b.GetUid(), diags)
}
