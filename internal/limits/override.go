package limits

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

var overrideFields = []string{
	"max_concurrent_per_user", "rate_per_user", "timeout", "max_time_range", "bypass_shared",
	"mcp_logs_max_rows", "mcp_logs_max_bytes", "max_streams_per_user",
	"max_stream_bytes_per_minute", "max_stream_targets", "manager",
}

type overrideModel struct {
	ID                      types.String         `tfsdk:"id"`
	ResourceKind            types.String         `tfsdk:"resource_kind"`
	ResourceName            types.String         `tfsdk:"resource_name"`
	SubjectKind             types.String         `tfsdk:"subject_kind"`
	SubjectName             types.String         `tfsdk:"subject_name"`
	MaxConcurrentPerUser    types.Int64          `tfsdk:"max_concurrent_per_user"`
	RatePerUser             types.Object         `tfsdk:"rate_per_user"`
	Timeout                 shared.SemanticValue `tfsdk:"timeout"`
	MaxTimeRange            shared.SemanticValue `tfsdk:"max_time_range"`
	BypassShared            types.Bool           `tfsdk:"bypass_shared"`
	MCPLogsMaxRows          types.Int64          `tfsdk:"mcp_logs_max_rows"`
	MCPLogsMaxBytes         types.Int64          `tfsdk:"mcp_logs_max_bytes"`
	MaxStreamsPerUser       types.Int64          `tfsdk:"max_streams_per_user"`
	MaxStreamBytesPerMinute types.Int64          `tfsdk:"max_stream_bytes_per_minute"`
	MaxStreamTargets        types.Int64          `tfsdk:"max_stream_targets"`
	ManagedBy               types.String         `tfsdk:"managed_by"`
}

type overrideResource struct {
	data *shared.Data
}

var (
	_ resource.ResourceWithConfigure      = (*overrideResource)(nil)
	_ resource.ResourceWithImportState    = (*overrideResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*overrideResource)(nil)
	_ resource.ResourceWithValidateConfig = (*overrideResource)(nil)
)

func NewOverrideResource() resource.Resource {
	return &overrideResource{}
}

func (r *overrideResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_guardrail_override"
}

func (r *overrideResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resourceKind, resourceName := scopeSchema("whose guardrails the override changes")
	subjectKind, subjectName := subjectSchema()
	resp.Schema = schema.Schema{
		MarkdownDescription: "An override: per-person guardrails of one person or service account on a connection or a source. A limit left out is inherited from the guardrails; `0` means no limit.",
		Attributes: map[string]schema.Attribute{
			"id":                      shared.IDSchema("`<connection|source>/<slug>/<user|service_account>/<name>`, the import ID."),
			"resource_kind":           resourceKind,
			"resource_name":           resourceName,
			"subject_kind":            subjectKind,
			"subject_name":            subjectName,
			"max_concurrent_per_user": countSchema("How many queries the subject can run at the same time; `0` means no limit.", 0),
			"rate_per_user":           rateSchema("How many queries the subject can start in a window; `requests = 0` means no limit.", true),
			"timeout":                 durationSchema("How long a query of the subject can run."),
			"max_time_range":          durationSchema("The longest time range that one query of the subject can read; `0s` means no limit."),
			"bypass_shared": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Whether the limits for everyone together (`max_concurrent`, `rate`, `max_streams`) do not apply to the subject.",
			},
			"mcp_logs_max_rows":           countSchema("How many rows a log read through MCP returns at most to the subject.", 0),
			"mcp_logs_max_bytes":          countSchema("How many bytes a log read through MCP returns at most to the subject.", 0),
			"max_streams_per_user":        countSchema("How many live streams the subject can run at the same time; `0` means no limit.", 0),
			"max_stream_bytes_per_minute": countSchema("How many bytes a live stream of the subject can send in a minute; `0` means no limit.", 0),
			"max_stream_targets":          countSchema("How many targets one live stream of the subject can follow; `0` means no limit.", 0),
			shared.ManagedByAttribute:     shared.ManagedBySchema(),
		},
	}
}

func (r *overrideResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (r *overrideResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var rate types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("rate_per_user"), &rate)...)
	checkRate(rateOf(rate), path.Root("rate_per_user"), &resp.Diagnostics)
}

func (r *overrideResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	shared.PlanManagedBy(ctx, r.data, &resp.Plan, &resp.Diagnostics)
}

func (r *overrideResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan overrideModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := overrideToProto(plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	in.Manager = r.data.Label()
	out, err := r.data.Client.Guardrails.CreateOverride(ctx, &telescopev1.CreateGuardrailOverrideRequest{GuardrailOverride: in})
	if err != nil {
		plainFields.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "create the override of "+describeSubject(in.GetSubject())+" on "+describe(in.GetResource()), err)
		return
	}
	saveOverride(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *overrideResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state overrideModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	scope, subject := scopeOf(state.ResourceKind, state.ResourceName), subjectOf(state.SubjectKind, state.SubjectName)
	out, err := r.data.Client.Guardrails.GetOverride(ctx, &telescopev1.GetGuardrailOverrideRequest{Resource: scope, Subject: subject})
	if shared.Gone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read the override of "+describeSubject(subject)+" on "+describe(scope), err)
		return
	}
	if !shared.SameObject(ctx, req.Private, "The override of "+describeSubject(subject)+" on "+describe(scope), createdAt(out.GetCreateTime()), &resp.Diagnostics) {
		return
	}
	saveOverride(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *overrideResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan overrideModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := overrideToProto(plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	in.Manager = r.data.Label()
	in.Etag = shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics)
	out, err := r.data.Client.Guardrails.UpdateOverride(ctx, &telescopev1.UpdateGuardrailOverrideRequest{
		GuardrailOverride: in,
		UpdateMask:        &fieldmaskpb.FieldMask{Paths: overrideFields},
	})
	if err != nil {
		plainFields.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "update the override of "+describeSubject(in.GetSubject())+" on "+describe(in.GetResource()), err)
		return
	}
	saveOverride(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *overrideResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state overrideModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	scope, subject := scopeOf(state.ResourceKind, state.ResourceName), subjectOf(state.SubjectKind, state.SubjectName)
	err := r.data.Client.Guardrails.DeleteOverride(ctx, &telescopev1.DeleteGuardrailOverrideRequest{
		Resource:      scope,
		Subject:       subject,
		Etag:          shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics),
		IgnoreManager: r.data.Owns(state.ManagedBy),
	})
	if err != nil && !shared.Gone(err) {
		shared.AddError(&resp.Diagnostics, "delete the override of "+describeSubject(subject)+" on "+describe(scope), err)
	}
}

func (r *overrideResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	scope, subject, err := parseOverrideID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Wrong import ID", err.Error())
		return
	}
	resourceKind, resourceName, _ := scopeValues(scope)
	subjectKind, subjectName, _ := subjectValues(subject)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_kind"), resourceKind)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_name"), resourceName)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("subject_kind"), subjectKind)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("subject_name"), subjectName)...)
}

func overrideToProto(m overrideModel, diags *diag.Diagnostics) *telescopev1.GuardrailOverride {
	return &telescopev1.GuardrailOverride{
		Resource:                scopeOf(m.ResourceKind, m.ResourceName),
		Subject:                 subjectOf(m.SubjectKind, m.SubjectName),
		MaxConcurrentPerUser:    int32Ptr(m.MaxConcurrentPerUser),
		RatePerUser:             rateToProto(rateOf(m.RatePerUser), path.Root("rate_per_user"), diags),
		Timeout:                 shared.DurationToProto(m.Timeout, path.Root("timeout"), diags),
		MaxTimeRange:            shared.DurationToProto(m.MaxTimeRange, path.Root("max_time_range"), diags),
		BypassShared:            m.BypassShared.ValueBool(),
		McpLogsMaxRows:          int32Ptr(m.MCPLogsMaxRows),
		McpLogsMaxBytes:         int32Ptr(m.MCPLogsMaxBytes),
		MaxStreamsPerUser:       int32Ptr(m.MaxStreamsPerUser),
		MaxStreamBytesPerMinute: int32Ptr(m.MaxStreamBytesPerMinute),
		MaxStreamTargets:        int32Ptr(m.MaxStreamTargets),
	}
}

func overrideFromProto(o *telescopev1.GuardrailOverride) overrideModel {
	resourceKind, resourceName, scopeID := scopeValues(o.GetResource())
	subjectKind, subjectName, subjectID := subjectValues(o.GetSubject())
	return overrideModel{
		ID:                      types.StringValue(shared.JoinID(scopeID, subjectID)),
		ResourceKind:            resourceKind,
		ResourceName:            resourceName,
		SubjectKind:             subjectKind,
		SubjectName:             subjectName,
		MaxConcurrentPerUser:    int64Of(o.MaxConcurrentPerUser),
		RatePerUser:             rateValue(rateFromProto(o.GetRatePerUser())),
		Timeout:                 shared.DurationFromProto(o.GetTimeout()),
		MaxTimeRange:            shared.DurationFromProto(o.GetMaxTimeRange()),
		BypassShared:            types.BoolValue(o.GetBypassShared()),
		MCPLogsMaxRows:          int64Of(o.McpLogsMaxRows),
		MCPLogsMaxBytes:         int64Of(o.McpLogsMaxBytes),
		MaxStreamsPerUser:       int64Of(o.MaxStreamsPerUser),
		MaxStreamBytesPerMinute: int64Of(o.MaxStreamBytesPerMinute),
		MaxStreamTargets:        int64Of(o.MaxStreamTargets),
		ManagedBy:               shared.Manager(o.Manager),
	}
}

func saveOverride(ctx context.Context, out *telescopev1.GuardrailOverride, state shared.StateSetter, private shared.PrivateWriter, diags *diag.Diagnostics) {
	m := overrideFromProto(out)
	diags.Append(state.Set(ctx, &m)...)
	shared.Remember(ctx, private, out.GetEtag(), createdAt(out.GetCreateTime()), diags)
}

func createdAt(t *timestamppb.Timestamp) string {
	if t == nil {
		return ""
	}
	return t.AsTime().UTC().Format(time.RFC3339Nano)
}
