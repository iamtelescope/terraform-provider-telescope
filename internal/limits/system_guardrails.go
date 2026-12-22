package limits

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

var systemGuardrailFields = []string{"api_rate_per_user", "mcp_rate_per_user", "manager"}

type systemGuardrailsValues struct {
	ID             types.String `tfsdk:"id"`
	APIRatePerUser types.Object `tfsdk:"api_rate_per_user"`
	MCPRatePerUser types.Object `tfsdk:"mcp_rate_per_user"`
	ManagedBy      types.String `tfsdk:"managed_by"`
}

type systemGuardrailsModel struct {
	systemGuardrailsValues
	AdoptedEtag types.String `tfsdk:"adopted_etag"`
}

type systemGuardrailsResource struct {
	data *shared.Data
}

var (
	_ resource.ResourceWithConfigure   = (*systemGuardrailsResource)(nil)
	_ resource.ResourceWithImportState = (*systemGuardrailsResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*systemGuardrailsResource)(nil)
)

func NewSystemGuardrailsResource() resource.Resource {
	return &systemGuardrailsResource{}
}

func (r *systemGuardrailsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_system_guardrails"
}

func (r *systemGuardrailsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The system guardrails: the request rates of one person on the whole API and on MCP. They always exist, so the create takes them over and the destroy only removes the `managed_by` label; the values stay. The configuration is the whole truth: a rate that it leaves out is removed. Declare this resource once.",
		Attributes: map[string]schema.Attribute{
			"id":                      shared.IDSchema("Always `global`, the import ID."),
			"api_rate_per_user":       rateSchema("How many API requests one person can make in a window.", false),
			"mcp_rate_per_user":       rateSchema("How many MCP requests one person can make in a window.", false),
			shared.ManagedByAttribute: shared.ManagedBySchema(),
			adoptedEtagAttribute:      adoptedEtagSchema(),
		},
	}
}

func (r *systemGuardrailsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (r *systemGuardrailsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	shared.PlanManagedBy(ctx, r.data, &resp.Plan, &resp.Diagnostics)
	if r.data == nil || !isCreate(req.State, req.Plan) {
		return
	}
	var plan systemGuardrailsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := r.data.Client.Guardrails.GetSystem(ctx, &telescopev1.GetSystemGuardrailsRequest{})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read the system guardrails", err)
		return
	}
	now := systemGuardrailsFromProto(current)
	warnTakeover(&resp.Diagnostics, "system guardrails", changes([]change{
		{"api_rate_per_user", now.APIRatePerUser, plan.APIRatePerUser},
		{"mcp_rate_per_user", now.MCPRatePerUser, plan.MCPRatePerUser},
	}))
	setAdoptedEtag(ctx, &resp.Plan, current.GetEtag(), &resp.Diagnostics)
}

func (r *systemGuardrailsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan systemGuardrailsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	adopted := shared.KnownOr(plan.AdoptedEtag, "")
	r.apply(ctx, plan.systemGuardrailsValues, adopted.ValueString(), adopted, &resp.State, req.Plan.Schema, resp.Private, &resp.Diagnostics)
}

func (r *systemGuardrailsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan systemGuardrailsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	etag := shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics)
	r.apply(ctx, plan.systemGuardrailsValues, etag, shared.KnownOr(plan.AdoptedEtag, ""), &resp.State, req.Plan.Schema, resp.Private, &resp.Diagnostics)
}

func (r *systemGuardrailsResource) apply(ctx context.Context, plan systemGuardrailsValues, etag string, adopted types.String, state shared.StateSetter, schema shared.SchemaTypes, private shared.PrivateWriter, diags *diag.Diagnostics) {
	in := &telescopev1.SystemGuardrails{
		ApiRatePerUser: rateToProto(rateOf(plan.APIRatePerUser), path.Root("api_rate_per_user"), diags),
		McpRatePerUser: rateToProto(rateOf(plan.MCPRatePerUser), path.Root("mcp_rate_per_user"), diags),
		Etag:           etag,
		Manager:        r.data.Label(),
	}
	if diags.HasError() {
		return
	}
	out, err := r.data.Client.Guardrails.UpdateSystem(ctx, &telescopev1.UpdateSystemGuardrailsRequest{
		SystemGuardrails: in,
		UpdateMask:       &fieldmaskpb.FieldMask{Paths: systemGuardrailFields},
	})
	if err != nil {
		plainFields.AddError(ctx, diags, schema, "update the system guardrails", err)
		return
	}
	saveSystemGuardrails(ctx, out, adopted, state, private, diags)
}

func (r *systemGuardrailsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state systemGuardrailsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.data.Client.Guardrails.GetSystem(ctx, &telescopev1.GetSystemGuardrailsRequest{})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read the system guardrails", err)
		return
	}
	saveSystemGuardrails(ctx, out, shared.KnownOr(state.AdoptedEtag, ""), &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *systemGuardrailsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !ownState(ctx, r.data, req.State, &resp.Diagnostics) {
		return
	}
	_, err := r.data.Client.Guardrails.UpdateSystem(ctx, &telescopev1.UpdateSystemGuardrailsRequest{
		SystemGuardrails: &telescopev1.SystemGuardrails{
			Etag:    shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics),
			Manager: release(),
		},
		UpdateMask:    &fieldmaskpb.FieldMask{Paths: []string{"manager"}},
		IgnoreManager: true,
	})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "release the system guardrails", err)
	}
}

func (r *systemGuardrailsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID != globalID {
		resp.Diagnostics.AddError("Wrong import ID", "The import ID of the system guardrails is always "+globalID+".")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), globalID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(adoptedEtagAttribute), "")...)
}

func systemGuardrailsFromProto(g *telescopev1.SystemGuardrails) systemGuardrailsValues {
	return systemGuardrailsValues{
		ID:             types.StringValue(globalID),
		APIRatePerUser: rateValue(rateFromProto(g.GetApiRatePerUser())),
		MCPRatePerUser: rateValue(rateFromProto(g.GetMcpRatePerUser())),
		ManagedBy:      shared.Manager(g.Manager),
	}
}

func saveSystemGuardrails(ctx context.Context, out *telescopev1.SystemGuardrails, adopted types.String, state shared.StateSetter, private shared.PrivateWriter, diags *diag.Diagnostics) {
	m := systemGuardrailsModel{systemGuardrailsValues: systemGuardrailsFromProto(out), AdoptedEtag: adopted}
	diags.Append(state.Set(ctx, &m)...)
	shared.Remember(ctx, private, out.GetEtag(), "", diags)
}
