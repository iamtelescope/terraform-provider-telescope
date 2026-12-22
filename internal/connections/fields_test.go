package connections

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
		{NewConnectionResource(), fieldNames, "connection.slug", "slug", ""},
		{NewConnectionResource(), fieldNames, "connection.name", "name", ""},
		{NewConnectionResource(), fieldNames, "connection.clickhouse.host", "clickhouse.host", ""},
		{NewConnectionResource(), fieldNames, "connection.clickhouse.password", "clickhouse.password_wo", ""},
		{NewConnectionResource(), fieldNames, "connection.clickhouse.client_cert_key", "clickhouse.client_cert_key_wo", ""},
		{NewConnectionResource(), fieldNames, "connection.starrocks.password", "starrocks.password_wo", ""},
		{NewConnectionResource(), fieldNames, "connection.starrocks.client_cert_key", "starrocks.client_cert_key_wo", ""},
		{NewConnectionResource(), fieldNames, "connection.docker.address", "docker.address", ""},
		{NewConnectionResource(), fieldNames, "connection.kubernetes.max_concurrent_requests", "kubernetes.max_concurrent_requests", ""},
		{NewConnectionResource(), fieldNames, "connection.kubernetes.credentials.server", "kubernetes.credentials.server", ""},
		{NewConnectionResource(), fieldNames, "connection.kubernetes.credentials.token", "kubernetes.credentials.token_wo", ""},
		{NewConnectionResource(), fieldNames, "connection.kubernetes.credentials.client_key_data", "kubernetes.credentials.client_key_data_wo", ""},
		{NewConnectionResource(), fieldNames, "connection.kubernetes.kubeconfig.content", "kubernetes.kubeconfig.content_wo", ""},
		{NewConnectionResource(), fieldNames, "connection.kubernetes.kubeconfig.path", "kubernetes.kubeconfig.path", ""},
		{NewConnectionResource(), fieldNames, "connection.kubernetes.auth", "kubernetes", "auth"},
		{NewConnectionResource(), fieldNames, "connection", "", "connection"},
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
