package connections

import (
	"context"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"
)

func ch(dest string) shape { return shape{kind: kindClickHouse, destination: dest} }

func set(v string) secretInput { return secretInput{set: true, known: true, value: v} }

func TestPlanSecrets(t *testing.T) {
	rev := map[string]string{secretPassword: "r1"}
	cases := []struct {
		name    string
		f       secretFacts
		send    []string
		drifted []string
		missing []string
		touches bool
	}{
		{
			name: "nothing changed",
			f:    secretFacts{before: ch("a"), after: ch("a"), config: map[string]secretInput{secretPassword: set("p")}, seen: rev, applied: rev},
		},
		{
			name:    "changed outside",
			f:       secretFacts{before: ch("a"), after: ch("a"), config: map[string]secretInput{secretPassword: set("p")}, seen: map[string]string{secretPassword: "r2"}, applied: rev},
			send:    []string{secretPassword},
			drifted: []string{secretPassword},
			touches: true,
		},
		{
			name: "changed outside but not in the configuration",
			f:    secretFacts{before: ch("a"), after: ch("a"), config: map[string]secretInput{}, seen: map[string]string{secretPassword: "r2"}, applied: rev},
		},
		{
			name:    "cleared outside",
			f:       secretFacts{before: ch("a"), after: ch("a"), config: map[string]secretInput{secretPassword: set("p")}, seen: map[string]string{}, applied: rev},
			send:    []string{secretPassword},
			drifted: []string{secretPassword},
			touches: true,
		},
		{
			name:    "cleared in the configuration",
			f:       secretFacts{before: ch("a"), after: ch("a"), config: map[string]secretInput{secretPassword: set("")}, seen: rev, applied: rev},
			send:    []string{secretPassword},
			touches: true,
		},
		{
			name: "empty in the configuration and not stored",
			f:    secretFacts{before: ch("a"), after: ch("a"), config: map[string]secretInput{secretPassword: set("")}, seen: map[string]string{}, applied: map[string]string{}},
		},
		{
			name:    "set in the configuration and not stored",
			f:       secretFacts{before: ch("a"), after: ch("a"), config: map[string]secretInput{secretPassword: set("p")}, seen: map[string]string{}, applied: map[string]string{}},
			send:    []string{secretPassword},
			touches: true,
		},
		{
			name:    "new version",
			f:       secretFacts{before: ch("a"), after: ch("a"), versionChanged: true, config: map[string]secretInput{secretPassword: set("p"), secretClientCertKey: set("k")}, seen: map[string]string{secretPassword: "r1", secretClientCertKey: "k1"}, applied: map[string]string{secretPassword: "r1", secretClientCertKey: "k1"}},
			send:    []string{secretClientCertKey, secretPassword},
			touches: true,
		},
		{
			name:    "new destination with the secret",
			f:       secretFacts{before: ch("a"), after: ch("b"), config: map[string]secretInput{secretPassword: set("p")}, seen: rev, applied: rev},
			send:    []string{secretPassword},
			touches: true,
		},
		{
			name:    "new destination without the secret",
			f:       secretFacts{before: ch("a"), after: ch("b"), config: map[string]secretInput{}, seen: rev, applied: rev},
			missing: []string{secretPassword},
		},
		{
			name:    "unknown destination",
			f:       secretFacts{before: ch("a"), after: shape{kind: kindClickHouse, unknown: true}, config: map[string]secretInput{}, seen: rev, applied: rev},
			touches: true,
		},
		{
			name:    "unknown secret",
			f:       secretFacts{before: ch("a"), after: ch("a"), config: map[string]secretInput{secretPassword: {set: true}}, seen: rev, applied: rev},
			send:    []string{secretPassword},
			touches: true,
		},
		{
			name: "revisions of a secret out of the configuration differ",
			f: secretFacts{before: ch("a"), after: ch("a"), config: map[string]secretInput{},
				seen: map[string]string{secretPassword: "r2"}, applied: rev},
			touches: false,
		},
		{
			name: "auth switch to credentials",
			f: secretFacts{
				before: shape{kind: kindKubernetes, branch: branchKubeconfig}, after: shape{kind: kindKubernetes, branch: branchCredentials, destination: "s"},
				config: map[string]secretInput{secretToken: set("t")},
				seen:   map[string]string{secretKubeconfig: "k1"}, applied: map[string]string{secretKubeconfig: "k1"},
			},
			send:    []string{secretToken},
			touches: true,
		},
		{
			name: "kubeconfig from content to path",
			f: secretFacts{
				before: shape{kind: kindKubernetes, branch: branchKubeconfig}, after: shape{kind: kindKubernetes, branch: branchKubeconfig, path: "/k"},
				config: map[string]secretInput{},
				seen:   map[string]string{secretKubeconfig: "k1"}, applied: map[string]string{secretKubeconfig: "k1"},
			},
			touches: true,
		},
		{
			name: "kubeconfig from path to content",
			f: secretFacts{
				before: shape{kind: kindKubernetes, branch: branchKubeconfig, path: "/k"}, after: shape{kind: kindKubernetes, branch: branchKubeconfig},
				config: map[string]secretInput{secretKubeconfig: set("apiVersion: v1")},
				seen:   map[string]string{}, applied: map[string]string{},
			},
			send:    []string{secretKubeconfig},
			touches: true,
		},
		{
			name: "docker has no secrets",
			f:    secretFacts{before: shape{kind: kindDocker}, after: shape{kind: kindDocker}, versionChanged: true, seen: map[string]string{}, applied: map[string]string{}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := planSecrets(c.f)
			if !slices.Equal(p.send, c.send) || !slices.Equal(p.drifted, c.drifted) || !slices.Equal(p.missing, c.missing) {
				t.Fatalf("send %v drifted %v missing %v; want %v %v %v", p.send, p.drifted, p.missing, c.send, c.drifted, c.missing)
			}
			if p.touches != c.touches {
				t.Fatalf("touches %v, want %v", p.touches, c.touches)
			}
		})
	}
}

func TestUpdatePathsAreConcrete(t *testing.T) {
	cases := []struct {
		s    shape
		send []string
		want []string
	}{
		{
			s:    shape{kind: kindStarRocks},
			send: []string{secretPassword},
			want: []string{"name", "description", "manager", "starrocks.host", "starrocks.port", "starrocks.user", "starrocks.ssl", "starrocks.verify", "starrocks.ca_cert", "starrocks.client_cert", "starrocks.server_host_name", "starrocks.password"},
		},
		{
			s:    shape{kind: kindDocker},
			want: []string{"name", "description", "manager", "docker.address"},
		},
		{
			s:    shape{kind: kindKubernetes, branch: branchCredentials},
			send: []string{secretToken, secretClientKeyData},
			want: []string{"name", "description", "manager", "kubernetes.max_concurrent_requests", "kubernetes.credentials.server", "kubernetes.credentials.ca_data", "kubernetes.credentials.tls_server_name", "kubernetes.credentials.client_cert_data", "kubernetes.credentials.token", "kubernetes.credentials.client_key_data"},
		},
		{
			s:    shape{kind: kindKubernetes, branch: branchKubeconfig},
			send: []string{secretKubeconfig},
			want: []string{"name", "description", "manager", "kubernetes.max_concurrent_requests", "kubernetes.kubeconfig.path", "kubernetes.kubeconfig.context_filter", "kubernetes.kubeconfig.content"},
		},
		{
			s:    shape{kind: kindKubernetes, branch: branchInCluster},
			want: []string{"name", "description", "manager", "kubernetes.max_concurrent_requests", "kubernetes.in_cluster"},
		},
	}
	for _, c := range cases {
		got := updatePaths(c.s, c.send)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s/%s: got %v, want %v", c.s.kind, c.s.branch, got, c.want)
		}
		for _, p := range got {
			if p == "clickhouse" || p == "starrocks" || p == "kubernetes" || p == "docker" || p == "kubernetes.credentials" || p == "kubernetes.kubeconfig" {
				t.Errorf("whole block in the mask: %s", p)
			}
		}
	}
}

func TestCreateSendsOnlyNonEmptySecretsOfTheBranch(t *testing.T) {
	config := map[string]secretInput{secretToken: set("t"), secretClientKeyData: set(""), secretKubeconfig: set("x")}
	got := createSecrets(shape{kind: kindKubernetes, branch: branchCredentials}, config)
	if !slices.Equal(got, []string{secretToken}) {
		t.Fatalf("got %v", got)
	}
}

func TestFromProtoNormalizesAbsentValues(t *testing.T) {
	ctx := context.Background()
	var diags diag.Diagnostics
	ssl, verify := true, false
	m := fromProto(ctx, &telescopev1.Connection{
		Slug: "c", Name: "C",
		Config: &telescopev1.Connection_Clickhouse{Clickhouse: &telescopev1.ClickHouseConnection{Host: "h", Port: 9000, User: "u", Ssl: &ssl, Verify: &verify}},
	}, &diags)
	v := objectAs[serverModel](ctx, m.ClickHouse, &diags)
	if diags.HasError() || v == nil {
		t.Fatalf("%v", diags)
	}
	if v.CACert.ValueString() != "" || v.CACert.IsNull() || v.ServerHostName.IsNull() || v.ClientCert.IsNull() {
		t.Fatalf("absent optional strings must be empty strings: %+v", v)
	}
	if !v.PasswordWO.IsNull() || !v.ClientCertKeyWO.IsNull() {
		t.Fatal("write-only values must be null in the state")
	}
	if !m.StarRocks.IsNull() || !m.Docker.IsNull() || !m.Kubernetes.IsNull() {
		t.Fatal("other kinds must be null")
	}

	m = fromProto(ctx, &telescopev1.Connection{
		Slug: "k", Name: "K",
		Config: &telescopev1.Connection_Kubernetes{Kubernetes: &telescopev1.KubernetesConnection{
			Auth: &telescopev1.KubernetesConnection_Kubeconfig{Kubeconfig: &telescopev1.KubernetesKubeconfig{Path: "/k"}},
		}},
	}, &diags)
	k := objectAs[kubernetesModel](ctx, m.Kubernetes, &diags)
	kc := objectAs[kubeconfigModel](ctx, k.Kubeconfig, &diags)
	if diags.HasError() {
		t.Fatalf("%v", diags)
	}
	if !k.MaxConcurrentRequests.IsNull() {
		t.Fatal("max_concurrent_requests not set must stay null")
	}
	if kc.ContextFilter.IsNull() || kc.ContextFilter.ValueString() != "" {
		t.Fatal("context_filter not set must be an empty string")
	}
	if s := shapeOf(ctx, m, &diags); s.branch != branchKubeconfig || s.path != "/k" || len(secretKeys(s)) != 0 {
		t.Fatalf("shape %+v", s)
	}
}

func TestToProtoRoundTrip(t *testing.T) {
	ctx := context.Background()
	var diags diag.Diagnostics
	in := &telescopev1.Connection{
		Slug: "k", Name: "K",
		Config: &telescopev1.Connection_Kubernetes{Kubernetes: &telescopev1.KubernetesConnection{
			MaxConcurrentRequests: ptr(int32(4)),
			Auth: &telescopev1.KubernetesConnection_Credentials{Credentials: &telescopev1.KubernetesCredentials{
				Server: "https://k", TlsServerName: "n",
			}},
		}},
	}
	m := fromProto(ctx, in, &diags)
	out := m.toProto(ctx, map[string]string{secretToken: "t"}, &diags)
	if diags.HasError() {
		t.Fatalf("%v", diags)
	}
	c := out.GetKubernetes().GetCredentials()
	if c.GetServer() != "https://k" || c.GetTlsServerName() != "n" || c.GetToken() != "t" || out.GetKubernetes().GetMaxConcurrentRequests() != 4 {
		t.Fatalf("got %v", out)
	}
}

func TestModelsMatchTheSchemas(t *testing.T) {
	ctx := context.Background()
	var rs resource.SchemaResponse
	NewConnectionResource().Schema(ctx, resource.SchemaRequest{}, &rs)
	var ds datasource.SchemaResponse
	NewConnectionDataSource().Schema(ctx, datasource.SchemaRequest{}, &ds)
	ssl := true
	conns := []*telescopev1.Connection{
		{Slug: "a", Config: &telescopev1.Connection_Clickhouse{Clickhouse: &telescopev1.ClickHouseConnection{Ssl: &ssl, Verify: &ssl}}},
		{Slug: "b", Config: &telescopev1.Connection_Starrocks{Starrocks: &telescopev1.StarRocksConnection{}}},
		{Slug: "c", Config: &telescopev1.Connection_Docker{Docker: &telescopev1.DockerConnection{Address: "x"}}},
		{Slug: "d", Config: &telescopev1.Connection_Kubernetes{Kubernetes: &telescopev1.KubernetesConnection{Auth: &telescopev1.KubernetesConnection_InCluster{InCluster: &telescopev1.KubernetesInCluster{}}}}},
		{Slug: "e", Config: &telescopev1.Connection_Kubernetes{Kubernetes: &telescopev1.KubernetesConnection{Auth: &telescopev1.KubernetesConnection_Credentials{Credentials: &telescopev1.KubernetesCredentials{}}}}},
		{Slug: "f", SecretStates: map[string]*telescopev1.SecretState{secretKubeconfig: {Revision: "1"}}, Config: &telescopev1.Connection_Kubernetes{Kubernetes: &telescopev1.KubernetesConnection{Auth: &telescopev1.KubernetesConnection_Kubeconfig{Kubeconfig: &telescopev1.KubernetesKubeconfig{}}}}},
	}
	for _, c := range conns {
		var diags diag.Diagnostics
		state := tfsdk.State{Schema: rs.Schema, Raw: tftypes.NewValue(rs.Schema.Type().TerraformType(ctx), nil)}
		(&connectionResource{}).save(ctx, c, types.Int64Null(), nil, &state, nil, &diags)
		data := tfsdk.State{Schema: ds.Schema, Raw: tftypes.NewValue(ds.Schema.Type().TerraformType(ctx), nil)}
		m := connectionDataFromProto(ctx, c, &diags)
		diags.Append(data.Set(ctx, &m)...)
		if diags.HasError() {
			t.Fatalf("%s: %v", c.GetSlug(), diags)
		}
		var back connectionModel
		diags.Append(state.Get(ctx, &back)...)
		if diags.HasError() {
			t.Fatalf("%s: %v", c.GetSlug(), diags)
		}
	}
}

func TestSchemasAreValid(t *testing.T) {
	ctx := context.Background()
	for _, f := range Resources() {
		var resp resource.SchemaResponse
		f().Schema(ctx, resource.SchemaRequest{}, &resp)
		resp.Diagnostics.Append(resp.Schema.ValidateImplementation(ctx)...)
		if resp.Diagnostics.HasError() {
			t.Fatalf("%v", resp.Diagnostics)
		}
	}
	for _, f := range DataSources() {
		var resp datasource.SchemaResponse
		f().Schema(ctx, datasource.SchemaRequest{}, &resp)
		resp.Diagnostics.Append(resp.Schema.ValidateImplementation(ctx)...)
		if resp.Diagnostics.HasError() {
			t.Fatalf("%v", resp.Diagnostics)
		}
	}
}
