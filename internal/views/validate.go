package views

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"google.golang.org/grpc/codes"

	"github.com/iamtelescope/telescope/api/client"
	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

var diagnosticFields = map[string]string{
	"query":         "query",
	"columns":       "columns",
	"group_column":  "graph_group_column",
	"raw_query":     "raw_query",
	"query.columns": "columns",
}

var missingColumnCodes = []string{"unknown_column", "unknown_column_value", "unknown_transformer_arg_column", "value_not_allowed"}

type expressions struct {
	Source      string
	Query       string
	Columns     string
	GroupColumn string
	RawQuery    string
}

func (e expressions) empty() bool {
	return e.Query == "" && e.Columns == "" && e.GroupColumn == "" && e.RawQuery == ""
}

func checkQuery(ctx context.Context, c *client.Client, e expressions, atPlan bool, diags *diag.Diagnostics) {
	if e.empty() {
		return
	}
	resp, err := c.Query.Validate(ctx, &telescopev1.ValidateQueryRequest{
		Source:      e.Source,
		Query:       e.Query,
		Columns:     e.Columns,
		GroupColumn: e.GroupColumn,
		RawQuery:    e.RawQuery,
	})
	if err != nil {
		var ce *client.Error
		if errors.As(err, &ce) {
			if atPlan && ce.Code == codes.NotFound {
				return
			}
			if len(ce.Diagnostics) > 0 {
				report(ce.Diagnostics, atPlan, diags)
				return
			}
		}
		shared.AddError(diags, "check the query of saved view against source "+e.Source, err)
		return
	}
	report(resp.GetDiagnostics(), atPlan, diags)
	if !resp.GetValid() && !diags.HasError() && len(resp.GetDiagnostics()) == 0 {
		diags.AddError("The query is not valid", "Telescope refused the expressions of the saved view on source "+e.Source+".")
	}
}

func report(list []*telescopev1.QueryDiagnostic, atPlan bool, diags *diag.Diagnostics) {
	for _, d := range list {
		attr := attributeOf(d.GetField())
		summary := "Wrong " + attr
		detail := describe(d)
		if d.GetSeverity() == telescopev1.QueryDiagnosticSeverity_QUERY_DIAGNOSTIC_SEVERITY_WARNING {
			diags.AddAttributeWarning(path.Root(attr), "Warning in "+attr, detail)
			continue
		}
		if atPlan && slices.Contains(missingColumnCodes, d.GetCode()) {
			diags.AddAttributeWarning(path.Root(attr), summary+" (checked in the plan)", detail+". The apply fails unless this run changes the source.")
			continue
		}
		diags.AddAttributeError(path.Root(attr), summary, detail)
	}
}

func attributeOf(field string) string {
	if a, ok := diagnosticFields[field]; ok {
		return a
	}
	best, out := "", "query"
	for prefix, a := range diagnosticFields {
		if strings.HasPrefix(field, prefix+".") && len(prefix) > len(best) {
			best, out = prefix, a
		}
	}
	return out
}

func describe(d *telescopev1.QueryDiagnostic) string {
	msg := d.GetMessage()
	if r := d.GetRange(); r != nil && (r.GetStart() != 0 || r.GetEnd() != 0) {
		msg = fmt.Sprintf("%s (characters %d to %d)", msg, r.GetStart(), r.GetEnd())
	}
	if code := d.GetCode(); code != "" {
		msg += " [" + code + "]"
	}
	return msg
}
