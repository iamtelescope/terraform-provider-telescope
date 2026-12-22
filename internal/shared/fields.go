package shared

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"google.golang.org/grpc/codes"

	"github.com/iamtelescope/telescope/api/client"
	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"
)

type SchemaTypes interface {
	TypeAtPath(ctx context.Context, p path.Path) (attr.Type, diag.Diagnostics)
}

type Fields struct {
	Names map[string]string
	Item  func(i int) string
}

type FieldError struct {
	Path   path.Path
	Found  bool
	Detail string
}

var requestObjects = []string{
	"connection", "source", "saved_view", "role", "group", "service_account", "user", "token", "oauth_grant",
	"guardrails", "guardrail_override", "system_guardrails", "system_guardrail_override", "system_settings",
}

var commonNames = map[string]string{
	"resource":      "resource_kind",
	"resource.kind": "resource_kind",
	"resource.name": "resource_name",
	"subject":       "subject_name",
	"subject.kind":  "subject_kind",
	"subject.name":  "subject_name",
	"manager":       ManagedByAttribute,
}

func (f Fields) name(field string) string {
	for _, names := range []map[string]string{f.Names, commonNames} {
		if to, ok := names[field]; ok {
			return to
		}
	}
	end := strings.IndexAny(field, ".[")
	if end < 0 {
		return field
	}
	if to, ok := f.Names[field[:end]]; ok {
		return to + field[end:]
	}
	return field
}

func (f Fields) Locate(ctx context.Context, schema SchemaTypes, field string) (p path.Path, rest string, found bool) {
	if first, tail, ok := strings.Cut(field, "."); ok && slices.Contains(requestObjects, first) {
		field = tail
	}
	left := f.name(field)
	for left != "" {
		end := strings.IndexAny(left, ".[")
		name := left
		if end >= 0 {
			name = left[:end]
		}
		next := path.Root(name)
		if found {
			next = p.AtName(name)
		}
		if _, diags := schema.TypeAtPath(ctx, next); diags.HasError() {
			return p, left, found
		}
		p, found = next, true
		if end < 0 {
			return p, "", true
		}
		if left[end] == '[' {
			return p, left[end:], true
		}
		left = left[end+1:]
	}
	return p, "", found
}

func (f Fields) detail(rest, message string) string {
	if rest == "" {
		return message
	}
	if f.Item != nil && strings.HasPrefix(rest, "[") {
		if index, tail, ok := strings.Cut(rest[1:], "]"); ok {
			if i, err := strconv.Atoi(index); err == nil {
				if item := f.Item(i); item != "" {
					return strings.TrimSuffix(item+" "+strings.TrimPrefix(tail, "."), " ") + ": " + message
				}
			}
		}
	}
	return rest + ": " + message
}

func (f Fields) Errors(ctx context.Context, schema SchemaTypes, err error) []FieldError {
	var e *client.Error
	if schema == nil || !errors.As(err, &e) || e.Code != codes.InvalidArgument || len(e.Fields) == 0 {
		return nil
	}
	exists := e.Reason == telescopev1.ErrorReason_ALREADY_EXISTS
	if !exists && e.Reason != telescopev1.ErrorReason_ERROR_REASON_UNSPECIFIED {
		return nil
	}
	names := make([]string, 0, len(e.Fields))
	for name := range e.Fields {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]FieldError, 0, len(names))
	for _, name := range names {
		p, rest, found := f.Locate(ctx, schema, name)
		fe := FieldError{Path: p, Found: found}
		switch {
		case exists:
			_, fe.Detail = Explain("", err)
		case found:
			fe.Detail = "Telescope refused the value. " + f.detail(rest, e.Fields[name])
		default:
			fe.Detail = "Telescope refused the values. " + name + ": " + e.Fields[name]
		}
		out = append(out, fe)
	}
	return out
}

func (f Fields) AddError(ctx context.Context, diags *diag.Diagnostics, schema SchemaTypes, action string, err error) {
	list := f.Errors(ctx, schema, err)
	if len(list) == 0 {
		AddError(diags, action, err)
		return
	}
	for _, fe := range list {
		if fe.Found {
			diags.AddAttributeError(fe.Path, "Cannot "+action, fe.Detail)
		} else {
			diags.AddError("Cannot "+action, fe.Detail)
		}
	}
}
