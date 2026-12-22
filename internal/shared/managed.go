package shared

import (
	"context"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const ManagedByAttribute = "managed_by"

func ManagedBySchema() schema.StringAttribute {
	return schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "The label of the tool that manages the object in Telescope. The provider sets it to its own `managed_by` on every create and update; a different value means that someone changed the label outside Terraform.",
	}
}

func DataSourceManagedBySchema() dsschema.StringAttribute {
	return dsschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "The label of the tool that manages the object; empty when none does.",
	}
}

func IDSchema(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: description,
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func PlanManagedBy(ctx context.Context, data *Data, plan *tfsdk.Plan, diags *diag.Diagnostics) {
	if data == nil || plan.Raw.IsNull() {
		return
	}
	diags.Append(plan.SetAttribute(ctx, path.Root(ManagedByAttribute), types.StringValue(data.ManagedBy))...)
}

func Manager(v *string) types.String {
	if v == nil {
		return types.StringValue("")
	}
	return types.StringValue(*v)
}
