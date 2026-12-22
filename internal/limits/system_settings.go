package limits

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

const mcpAccessPrefix = "MCP_ACCESS_"

type systemSettingsValues struct {
	ID        types.String `tfsdk:"id"`
	MCPAccess types.String `tfsdk:"mcp_access"`
	ManagedBy types.String `tfsdk:"managed_by"`
}

type systemSettingsModel struct {
	systemSettingsValues
	AdoptedEtag types.String `tfsdk:"adopted_etag"`
}

type systemSettingsResource struct {
	data *shared.Data
}

var (
	_ resource.ResourceWithConfigure   = (*systemSettingsResource)(nil)
	_ resource.ResourceWithImportState = (*systemSettingsResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*systemSettingsResource)(nil)
)

func NewSystemSettingsResource() resource.Resource {
	return &systemSettingsResource{}
}

func mcpAccessNames() []string {
	return shared.EnumNames(mcpAccessPrefix, telescopev1.McpAccess_name)
}

func (r *systemSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_system_settings"
}

func (r *systemSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The system settings of Telescope. They always exist, so the create takes them over and the destroy only removes the `managed_by` label; the values stay. Declare this resource once.",
		Attributes: map[string]schema.Attribute{
			"id": shared.IDSchema("Always `global`, the import ID."),
			"mcp_access": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Who can use MCP: `off` (nobody), `permission` (who has the permission to use MCP) or `everyone`.",
				Validators:          []validator.String{stringvalidator.OneOf(mcpAccessNames()...)},
			},
			shared.ManagedByAttribute: shared.ManagedBySchema(),
			adoptedEtagAttribute:      adoptedEtagSchema(),
		},
	}
}

func (r *systemSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (r *systemSettingsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	shared.PlanManagedBy(ctx, r.data, &resp.Plan, &resp.Diagnostics)
	if r.data == nil || !isCreate(req.State, req.Plan) {
		return
	}
	var plan systemSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := r.data.Client.SystemSettings.Get(ctx, &telescopev1.GetSystemSettingsRequest{})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read the system settings", err)
		return
	}
	now := systemSettingsFromProto(current)
	warnTakeover(&resp.Diagnostics, "system settings", changes([]change{{"mcp_access", now.MCPAccess, plan.MCPAccess}}))
	setAdoptedEtag(ctx, &resp.Plan, current.GetEtag(), &resp.Diagnostics)
}

func (r *systemSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan systemSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	adopted := shared.KnownOr(plan.AdoptedEtag, "")
	r.apply(ctx, plan.systemSettingsValues, adopted.ValueString(), adopted, &resp.State, req.Plan.Schema, resp.Private, &resp.Diagnostics)
}

func (r *systemSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan systemSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	etag := shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics)
	r.apply(ctx, plan.systemSettingsValues, etag, shared.KnownOr(plan.AdoptedEtag, ""), &resp.State, req.Plan.Schema, resp.Private, &resp.Diagnostics)
}

func (r *systemSettingsResource) apply(ctx context.Context, plan systemSettingsValues, etag string, adopted types.String, state shared.StateSetter, schema shared.SchemaTypes, private shared.PrivateWriter, diags *diag.Diagnostics) {
	access, ok := shared.EnumValue(plan.MCPAccess.ValueString(), mcpAccessPrefix, telescopev1.McpAccess_value)
	if !ok {
		diags.AddAttributeError(path.Root("mcp_access"), "Wrong MCP access", "Unknown value "+plan.MCPAccess.ValueString())
		return
	}
	out, err := r.data.Client.SystemSettings.Update(ctx, &telescopev1.UpdateSystemSettingsRequest{
		SystemSettings: &telescopev1.SystemSettings{
			McpAccess: telescopev1.McpAccess(access),
			Etag:      etag,
			Manager:   r.data.Label(),
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"mcp_access", "manager"}},
	})
	if err != nil {
		plainFields.AddError(ctx, diags, schema, "update the system settings", err)
		return
	}
	saveSystemSettings(ctx, out, adopted, state, private, diags)
}

func (r *systemSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state systemSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.data.Client.SystemSettings.Get(ctx, &telescopev1.GetSystemSettingsRequest{})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read the system settings", err)
		return
	}
	saveSystemSettings(ctx, out, shared.KnownOr(state.AdoptedEtag, ""), &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *systemSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !ownState(ctx, r.data, req.State, &resp.Diagnostics) {
		return
	}
	_, err := r.data.Client.SystemSettings.Update(ctx, &telescopev1.UpdateSystemSettingsRequest{
		SystemSettings: &telescopev1.SystemSettings{
			Etag:    shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics),
			Manager: release(),
		},
		UpdateMask:    &fieldmaskpb.FieldMask{Paths: []string{"manager"}},
		IgnoreManager: true,
	})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "release the system settings", err)
	}
}

func (r *systemSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID != globalID {
		resp.Diagnostics.AddError("Wrong import ID", "The import ID of the system settings is always "+globalID+".")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), globalID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(adoptedEtagAttribute), "")...)
}

func systemSettingsFromProto(s *telescopev1.SystemSettings) systemSettingsValues {
	return systemSettingsValues{
		ID:        types.StringValue(globalID),
		MCPAccess: types.StringValue(shared.EnumName(s.GetMcpAccess().String(), mcpAccessPrefix)),
		ManagedBy: shared.Manager(s.Manager),
	}
}

func saveSystemSettings(ctx context.Context, out *telescopev1.SystemSettings, adopted types.String, state shared.StateSetter, private shared.PrivateWriter, diags *diag.Diagnostics) {
	m := systemSettingsModel{systemSettingsValues: systemSettingsFromProto(out), AdoptedEtag: adopted}
	diags.Append(state.Set(ctx, &m)...)
	shared.Remember(ctx, private, out.GetEtag(), "", diags)
}
