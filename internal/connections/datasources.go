package connections

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type connectionDataSource struct {
	data *shared.Data
}

type connectionDataModel struct {
	ID              types.String `tfsdk:"id"`
	Slug            types.String `tfsdk:"slug"`
	UID             types.String `tfsdk:"uid"`
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	Kind            types.String `tfsdk:"kind"`
	ClickHouse      types.Object `tfsdk:"clickhouse"`
	StarRocks       types.Object `tfsdk:"starrocks"`
	Docker          types.Object `tfsdk:"docker"`
	Kubernetes      types.Object `tfsdk:"kubernetes"`
	SecretRevisions types.Map    `tfsdk:"secret_revisions"`
	Permissions     types.Set    `tfsdk:"permissions"`
	ManagedBy       types.String `tfsdk:"managed_by"`
}

type serverDataModel struct {
	Host           types.String `tfsdk:"host"`
	Port           types.Int64  `tfsdk:"port"`
	User           types.String `tfsdk:"user"`
	SSL            types.Bool   `tfsdk:"ssl"`
	Verify         types.Bool   `tfsdk:"verify"`
	CACert         types.String `tfsdk:"ca_cert"`
	ClientCert     types.String `tfsdk:"client_cert"`
	ServerHostName types.String `tfsdk:"server_host_name"`
	PasswordSet    types.Bool   `tfsdk:"password_set"`
	ClientKeySet   types.Bool   `tfsdk:"client_cert_key_set"`
}

type kubernetesDataModel struct {
	MaxConcurrentRequests types.Int64  `tfsdk:"max_concurrent_requests"`
	Credentials           types.Object `tfsdk:"credentials"`
	Kubeconfig            types.Object `tfsdk:"kubeconfig"`
	InCluster             types.Object `tfsdk:"in_cluster"`
}

type credentialsDataModel struct {
	Server           types.String `tfsdk:"server"`
	CAData           types.String `tfsdk:"ca_data"`
	TLSServerName    types.String `tfsdk:"tls_server_name"`
	ClientCertData   types.String `tfsdk:"client_cert_data"`
	TokenSet         types.Bool   `tfsdk:"token_set"`
	ClientKeyDataSet types.Bool   `tfsdk:"client_key_data_set"`
}

type kubeconfigDataModel struct {
	Path          types.String `tfsdk:"path"`
	ContextFilter types.String `tfsdk:"context_filter"`
	ContentSet    types.Bool   `tfsdk:"content_set"`
}

var (
	serverDataAttrTypes = map[string]attr.Type{
		"host":                types.StringType,
		"port":                types.Int64Type,
		"user":                types.StringType,
		"ssl":                 types.BoolType,
		"verify":              types.BoolType,
		"ca_cert":             types.StringType,
		"client_cert":         types.StringType,
		"server_host_name":    types.StringType,
		"password_set":        types.BoolType,
		"client_cert_key_set": types.BoolType,
	}
	credentialsDataAttrTypes = map[string]attr.Type{
		"server":              types.StringType,
		"ca_data":             types.StringType,
		"tls_server_name":     types.StringType,
		"client_cert_data":    types.StringType,
		"token_set":           types.BoolType,
		"client_key_data_set": types.BoolType,
	}
	kubeconfigDataAttrTypes = map[string]attr.Type{
		"path":           types.StringType,
		"context_filter": types.StringType,
		"content_set":    types.BoolType,
	}
	kubernetesDataAttrTypes = map[string]attr.Type{
		"max_concurrent_requests": types.Int64Type,
		"credentials":             types.ObjectType{AttrTypes: credentialsDataAttrTypes},
		"kubeconfig":              types.ObjectType{AttrTypes: kubeconfigDataAttrTypes},
		"in_cluster":              types.ObjectType{AttrTypes: inClusterAttrTypes},
	}
)

func NewConnectionDataSource() datasource.DataSource {
	return &connectionDataSource{}
}

func (d *connectionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_connection"
}

func computedString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, MarkdownDescription: description}
}

func computedBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{Computed: true, MarkdownDescription: description}
}

func serverDataSchema(product string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: "Set when the connection is a " + product + " one.",
		Attributes: map[string]schema.Attribute{
			"host":                computedString("The host of the server."),
			"port":                schema.Int64Attribute{Computed: true, MarkdownDescription: "The port of the server."},
			"user":                computedString("The user Telescope connects as."),
			"ssl":                 computedBool("Connect over TLS."),
			"verify":              computedBool("Check the certificate of the server."),
			"ca_cert":             computedString("The CA certificate (PEM)."),
			"client_cert":         computedString("The client certificate (PEM)."),
			"server_host_name":    computedString("The name to check in the certificate of the server."),
			"password_set":        computedBool("A password is stored."),
			"client_cert_key_set": computedBool("A client certificate key is stored."),
		},
	}
}

func (d *connectionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One connection, by slug. Secrets are never read: only whether each one is stored.",
		Attributes: map[string]schema.Attribute{
			"id": computedString("The slug."),
			"slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The slug of the connection.",
				Validators:          shared.SlugValidators(),
			},
			"uid":          computedString("The identifier that stays the same for the life of the connection."),
			"name":         computedString("The name people see."),
			"description":  computedString("What the connection is for."),
			"kind":         computedString("`clickhouse`, `starrocks`, `docker` or `kubernetes`."),
			kindClickHouse: serverDataSchema("ClickHouse"),
			kindStarRocks:  serverDataSchema("StarRocks"),
			kindDocker:     schema.SingleNestedAttribute{Computed: true, MarkdownDescription: "Set when the connection is a Docker one.", Attributes: map[string]schema.Attribute{"address": computedString("The address of the Docker daemon.")}},
			kindKubernetes: schema.SingleNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Set when the connection is a Kubernetes one.",
				Attributes: map[string]schema.Attribute{
					"max_concurrent_requests": schema.Int64Attribute{Computed: true, MarkdownDescription: "The most requests at one time; null for the server default."},
					branchCredentials: schema.SingleNestedAttribute{
						Computed:            true,
						MarkdownDescription: "Set when the connection uses the address and credentials of one cluster.",
						Attributes: map[string]schema.Attribute{
							"server":              computedString("The address of the API server."),
							"ca_data":             computedString("The CA certificate (PEM)."),
							"tls_server_name":     computedString("The name to check in the certificate of the API server."),
							"client_cert_data":    computedString("The client certificate (PEM)."),
							"token_set":           computedBool("A token is stored."),
							"client_key_data_set": computedBool("A client key is stored."),
						},
					},
					branchKubeconfig: schema.SingleNestedAttribute{
						Computed:            true,
						MarkdownDescription: "Set when the connection uses a kubeconfig.",
						Attributes: map[string]schema.Attribute{
							"path":           computedString("The path of the kubeconfig file on the server; empty when the content is stored."),
							"context_filter": computedString("The FlyQL filter of the contexts."),
							"content_set":    computedBool("The content of a kubeconfig is stored."),
						},
					},
					branchInCluster: schema.SingleNestedAttribute{
						Computed:            true,
						MarkdownDescription: "Set when the connection uses the cluster Telescope runs in.",
						Attributes:          map[string]schema.Attribute{},
					},
				},
			},
			"secret_revisions": schema.MapAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "The revision of each stored secret."},
			"permissions": schema.SetAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "What the token of the provider may do with the connection.",
			},
			shared.ManagedByAttribute: shared.DataSourceManagedBySchema(),
		},
	}
}

func (d *connectionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (d *connectionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg connectionDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := d.data.Client.Connections.Get(ctx, &telescopev1.GetConnectionRequest{Slug: cfg.Slug.ValueString()})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read connection "+cfg.Slug.ValueString(), err)
		return
	}
	m := connectionDataFromProto(ctx, out, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func serverDataFromProto(ctx context.Context, c interface {
	serverProto
	GetPasswordSet() bool
	GetClientCertKeySet() bool
}, diags *diag.Diagnostics) types.Object {
	return objectOf(ctx, serverDataAttrTypes, serverDataModel{
		Host:           types.StringValue(c.GetHost()),
		Port:           types.Int64Value(int64(c.GetPort())),
		User:           types.StringValue(c.GetUser()),
		SSL:            types.BoolValue(c.GetSsl()),
		Verify:         types.BoolValue(c.GetVerify()),
		CACert:         types.StringValue(c.GetCaCert()),
		ClientCert:     types.StringValue(c.GetClientCert()),
		ServerHostName: types.StringValue(c.GetServerHostName()),
		PasswordSet:    types.BoolValue(c.GetPasswordSet()),
		ClientKeySet:   types.BoolValue(c.GetClientCertKeySet()),
	}, diags)
}

func connectionDataFromProto(ctx context.Context, out *telescopev1.Connection, diags *diag.Diagnostics) connectionDataModel {
	m := connectionDataModel{
		ID:              types.StringValue(out.GetSlug()),
		Slug:            types.StringValue(out.GetSlug()),
		UID:             types.StringValue(out.GetUid()),
		Name:            types.StringValue(out.GetName()),
		Description:     types.StringValue(out.GetDescription()),
		Kind:            types.StringValue(shared.EnumName(out.GetKind().String(), "CONNECTION_KIND_")),
		ClickHouse:      types.ObjectNull(serverDataAttrTypes),
		StarRocks:       types.ObjectNull(serverDataAttrTypes),
		Docker:          types.ObjectNull(dockerAttrTypes),
		Kubernetes:      types.ObjectNull(kubernetesDataAttrTypes),
		SecretRevisions: revisionMap(ctx, revisionsOf(out), diags),
		Permissions:     shared.StringSet(ctx, out.GetPermissions(), diags),
		ManagedBy:       shared.Manager(out.Manager),
	}
	switch {
	case out.GetClickhouse() != nil:
		m.ClickHouse = serverDataFromProto(ctx, out.GetClickhouse(), diags)
	case out.GetStarrocks() != nil:
		m.StarRocks = serverDataFromProto(ctx, out.GetStarrocks(), diags)
	case out.GetDocker() != nil:
		m.Docker = objectOf(ctx, dockerAttrTypes, dockerModel{Address: types.StringValue(out.GetDocker().GetAddress())}, diags)
	case out.GetKubernetes() != nil:
		k := out.GetKubernetes()
		v := kubernetesDataModel{
			MaxConcurrentRequests: types.Int64Null(),
			Credentials:           types.ObjectNull(credentialsDataAttrTypes),
			Kubeconfig:            types.ObjectNull(kubeconfigDataAttrTypes),
			InCluster:             types.ObjectNull(inClusterAttrTypes),
		}
		if k.MaxConcurrentRequests != nil {
			v.MaxConcurrentRequests = types.Int64Value(int64(k.GetMaxConcurrentRequests()))
		}
		switch {
		case k.GetCredentials() != nil:
			c := k.GetCredentials()
			v.Credentials = objectOf(ctx, credentialsDataAttrTypes, credentialsDataModel{
				Server:           types.StringValue(c.GetServer()),
				CAData:           types.StringValue(c.GetCaData()),
				TLSServerName:    types.StringValue(c.GetTlsServerName()),
				ClientCertData:   types.StringValue(c.GetClientCertData()),
				TokenSet:         types.BoolValue(c.GetTokenSet()),
				ClientKeyDataSet: types.BoolValue(c.GetClientKeyDataSet()),
			}, diags)
		case k.GetKubeconfig() != nil:
			c := k.GetKubeconfig()
			v.Kubeconfig = objectOf(ctx, kubeconfigDataAttrTypes, kubeconfigDataModel{
				Path:          types.StringValue(c.GetPath()),
				ContextFilter: types.StringValue(c.GetContextFilter()),
				ContentSet:    types.BoolValue(c.GetContentSet()),
			}, diags)
		case k.GetInCluster() != nil:
			v.InCluster = objectOf(ctx, inClusterAttrTypes, struct{}{}, diags)
		}
		m.Kubernetes = objectOf(ctx, kubernetesDataAttrTypes, v, diags)
	}
	return m
}
