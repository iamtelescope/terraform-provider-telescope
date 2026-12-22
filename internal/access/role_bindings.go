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

type roleBindingsResource struct {
	data *shared.Data
}

type roleBindingsModel struct {
	ID           types.String `tfsdk:"id"`
	ResourceKind types.String `tfsdk:"resource_kind"`
	ResourceName types.String `tfsdk:"resource_name"`
	Bindings     types.Set    `tfsdk:"bindings"`
	Adopted      types.String `tfsdk:"adopted_revision"`
}

var (
	_ resource.ResourceWithConfigure      = (*roleBindingsResource)(nil)
	_ resource.ResourceWithImportState    = (*roleBindingsResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*roleBindingsResource)(nil)
	_ resource.ResourceWithValidateConfig = (*roleBindingsResource)(nil)
)

func NewRoleBindingsResource() resource.Resource {
	return &roleBindingsResource{}
}

func (r *roleBindingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role_bindings"
}

func bindingNestedSchema() schema.NestedAttributeObject {
	return schema.NestedAttributeObject{
		Attributes: map[string]schema.Attribute{
			"subject_kind": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "`user`, `group` or `service_account`.",
				Validators:          []validator.String{stringvalidator.OneOf(subjectKinds...)},
			},
			"subject_name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The username of a person, or the slug of a group or a service account.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"role": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The slug of the role.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (r *roleBindingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Every role binding on one resource. A grant made outside Terraform shows in the plan, and apply revokes it. The whole list changes in one transaction, and only when nobody changed it after the plan.\n\n" +
			"Telescope refuses a list that would take from the provider's own token the right to change the bindings (the `owner` binding that the creator of a connection, source or service account gets is one such grant: keep it in the list). " +
			"Destroy revokes every binding except the ones of the provider's own identity. Do not use it together with `telescope_role_binding` on the same resource.",
		Attributes: map[string]schema.Attribute{
			"id":            shared.IDSchema("`<resource_kind>/<resource_name>`, the import ID, such as `source/logs`; for the global grants it is `global`."),
			"resource_kind": resourceKindSchema(),
			"resource_name": resourceNameSchema(),
			"bindings": schema.SetNestedAttribute{
				Required:            true,
				MarkdownDescription: "All the bindings the resource is to have, at most 10000.",
				NestedObject:        bindingNestedSchema(),
			},
			shared.AdoptedRevisionAttribute: shared.AdoptedRevisionSchema(),
		},
	}
}

func (r *roleBindingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (r *roleBindingsResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m roleBindingsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	validateResourceName(m.ResourceKind, m.ResourceName, &resp.Diagnostics)
}

func (m roleBindingsModel) resource() *telescopev1.Resource {
	return resourceProto(m.ResourceKind.ValueString(), optionalName(m.ResourceName))
}

func (m roleBindingsModel) label() string {
	return "the role bindings of " + resourceID(m.ResourceKind.ValueString(), optionalName(m.ResourceName))
}

func (r *roleBindingsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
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
	var plan roleBindingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !shared.Known(plan.ResourceKind) || plan.ResourceName.IsUnknown() {
		return
	}
	fresh := req.State.Raw.IsNull()
	if !fresh {
		var state roleBindingsModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		fresh = resourceID(state.ResourceKind.ValueString(), optionalName(state.ResourceName)) != resourceID(plan.ResourceKind.ValueString(), optionalName(plan.ResourceName))
		if fresh {
			r.warnDestroy(ctx, req.State, &resp.Diagnostics)
		}
	}
	revision := shared.GetPrivate(ctx, req.Private, shared.KeyRevision, &resp.Diagnostics)
	if fresh {
		_, current, err := listBindings(ctx, r.data.Client, plan.resource(), "")
		if err != nil {
			if !shared.Gone(err) {
				resp.Diagnostics.AddWarning("Cannot check "+plan.label()+" in the plan", err.Error())
			}
			return
		}
		revision = current
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(shared.AdoptedRevisionAttribute), types.StringValue(current))...)
	}
	if plan.Bindings.IsUnknown() || unknownEntries(plan.Bindings) {
		return
	}
	entries := bindingEntries(ctx, plan.Bindings, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.data.Client.Access.Set(ctx, &telescopev1.SetRoleBindingsRequest{
		Resource:      plan.resource(),
		RoleBindings:  entries,
		Revision:      revision,
		ValidateOnly:  true,
		IgnoreManager: true,
	})
	if err != nil {
		reportPlanCheck(ctx, &resp.Diagnostics, bindingsFields(entries), req.Plan.Schema, "set "+plan.label(), err)
		return
	}
	if fresh && len(out.GetRevoked()) > 0 {
		var gone []string
		for _, b := range out.GetRevoked() {
			gone = append(gone, bindingText(b.GetSubject(), b.GetRole()))
		}
		resp.Diagnostics.AddWarning("Apply revokes grants that are not in the configuration", plan.label()+" now hold grants that the configuration does not list, and apply revokes them: "+shorten(gone)+".")
	}
	r.warnForeign(out.GetRevoked(), "Apply", &resp.Diagnostics)
	shared.SetPrivate(ctx, resp.Private, shared.KeyRevision, out.GetRevision(), &resp.Diagnostics)
}

func (r *roleBindingsResource) warnForeign(revoked []*telescopev1.RoleBinding, action string, diags *diag.Diagnostics) {
	var foreign []string
	for _, b := range revoked {
		if label := b.GetManager(); label != "" && label != r.data.ManagedBy {
			foreign = append(foreign, bindingText(b.GetSubject(), b.GetRole())+" (managed by "+label+")")
		}
	}
	if len(foreign) > 0 {
		diags.AddWarning(action+" revokes grants that another tool manages", "Another tool put its label on these grants, and may grant them again: "+shorten(foreign)+".")
	}
}

func (r *roleBindingsResource) warnDestroy(ctx context.Context, from tfsdk.State, diags *diag.Diagnostics) {
	var state roleBindingsModel
	diags.Append(from.Get(ctx, &state)...)
	if diags.HasError() {
		return
	}
	me, err := caller(ctx, r.data.Client)
	if err != nil {
		shared.AddError(diags, "find who the provider works as", err)
		return
	}
	list, _, err := listBindings(ctx, r.data.Client, state.resource(), "")
	if shared.Gone(err) {
		return
	}
	if err != nil {
		shared.AddError(diags, "read "+state.label(), err)
		return
	}
	var gone []string
	var revoked []*telescopev1.RoleBinding
	for _, b := range list {
		if !sameSubject(b.GetSubject(), me) {
			gone = append(gone, bindingText(b.GetSubject(), b.GetRole()))
			revoked = append(revoked, b)
		}
	}
	if len(gone) == 0 {
		return
	}
	diags.AddWarning("Destroy revokes the grants of the resource", "Destroy of "+state.label()+" revokes "+shorten(gone)+".")
	r.warnForeign(revoked, "Destroy", diags)
}

func reportPlanCheck(ctx context.Context, diags *diag.Diagnostics, fields shared.Fields, schema shared.SchemaTypes, action string, err error) {
	if planBlocking(err) {
		fields.AddError(ctx, diags, schema, action, err)
		return
	}
	summary, detail := shared.Explain(action, err)
	summary += " (checked in the plan)"
	const later = " This may pass at apply when an object it names is created in the same run."
	list := fields.Errors(ctx, schema, err)
	if len(list) == 0 {
		diags.AddWarning(summary, detail+later)
		return
	}
	for _, fe := range list {
		if fe.Found {
			diags.AddAttributeWarning(fe.Path, summary, fe.Detail+later)
		} else {
			diags.AddWarning(summary, fe.Detail+later)
		}
	}
}

func unknownEntries(set types.Set) bool {
	for _, el := range set.Elements() {
		if el.IsUnknown() {
			return true
		}
		obj, ok := el.(types.Object)
		if !ok {
			continue
		}
		for _, v := range obj.Attributes() {
			if v.IsUnknown() {
				return true
			}
		}
	}
	return false
}

func (r *roleBindingsResource) apply(ctx context.Context, plan roleBindingsModel, revision string, state shared.StateSetter, schema shared.SchemaTypes, out shared.PrivateWriter, diags *diag.Diagnostics) {
	entries := bindingEntries(ctx, plan.Bindings, diags)
	if diags.HasError() {
		return
	}
	res, err := r.data.Client.Access.Set(ctx, &telescopev1.SetRoleBindingsRequest{
		Resource:      plan.resource(),
		RoleBindings:  entries,
		Revision:      revision,
		IgnoreManager: true,
	})
	if err != nil {
		bindingsFields(entries).AddError(ctx, diags, schema, "set "+plan.label(), err)
		return
	}
	saveBindings(ctx, plan, res.GetRoleBindings(), res.GetRevision(), state, out, diags)
}

func (r *roleBindingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan roleBindingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.Adopted = shared.KnownOr(plan.Adopted, "")
	r.apply(ctx, plan, plan.Adopted.ValueString(), &resp.State, req.Plan.Schema, resp.Private, &resp.Diagnostics)
}

func (r *roleBindingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan roleBindingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, plan, shared.GetPrivate(ctx, req.Private, shared.KeyRevision, &resp.Diagnostics), &resp.State, req.Plan.Schema, resp.Private, &resp.Diagnostics)
}

func (r *roleBindingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state roleBindingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	list, revision, err := listBindings(ctx, r.data.Client, state.resource(), "")
	if shared.Gone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read "+state.label(), err)
		return
	}
	saveBindings(ctx, state, list, revision, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *roleBindingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state roleBindingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	me, err := caller(ctx, r.data.Client)
	if err != nil {
		shared.AddError(&resp.Diagnostics, "find who the provider works as", err)
		return
	}
	list, current, err := listBindings(ctx, r.data.Client, state.resource(), "")
	if shared.Gone(err) {
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read "+state.label(), err)
		return
	}
	var keep []*telescopev1.RoleBindingEntry
	for _, b := range list {
		if sameSubject(b.GetSubject(), me) {
			keep = append(keep, &telescopev1.RoleBindingEntry{Subject: b.GetSubject(), Role: b.GetRole()})
		}
	}
	if len(keep) == len(list) {
		return
	}
	revision := shared.GetPrivate(ctx, req.Private, shared.KeyRevision, &resp.Diagnostics)
	if revision == "" {
		revision = current
	}
	_, err = r.data.Client.Access.Set(ctx, &telescopev1.SetRoleBindingsRequest{
		Resource:      state.resource(),
		RoleBindings:  keep,
		Revision:      revision,
		IgnoreManager: true,
	})
	if err != nil && !shared.Gone(err) {
		shared.AddError(&resp.Diagnostics, "revoke "+state.label(), err)
	}
}

func (r *roleBindingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	kind, name, err := parseResource(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Wrong import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_kind"), kind)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_name"), nameValue(name))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(shared.AdoptedRevisionAttribute), "")...)
}

func saveBindings(ctx context.Context, from roleBindingsModel, list []*telescopev1.RoleBinding, revision string, state shared.StateSetter, private shared.PrivateWriter, diags *diag.Diagnostics) {
	kind := from.ResourceKind.ValueString()
	name := optionalName(from.ResourceName)
	m := roleBindingsModel{
		ID:           types.StringValue(resourceID(kind, name)),
		ResourceKind: types.StringValue(kind),
		ResourceName: from.ResourceName,
		Bindings:     bindingSet(ctx, list, diags),
		Adopted:      shared.KnownOr(from.Adopted, ""),
	}
	if m.ResourceName.IsUnknown() {
		m.ResourceName = nameValue(name)
	}
	diags.Append(state.Set(ctx, &m)...)
	shared.SetPrivate(ctx, private, shared.KeyRevision, revision, diags)
}
