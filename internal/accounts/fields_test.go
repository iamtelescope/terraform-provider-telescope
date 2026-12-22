package accounts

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
		{NewUserResource(), plainFields, "user.username", "username", ""},
		{NewUserResource(), plainFields, "user.first_name", "first_name", ""},
		{NewServiceAccountResource(), plainFields, "service_account.slug", "slug", ""},
		{NewServiceAccountResource(), plainFields, "service_account.description", "description", ""},
		{NewServiceAccountTokenResource(), tokenFieldNames, "token.expire_time", "expire_time", ""},
		{NewServiceAccountTokenResource(), tokenFieldNames, "token.mode", "scopes", ""},
		{NewServiceAccountTokenResource(), tokenFieldNames, "service_account", "service_account", ""},
		{NewTokenResource(), tokenFieldNames, "token.scopes", "scopes", ""},
		{NewOAuthGrantResource(), plainFields, "oauth_grant.sources", "sources", ""},
		{NewOAuthGrantResource(), plainFields, "oauth_grant.expire_time", "expire_time", ""},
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
