package sources

import (
	"context"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type sourceResource struct {
	data *shared.Data
}

var (
	_ resource.ResourceWithConfigure        = (*sourceResource)(nil)
	_ resource.ResourceWithImportState      = (*sourceResource)(nil)
	_ resource.ResourceWithModifyPlan       = (*sourceResource)(nil)
	_ resource.ResourceWithValidateConfig   = (*sourceResource)(nil)
	_ resource.ResourceWithConfigValidators = (*sourceResource)(nil)
)

var fieldNames = shared.Fields{Names: map[string]string{"connection": "connection_slug"}}

func NewSourceResource() resource.Resource {
	return &sourceResource{}
}

func (r *sourceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_source"
}

func (r *sourceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = resourceSchema()
}

func (r *sourceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (r *sourceResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	paths := make([]path.Expression, 0, len(kinds))
	for _, k := range kinds {
		paths = append(paths, path.MatchRoot(k))
	}
	return []resource.ConfigValidator{resourcevalidator.ExactlyOneOf(paths...)}
}

func (r *sourceResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m sourceModel
	if d := req.Config.Get(ctx, &m); d.HasError() {
		return
	}
	for _, p := range validateSource(m) {
		resp.Diagnostics.AddAttributeError(p.path, p.summary, p.detail)
	}
}

func (r *sourceResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	shared.PlanManagedBy(ctx, r.data, &resp.Plan, &resp.Diagnostics)
	var configured types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("execute_query_on_open"), &configured)...)
	if !configured.IsNull() {
		return
	}
	var kubernetes types.Object
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(kindKubernetes), &kubernetes)...)
	if kubernetes.IsUnknown() {
		return
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("execute_query_on_open"), types.BoolValue(kubernetes.IsNull()))...)
}

func (r *sourceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan sourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := toProto(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	in.Manager = r.data.Label()
	out, err := r.data.Client.Sources.Create(ctx, &telescopev1.CreateSourceRequest{Source: in})
	if err != nil {
		fieldNames.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "create source "+plan.Slug.ValueString(), err)
		return
	}
	save(ctx, out, &plan, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *sourceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state sourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.data.Client.Sources.Get(ctx, &telescopev1.GetSourceRequest{Slug: state.Slug.ValueString()})
	if shared.Gone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read source "+state.Slug.ValueString(), err)
		return
	}
	if !shared.SameObject(ctx, req.Private, "Source "+out.GetSlug(), out.GetUid(), &resp.Diagnostics) {
		return
	}
	save(ctx, out, &state, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *sourceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan sourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := toProto(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	in.Manager = r.data.Label()
	in.Etag = shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics)
	out, err := r.data.Client.Sources.Update(ctx, &telescopev1.UpdateSourceRequest{
		Source:     in,
		UpdateMask: &fieldmaskpb.FieldMask{Paths: changedPaths(state, plan)},
	})
	if err != nil {
		fieldNames.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "update source "+plan.Slug.ValueString(), err)
		return
	}
	save(ctx, out, &plan, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *sourceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state sourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.data.Client.Sources.Delete(ctx, &telescopev1.DeleteSourceRequest{
		Slug:          state.Slug.ValueString(),
		Etag:          shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics),
		IgnoreManager: r.data.Owns(state.ManagedBy),
	})
	if err != nil && !shared.Gone(err) {
		shared.AddError(&resp.Diagnostics, "delete source "+state.Slug.ValueString(), err)
	}
}

func (r *sourceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), req.ID)...)
}

var kindPaths = map[string][]string{
	kindClickHouse: {"database", "table", "settings", "columns", "time_column", "date_column", "severity_column", "default_chosen_columns", "scope", "graph_window", "graph_parallel_queries", "order_by", "row_filter"},
	kindStarRocks:  {"catalog", "database", "table", "settings", "columns", "time_column", "date_column", "severity_column", "default_chosen_columns", "scope", "graph_window", "graph_parallel_queries", "order_by", "row_filter"},
	kindDocker:     {"row_filter", "default_chosen_columns", "severity_rules", "column_descriptions"},
	kindKubernetes: {"namespace", "namespace_label_selector", "namespace_field_selector", "pod_label_selector", "pod_field_selector", "max_streams", "row_filter", "default_chosen_columns", "severity_rules", "column_descriptions"},
}

func updatePaths(kind string) []string {
	paths := []string{"name", "description", "connection", "execute_query_on_open", "manager"}
	for _, p := range kindPaths[kind] {
		paths = append(paths, kind+"."+p)
	}
	return paths
}

func changedPaths(state, plan sourceModel) []string {
	paths := updatePaths(plan.kind())
	if !state.descriptions().IsNull() || !plan.descriptions().IsNull() {
		return paths
	}
	return slices.DeleteFunc(paths, func(p string) bool { return p == plan.kind()+".column_descriptions" })
}

func save(ctx context.Context, out *telescopev1.Source, prior *sourceModel, state shared.StateSetter, private shared.PrivateWriter, diags *diag.Diagnostics) {
	m := fromProto(ctx, out, prior, diags)
	diags.Append(state.Set(ctx, &m)...)
	shared.Remember(ctx, private, out.GetEtag(), out.GetUid(), diags)
}
