package connections

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type shape struct {
	kind        string
	branch      string
	path        string
	destination string
	unknown     bool
}

type secretInput struct {
	set   bool
	known bool
	value string
}

type secretFacts struct {
	before         shape
	after          shape
	versionChanged bool
	config         map[string]secretInput
	seen           map[string]string
	applied        map[string]string
}

type secretPlan struct {
	send    []string
	drifted []string
	missing []string
	touches bool
}

var serverFields = []string{"host", "port", "user", "ssl", "verify", "ca_cert", "client_cert", "server_host_name"}

func secretKeys(s shape) []string {
	switch s.kind {
	case kindClickHouse, kindStarRocks:
		return []string{secretClientCertKey, secretPassword}
	case kindKubernetes:
		switch s.branch {
		case branchCredentials:
			return []string{secretClientKeyData, secretToken}
		case branchKubeconfig:
			if s.path == "" {
				return []string{secretKubeconfig}
			}
		}
	}
	return nil
}

func planSecrets(f secretFacts) secretPlan {
	var p secretPlan
	switched := f.before.kind != f.after.kind || f.before.branch != f.after.branch
	unknown := f.before.unknown || f.after.unknown
	retarget := !switched && (f.after.unknown || f.after.destination != "" && f.before.destination != f.after.destination)
	for _, k := range secretKeys(f.after) {
		in := f.config[k]
		_, stored := f.seen[k]
		if !in.set {
			if retarget && stored && !unknown {
				p.missing = append(p.missing, k)
			}
			continue
		}
		if !in.known {
			p.touches = true
		}
		drifted := !switched && f.seen[k] != f.applied[k]
		absent := in.known && (in.value != "") != stored
		if drifted {
			p.drifted = append(p.drifted, k)
		}
		if drifted || absent || switched || retarget || f.versionChanged || !in.known {
			p.send = append(p.send, k)
		}
	}
	p.touches = p.touches || unknown || len(p.send) > 0 || switched || f.before.path != f.after.path
	return p
}

func createSecrets(s shape, config map[string]secretInput) []string {
	var out []string
	for _, k := range secretKeys(s) {
		if in := config[k]; in.set && in.value != "" {
			out = append(out, k)
		}
	}
	return out
}

func secretPath(kind, key string) string {
	switch key {
	case secretToken, secretClientKeyData:
		return kindKubernetes + "." + branchCredentials + "." + key
	case secretKubeconfig:
		return kindKubernetes + "." + branchKubeconfig + ".content"
	}
	return kind + "." + key
}

func updatePaths(s shape, send []string) []string {
	paths := []string{"name", "description", "manager"}
	switch s.kind {
	case kindClickHouse, kindStarRocks:
		for _, f := range serverFields {
			paths = append(paths, s.kind+"."+f)
		}
	case kindDocker:
		paths = append(paths, "docker.address")
	case kindKubernetes:
		paths = append(paths, "kubernetes.max_concurrent_requests")
		switch s.branch {
		case branchCredentials:
			for _, f := range []string{"server", "ca_data", "tls_server_name", "client_cert_data"} {
				paths = append(paths, "kubernetes.credentials."+f)
			}
		case branchKubeconfig:
			paths = append(paths, "kubernetes.kubeconfig.path", "kubernetes.kubeconfig.context_filter")
		case branchInCluster:
			paths = append(paths, "kubernetes.in_cluster")
		}
	}
	for _, k := range send {
		paths = append(paths, secretPath(s.kind, k))
	}
	return paths
}

func secretAttribute(s shape, key string) path.Path {
	switch key {
	case secretToken:
		return path.Root(kindKubernetes).AtName(branchCredentials).AtName("token_wo")
	case secretClientKeyData:
		return path.Root(kindKubernetes).AtName(branchCredentials).AtName("client_key_data_wo")
	case secretKubeconfig:
		return path.Root(kindKubernetes).AtName(branchKubeconfig).AtName("content_wo")
	}
	return path.Root(s.kind).AtName(key + "_wo")
}

func secretValues(send []string, config map[string]secretInput) map[string]string {
	out := map[string]string{}
	for _, k := range send {
		out[k] = config[k].value
	}
	return out
}

func anyUnknown(values ...attr.Value) bool {
	return slices.ContainsFunc(values, attr.Value.IsUnknown)
}

func shapeOf(ctx context.Context, m connectionModel, diags *diag.Diagnostics) shape {
	switch {
	case !m.ClickHouse.IsNull():
		return serverShape(ctx, kindClickHouse, m.ClickHouse, diags)
	case !m.StarRocks.IsNull():
		return serverShape(ctx, kindStarRocks, m.StarRocks, diags)
	case !m.Docker.IsNull():
		return shape{kind: kindDocker, unknown: m.Docker.IsUnknown()}
	case !m.Kubernetes.IsNull():
		return kubernetesShape(ctx, m.Kubernetes, diags)
	}
	return shape{}
}

func serverShape(ctx context.Context, kind string, o types.Object, diags *diag.Diagnostics) shape {
	s := shape{kind: kind}
	v := objectAs[serverModel](ctx, o, diags)
	if v == nil {
		s.unknown = true
		return s
	}
	s.unknown = anyUnknown(v.Host, v.Port, v.SSL, v.Verify, v.ServerHostName, v.CACert)
	s.destination = strings.Join([]string{
		v.Host.ValueString(),
		strconv.FormatInt(v.Port.ValueInt64(), 10),
		strconv.FormatBool(v.SSL.ValueBool()),
		strconv.FormatBool(v.Verify.ValueBool()),
		v.ServerHostName.ValueString(),
		v.CACert.ValueString(),
	}, "\x00")
	return s
}

func kubernetesShape(ctx context.Context, o types.Object, diags *diag.Diagnostics) shape {
	s := shape{kind: kindKubernetes}
	v := objectAs[kubernetesModel](ctx, o, diags)
	if v == nil {
		s.unknown = true
		return s
	}
	switch {
	case !v.Credentials.IsNull():
		s.branch = branchCredentials
		c := objectAs[credentialsModel](ctx, v.Credentials, diags)
		if c == nil {
			s.unknown = true
			return s
		}
		s.unknown = anyUnknown(c.Server, c.TLSServerName, c.CAData)
		s.destination = strings.Join([]string{c.Server.ValueString(), c.TLSServerName.ValueString(), c.CAData.ValueString()}, "\x00")
	case !v.Kubeconfig.IsNull():
		s.branch = branchKubeconfig
		c := objectAs[kubeconfigModel](ctx, v.Kubeconfig, diags)
		if c == nil {
			s.unknown = true
			return s
		}
		s.unknown = c.Path.IsUnknown()
		s.path = c.Path.ValueString()
	case !v.InCluster.IsNull():
		s.branch = branchInCluster
		s.unknown = v.InCluster.IsUnknown()
	}
	return s
}

func configSecrets(ctx context.Context, m connectionModel, diags *diag.Diagnostics) map[string]secretInput {
	out := map[string]secretInput{}
	put := func(key string, v types.String) {
		out[key] = secretInput{set: !v.IsNull(), known: !v.IsUnknown(), value: v.ValueString()}
	}
	server := func(o types.Object) {
		if v := objectAs[serverModel](ctx, o, diags); v != nil {
			put(secretPassword, v.PasswordWO)
			put(secretClientCertKey, v.ClientCertKeyWO)
		}
	}
	server(m.ClickHouse)
	server(m.StarRocks)
	k := objectAs[kubernetesModel](ctx, m.Kubernetes, diags)
	if k == nil {
		return out
	}
	if c := objectAs[credentialsModel](ctx, k.Credentials, diags); c != nil {
		put(secretToken, c.TokenWO)
		put(secretClientKeyData, c.ClientKeyDataWO)
	}
	if c := objectAs[kubeconfigModel](ctx, k.Kubeconfig, diags); c != nil {
		put(secretKubeconfig, c.ContentWO)
	}
	return out
}

func factsOf(ctx context.Context, state, plan, config connectionModel, diags *diag.Diagnostics) secretFacts {
	return secretFacts{
		before:         shapeOf(ctx, state, diags),
		after:          shapeOf(ctx, plan, diags),
		versionChanged: plan.SecretsWOVersion.IsUnknown() || !plan.SecretsWOVersion.Equal(state.SecretsWOVersion),
		config:         configSecrets(ctx, config, diags),
		seen:           mapOf(ctx, state.SecretRevisions, diags),
		applied:        appliedOf(ctx, state, diags),
	}
}

func appliedOf(ctx context.Context, state connectionModel, diags *diag.Diagnostics) map[string]string {
	if state.AppliedSecretRevisions.IsNull() || state.AppliedSecretRevisions.IsUnknown() {
		return mapOf(ctx, state.SecretRevisions, diags)
	}
	return mapOf(ctx, state.AppliedSecretRevisions, diags)
}
