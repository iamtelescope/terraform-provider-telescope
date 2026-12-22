package views

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/attr/xattr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

var relativeTime = regexp.MustCompile(`^now(?:-(\d+)([dhms]))?$`)

type timePointType struct {
	basetypes.StringType
}

var _ basetypes.StringTypable = timePointType{}

func (t timePointType) Equal(o attr.Type) bool {
	_, ok := o.(timePointType)
	return ok
}

func (t timePointType) String() string { return "views.timePointType" }

func (t timePointType) ValueFromString(_ context.Context, in basetypes.StringValue) (basetypes.StringValuable, diag.Diagnostics) {
	return timePoint{StringValue: in}, nil
}

func (t timePointType) ValueFromTerraform(ctx context.Context, in tftypes.Value) (attr.Value, error) {
	v, err := t.StringType.ValueFromTerraform(ctx, in)
	if err != nil {
		return nil, err
	}
	s, ok := v.(basetypes.StringValue)
	if !ok {
		return nil, fmt.Errorf("unexpected value type %T", v)
	}
	return timePoint{StringValue: s}, nil
}

func (t timePointType) ValueType(context.Context) attr.Value { return timePoint{} }

type timePoint struct {
	basetypes.StringValue
}

var (
	_ basetypes.StringValuableWithSemanticEquals = timePoint{}
	_ xattr.ValidateableAttribute                = timePoint{}
)

func newTimePoint(v string) timePoint {
	if v == "" {
		return timePoint{StringValue: basetypes.NewStringNull()}
	}
	return timePoint{StringValue: basetypes.NewStringValue(v)}
}

func (v timePoint) Type(context.Context) attr.Type { return timePointType{} }

func (v timePoint) Equal(o attr.Value) bool {
	other, ok := o.(timePoint)
	return ok && v.StringValue.Equal(other.StringValue)
}

func (v timePoint) StringSemanticEquals(_ context.Context, newValuable basetypes.StringValuable) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	other, ok := newValuable.(timePoint)
	if !ok {
		diags.AddError("Wrong value type", fmt.Sprintf("Expected timePoint, got %T. This is a bug in the provider.", newValuable))
		return false, diags
	}
	return sameTimePoint(v.ValueString(), other.ValueString()), diags
}

func (v timePoint) ValidateAttribute(_ context.Context, req xattr.ValidateAttributeRequest, resp *xattr.ValidateAttributeResponse) {
	if v.IsNull() || v.IsUnknown() {
		return
	}
	if !validTimePoint(v.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Wrong time",
			fmt.Sprintf("%q is neither a time like 2026-01-02T15:04:05Z nor \"now\" or \"now-N\" with a unit of d, h, m or s, such as \"now-15m\".", v.ValueString()))
	}
}

func validTimePoint(s string) bool {
	if relativeTime.MatchString(s) {
		return true
	}
	_, err := time.Parse(time.RFC3339Nano, s)
	return err == nil
}

func sameTimePoint(a, b string) bool {
	if a == b {
		return true
	}
	ta, errA := time.Parse(time.RFC3339Nano, a)
	tb, errB := time.Parse(time.RFC3339Nano, b)
	if errA != nil || errB != nil {
		return false
	}
	return ta.Truncate(time.Millisecond).Equal(tb.Truncate(time.Millisecond))
}
