package sources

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
		{NewSourceResource(), fieldNames, "source.connection", "connection_slug", ""},
		{NewSourceResource(), fieldNames, "source.type", "type", ""},
		{NewSourceResource(), fieldNames, "source.clickhouse", "clickhouse", ""},
		{NewSourceResource(), fieldNames, "source.clickhouse.columns", "clickhouse.columns", ""},
		{NewSourceResource(), fieldNames, "source.clickhouse.graph_window", "clickhouse.graph_window", ""},
		{NewSourceResource(), fieldNames, "source.clickhouse.row_filter", "clickhouse.row_filter", ""},
		{NewSourceResource(), fieldNames, "source.starrocks.time_column", "starrocks.time_column", ""},
		{NewSourceResource(), fieldNames, "source.kubernetes.severity_rules", "kubernetes.severity_rules", ""},
		{NewSourceResource(), fieldNames, "source.docker.column_descriptions", "docker.column_descriptions", ""},
		{NewSourceResource(), fieldNames, "source.clickhouse.columns[1].type", "clickhouse.columns", "[1].type"},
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
