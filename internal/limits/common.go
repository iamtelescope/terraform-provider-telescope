package limits

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

const (
	adoptedEtagAttribute = "adopted_etag"
	globalID             = "global"
)

var plainFields shared.Fields

type rateModel struct {
	Requests types.Int64          `tfsdk:"requests"`
	Period   shared.SemanticValue `tfsdk:"period"`
}

var rateAttrTypes = map[string]attr.Type{
	"requests": types.Int64Type,
	"period":   shared.DurationType,
}

func rateOf(v types.Object) *rateModel {
	if !shared.Known(v) {
		return nil
	}
	m := &rateModel{Requests: types.Int64Null(), Period: shared.NullDuration()}
	if n, ok := v.Attributes()["requests"].(types.Int64); ok {
		m.Requests = n
	}
	if p, ok := v.Attributes()["period"].(shared.SemanticValue); ok {
		m.Period = p
	}
	return m
}

func rateValue(m *rateModel) types.Object {
	if m == nil {
		return types.ObjectNull(rateAttrTypes)
	}
	return types.ObjectValueMust(rateAttrTypes, map[string]attr.Value{"requests": m.Requests, "period": m.Period})
}

func rateSchema(description string, zeroAllowed bool) schema.SingleNestedAttribute {
	min := int64(1)
	period := schema.StringAttribute{
		CustomType:          shared.DurationType,
		Required:            true,
		MarkdownDescription: "The window, such as `1m` or `1h`.",
		PlanModifiers:       keepDuration(),
	}
	if zeroAllowed {
		min = 0
		period.Required = false
		period.Optional = true
		period.MarkdownDescription = "The window, such as `1m` or `1h`. Required when `requests` is above 0; left out when `requests` is 0."
	}
	return schema.SingleNestedAttribute{
		Optional:            true,
		MarkdownDescription: description,
		Attributes: map[string]schema.Attribute{
			"requests": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "How many requests the window allows.",
				Validators:          []validator.Int64{int64validator.Between(min, math.MaxInt32)},
			},
			"period": period,
		},
	}
}

func dsRateSchema(description string) dsschema.SingleNestedAttribute {
	return dsschema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: description,
		Attributes: map[string]dsschema.Attribute{
			"requests": dsschema.Int64Attribute{Computed: true, MarkdownDescription: "How many requests the window allows; 0 means no limit."},
			"period":   dsschema.StringAttribute{CustomType: shared.DurationType, Computed: true, MarkdownDescription: "The window."},
		},
	}
}

func checkRate(r *rateModel, p path.Path, diags *diag.Diagnostics) {
	if r == nil || r.Requests.IsUnknown() || r.Period.IsUnknown() || r.Requests.IsNull() {
		return
	}
	switch {
	case r.Requests.ValueInt64() == 0 && !r.Period.IsNull():
		diags.AddAttributeError(p.AtName("period"), "Period with no limit", "With requests = 0 there is no limit, and Telescope keeps no period. Leave period out.")
	case r.Requests.ValueInt64() > 0 && r.Period.IsNull():
		diags.AddAttributeError(p.AtName("period"), "Missing period", "A rate with requests above 0 needs a period.")
	}
}

func rateToProto(r *rateModel, p path.Path, diags *diag.Diagnostics) *telescopev1.RateLimit {
	if r == nil {
		return nil
	}
	out := &telescopev1.RateLimit{Requests: int32(r.Requests.ValueInt64())}
	if out.Requests > 0 {
		out.Period = shared.DurationToProto(r.Period, p.AtName("period"), diags)
	}
	return out
}

func rateFromProto(r *telescopev1.RateLimit) *rateModel {
	if r == nil {
		return nil
	}
	m := &rateModel{Requests: types.Int64Value(int64(r.GetRequests())), Period: shared.NullDuration()}
	if r.GetRequests() > 0 && r.GetPeriod() != nil {
		m.Period = shared.DurationFromProto(r.GetPeriod())
	}
	return m
}

func int32Ptr(v types.Int64) *int32 {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	n := int32(v.ValueInt64())
	return &n
}

func int64Of(v *int32) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

func countSchema(description string, min int64) schema.Int64Attribute {
	return schema.Int64Attribute{
		Optional:            true,
		MarkdownDescription: description,
		Validators:          []validator.Int64{int64validator.Between(min, math.MaxInt32)},
	}
}

func durationSchema(description string) schema.StringAttribute {
	return schema.StringAttribute{
		CustomType:          shared.DurationType,
		Optional:            true,
		MarkdownDescription: description,
		PlanModifiers:       keepDuration(),
	}
}

func keepDuration() []planmodifier.String {
	return []planmodifier.String{shared.KeepKind(shared.KindDuration)}
}

func dsCount(description string) dsschema.Int64Attribute {
	return dsschema.Int64Attribute{Computed: true, MarkdownDescription: description}
}

func dsDuration(description string) dsschema.StringAttribute {
	return dsschema.StringAttribute{CustomType: shared.DurationType, Computed: true, MarkdownDescription: description}
}

func adoptedEtagSchema() schema.StringAttribute {
	return schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "The version of the values that Terraform took over on create. The create refuses to apply when the values changed in Telescope after the plan. Terraform reports this as an \"inconsistent final plan\" for this attribute: run the plan again and look at it once more.",
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

var (
	scopeKinds   = []string{"connection", "source"}
	subjectKinds = []string{"user", "service_account"}
)

func replaced() []planmodifier.String {
	return []planmodifier.String{stringplanmodifier.RequiresReplace()}
}

func scopeSchema(what string) (schema.StringAttribute, schema.StringAttribute) {
	return schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The kind of the resource " + what + ": `connection` or `source`. A change makes a new resource.",
			Validators:          []validator.String{stringvalidator.OneOf(scopeKinds...)},
			PlanModifiers:       replaced(),
		}, schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The slug of the connection or the source. A change makes a new resource.",
			Validators:          shared.SlugValidators(),
			PlanModifiers:       replaced(),
		}
}

func dsScopeSchema(what string) (dsschema.StringAttribute, dsschema.StringAttribute) {
	return dsschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The kind of the resource " + what + ": `connection` or `source`.",
			Validators:          []validator.String{stringvalidator.OneOf(scopeKinds...)},
		}, dsschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The slug of the connection or the source.",
			Validators:          shared.SlugValidators(),
		}
}

func subjectSchema() (schema.StringAttribute, schema.StringAttribute) {
	return schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Whom the override is for: `user` or `service_account`. A change makes a new resource.",
			Validators:          []validator.String{stringvalidator.OneOf(subjectKinds...)},
			PlanModifiers:       replaced(),
		}, schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The username of the person or the slug of the service account. A change makes a new resource.",
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1), shared.Trimmed()},
			PlanModifiers:       replaced(),
		}
}

func dsSubjectSchema() (dsschema.StringAttribute, dsschema.StringAttribute) {
	return dsschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Whom the override is for: `user` or `service_account`.",
			Validators:          []validator.String{stringvalidator.OneOf(subjectKinds...)},
		}, dsschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The username of the person or the slug of the service account.",
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		}
}

func scopeOf(kind, name types.String) *telescopev1.Resource {
	if !shared.Known(kind) || !shared.Known(name) {
		return nil
	}
	r, err := parseScope(kind.ValueString(), name.ValueString())
	if err != nil {
		return nil
	}
	return r
}

func scopeValues(r *telescopev1.Resource) (kind, name types.String, id string) {
	k := shared.EnumName(r.GetKind().String(), "RESOURCE_KIND_")
	return types.StringValue(k), types.StringValue(r.GetName()), shared.JoinID(k, r.GetName())
}

func subjectOf(kind, name types.String) *telescopev1.Subject {
	if !shared.Known(kind) || !shared.Known(name) {
		return nil
	}
	s, err := parseSubject(kind.ValueString(), name.ValueString())
	if err != nil {
		return nil
	}
	return s
}

func subjectValues(s *telescopev1.Subject) (kind, name types.String, id string) {
	k := shared.EnumName(s.GetKind().String(), "SUBJECT_KIND_")
	return types.StringValue(k), types.StringValue(s.GetName()), shared.JoinID(k, s.GetName())
}

func describe(r *telescopev1.Resource) string {
	return shared.EnumName(r.GetKind().String(), "RESOURCE_KIND_") + " " + r.GetName()
}

func describeSubject(s *telescopev1.Subject) string {
	return strings.ReplaceAll(shared.EnumName(s.GetKind().String(), "SUBJECT_KIND_"), "_", " ") + " " + s.GetName()
}

func parseScope(kind, name string) (*telescopev1.Resource, error) {
	switch kind {
	case "connection":
		return &telescopev1.Resource{Kind: telescopev1.ResourceKind_RESOURCE_KIND_CONNECTION, Name: name}, nil
	case "source":
		return &telescopev1.Resource{Kind: telescopev1.ResourceKind_RESOURCE_KIND_SOURCE, Name: name}, nil
	}
	return nil, fmt.Errorf("the kind %q must be connection or source", kind)
}

func parseSubject(kind, name string) (*telescopev1.Subject, error) {
	switch kind {
	case "user":
		return &telescopev1.Subject{Kind: telescopev1.SubjectKind_SUBJECT_KIND_USER, Name: name}, nil
	case "service_account":
		return &telescopev1.Subject{Kind: telescopev1.SubjectKind_SUBJECT_KIND_SERVICE_ACCOUNT, Name: name}, nil
	}
	return nil, fmt.Errorf("the kind %q must be user or service_account", kind)
}

func splitParts(id string, n int, form string) ([]string, error) {
	parts := strings.SplitN(id, shared.IDSeparator, n)
	if len(parts) != n {
		return nil, fmt.Errorf("the import ID %q must have the form %s", id, form)
	}
	for _, p := range parts {
		if p == "" {
			return nil, fmt.Errorf("the import ID %q must have the form %s", id, form)
		}
	}
	return parts, nil
}

func parseScopeID(id string) (*telescopev1.Resource, error) {
	parts, err := splitParts(id, 2, "<connection|source>/<slug>")
	if err != nil {
		return nil, err
	}
	if strings.Contains(parts[1], shared.IDSeparator) {
		return nil, fmt.Errorf("the import ID %q must have the form <connection|source>/<slug>", id)
	}
	return parseScope(parts[0], parts[1])
}

func parseSubjectID(id string) (*telescopev1.Subject, error) {
	parts, err := splitParts(id, 2, "<user|service_account>/<name>")
	if err != nil {
		return nil, err
	}
	return parseSubject(parts[0], parts[1])
}

func parseOverrideID(id string) (*telescopev1.Resource, *telescopev1.Subject, error) {
	parts, err := splitParts(id, 4, "<connection|source>/<slug>/<user|service_account>/<name>")
	if err != nil {
		return nil, nil, err
	}
	scope, err := parseScope(parts[0], parts[1])
	if err != nil {
		return nil, nil, err
	}
	subject, err := parseSubject(parts[2], parts[3])
	if err != nil {
		return nil, nil, err
	}
	return scope, subject, nil
}

func display(v any) string {
	switch x := v.(type) {
	case types.Int64:
		switch {
		case x.IsUnknown():
			return "(known after apply)"
		case x.IsNull():
			return "none"
		}
		return strconv.FormatInt(x.ValueInt64(), 10)
	case shared.SemanticValue:
		switch {
		case x.IsUnknown():
			return "(known after apply)"
		case x.IsNull():
			return "none"
		}
		return x.ValueString()
	case types.String:
		switch {
		case x.IsUnknown():
			return "(known after apply)"
		case x.IsNull(), x.ValueString() == "":
			return "none"
		}
		return x.ValueString()
	case types.Object:
		if x.IsUnknown() {
			return "(known after apply)"
		}
		return display(rateOf(x))
	case *rateModel:
		switch {
		case x == nil:
			return "none"
		case x.Requests.IsUnknown():
			return "(known after apply)"
		case x.Requests.ValueInt64() == 0:
			return "0 (no limit)"
		}
		return fmt.Sprintf("%d per %s", x.Requests.ValueInt64(), display(x.Period))
	}
	return fmt.Sprint(v)
}

func sameValue(a, b any) bool {
	switch x := a.(type) {
	case shared.SemanticValue:
		y, ok := b.(shared.SemanticValue)
		if !ok || x.IsUnknown() || y.IsUnknown() {
			return false
		}
		if x.IsNull() || y.IsNull() {
			return x.IsNull() == y.IsNull()
		}
		return shared.SameMeaning(shared.KindDuration, x.ValueString(), y.ValueString())
	case types.Object:
		y, ok := b.(types.Object)
		if !ok || x.IsUnknown() || y.IsUnknown() {
			return false
		}
		return sameValue(rateOf(x), rateOf(y))
	case *rateModel:
		y, ok := b.(*rateModel)
		if !ok {
			return false
		}
		if x == nil || y == nil {
			return x == nil && y == nil
		}
		if x.Requests.IsUnknown() || y.Requests.IsUnknown() || x.Requests.ValueInt64() != y.Requests.ValueInt64() {
			return false
		}
		return x.Requests.ValueInt64() == 0 || sameValue(x.Period, y.Period)
	}
	return display(a) == display(b)
}

type change struct {
	name    string
	current any
	planned any
}

func changes(list []change) []string {
	var out []string
	for _, c := range list {
		if !sameValue(c.current, c.planned) {
			out = append(out, fmt.Sprintf("%s: %s -> %s", c.name, display(c.current), display(c.planned)))
		}
	}
	sort.Strings(out)
	return out
}

func warnTakeover(diags *diag.Diagnostics, what string, list []string) {
	if len(list) == 0 {
		return
	}
	diags.AddWarning("Terraform takes over "+what,
		"The "+what+" always exist in Telescope, and this resource takes them over with the values of the configuration. A limit that the configuration leaves out is removed. These values change:\n  "+strings.Join(list, "\n  "))
}

func isCreate(state tfsdk.State, plan tfsdk.Plan) bool {
	return state.Raw.IsNull() && !plan.Raw.IsNull()
}

func setAdoptedEtag(ctx context.Context, plan *tfsdk.Plan, etag string, diags *diag.Diagnostics) {
	diags.Append(plan.SetAttribute(ctx, path.Root(adoptedEtagAttribute), types.StringValue(etag))...)
}

func release() *string {
	empty := ""
	return &empty
}

func ownState(ctx context.Context, data *shared.Data, state tfsdk.State, diags *diag.Diagnostics) bool {
	var managedBy types.String
	diags.Append(state.GetAttribute(ctx, path.Root(shared.ManagedByAttribute), &managedBy)...)
	return data.Owns(managedBy)
}
