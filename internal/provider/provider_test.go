package provider

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type fakeIdentity struct {
	telescopev1.UnimplementedIdentityServiceServer
	version string

	mu        sync.Mutex
	auth      []string
	userAgent []string
}

func (f *fakeIdentity) GetVersion(ctx context.Context, _ *telescopev1.GetVersionRequest) (*telescopev1.GetVersionResponse, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	f.mu.Lock()
	f.auth = append(f.auth, md.Get("authorization")...)
	f.userAgent = append(f.userAgent, md.Get("user-agent")...)
	f.mu.Unlock()
	return &telescopev1.GetVersionResponse{Version: f.version, Commit: "abc"}, nil
}

type stand struct {
	server   string
	identity *fakeIdentity
	grpcURL  string
}

func newStand(t *testing.T, version, path string) *stand {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gs := grpc.NewServer()
	id := &fakeIdentity{version: version}
	telescopev1.RegisterIdentityServiceServer(gs, id)
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(gs.Stop)

	st := &stand{identity: id, grpcURL: "http://" + lis.Addr().String()}
	mux := http.NewServeMux()
	web := httptest.NewServer(mux)
	t.Cleanup(web.Close)
	st.server = web.URL + path
	mux.HandleFunc("/.well-known/oauth-protected-resource"+path+"/grpc", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"resource": st.server + "/grpc", "telescope_grpc_url": st.grpcURL})
	})
	return st
}

func configure(t *testing.T, p *telescopeProvider, vals map[string]tftypes.Value, terraformVersion string) *provider.ConfigureResponse {
	t.Helper()
	ctx := context.Background()
	var sr provider.SchemaResponse
	p.Schema(ctx, provider.SchemaRequest{}, &sr)
	typ := sr.Schema.Type().TerraformType(ctx)
	full := map[string]tftypes.Value{}
	for name, at := range typ.(tftypes.Object).AttributeTypes {
		if v, ok := vals[name]; ok {
			full[name] = v
			continue
		}
		full[name] = tftypes.NewValue(at, nil)
	}
	resp := &provider.ConfigureResponse{}
	p.Configure(ctx, provider.ConfigureRequest{
		Config:           tfsdk.Config{Schema: sr.Schema, Raw: tftypes.NewValue(typ, full)},
		TerraformVersion: terraformVersion,
	}, resp)
	return resp
}

func testProvider(vars map[string]string) *telescopeProvider {
	p := New("test")().(*telescopeProvider)
	p.getenv = env(vars)
	return p
}

func str(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }

func TestConfigureFindsTheGRPCAddressAndSendsTheToken(t *testing.T) {
	st := newStand(t, "1.2.0", "")
	p := testProvider(map[string]string{envToken: "tlsc_env"})
	resp := configure(t, p, map[string]tftypes.Value{"server": str(st.server), "managed_by": str("terraform:acme")}, "1.11.0")
	if resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() > 0 {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	data := resp.ResourceData.(*shared.Data)
	if data.ManagedBy != "terraform:acme" || data.ServerVersion != "1.2.0" || data.Server != st.server {
		t.Fatalf("data: %+v", data)
	}
	if resp.DataSourceData != resp.ResourceData {
		t.Fatal("data sources and resources must share the client")
	}
	if len(st.identity.auth) != 1 || st.identity.auth[0] != "Bearer tlsc_env" {
		t.Fatalf("authorization: %v", st.identity.auth)
	}
	if len(st.identity.userAgent) != 1 || !strings.HasPrefix(st.identity.userAgent[0], "terraform-provider-telescope/test (terraform 1.11.0)") {
		t.Fatalf("user agent: %v", st.identity.userAgent)
	}
}

func TestConfigureFindsTheAddressOfAServerUnderAPath(t *testing.T) {
	st := newStand(t, "1.2.0", "/telescope")
	resp := configure(t, testProvider(map[string]string{envServer: st.server + "/", envToken: "t"}), nil, "1.11.0")
	if resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
}

func TestConfigureRefusesAnOldServer(t *testing.T) {
	st := newStand(t, "1.1.0", "")
	resp := configure(t, testProvider(map[string]string{envServer: st.server, envToken: "t"}), nil, "1.11.0")
	if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "needs Telescope "+MinServerVersion) {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	if resp.ResourceData != nil {
		t.Fatal("no data after an error")
	}
}

func TestConfigureWarnsAboutADevServer(t *testing.T) {
	st := newStand(t, "dev", "")
	resp := configure(t, testProvider(map[string]string{envServer: st.server, envToken: "t"}), nil, "1.11.0")
	if resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() != 1 {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
}

func TestConfigureRefusesAnOldTerraformBeforeItCallsTheServer(t *testing.T) {
	st := newStand(t, "1.2.0", "")
	resp := configure(t, testProvider(map[string]string{envServer: st.server, envToken: "t"}), nil, "1.10.4")
	if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), MinTerraformVersion) {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	if len(st.identity.auth) != 0 {
		t.Fatal("the server was called")
	}
}

func TestConfigureRefusesPlainGRPCFarAwayWithoutPlaintext(t *testing.T) {
	st := newStand(t, "1.2.0", "")
	st.grpcURL = "http://grpc.example.com:9900"
	resp := configure(t, testProvider(map[string]string{envServer: st.server, envToken: "t"}), nil, "1.11.0")
	if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "plaintext = true") {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
}

func TestConfigureRefusesAServerWithoutAGRPCAddress(t *testing.T) {
	st := newStand(t, "1.2.0", "")
	st.grpcURL = ""
	resp := configure(t, testProvider(map[string]string{envServer: st.server, envToken: "t"}), nil, "1.11.0")
	if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "grpc.public_url") {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
}

func TestConfigureRefusesMetadataForAnotherResource(t *testing.T) {
	mux := http.NewServeMux()
	web := httptest.NewServer(mux)
	t.Cleanup(web.Close)
	mux.HandleFunc("/.well-known/oauth-protected-resource/grpc", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"resource": "https://evil.example.com/grpc", "telescope_grpc_url": "https://evil.example.com"})
	})
	resp := configure(t, testProvider(map[string]string{envServer: web.URL, envToken: "t"}), nil, "1.11.0")
	if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "evil.example.com") {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
}

func TestConfigureDoesNotFollowRedirects(t *testing.T) {
	st := newStand(t, "1.2.0", "")
	mux := http.NewServeMux()
	web := httptest.NewServer(mux)
	t.Cleanup(web.Close)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, st.server+r.URL.Path, http.StatusFound)
	})
	resp := configure(t, testProvider(map[string]string{envServer: web.URL, envToken: "t"}), nil, "1.11.0")
	if !resp.Diagnostics.HasError() || len(st.identity.auth) != 0 {
		t.Fatalf("diagnostics: %v; calls: %v", resp.Diagnostics, st.identity.auth)
	}
}
