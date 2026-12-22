package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	grpcResourcePath  = "/grpc"
	resourceWellKnown = "/.well-known/oauth-protected-resource"
	maxMetadataBytes  = 1 << 20
)

func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func discoverGRPC(ctx context.Context, hc *http.Client, server, userAgent string) (string, error) {
	resource := server + grpcResourcePath
	u, err := url.Parse(server)
	if err != nil {
		return "", err
	}
	tries := []string{u.Scheme + "://" + u.Host + resourceWellKnown + strings.TrimRight(u.Path, "/") + grpcResourcePath}
	if strings.Trim(u.Path, "/") != "" {
		tries = append(tries, server+resourceWellKnown+grpcResourcePath)
	}
	var meta struct {
		Resource string `json:"resource"`
		GRPCURL  string `json:"telescope_grpc_url"`
	}
	var last error
	found := false
	for _, addr := range tries {
		status, body, err := get(ctx, hc, addr, userAgent)
		if err != nil {
			return "", fmt.Errorf("cannot reach %s: %w", addr, err)
		}
		if status == http.StatusNotFound {
			last = fmt.Errorf("%s answers 404: is it a Telescope server?", addr)
			continue
		}
		if status != http.StatusOK {
			return "", fmt.Errorf("%s answers HTTP %d", addr, status)
		}
		if err := json.Unmarshal(body, &meta); err != nil {
			return "", fmt.Errorf("%s does not answer with JSON metadata", addr)
		}
		found = true
		break
	}
	if !found {
		return "", last
	}
	if meta.Resource != resource {
		return "", fmt.Errorf("the server names its gRPC API %q, not %q", meta.Resource, resource)
	}
	if meta.GRPCURL == "" {
		return "", fmt.Errorf("the server does not name its gRPC address: grpc.public_url is not set there")
	}
	return meta.GRPCURL, nil
}

func get(ctx context.Context, hc *http.Client, addr, userAgent string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := hc.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxMetadataBytes))
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, body, nil
}
