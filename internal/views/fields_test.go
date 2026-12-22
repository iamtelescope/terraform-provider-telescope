package views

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
		{NewSavedViewResource(), plainFields, "saved_view.slug", "slug", ""},
		{NewSavedViewResource(), plainFields, "saved_view.name", "name", ""},
		{NewSavedViewResource(), plainFields, "saved_view.description", "description", ""},
		{NewSavedViewResource(), plainFields, "saved_view.scope", "scope", ""},
		{NewSavedViewResource(), plainFields, "saved_view.columns", "columns", ""},
		{NewSavedViewResource(), plainFields, "saved_view.query", "query", ""},
		{NewSavedViewResource(), plainFields, "saved_view.time_zone", "time_zone", ""},
		{NewSavedViewResource(), plainFields, "saved_view.start", "start", ""},
		{NewSavedViewResource(), plainFields, "saved_view.end", "end", ""},
		{NewSavedViewResource(), plainFields, "saved_view.limit", "limit", ""},
		{NewSavedViewResource(), plainFields, "saved_view.graph_group_column", "graph_group_column", ""},
		{NewSavedViewResource(), plainFields, "source", "source", ""},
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
