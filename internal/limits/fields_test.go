package limits

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

func TestServerFieldsPointAtAttributes(t *testing.T) {
	cases := []struct {
		resource resource.Resource
		fields   shared.Fields
		server   string
		path     string
		rest     string
	}{
		{NewGuardrailsResource(), plainFields, "guardrails.timeout", "timeout", ""},
		{NewGuardrailsResource(), plainFields, "guardrails.rate_per_user.period", "rate_per_user.period", ""},
		{NewGuardrailsResource(), plainFields, "guardrails.resource.name", "resource_name", ""},
		{NewOverrideResource(), plainFields, "guardrail_override.subject.name", "subject_name", ""},
		{NewOverrideResource(), plainFields, "guardrail_override.max_concurrent_per_user", "max_concurrent_per_user", ""},
		{NewSystemOverrideResource(), plainFields, "system_guardrail_override.api_rate_per_user.requests", "api_rate_per_user.requests", ""},
		{NewSystemGuardrailsResource(), plainFields, "system_guardrails.mcp_rate_per_user", "mcp_rate_per_user", ""},
		{NewSystemSettingsResource(), plainFields, "system_settings.mcp_access", "mcp_access", ""},
	}
	for _, c := range cases {
		var resp resource.SchemaResponse
		c.resource.Schema(context.Background(), resource.SchemaRequest{}, &resp)
		p, rest, found := c.fields.Locate(context.Background(), resp.Schema, c.server)
		if found != (c.path != "") || p.String() != c.path || rest != c.rest {
			t.Errorf("%s: got %q, rest %q, found %v; want %q, rest %q", c.server, p, rest, found, c.path, c.rest)
		}
	}
}
