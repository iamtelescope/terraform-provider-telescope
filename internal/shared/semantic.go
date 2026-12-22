package shared

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/attr/xattr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type Kind int

const (
	KindDuration Kind = iota + 1
	KindTime
)

var (
	DurationType = SemanticType{Kind: KindDuration}
	TimeType     = SemanticType{Kind: KindTime}
)

type SemanticType struct {
	basetypes.StringType
	Kind Kind
}

var _ basetypes.StringTypable = SemanticType{}

func (t SemanticType) Equal(o attr.Type) bool {
	other, ok := o.(SemanticType)
	return ok && other.Kind == t.Kind
}

func (t SemanticType) String() string {
	switch t.Kind {
	case KindDuration:
		return "shared.DurationType"
	case KindTime:
		return "shared.TimeType"
	}
	return "shared.SemanticType"
}

func (t SemanticType) ValueFromString(_ context.Context, in basetypes.StringValue) (basetypes.StringValuable, diag.Diagnostics) {
	return SemanticValue{StringValue: in, Kind: t.Kind}, nil
}

func (t SemanticType) ValueFromTerraform(ctx context.Context, in tftypes.Value) (attr.Value, error) {
	v, err := t.StringType.ValueFromTerraform(ctx, in)
	if err != nil {
		return nil, err
	}
	s, ok := v.(basetypes.StringValue)
	if !ok {
		return nil, fmt.Errorf("unexpected value type %T", v)
	}
	out, diags := t.ValueFromString(ctx, s)
	if diags.HasError() {
		return nil, fmt.Errorf("cannot convert the value: %v", diags)
	}
	return out, nil
}

func (t SemanticType) ValueType(context.Context) attr.Value {
	return SemanticValue{Kind: t.Kind}
}

type SemanticValue struct {
	basetypes.StringValue
	Kind Kind
}

var (
	_ basetypes.StringValuableWithSemanticEquals = SemanticValue{}
	_ xattr.ValidateableAttribute                = SemanticValue{}
)

func NewDuration(v string) SemanticValue {
	return SemanticValue{StringValue: basetypes.NewStringValue(v), Kind: KindDuration}
}

func NullDuration() SemanticValue {
	return SemanticValue{StringValue: basetypes.NewStringNull(), Kind: KindDuration}
}

func NewTime(v string) SemanticValue {
	return SemanticValue{StringValue: basetypes.NewStringValue(v), Kind: KindTime}
}

func NullTime() SemanticValue {
	return SemanticValue{StringValue: basetypes.NewStringNull(), Kind: KindTime}
}

func (v SemanticValue) Type(context.Context) attr.Type {
	return SemanticType{Kind: v.Kind}
}

func (v SemanticValue) Equal(o attr.Value) bool {
	other, ok := o.(SemanticValue)
	return ok && other.Kind == v.Kind && v.StringValue.Equal(other.StringValue)
}

func (v SemanticValue) StringSemanticEquals(_ context.Context, newValuable basetypes.StringValuable) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	other, ok := newValuable.(SemanticValue)
	if !ok {
		diags.AddError("Wrong value type", fmt.Sprintf("Expected SemanticValue, got %T. This is a bug in the provider.", newValuable))
		return false, diags
	}
	return SameMeaning(v.Kind, v.ValueString(), other.ValueString()), diags
}

func (v SemanticValue) ValidateAttribute(_ context.Context, req xattr.ValidateAttributeRequest, resp *xattr.ValidateAttributeResponse) {
	if v.IsNull() || v.IsUnknown() {
		return
	}
	switch v.Kind {
	case KindDuration:
		if _, err := time.ParseDuration(v.ValueString()); err != nil {
			resp.Diagnostics.AddAttributeError(req.Path, "Wrong duration", fmt.Sprintf("%q is not a duration like 30s, 5m or 1h30m.", v.ValueString()))
		}
	case KindTime:
		if _, err := time.Parse(time.RFC3339Nano, v.ValueString()); err != nil {
			resp.Diagnostics.AddAttributeError(req.Path, "Wrong time", fmt.Sprintf("%q is not a time like 2026-01-02T15:04:05Z.", v.ValueString()))
		}
	}
}

func SameMeaning(kind Kind, a, b string) bool {
	if a == b {
		return true
	}
	switch kind {
	case KindDuration:
		da, errA := time.ParseDuration(a)
		db, errB := time.ParseDuration(b)
		return errA == nil && errB == nil && da == db
	case KindTime:
		ta, errA := time.Parse(time.RFC3339Nano, a)
		tb, errB := time.Parse(time.RFC3339Nano, b)
		return errA == nil && errB == nil && ta.Equal(tb)
	}
	return false
}

func DurationToProto(v SemanticValue, p path.Path, diags *diag.Diagnostics) *durationpb.Duration {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	d, err := time.ParseDuration(v.ValueString())
	if err != nil {
		diags.AddAttributeError(p, "Wrong duration", err.Error())
		return nil
	}
	return durationpb.New(d)
}

func DurationFromProto(d *durationpb.Duration) SemanticValue {
	if d == nil {
		return NullDuration()
	}
	return NewDuration(FormatDuration(d.AsDuration()))
}

func FormatDuration(d time.Duration) string {
	if d == 0 {
		return "0s"
	}
	for _, u := range []struct {
		unit   time.Duration
		suffix string
	}{{time.Hour, "h"}, {time.Minute, "m"}, {time.Second, "s"}, {time.Millisecond, "ms"}} {
		if d%u.unit == 0 {
			return fmt.Sprintf("%d%s", d/u.unit, u.suffix)
		}
	}
	return d.String()
}

func TimeToProto(v SemanticValue, p path.Path, diags *diag.Diagnostics) *timestamppb.Timestamp {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, v.ValueString())
	if err != nil {
		diags.AddAttributeError(p, "Wrong time", err.Error())
		return nil
	}
	return timestamppb.New(t)
}

func TimeFromProto(t *timestamppb.Timestamp) SemanticValue {
	if t == nil {
		return NullTime()
	}
	return NewTime(t.AsTime().UTC().Format(time.RFC3339Nano))
}
