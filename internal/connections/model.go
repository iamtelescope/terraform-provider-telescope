package connections

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

const (
	kindClickHouse = "clickhouse"
	kindStarRocks  = "starrocks"
	kindDocker     = "docker"
	kindKubernetes = "kubernetes"

	branchCredentials = "credentials"
	branchKubeconfig  = "kubeconfig"
	branchInCluster   = "in_cluster"

	secretPassword      = "password"
	secretClientCertKey = "client_cert_key"
	secretToken         = "token"
	secretClientKeyData = "client_key_data"
	secretKubeconfig    = "kubeconfig"
)

var fieldNames = shared.Fields{Names: map[string]string{
	"clickhouse.password":                    "clickhouse.password_wo",
	"clickhouse.client_cert_key":             "clickhouse.client_cert_key_wo",
	"starrocks.password":                     "starrocks.password_wo",
	"starrocks.client_cert_key":              "starrocks.client_cert_key_wo",
	"kubernetes.credentials.token":           "kubernetes.credentials.token_wo",
	"kubernetes.credentials.client_key_data": "kubernetes.credentials.client_key_data_wo",
	"kubernetes.kubeconfig.content":          "kubernetes.kubeconfig.content_wo",
}}

type connectionModel struct {
	ID                     types.String `tfsdk:"id"`
	Slug                   types.String `tfsdk:"slug"`
	Name                   types.String `tfsdk:"name"`
	Description            types.String `tfsdk:"description"`
	ClickHouse             types.Object `tfsdk:"clickhouse"`
	StarRocks              types.Object `tfsdk:"starrocks"`
	Docker                 types.Object `tfsdk:"docker"`
	Kubernetes             types.Object `tfsdk:"kubernetes"`
	SecretsWOVersion       types.Int64  `tfsdk:"secrets_wo_version"`
	SecretRevisions        types.Map    `tfsdk:"secret_revisions"`
	AppliedSecretRevisions types.Map    `tfsdk:"applied_secret_revisions"`
	ManagedBy              types.String `tfsdk:"managed_by"`
}

type serverModel struct {
	Host            types.String `tfsdk:"host"`
	Port            types.Int64  `tfsdk:"port"`
	User            types.String `tfsdk:"user"`
	SSL             types.Bool   `tfsdk:"ssl"`
	Verify          types.Bool   `tfsdk:"verify"`
	CACert          types.String `tfsdk:"ca_cert"`
	ClientCert      types.String `tfsdk:"client_cert"`
	ServerHostName  types.String `tfsdk:"server_host_name"`
	PasswordWO      types.String `tfsdk:"password_wo"`
	ClientCertKeyWO types.String `tfsdk:"client_cert_key_wo"`
}

type dockerModel struct {
	Address types.String `tfsdk:"address"`
}

type kubernetesModel struct {
	MaxConcurrentRequests types.Int64  `tfsdk:"max_concurrent_requests"`
	Credentials           types.Object `tfsdk:"credentials"`
	Kubeconfig            types.Object `tfsdk:"kubeconfig"`
	InCluster             types.Object `tfsdk:"in_cluster"`
}

type credentialsModel struct {
	Server          types.String `tfsdk:"server"`
	CAData          types.String `tfsdk:"ca_data"`
	TLSServerName   types.String `tfsdk:"tls_server_name"`
	ClientCertData  types.String `tfsdk:"client_cert_data"`
	TokenWO         types.String `tfsdk:"token_wo"`
	ClientKeyDataWO types.String `tfsdk:"client_key_data_wo"`
}

type kubeconfigModel struct {
	Path          types.String `tfsdk:"path"`
	ContextFilter types.String `tfsdk:"context_filter"`
	ContentWO     types.String `tfsdk:"content_wo"`
}

var (
	serverAttrTypes = map[string]attr.Type{
		"host":               types.StringType,
		"port":               types.Int64Type,
		"user":               types.StringType,
		"ssl":                types.BoolType,
		"verify":             types.BoolType,
		"ca_cert":            types.StringType,
		"client_cert":        types.StringType,
		"server_host_name":   types.StringType,
		"password_wo":        types.StringType,
		"client_cert_key_wo": types.StringType,
	}
	dockerAttrTypes      = map[string]attr.Type{"address": types.StringType}
	credentialsAttrTypes = map[string]attr.Type{
		"server":             types.StringType,
		"ca_data":            types.StringType,
		"tls_server_name":    types.StringType,
		"client_cert_data":   types.StringType,
		"token_wo":           types.StringType,
		"client_key_data_wo": types.StringType,
	}
	kubeconfigAttrTypes = map[string]attr.Type{
		"path":           types.StringType,
		"context_filter": types.StringType,
		"content_wo":     types.StringType,
	}
	inClusterAttrTypes  = map[string]attr.Type{}
	kubernetesAttrTypes = map[string]attr.Type{
		"max_concurrent_requests": types.Int64Type,
		"credentials":             types.ObjectType{AttrTypes: credentialsAttrTypes},
		"kubeconfig":              types.ObjectType{AttrTypes: kubeconfigAttrTypes},
		"in_cluster":              types.ObjectType{AttrTypes: inClusterAttrTypes},
	}
)

func objectAs[T any](ctx context.Context, o types.Object, diags *diag.Diagnostics) *T {
	if o.IsNull() || o.IsUnknown() {
		return nil
	}
	var v T
	diags.Append(o.As(ctx, &v, basetypes.ObjectAsOptions{})...)
	return &v
}

func objectOf(ctx context.Context, attrTypes map[string]attr.Type, v any, diags *diag.Diagnostics) types.Object {
	o, d := types.ObjectValueFrom(ctx, attrTypes, v)
	diags.Append(d...)
	return o
}

func nullObjects() (types.Object, types.Object, types.Object, types.Object) {
	return types.ObjectNull(serverAttrTypes), types.ObjectNull(serverAttrTypes), types.ObjectNull(dockerAttrTypes), types.ObjectNull(kubernetesAttrTypes)
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func ptr[T any](v T) *T { return &v }

type serverProto interface {
	GetHost() string
	GetPort() int32
	GetUser() string
	GetSsl() bool
	GetVerify() bool
	GetCaCert() string
	GetClientCert() string
	GetServerHostName() string
}

func serverFromProto(ctx context.Context, c serverProto, diags *diag.Diagnostics) types.Object {
	return objectOf(ctx, serverAttrTypes, serverModel{
		Host:            types.StringValue(c.GetHost()),
		Port:            types.Int64Value(int64(c.GetPort())),
		User:            types.StringValue(c.GetUser()),
		SSL:             types.BoolValue(c.GetSsl()),
		Verify:          types.BoolValue(c.GetVerify()),
		CACert:          types.StringValue(c.GetCaCert()),
		ClientCert:      types.StringValue(c.GetClientCert()),
		ServerHostName:  types.StringValue(c.GetServerHostName()),
		PasswordWO:      types.StringNull(),
		ClientCertKeyWO: types.StringNull(),
	}, diags)
}

func fromProto(ctx context.Context, out *telescopev1.Connection, diags *diag.Diagnostics) connectionModel {
	m := connectionModel{
		ID:          types.StringValue(out.GetSlug()),
		Slug:        types.StringValue(out.GetSlug()),
		Name:        types.StringValue(out.GetName()),
		Description: types.StringValue(out.GetDescription()),
	}
	m.ClickHouse, m.StarRocks, m.Docker, m.Kubernetes = nullObjects()
	switch {
	case out.GetClickhouse() != nil:
		m.ClickHouse = serverFromProto(ctx, out.GetClickhouse(), diags)
	case out.GetStarrocks() != nil:
		m.StarRocks = serverFromProto(ctx, out.GetStarrocks(), diags)
	case out.GetDocker() != nil:
		m.Docker = objectOf(ctx, dockerAttrTypes, dockerModel{Address: types.StringValue(out.GetDocker().GetAddress())}, diags)
	case out.GetKubernetes() != nil:
		m.Kubernetes = kubernetesFromProto(ctx, out.GetKubernetes(), diags)
	}
	return m
}

func kubernetesFromProto(ctx context.Context, k *telescopev1.KubernetesConnection, diags *diag.Diagnostics) types.Object {
	v := kubernetesModel{
		MaxConcurrentRequests: types.Int64Null(),
		Credentials:           types.ObjectNull(credentialsAttrTypes),
		Kubeconfig:            types.ObjectNull(kubeconfigAttrTypes),
		InCluster:             types.ObjectNull(inClusterAttrTypes),
	}
	if k.MaxConcurrentRequests != nil {
		v.MaxConcurrentRequests = types.Int64Value(int64(k.GetMaxConcurrentRequests()))
	}
	switch {
	case k.GetCredentials() != nil:
		c := k.GetCredentials()
		v.Credentials = objectOf(ctx, credentialsAttrTypes, credentialsModel{
			Server:          types.StringValue(c.GetServer()),
			CAData:          types.StringValue(c.GetCaData()),
			TLSServerName:   types.StringValue(c.GetTlsServerName()),
			ClientCertData:  types.StringValue(c.GetClientCertData()),
			TokenWO:         types.StringNull(),
			ClientKeyDataWO: types.StringNull(),
		}, diags)
	case k.GetKubeconfig() != nil:
		c := k.GetKubeconfig()
		v.Kubeconfig = objectOf(ctx, kubeconfigAttrTypes, kubeconfigModel{
			Path:          types.StringValue(c.GetPath()),
			ContextFilter: types.StringValue(c.GetContextFilter()),
			ContentWO:     types.StringNull(),
		}, diags)
	case k.GetInCluster() != nil:
		v.InCluster = objectOf(ctx, inClusterAttrTypes, struct{}{}, diags)
	}
	return objectOf(ctx, kubernetesAttrTypes, v, diags)
}

func revisionsOf(out *telescopev1.Connection) map[string]string {
	m := make(map[string]string, len(out.GetSecretStates()))
	for k, s := range out.GetSecretStates() {
		m[k] = s.GetRevision()
	}
	return m
}

func revisionMap(ctx context.Context, m map[string]string, diags *diag.Diagnostics) types.Map {
	v, d := types.MapValueFrom(ctx, types.StringType, m)
	diags.Append(d...)
	return v
}

func mapOf(ctx context.Context, v types.Map, diags *diag.Diagnostics) map[string]string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	out := map[string]string{}
	diags.Append(v.ElementsAs(ctx, &out, false)...)
	return out
}

func (m connectionModel) toProto(ctx context.Context, secrets map[string]string, diags *diag.Diagnostics) *telescopev1.Connection {
	c := &telescopev1.Connection{
		Slug:        m.Slug.ValueString(),
		Name:        m.Name.ValueString(),
		Description: m.Description.ValueString(),
	}
	switch {
	case !m.ClickHouse.IsNull():
		v := objectAs[serverModel](ctx, m.ClickHouse, diags)
		if v == nil {
			return c
		}
		c.Config = &telescopev1.Connection_Clickhouse{Clickhouse: &telescopev1.ClickHouseConnection{
			Host:           v.Host.ValueString(),
			Port:           int32(v.Port.ValueInt64()),
			User:           v.User.ValueString(),
			Ssl:            ptr(v.SSL.ValueBool()),
			Verify:         ptr(v.Verify.ValueBool()),
			CaCert:         ptr(v.CACert.ValueString()),
			ClientCert:     ptr(v.ClientCert.ValueString()),
			ServerHostName: ptr(v.ServerHostName.ValueString()),
			Password:       secrets[secretPassword],
			ClientCertKey:  secrets[secretClientCertKey],
		}}
	case !m.StarRocks.IsNull():
		v := objectAs[serverModel](ctx, m.StarRocks, diags)
		if v == nil {
			return c
		}
		c.Config = &telescopev1.Connection_Starrocks{Starrocks: &telescopev1.StarRocksConnection{
			Host:           v.Host.ValueString(),
			Port:           int32(v.Port.ValueInt64()),
			User:           v.User.ValueString(),
			Ssl:            ptr(v.SSL.ValueBool()),
			Verify:         ptr(v.Verify.ValueBool()),
			CaCert:         ptr(v.CACert.ValueString()),
			ClientCert:     ptr(v.ClientCert.ValueString()),
			ServerHostName: ptr(v.ServerHostName.ValueString()),
			Password:       secrets[secretPassword],
			ClientCertKey:  secrets[secretClientCertKey],
		}}
	case !m.Docker.IsNull():
		v := objectAs[dockerModel](ctx, m.Docker, diags)
		if v == nil {
			return c
		}
		c.Config = &telescopev1.Connection_Docker{Docker: &telescopev1.DockerConnection{Address: v.Address.ValueString()}}
	case !m.Kubernetes.IsNull():
		v := objectAs[kubernetesModel](ctx, m.Kubernetes, diags)
		if v == nil {
			return c
		}
		k := &telescopev1.KubernetesConnection{}
		if !v.MaxConcurrentRequests.IsNull() && !v.MaxConcurrentRequests.IsUnknown() {
			k.MaxConcurrentRequests = ptr(int32(v.MaxConcurrentRequests.ValueInt64()))
		}
		switch {
		case !v.Credentials.IsNull():
			cr := objectAs[credentialsModel](ctx, v.Credentials, diags)
			if cr == nil {
				return c
			}
			k.Auth = &telescopev1.KubernetesConnection_Credentials{Credentials: &telescopev1.KubernetesCredentials{
				Server:         cr.Server.ValueString(),
				CaData:         cr.CAData.ValueString(),
				TlsServerName:  cr.TLSServerName.ValueString(),
				ClientCertData: cr.ClientCertData.ValueString(),
				Token:          secrets[secretToken],
				ClientKeyData:  secrets[secretClientKeyData],
			}}
		case !v.Kubeconfig.IsNull():
			kc := objectAs[kubeconfigModel](ctx, v.Kubeconfig, diags)
			if kc == nil {
				return c
			}
			k.Auth = &telescopev1.KubernetesConnection_Kubeconfig{Kubeconfig: &telescopev1.KubernetesKubeconfig{
				Path:          kc.Path.ValueString(),
				ContextFilter: ptr(kc.ContextFilter.ValueString()),
				Content:       secrets[secretKubeconfig],
			}}
		case !v.InCluster.IsNull():
			k.Auth = &telescopev1.KubernetesConnection_InCluster{InCluster: &telescopev1.KubernetesInCluster{}}
		}
		c.Config = &telescopev1.Connection_Kubernetes{Kubernetes: k}
	}
	return c
}
