package shared

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const AdoptedRevisionAttribute = "adopted_revision"

type keepMeaning struct {
	same func(a, b string) bool
}

func KeepMeaning(same func(a, b string) bool) planmodifier.String {
	return keepMeaning{same: same}
}

func KeepKind(kind Kind) planmodifier.String {
	return KeepMeaning(func(a, b string) bool { return SameMeaning(kind, a, b) })
}

func (m keepMeaning) Description(context.Context) string {
	return "Another spelling of the same value is no change."
}

func (m keepMeaning) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m keepMeaning) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !Known(req.StateValue) || !Known(req.PlanValue) || !Known(req.ConfigValue) {
		return
	}
	if m.same(req.StateValue.ValueString(), req.PlanValue.ValueString()) {
		resp.PlanValue = req.StateValue
	}
}

func AdoptedRevisionSchema() schema.StringAttribute {
	return schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "The version of the list that Terraform took over on create. The create refuses to apply when the list changed in Telescope after the plan. Terraform reports this as an \"inconsistent final plan\" for this attribute: run the plan again and look at it once more.",
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func KnownOr(v types.String, fallback string) types.String {
	if !Known(v) {
		return types.StringValue(fallback)
	}
	return v
}
