package access

import (
	"context"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

const builtinPrefix = "tlsc-"

var roleKinds = []string{"global", "connection", "source", "service_account"}

type roleResource struct {
	data *shared.Data
}

type roleModel struct {
	ID          types.String `tfsdk:"id"`
	Kind        types.String `tfsdk:"kind"`
	Slug        types.String `tfsdk:"slug"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Permissions types.Set    `tfsdk:"permissions"`
	ManagedBy   types.String `tfsdk:"managed_by"`
}

var (
	_ resource.ResourceWithConfigure   = (*roleResource)(nil)
	_ resource.ResourceWithImportState = (*roleResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*roleResource)(nil)
)

func NewRoleResource() resource.Resource {
	return &roleResource{}
}

func (r *roleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role"
}

func (r *roleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A custom role: a named set of permissions on one kind of resource. Built-in roles (`tlsc-*`) cannot be managed; read them with the `telescope_role` data source.",
		Attributes: map[string]schema.Attribute{
			"id": shared.IDSchema("`<kind>/<slug>`, the import ID."),
			"kind": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "What the role is granted on: `global`, `connection`, `source` or `service_account`. A change makes a new role.",
				Validators:          []validator.String{stringvalidator.OneOf(roleKinds...)},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The address of the role. A change makes a new role. Must not start with `tlsc-`, which built-in roles use.",
				Validators: append(shared.SlugValidators(),
					shared.NoPrefix(builtinPrefix, "it belongs to built-in roles")),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The name people see.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1), shared.Trimmed()},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				MarkdownDescription: "What the role is for.",
				Validators:          []validator.String{shared.Trimmed()},
			},
			"permissions": schema.SetAttribute{
				Required:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "The permissions the role gives; they must belong to its kind. The `telescope_permissions` data source lists them.",
			},
			shared.ManagedByAttribute: shared.ManagedBySchema(),
		},
	}
}

func (r *roleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (r *roleResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	shared.PlanManagedBy(ctx, r.data, &resp.Plan, &resp.Diagnostics)
}

func (r *roleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan roleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := r.toProto(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	in.Manager = r.data.Label()
	out, err := r.data.Client.Roles.Create(ctx, &telescopev1.CreateRoleRequest{Role: in})
	if err != nil {
		plainFields.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "create role "+plan.Slug.ValueString(), err)
		return
	}
	r.save(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *roleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state roleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	kind, ok := roleKind(state.Kind.ValueString())
	if !ok {
		resp.Diagnostics.AddAttributeError(path.Root("kind"), "Wrong kind", "Unknown role kind "+state.Kind.ValueString())
		return
	}
	out, err := r.data.Client.Roles.Get(ctx, &telescopev1.GetRoleRequest{Kind: kind, Slug: state.Slug.ValueString()})
	if shared.Gone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read role "+state.Slug.ValueString(), err)
		return
	}
	if out.GetBuiltin() {
		resp.Diagnostics.AddError("A built-in role cannot be managed", "Role "+out.GetSlug()+" is built in. Read it with the telescope_role data source instead.")
		return
	}
	if !shared.SameObject(ctx, req.Private, "Role "+out.GetSlug(), identity(out), &resp.Diagnostics) {
		return
	}
	r.save(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *roleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan roleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := r.toProto(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	in.Manager = r.data.Label()
	in.Etag = shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics)
	out, err := r.data.Client.Roles.Update(ctx, &telescopev1.UpdateRoleRequest{
		Role:       in,
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name", "description", "permissions", "manager"}},
	})
	if err != nil {
		plainFields.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "update role "+plan.Slug.ValueString(), err)
		return
	}
	r.save(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *roleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state roleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	kind, _ := roleKind(state.Kind.ValueString())
	err := r.data.Client.Roles.Delete(ctx, &telescopev1.DeleteRoleRequest{
		Kind:          kind,
		Slug:          state.Slug.ValueString(),
		Etag:          shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics),
		IgnoreManager: r.data.Owns(state.ManagedBy),
	})
	if err != nil && !shared.Gone(err) {
		shared.AddError(&resp.Diagnostics, "delete role "+state.Slug.ValueString(), err)
	}
}

func (r *roleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := shared.SplitID(req.ID, "kind", "slug")
	if err != nil {
		resp.Diagnostics.AddError("Wrong import ID", err.Error())
		return
	}
	if _, ok := roleKind(parts[0]); !ok {
		resp.Diagnostics.AddError("Wrong import ID", "The kind must be one of "+strings.Join(roleKinds, ", "))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("kind"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), parts[1])...)
}

func (r *roleResource) toProto(ctx context.Context, m roleModel, diags *diag.Diagnostics) *telescopev1.Role {
	kind, ok := roleKind(m.Kind.ValueString())
	if !ok {
		diags.AddAttributeError(path.Root("kind"), "Wrong kind", "Unknown role kind "+m.Kind.ValueString())
		return nil
	}
	return &telescopev1.Role{
		Kind:        kind,
		Slug:        m.Slug.ValueString(),
		Name:        m.Name.ValueString(),
		Description: m.Description.ValueString(),
		Permissions: shared.Strings(ctx, m.Permissions, diags),
	}
}

func (r *roleResource) save(ctx context.Context, out *telescopev1.Role, state shared.StateSetter, private shared.PrivateWriter, diags *diag.Diagnostics) {
	kind := shared.EnumName(out.GetKind().String(), "RESOURCE_KIND_")
	m := roleModel{
		ID:          types.StringValue(shared.JoinID(kind, out.GetSlug())),
		Kind:        types.StringValue(kind),
		Slug:        types.StringValue(out.GetSlug()),
		Name:        types.StringValue(out.GetName()),
		Description: types.StringValue(out.GetDescription()),
		Permissions: shared.StringSet(ctx, out.GetPermissions(), diags),
		ManagedBy:   shared.Manager(out.Manager),
	}
	diags.Append(state.Set(ctx, &m)...)
	shared.Remember(ctx, private, out.GetEtag(), identity(out), diags)
}

func identity(r *telescopev1.Role) string {
	if r.GetCreateTime() == nil {
		return ""
	}
	return r.GetCreateTime().AsTime().UTC().Format(time.RFC3339Nano)
}

func roleKind(name string) (telescopev1.ResourceKind, bool) {
	v, ok := shared.EnumValue(name, "RESOURCE_KIND_", telescopev1.ResourceKind_value)
	return telescopev1.ResourceKind(v), ok
}
