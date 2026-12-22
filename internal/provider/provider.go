package provider

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"google.golang.org/grpc"

	"github.com/iamtelescope/telescope/api/client"
	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/access"
	"github.com/iamtelescope/terraform-provider-telescope/internal/accounts"
	"github.com/iamtelescope/terraform-provider-telescope/internal/connections"
	"github.com/iamtelescope/terraform-provider-telescope/internal/limits"
	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
	"github.com/iamtelescope/terraform-provider-telescope/internal/sources"
	"github.com/iamtelescope/terraform-provider-telescope/internal/views"
)

const Address = "registry.terraform.io/iamtelescope/telescope"

type telescopeProvider struct {
	version string
	getenv  func(string) string
	http    *http.Client
	dial    func(target, string, string) (*client.Client, error)
}

var _ provider.Provider = (*telescopeProvider)(nil)

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &telescopeProvider{version: version, getenv: os.Getenv, http: newHTTPClient(), dial: dial}
	}
}

const callTimeout = 2 * time.Minute

func withDeadline(d time.Duration) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoke grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		if _, ok := ctx.Deadline(); ok {
			return invoke(ctx, method, req, reply, cc, opts...)
		}
		ctx, cancel := context.WithTimeout(ctx, d)
		defer cancel()
		return invoke(ctx, method, req, reply, cc, opts...)
	}
}

func dial(t target, token, userAgent string) (*client.Client, error) {
	opts := []client.Option{
		client.WithToken(token),
		client.WithUserAgent(userAgent),
		client.WithRetryPolicy(),
		client.WithKeepalive(),
		client.WithInterceptor(withDeadline(callTimeout)),
	}
	if t.Insecure {
		opts = append(opts, client.WithInsecure())
	}
	return client.New(t.Addr, opts...)
}

func (p *telescopeProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "telescope"
	resp.Version = p.version
}

func (p *telescopeProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the configuration of [Telescope](https://iamtelescope.net) through its gRPC API.",
		Attributes: map[string]schema.Attribute{
			"server": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The address of Telescope, such as `https://telescope.example.com`; the same address as `telescopectl login --server`. The provider finds the gRPC address from it. Default: the `TELESCOPE_SERVER` environment variable.",
			},
			"token": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "An API token of Telescope (`tlsc_…`), usually of a service account. Default: the `TELESCOPE_TOKEN` environment variable.",
			},
			"plaintext": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Allow gRPC without TLS on an address that is not loopback, like `telescopectl login --plaintext`. The token then goes in clear text. Plain `http` on a loopback address needs no setting.",
			},
			"managed_by": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The label the provider puts on every object it creates or changes, so that the UI, `telescopectl` and MCP ask before they change it. Default: `terraform`. A longer label, such as `terraform:github.com/acme/infra`, says which configuration manages the object.",
			},
		},
	}
}

func (p *telescopeProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	if err := checkTerraformVersion(req.TerraformVersion); err != nil {
		resp.Diagnostics.AddError("Terraform is too old", err.Error())
		return
	}
	var m providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if m.Server.IsUnknown() || m.Token.IsUnknown() || m.ManagedBy.IsUnknown() || m.Plaintext.IsUnknown() {
		resp.Diagnostics.AddError("The provider settings are not known yet",
			"server, token, plaintext and managed_by must be known at plan time; they cannot come from a resource that is not created yet.")
		return
	}
	s, err := resolve(m, p.getenv)
	if err != nil {
		if se, ok := err.(*settingError); ok {
			resp.Diagnostics.AddAttributeError(path.Root(se.Attribute), se.Summary, se.Detail)
			return
		}
		resp.Diagnostics.AddError("Wrong provider settings", err.Error())
		return
	}

	ua := p.userAgent(req.TerraformVersion)
	grpcURL, err := discoverGRPC(ctx, p.http, s.Server, ua)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("server"), "Cannot find the gRPC address of Telescope", err.Error())
		return
	}
	t, err := parseGRPC(grpcURL, s.Plaintext)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("server"), "Wrong gRPC address of Telescope", err.Error())
		return
	}
	c, err := p.dial(t, s.Token, ua)
	if err != nil {
		resp.Diagnostics.AddError("Cannot connect to Telescope", err.Error())
		return
	}
	v, err := c.Identity.Version(ctx, &telescopev1.GetVersionRequest{})
	if err != nil {
		_ = c.Close()
		summary, detail := shared.Explain("read the version of Telescope", err)
		resp.Diagnostics.AddError(summary, detail)
		return
	}
	warning, err := checkServerVersion(v.GetVersion())
	if err != nil {
		_ = c.Close()
		resp.Diagnostics.AddError("Telescope is too old", err.Error())
		return
	}
	if warning != "" {
		resp.Diagnostics.AddWarning("Telescope version not checked", warning)
	}

	data := &shared.Data{Client: c, Server: s.Server, ManagedBy: s.ManagedBy, ServerVersion: v.GetVersion(), ServerCommit: v.GetCommit()}
	resp.DataSourceData = data
	resp.ResourceData = data
	resp.EphemeralResourceData = data
}

func (p *telescopeProvider) userAgent(terraformVersion string) string {
	ua := "terraform-provider-telescope/" + p.version
	if terraformVersion != "" {
		ua += " (terraform " + terraformVersion + ")"
	}
	return ua
}

func (p *telescopeProvider) Resources(context.Context) []func() resource.Resource {
	var out []func() resource.Resource
	for _, group := range [][]func() resource.Resource{
		access.Resources(),
		connections.Resources(),
		sources.Resources(),
		accounts.Resources(),
		limits.Resources(),
		views.Resources(),
	} {
		out = append(out, group...)
	}
	return out
}

func (p *telescopeProvider) DataSources(context.Context) []func() datasource.DataSource {
	out := []func() datasource.DataSource{
		newServerVersionDataSource,
		newCurrentIdentityDataSource,
	}
	for _, group := range [][]func() datasource.DataSource{
		access.DataSources(),
		connections.DataSources(),
		sources.DataSources(),
		accounts.DataSources(),
		limits.DataSources(),
		views.DataSources(),
	} {
		out = append(out, group...)
	}
	return out
}

func Connect(ctx context.Context, server, token string, plaintext bool) (*client.Client, error) {
	s, err := normalizeServer(server)
	if err != nil {
		return nil, err
	}
	ua := "terraform-provider-telescope/test"
	grpcURL, err := discoverGRPC(ctx, newHTTPClient(), s, ua)
	if err != nil {
		return nil, err
	}
	t, err := parseGRPC(grpcURL, plaintext)
	if err != nil {
		return nil, err
	}
	return dial(t, token, ua)
}
