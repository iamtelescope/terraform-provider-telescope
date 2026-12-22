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

var guardrailFields = []string{
	"max_concurrent", "max_concurrent_per_user", "rate", "rate_per_user", "timeout", "max_time_range",
	"mcp_logs_max_rows", "mcp_logs_max_bytes", "max_streams", "max_streams_per_user",
	"max_stream_bytes_per_minute", "max_stream_targets", "manager",
}

type guardrailsValues struct {
	ID                      types.String         `tfsdk:"id"`
	ResourceKind            types.String         `tfsdk:"resource_kind"`
	ResourceName            types.String         `tfsdk:"resource_name"`
	MaxConcurrent           types.Int64          `tfsdk:"max_concurrent"`
	MaxConcurrentPerUser    types.Int64          `tfsdk:"max_concurrent_per_user"`
	Rate                    types.Object         `tfsdk:"rate"`
	RatePerUser             types.Object         `tfsdk:"rate_per_user"`
	Timeout                 shared.SemanticValue `tfsdk:"timeout"`
	MaxTimeRange            shared.SemanticValue `tfsdk:"max_time_range"`
	MCPLogsMaxRows          types.Int64          `tfsdk:"mcp_logs_max_rows"`
	MCPLogsMaxBytes         types.Int64          `tfsdk:"mcp_logs_max_bytes"`
	MaxStreams              types.Int64          `tfsdk:"max_streams"`
	MaxStreamsPerUser       types.Int64          `tfsdk:"max_streams_per_user"`
	MaxStreamBytesPerMinute types.Int64          `tfsdk:"max_stream_bytes_per_minute"`
	MaxStreamTargets        types.Int64          `tfsdk:"max_stream_targets"`
	ManagedBy               types.String         `tfsdk:"managed_by"`
}

type guardrailsModel struct {
	guardrailsValues
	AdoptedEtag types.String `tfsdk:"adopted_etag"`
}

type guardrailsResource struct {
	data *shared.Data
}

var (
	_ resource.ResourceWithConfigure   = (*guardrailsResource)(nil)
	_ resource.ResourceWithImportState = (*guardrailsResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*guardrailsResource)(nil)
)

func NewGuardrailsResource() resource.Resource {
	return &guardrailsResource{}
}

func (r *guardrailsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_guardrails"
}

func (r *guardrailsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resourceKind, resourceName := scopeSchema("that the guardrails belong to")
	resp.Schema = schema.Schema{
		MarkdownDescription: "The guardrails of a connection or a source: the query limits that apply to everyone. Every connection and source always has guardrails, so the create takes them over and the destroy only removes the `managed_by` label; the values stay. The configuration is the whole truth: a limit that it leaves out is removed.",
		Attributes: map[string]schema.Attribute{
			"id":                          shared.IDSchema("`connection/<slug>` or `source/<slug>`, the import ID."),
			"resource_kind":               resourceKind,
			"resource_name":               resourceName,
			"max_concurrent":              countSchema("How many queries can run at the same time for everyone together.", 1),
			"max_concurrent_per_user":     countSchema("How many queries one person can run at the same time.", 1),
			"rate":                        rateSchema("How many queries everyone together can start in a window.", false),
			"rate_per_user":               rateSchema("How many queries one person can start in a window.", false),
			"timeout":                     durationRequired("How long a query can run, from `1s` to `5m`."),
			"max_time_range":              durationSchema("The longest time range that one query can read, from `1m` to `8760h`."),
			"mcp_logs_max_rows":           countSchema("How many rows a log read through MCP returns at most.", 1),
			"mcp_logs_max_bytes":          countSchema("How many bytes a log read through MCP returns at most; at least `1024`.", 1024),
			"max_streams":                 countSchema("How many live streams can run at the same time for everyone together.", 1),
			"max_streams_per_user":        countSchema("How many live streams one person can run at the same time.", 1),
			"max_stream_bytes_per_minute": countSchema("How many bytes a live stream can send in a minute; at least `1024`.", 1024),
			"max_stream_targets":          countSchema("How many targets one live stream can follow.", 1),
			shared.ManagedByAttribute:     shared.ManagedBySchema(),
			adoptedEtagAttribute:          adoptedEtagSchema(),
		},
	}
}

func durationRequired(description string) schema.StringAttribute {
	return schema.StringAttribute{
		CustomType:          shared.DurationType,
		Required:            true,
		MarkdownDescription: description,
		PlanModifiers:       keepDuration(),
	}
}

func (r *guardrailsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (r *guardrailsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	shared.PlanManagedBy(ctx, r.data, &resp.Plan, &resp.Diagnostics)
	if r.data == nil || !isCreate(req.State, req.Plan) {
		return
	}
	var plan guardrailsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	scope := scopeOf(plan.ResourceKind, plan.ResourceName)
	if scope == nil {
		return
	}
	current, err := r.data.Client.Guardrails.Get(ctx, &telescopev1.GetGuardrailsRequest{Resource: scope})
	missing := shared.Gone(err)
	if missing {
		current, err = r.data.Client.Guardrails.GetDefaults(ctx, &telescopev1.GetDefaultGuardrailsRequest{Kind: scope.GetKind()})
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read the guardrails of "+describe(scope), err)
		return
	}
	warnTakeover(&resp.Diagnostics, "guardrails of "+describe(scope), changes(guardrailChanges(guardrailsFromProto(current), plan.guardrailsValues)))
	if !missing {
		setAdoptedEtag(ctx, &resp.Plan, current.GetEtag(), &resp.Diagnostics)
	}
}

func guardrailChanges(current, planned guardrailsValues) []change {
	return []change{
		{"max_concurrent", current.MaxConcurrent, planned.MaxConcurrent},
		{"max_concurrent_per_user", current.MaxConcurrentPerUser, planned.MaxConcurrentPerUser},
		{"rate", current.Rate, planned.Rate},
		{"rate_per_user", current.RatePerUser, planned.RatePerUser},
		{"timeout", current.Timeout, planned.Timeout},
		{"max_time_range", current.MaxTimeRange, planned.MaxTimeRange},
		{"mcp_logs_max_rows", current.MCPLogsMaxRows, planned.MCPLogsMaxRows},
		{"mcp_logs_max_bytes", current.MCPLogsMaxBytes, planned.MCPLogsMaxBytes},
		{"max_streams", current.MaxStreams, planned.MaxStreams},
		{"max_streams_per_user", current.MaxStreamsPerUser, planned.MaxStreamsPerUser},
		{"max_stream_bytes_per_minute", current.MaxStreamBytesPerMinute, planned.MaxStreamBytesPerMinute},
		{"max_stream_targets", current.MaxStreamTargets, planned.MaxStreamTargets},
	}
}

func (r *guardrailsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan guardrailsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	adopted := shared.KnownOr(plan.AdoptedEtag, "")
	r.apply(ctx, plan.guardrailsValues, adopted.ValueString(), adopted, &resp.State, req.Plan.Schema, resp.Private, &resp.Diagnostics)
}

func (r *guardrailsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan guardrailsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	etag := shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics)
	r.apply(ctx, plan.guardrailsValues, etag, shared.KnownOr(plan.AdoptedEtag, ""), &resp.State, req.Plan.Schema, resp.Private, &resp.Diagnostics)
}

func (r *guardrailsResource) apply(ctx context.Context, plan guardrailsValues, etag string, adopted types.String, state shared.StateSetter, schema shared.SchemaTypes, private shared.PrivateWriter, diags *diag.Diagnostics) {
	in := guardrailsToProto(plan, diags)
	if diags.HasError() {
		return
	}
	in.Etag = etag
	in.Manager = r.data.Label()
	out, err := r.data.Client.Guardrails.Update(ctx, &telescopev1.UpdateGuardrailsRequest{
		Guardrails: in,
		UpdateMask: &fieldmaskpb.FieldMask{Paths: guardrailFields},
	})
	if err != nil {
		plainFields.AddError(ctx, diags, schema, "update the guardrails of "+describe(in.GetResource()), err)
		return
	}
	saveGuardrails(ctx, out, adopted, state, private, diags)
}

func (r *guardrailsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state guardrailsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	scope := scopeOf(state.ResourceKind, state.ResourceName)
	if scope == nil {
		resp.Diagnostics.AddError("Wrong state", "The state has no resource_kind or resource_name.")
		return
	}
	out, err := r.data.Client.Guardrails.Get(ctx, &telescopev1.GetGuardrailsRequest{Resource: scope})
	if shared.Gone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read the guardrails of "+describe(scope), err)
		return
	}
	saveGuardrails(ctx, out, shared.KnownOr(state.AdoptedEtag, ""), &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *guardrailsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state guardrailsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !r.data.Owns(state.ManagedBy) {
		return
	}
	scope := scopeOf(state.ResourceKind, state.ResourceName)
	_, err := r.data.Client.Guardrails.Update(ctx, &telescopev1.UpdateGuardrailsRequest{
		Guardrails: &telescopev1.Guardrails{
			Resource: scope,
			Etag:     shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics),
			Manager:  release(),
		},
		UpdateMask:    &fieldmaskpb.FieldMask{Paths: []string{"manager"}},
		IgnoreManager: true,
	})
	if err != nil && !shared.Gone(err) {
		shared.AddError(&resp.Diagnostics, "release the guardrails of "+describe(scope), err)
	}
}

func (r *guardrailsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	scope, err := parseScopeID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Wrong import ID", err.Error())
		return
	}
	resourceKind, resourceName, id := scopeValues(scope)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_kind"), resourceKind)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_name"), resourceName)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(adoptedEtagAttribute), "")...)
}

func guardrailsToProto(m guardrailsValues, diags *diag.Diagnostics) *telescopev1.Guardrails {
	return &telescopev1.Guardrails{
		Resource:                scopeOf(m.ResourceKind, m.ResourceName),
		MaxConcurrent:           int32Ptr(m.MaxConcurrent),
		MaxConcurrentPerUser:    int32Ptr(m.MaxConcurrentPerUser),
		Rate:                    rateToProto(rateOf(m.Rate), path.Root("rate"), diags),
		RatePerUser:             rateToProto(rateOf(m.RatePerUser), path.Root("rate_per_user"), diags),
		Timeout:                 shared.DurationToProto(m.Timeout, path.Root("timeout"), diags),
		MaxTimeRange:            shared.DurationToProto(m.MaxTimeRange, path.Root("max_time_range"), diags),
		McpLogsMaxRows:          int32Ptr(m.MCPLogsMaxRows),
		McpLogsMaxBytes:         int32Ptr(m.MCPLogsMaxBytes),
		MaxStreams:              int32Ptr(m.MaxStreams),
		MaxStreamsPerUser:       int32Ptr(m.MaxStreamsPerUser),
		MaxStreamBytesPerMinute: int32Ptr(m.MaxStreamBytesPerMinute),
		MaxStreamTargets:        int32Ptr(m.MaxStreamTargets),
	}
}

func guardrailsFromProto(g *telescopev1.Guardrails) guardrailsValues {
	resourceKind, resourceName, id := scopeValues(g.GetResource())
	return guardrailsValues{
		ID:                      types.StringValue(id),
		ResourceKind:            resourceKind,
		ResourceName:            resourceName,
		MaxConcurrent:           int64Of(g.MaxConcurrent),
		MaxConcurrentPerUser:    int64Of(g.MaxConcurrentPerUser),
		Rate:                    rateValue(rateFromProto(g.GetRate())),
		RatePerUser:             rateValue(rateFromProto(g.GetRatePerUser())),
		Timeout:                 shared.DurationFromProto(g.GetTimeout()),
		MaxTimeRange:            shared.DurationFromProto(g.GetMaxTimeRange()),
		MCPLogsMaxRows:          int64Of(g.McpLogsMaxRows),
		MCPLogsMaxBytes:         int64Of(g.McpLogsMaxBytes),
		MaxStreams:              int64Of(g.MaxStreams),
		MaxStreamsPerUser:       int64Of(g.MaxStreamsPerUser),
		MaxStreamBytesPerMinute: int64Of(g.MaxStreamBytesPerMinute),
		MaxStreamTargets:        int64Of(g.MaxStreamTargets),
		ManagedBy:               shared.Manager(g.Manager),
	}
}

func saveGuardrails(ctx context.Context, out *telescopev1.Guardrails, adopted types.String, state shared.StateSetter, private shared.PrivateWriter, diags *diag.Diagnostics) {
	m := guardrailsModel{guardrailsValues: guardrailsFromProto(out), AdoptedEtag: adopted}
	diags.Append(state.Set(ctx, &m)...)
	shared.Remember(ctx, private, out.GetEtag(), "", diags)
}
