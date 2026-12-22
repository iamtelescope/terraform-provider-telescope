package views

import (
	"context"
	"math"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

var scopes = []string{"personal", "source"}

var updatePaths = []string{
	"name", "description", "scope", "shared", "columns", "query", "raw_query", "start", "end",
	"time_zone", "limit", "graph_group_column", "show_graph", "context_columns", "manager",
}

type savedViewResource struct {
	data *shared.Data

	whoOnce sync.Once
	who     string
	whoErr  error
}

type savedViewModel struct {
	ID               types.String `tfsdk:"id"`
	Source           types.String `tfsdk:"source"`
	Slug             types.String `tfsdk:"slug"`
	Name             types.String `tfsdk:"name"`
	Description      types.String `tfsdk:"description"`
	Scope            types.String `tfsdk:"scope"`
	Shared           types.Bool   `tfsdk:"shared"`
	Columns          types.String `tfsdk:"columns"`
	Query            types.String `tfsdk:"query"`
	RawQuery         types.String `tfsdk:"raw_query"`
	Start            timePoint    `tfsdk:"start"`
	End              timePoint    `tfsdk:"end"`
	TimeZone         types.String `tfsdk:"time_zone"`
	Limit            types.Int64  `tfsdk:"limit"`
	GraphGroupColumn types.String `tfsdk:"graph_group_column"`
	ShowGraph        types.Bool   `tfsdk:"show_graph"`
	ContextColumns   types.Map    `tfsdk:"context_columns"`
	Owner            types.String `tfsdk:"owner"`
	ManagedBy        types.String `tfsdk:"managed_by"`
}

var (
	_ resource.ResourceWithConfigure   = (*savedViewResource)(nil)
	_ resource.ResourceWithImportState = (*savedViewResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*savedViewResource)(nil)
)

var plainFields shared.Fields

func NewSavedViewResource() resource.Resource {
	return &savedViewResource{}
}

func (r *savedViewResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_saved_view"
}

func (r *savedViewResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A saved view of a source: a query, columns and a time range under a name. A `personal` view belongs to the identity the provider works as; a `source` view is shared with everyone who reads the source and needs `manage_saved_views` on it. A `raw_query` needs `raw_query` on the source. The query is checked against the source in `terraform plan`; a column that the source does not have yet is a warning there and an error in the apply, because the same run may add it.",
		Attributes: map[string]schema.Attribute{
			"id": shared.IDSchema("`<source>/<slug>`, the import ID."),
			"source": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The slug of the source. A change makes a new view.",
				Validators:          shared.SlugValidators(),
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The address of the view, unique in the source. A change makes a new view.",
				Validators:          shared.SlugValidators(),
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The name people see.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 255), shared.Trimmed()},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				MarkdownDescription: "What the view shows.",
				Validators:          []validator.String{stringvalidator.LengthAtMost(4096)},
			},
			"scope": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "`personal` (the view of the identity the provider works as) or `source` (a view of the source for everyone who reads it). A change moves the view in place.",
				Validators:          []validator.String{stringvalidator.OneOf(scopes...)},
			},
			"shared": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "A `personal` view that others who read the source may see. Default: `false`.",
			},
			"columns": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The FlyQL columns expression. Not set: the columns of the source.",
			},
			"query": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				MarkdownDescription: "The FlyQL filter.",
			},
			"raw_query": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				MarkdownDescription: "A filter in the language of the source, such as SQL. Needs `raw_query` on the source.",
			},
			"start": schema.StringAttribute{
				Optional:            true,
				CustomType:          timePointType{},
				MarkdownDescription: "The start of the time range: an RFC 3339 time, `now`, or `now-N` with a unit of `d`, `h`, `m` or `s`, such as `now-15m`. Telescope keeps an absolute time in UTC to the millisecond; the same moment in another zone is no change.",
				PlanModifiers:       []planmodifier.String{shared.KeepMeaning(sameTimePoint)},
			},
			"end": schema.StringAttribute{
				Optional:            true,
				CustomType:          timePointType{},
				MarkdownDescription: "The end of the time range, in the same form as `start`.",
				PlanModifiers:       []planmodifier.String{shared.KeepMeaning(sameTimePoint)},
			},
			"time_zone": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				MarkdownDescription: "The IANA time zone the view shows times in, such as `Europe/Berlin`. Empty: the zone of the browser.",
			},
			"limit": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(0),
				MarkdownDescription: "The number of rows. `0`: the default of the source.",
				Validators:          []validator.Int64{int64validator.Between(0, math.MaxInt32)},
			},
			"graph_group_column": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The column the graph groups by.",
			},
			"show_graph": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Whether the graph is shown. Not set: the default of the explorer.",
			},
			"context_columns": schema.MapAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Values of the context columns of a Docker or Kubernetes source, by column.",
				Validators:          []validator.Map{mapvalidator.SizeAtLeast(1)},
			},
			"owner": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The username of the person, or the slug of the service account, who made the view.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			shared.ManagedByAttribute: shared.ManagedBySchema(),
		},
	}
}

func (r *savedViewResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (r *savedViewResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	shared.PlanManagedBy(ctx, r.data, &resp.Plan, &resp.Diagnostics)
	if r.data == nil || req.Plan.Raw.IsNull() {
		return
	}
	var plan savedViewModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	e, ok := expressionsOf(plan)
	if !ok {
		return
	}
	if !req.State.Raw.IsNull() {
		var state savedViewModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if before, ok := expressionsOf(state); ok && before == e {
			return
		}
	}
	checkQuery(ctx, r.data.Client, e, true, &resp.Diagnostics)
}

func (r *savedViewResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan savedViewModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if e, ok := expressionsOf(plan); ok {
		checkQuery(ctx, r.data.Client, e, false, &resp.Diagnostics)
	}
	in := toProto(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	in.Manager = r.data.Label()
	out, err := r.data.Client.SavedViews.Create(ctx, &telescopev1.CreateSavedViewRequest{Source: plan.Source.ValueString(), SavedView: in})
	if err != nil {
		plainFields.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "create saved view "+plan.Slug.ValueString(), err)
		return
	}
	save(ctx, plan.Source.ValueString(), out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *savedViewResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state savedViewModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	source, slug := state.Source.ValueString(), state.Slug.ValueString()
	out, err := r.data.Client.SavedViews.Get(ctx, &telescopev1.GetSavedViewRequest{Source: source, Slug: slug})
	if shared.Gone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read saved view "+slug, err)
		return
	}
	if !shared.SameObject(ctx, req.Private, "Saved view "+slug, out.GetUid(), &resp.Diagnostics) {
		return
	}
	if !r.ownedByCaller(ctx, out, &resp.Diagnostics) {
		return
	}
	save(ctx, source, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *savedViewResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan savedViewModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if e, ok := expressionsOf(plan); ok {
		checkQuery(ctx, r.data.Client, e, false, &resp.Diagnostics)
	}
	in := toProto(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	in.Manager = r.data.Label()
	in.Etag = shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics)
	out, err := r.data.Client.SavedViews.Update(ctx, &telescopev1.UpdateSavedViewRequest{
		Source:     plan.Source.ValueString(),
		SavedView:  in,
		UpdateMask: &fieldmaskpb.FieldMask{Paths: updatePaths},
	})
	if err != nil {
		plainFields.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "update saved view "+plan.Slug.ValueString(), err)
		return
	}
	save(ctx, plan.Source.ValueString(), out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *savedViewResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state savedViewModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.data.Client.SavedViews.Delete(ctx, &telescopev1.DeleteSavedViewRequest{
		Source:        state.Source.ValueString(),
		Slug:          state.Slug.ValueString(),
		Etag:          shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics),
		IgnoreManager: r.data.Owns(state.ManagedBy),
	})
	if err != nil && !shared.Gone(err) {
		shared.AddError(&resp.Diagnostics, "delete saved view "+state.Slug.ValueString(), err)
	}
}

func (r *savedViewResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := shared.SplitID(req.ID, "source", "slug")
	if err != nil {
		resp.Diagnostics.AddError("Wrong import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("source"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), parts[1])...)
}

func (r *savedViewResource) caller(ctx context.Context) (string, error) {
	r.whoOnce.Do(func() {
		who, err := r.data.Client.Identity.WhoAmI(ctx, &telescopev1.WhoAmiRequest{})
		if err != nil {
			r.whoErr = err
			return
		}
		r.who = who.GetName()
	})
	return r.who, r.whoErr
}

func (r *savedViewResource) ownedByCaller(ctx context.Context, out *telescopev1.SavedView, diags *diag.Diagnostics) bool {
	if out.GetScope() != telescopev1.SavedViewScope_SAVED_VIEW_SCOPE_PERSONAL {
		return true
	}
	who, err := r.caller(ctx)
	if err != nil {
		shared.AddError(diags, "read who the provider works as", err)
		return false
	}
	if out.GetOwner() == who {
		return true
	}
	diags.AddError("Saved view "+out.GetSlug()+" belongs to someone else",
		"It is a personal view of "+out.GetOwner()+", and the provider works as "+who+". "+
			"A personal view is managed only by its owner: use the owner's token, or remove the view from the state with terraform state rm.")
	return false
}

func expressionsOf(m savedViewModel) (expressions, bool) {
	if !shared.Known(m.Source) {
		return expressions{}, false
	}
	for _, v := range []types.String{m.Query, m.Columns, m.GraphGroupColumn, m.RawQuery} {
		if v.IsUnknown() {
			return expressions{}, false
		}
	}
	return expressions{
		Source:      m.Source.ValueString(),
		Query:       m.Query.ValueString(),
		Columns:     m.Columns.ValueString(),
		GroupColumn: m.GraphGroupColumn.ValueString(),
		RawQuery:    m.RawQuery.ValueString(),
	}, true
}

func scopeOf(name string) telescopev1.SavedViewScope {
	v, _ := shared.EnumValue(name, "SAVED_VIEW_SCOPE_", telescopev1.SavedViewScope_value)
	return telescopev1.SavedViewScope(v)
}

func toProto(ctx context.Context, m savedViewModel, diags *diag.Diagnostics) *telescopev1.SavedView {
	v := &telescopev1.SavedView{
		Slug:        m.Slug.ValueString(),
		Name:        m.Name.ValueString(),
		Description: m.Description.ValueString(),
		Scope:       scopeOf(m.Scope.ValueString()),
		Shared:      m.Shared.ValueBool(),
		Query:       m.Query.ValueString(),
		RawQuery:    m.RawQuery.ValueString(),
		Start:       m.Start.ValueString(),
		End:         m.End.ValueString(),
		TimeZone:    m.TimeZone.ValueString(),
		Limit:       int32(m.Limit.ValueInt64()),
	}
	if shared.Known(m.Columns) {
		s := m.Columns.ValueString()
		v.Columns = &s
	}
	if shared.Known(m.GraphGroupColumn) {
		s := m.GraphGroupColumn.ValueString()
		v.GraphGroupColumn = &s
	}
	if shared.Known(m.ShowGraph) {
		b := m.ShowGraph.ValueBool()
		v.ShowGraph = &b
	}
	if shared.Known(m.ContextColumns) {
		cols := map[string]string{}
		diags.Append(m.ContextColumns.ElementsAs(ctx, &cols, false)...)
		v.ContextColumns = cols
	}
	return v
}

func modelOf(ctx context.Context, source string, out *telescopev1.SavedView, diags *diag.Diagnostics) savedViewModel {
	m := savedViewModel{
		ID:               types.StringValue(shared.JoinID(source, out.GetSlug())),
		Source:           types.StringValue(source),
		Slug:             types.StringValue(out.GetSlug()),
		Name:             types.StringValue(out.GetName()),
		Description:      types.StringValue(out.GetDescription()),
		Scope:            types.StringValue(shared.EnumName(out.GetScope().String(), "SAVED_VIEW_SCOPE_")),
		Shared:           types.BoolValue(out.GetShared()),
		Columns:          types.StringPointerValue(out.Columns),
		Query:            types.StringValue(out.GetQuery()),
		RawQuery:         types.StringValue(out.GetRawQuery()),
		Start:            newTimePoint(out.GetStart()),
		End:              newTimePoint(out.GetEnd()),
		TimeZone:         types.StringValue(out.GetTimeZone()),
		Limit:            types.Int64Value(int64(out.GetLimit())),
		GraphGroupColumn: types.StringPointerValue(out.GraphGroupColumn),
		ShowGraph:        types.BoolPointerValue(out.ShowGraph),
		ContextColumns:   types.MapNull(types.StringType),
		Owner:            types.StringValue(out.GetOwner()),
		ManagedBy:        shared.Manager(out.Manager),
	}
	if len(out.GetContextColumns()) > 0 {
		cols, d := types.MapValueFrom(ctx, types.StringType, out.GetContextColumns())
		diags.Append(d...)
		m.ContextColumns = cols
	}
	return m
}

func save(ctx context.Context, source string, out *telescopev1.SavedView, state shared.StateSetter, private shared.PrivateWriter, diags *diag.Diagnostics) {
	m := modelOf(ctx, source, out, diags)
	diags.Append(state.Set(ctx, &m)...)
	shared.Remember(ctx, private, out.GetEtag(), out.GetUid(), diags)
}
