package limits

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type limitsDataSource struct {
	data *shared.Data
}

func (d *limitsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func dsID(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, MarkdownDescription: description}
}

type guardrailsDataSource struct{ limitsDataSource }

var _ datasource.DataSourceWithConfigure = (*guardrailsDataSource)(nil)

func NewGuardrailsDataSource() datasource.DataSource {
	return &guardrailsDataSource{}
}

func (d *guardrailsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_guardrails"
}

func (d *guardrailsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resourceKind, resourceName := dsScopeSchema("that the guardrails belong to")
	resp.Schema = schema.Schema{
		MarkdownDescription: "The guardrails of a connection or a source. A limit that is not set is null: there is no such limit.",
		Attributes: map[string]schema.Attribute{
			"id":                          dsID("`connection/<slug>` or `source/<slug>`."),
			"resource_kind":               resourceKind,
			"resource_name":               resourceName,
			"max_concurrent":              dsCount("How many queries can run at the same time for everyone together."),
			"max_concurrent_per_user":     dsCount("How many queries one person can run at the same time."),
			"rate":                        dsRateSchema("How many queries everyone together can start in a window."),
			"rate_per_user":               dsRateSchema("How many queries one person can start in a window."),
			"timeout":                     dsDuration("How long a query can run."),
			"max_time_range":              dsDuration("The longest time range that one query can read."),
			"mcp_logs_max_rows":           dsCount("How many rows a log read through MCP returns at most."),
			"mcp_logs_max_bytes":          dsCount("How many bytes a log read through MCP returns at most."),
			"max_streams":                 dsCount("How many live streams can run at the same time for everyone together."),
			"max_streams_per_user":        dsCount("How many live streams one person can run at the same time."),
			"max_stream_bytes_per_minute": dsCount("How many bytes a live stream can send in a minute."),
			"max_stream_targets":          dsCount("How many targets one live stream can follow."),
			shared.ManagedByAttribute:     shared.DataSourceManagedBySchema(),
		},
	}
}

func (d *guardrailsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg guardrailsValues
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	scope := scopeOf(cfg.ResourceKind, cfg.ResourceName)
	out, err := d.data.Client.Guardrails.Get(ctx, &telescopev1.GetGuardrailsRequest{Resource: scope})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read the guardrails of "+describe(scope), err)
		return
	}
	m := guardrailsFromProto(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type overrideDataSource struct{ limitsDataSource }

var _ datasource.DataSourceWithConfigure = (*overrideDataSource)(nil)

func NewOverrideDataSource() datasource.DataSource {
	return &overrideDataSource{}
}

func (d *overrideDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_guardrail_override"
}

func (d *overrideDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resourceKind, resourceName := dsScopeSchema("whose guardrails the override changes")
	subjectKind, subjectName := dsSubjectSchema()
	resp.Schema = schema.Schema{
		MarkdownDescription: "The override of one person or service account on a connection or a source. A null limit is inherited from the guardrails; `0` means no limit.",
		Attributes: map[string]schema.Attribute{
			"id":                          dsID("`<connection|source>/<slug>/<user|service_account>/<name>`."),
			"resource_kind":               resourceKind,
			"resource_name":               resourceName,
			"subject_kind":                subjectKind,
			"subject_name":                subjectName,
			"max_concurrent_per_user":     dsCount("How many queries the subject can run at the same time."),
			"rate_per_user":               dsRateSchema("How many queries the subject can start in a window."),
			"timeout":                     dsDuration("How long a query of the subject can run."),
			"max_time_range":              dsDuration("The longest time range that one query of the subject can read."),
			"bypass_shared":               schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the limits for everyone together do not apply to the subject."},
			"mcp_logs_max_rows":           dsCount("How many rows a log read through MCP returns at most to the subject."),
			"mcp_logs_max_bytes":          dsCount("How many bytes a log read through MCP returns at most to the subject."),
			"max_streams_per_user":        dsCount("How many live streams the subject can run at the same time."),
			"max_stream_bytes_per_minute": dsCount("How many bytes a live stream of the subject can send in a minute."),
			"max_stream_targets":          dsCount("How many targets one live stream of the subject can follow."),
			shared.ManagedByAttribute:     shared.DataSourceManagedBySchema(),
		},
	}
}

func (d *overrideDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg overrideModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	scope, subject := scopeOf(cfg.ResourceKind, cfg.ResourceName), subjectOf(cfg.SubjectKind, cfg.SubjectName)
	out, err := d.data.Client.Guardrails.GetOverride(ctx, &telescopev1.GetGuardrailOverrideRequest{Resource: scope, Subject: subject})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read the override of "+describeSubject(subject)+" on "+describe(scope), err)
		return
	}
	m := overrideFromProto(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type systemGuardrailsDataSource struct{ limitsDataSource }

var _ datasource.DataSourceWithConfigure = (*systemGuardrailsDataSource)(nil)

func NewSystemGuardrailsDataSource() datasource.DataSource {
	return &systemGuardrailsDataSource{}
}

func (d *systemGuardrailsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_system_guardrails"
}

func (d *systemGuardrailsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The system guardrails: the request rates of one person on the whole API and on MCP. A null rate means no limit.",
		Attributes: map[string]schema.Attribute{
			"id":                      dsID("Always `global`."),
			"api_rate_per_user":       dsRateSchema("How many API requests one person can make in a window."),
			"mcp_rate_per_user":       dsRateSchema("How many MCP requests one person can make in a window."),
			shared.ManagedByAttribute: shared.DataSourceManagedBySchema(),
		},
	}
}

func (d *systemGuardrailsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	out, err := d.data.Client.Guardrails.GetSystem(ctx, &telescopev1.GetSystemGuardrailsRequest{})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read the system guardrails", err)
		return
	}
	m := systemGuardrailsFromProto(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type systemOverrideDataSource struct{ limitsDataSource }

var _ datasource.DataSourceWithConfigure = (*systemOverrideDataSource)(nil)

func NewSystemOverrideDataSource() datasource.DataSource {
	return &systemOverrideDataSource{}
}

func (d *systemOverrideDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_system_guardrail_override"
}

func (d *systemOverrideDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	subjectKind, subjectName := dsSubjectSchema()
	resp.Schema = schema.Schema{
		MarkdownDescription: "The system override of one person or service account. A null rate is inherited from the system guardrails; `requests = 0` means no limit.",
		Attributes: map[string]schema.Attribute{
			"id":                      dsID("`<user|service_account>/<name>`."),
			"subject_kind":            subjectKind,
			"subject_name":            subjectName,
			"api_rate_per_user":       dsRateSchema("How many API requests the subject can make in a window."),
			"mcp_rate_per_user":       dsRateSchema("How many MCP requests the subject can make in a window."),
			shared.ManagedByAttribute: shared.DataSourceManagedBySchema(),
		},
	}
}

func (d *systemOverrideDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg systemOverrideModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	subject := subjectOf(cfg.SubjectKind, cfg.SubjectName)
	out, err := d.data.Client.Guardrails.GetSystemOverride(ctx, &telescopev1.GetSystemGuardrailOverrideRequest{Subject: subject})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read the system override of "+describeSubject(subject), err)
		return
	}
	m := systemOverrideFromProto(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type systemSettingsDataSource struct{ limitsDataSource }

var _ datasource.DataSourceWithConfigure = (*systemSettingsDataSource)(nil)

func NewSystemSettingsDataSource() datasource.DataSource {
	return &systemSettingsDataSource{}
}

func (d *systemSettingsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_system_settings"
}

func (d *systemSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The system settings of Telescope.",
		Attributes: map[string]schema.Attribute{
			"id":                      dsID("Always `global`."),
			"mcp_access":              schema.StringAttribute{Computed: true, MarkdownDescription: "Who can use MCP: `off`, `permission` or `everyone`."},
			shared.ManagedByAttribute: shared.DataSourceManagedBySchema(),
		},
	}
}

func (d *systemSettingsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	out, err := d.data.Client.SystemSettings.Get(ctx, &telescopev1.GetSystemSettingsRequest{})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read the system settings", err)
		return
	}
	m := systemSettingsFromProto(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
