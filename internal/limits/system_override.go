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

type systemOverrideModel struct {
	ID             types.String `tfsdk:"id"`
	SubjectKind    types.String `tfsdk:"subject_kind"`
	SubjectName    types.String `tfsdk:"subject_name"`
	APIRatePerUser types.Object `tfsdk:"api_rate_per_user"`
	MCPRatePerUser types.Object `tfsdk:"mcp_rate_per_user"`
	ManagedBy      types.String `tfsdk:"managed_by"`
}

type systemOverrideResource struct {
	data *shared.Data
}

var (
	_ resource.ResourceWithConfigure      = (*systemOverrideResource)(nil)
	_ resource.ResourceWithImportState    = (*systemOverrideResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*systemOverrideResource)(nil)
	_ resource.ResourceWithValidateConfig = (*systemOverrideResource)(nil)
)

func NewSystemOverrideResource() resource.Resource {
	return &systemOverrideResource{}
}

func (r *systemOverrideResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_system_guardrail_override"
}

func (r *systemOverrideResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	subjectKind, subjectName := subjectSchema()
	resp.Schema = schema.Schema{
		MarkdownDescription: "A system override: the API and MCP request rates of one person or service account. A rate left out is inherited from the system guardrails; `requests = 0` means no limit.",
		Attributes: map[string]schema.Attribute{
			"id":                      shared.IDSchema("`<user|service_account>/<name>`, the import ID."),
			"subject_kind":            subjectKind,
			"subject_name":            subjectName,
			"api_rate_per_user":       rateSchema("How many API requests the subject can make in a window.", true),
			"mcp_rate_per_user":       rateSchema("How many MCP requests the subject can make in a window.", true),
			shared.ManagedByAttribute: shared.ManagedBySchema(),
		},
	}
}

func (r *systemOverrideResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (r *systemOverrideResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	for _, name := range []string{"api_rate_per_user", "mcp_rate_per_user"} {
		var rate types.Object
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(name), &rate)...)
		checkRate(rateOf(rate), path.Root(name), &resp.Diagnostics)
	}
}

func (r *systemOverrideResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	shared.PlanManagedBy(ctx, r.data, &resp.Plan, &resp.Diagnostics)
}

func (r *systemOverrideResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan systemOverrideModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := systemOverrideToProto(plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	in.Manager = r.data.Label()
	out, err := r.data.Client.Guardrails.CreateSystemOverride(ctx, &telescopev1.CreateSystemGuardrailOverrideRequest{SystemGuardrailOverride: in})
	if err != nil {
		plainFields.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "create the system override of "+describeSubject(in.GetSubject()), err)
		return
	}
	saveSystemOverride(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *systemOverrideResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state systemOverrideModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	subject := subjectOf(state.SubjectKind, state.SubjectName)
	out, err := r.data.Client.Guardrails.GetSystemOverride(ctx, &telescopev1.GetSystemGuardrailOverrideRequest{Subject: subject})
	if shared.Gone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read the system override of "+describeSubject(subject), err)
		return
	}
	if !shared.SameObject(ctx, req.Private, "The system override of "+describeSubject(subject), createdAt(out.GetCreateTime()), &resp.Diagnostics) {
		return
	}
	saveSystemOverride(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *systemOverrideResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan systemOverrideModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := systemOverrideToProto(plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	in.Manager = r.data.Label()
	in.Etag = shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics)
	out, err := r.data.Client.Guardrails.UpdateSystemOverride(ctx, &telescopev1.UpdateSystemGuardrailOverrideRequest{
		SystemGuardrailOverride: in,
		UpdateMask:              &fieldmaskpb.FieldMask{Paths: systemGuardrailFields},
	})
	if err != nil {
		plainFields.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "update the system override of "+describeSubject(in.GetSubject()), err)
		return
	}
	saveSystemOverride(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *systemOverrideResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state systemOverrideModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	subject := subjectOf(state.SubjectKind, state.SubjectName)
	err := r.data.Client.Guardrails.DeleteSystemOverride(ctx, &telescopev1.DeleteSystemGuardrailOverrideRequest{
		Subject:       subject,
		Etag:          shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics),
		IgnoreManager: r.data.Owns(state.ManagedBy),
	})
	if err != nil && !shared.Gone(err) {
		shared.AddError(&resp.Diagnostics, "delete the system override of "+describeSubject(subject), err)
	}
}

func (r *systemOverrideResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	subject, err := parseSubjectID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Wrong import ID", err.Error())
		return
	}
	subjectKind, subjectName, _ := subjectValues(subject)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("subject_kind"), subjectKind)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("subject_name"), subjectName)...)
}

func systemOverrideToProto(m systemOverrideModel, diags *diag.Diagnostics) *telescopev1.SystemGuardrailOverride {
	return &telescopev1.SystemGuardrailOverride{
		Subject:        subjectOf(m.SubjectKind, m.SubjectName),
		ApiRatePerUser: rateToProto(rateOf(m.APIRatePerUser), path.Root("api_rate_per_user"), diags),
		McpRatePerUser: rateToProto(rateOf(m.MCPRatePerUser), path.Root("mcp_rate_per_user"), diags),
	}
}

func systemOverrideFromProto(o *telescopev1.SystemGuardrailOverride) systemOverrideModel {
	subjectKind, subjectName, id := subjectValues(o.GetSubject())
	return systemOverrideModel{
		ID:             types.StringValue(id),
		SubjectKind:    subjectKind,
		SubjectName:    subjectName,
		APIRatePerUser: rateValue(rateFromProto(o.GetApiRatePerUser())),
		MCPRatePerUser: rateValue(rateFromProto(o.GetMcpRatePerUser())),
		ManagedBy:      shared.Manager(o.Manager),
	}
}

func saveSystemOverride(ctx context.Context, out *telescopev1.SystemGuardrailOverride, state shared.StateSetter, private shared.PrivateWriter, diags *diag.Diagnostics) {
	m := systemOverrideFromProto(out)
	diags.Append(state.Set(ctx, &m)...)
	shared.Remember(ctx, private, out.GetEtag(), createdAt(out.GetCreateTime()), diags)
}
