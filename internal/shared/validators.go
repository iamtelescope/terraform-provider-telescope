package shared

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

type StateSetter interface {
	Set(ctx context.Context, val any) diag.Diagnostics
}

type trimmedValidator struct{}

func Trimmed() validator.String { return trimmedValidator{} }

func (trimmedValidator) Description(context.Context) string {
	return "must not start or end with a space"
}

func (v trimmedValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v trimmedValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	s := req.ConfigValue.ValueString()
	if strings.TrimSpace(s) != s {
		resp.Diagnostics.AddAttributeError(req.Path, "Spaces around the value", "Telescope removes spaces at the start and the end, so the value would never match the configuration. Remove them.")
	}
}

type noPrefixValidator struct {
	prefix string
	why    string
}

func NoPrefix(prefix, why string) validator.String {
	return noPrefixValidator{prefix: prefix, why: why}
}

func (v noPrefixValidator) Description(context.Context) string {
	return "must not start with " + v.prefix
}

func (v noPrefixValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v noPrefixValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if strings.HasPrefix(req.ConfigValue.ValueString(), v.prefix) {
		resp.Diagnostics.AddAttributeError(req.Path, "Reserved prefix", "The value must not start with "+v.prefix+": "+v.why)
	}
}
