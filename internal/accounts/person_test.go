package accounts_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/iamtelescope/telescope/api/client"
	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/acctest"
	"github.com/iamtelescope/terraform-provider-telescope/internal/provider"
)

const personPassword = "terraform-acc-password"

type person struct {
	username string
	token    string
	base     string
	http     *http.Client
}

func needAcc(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests need TF_ACC=1")
	}
	acctest.PreCheck(t)
}

func newPerson(t *testing.T) *person {
	t.Helper()
	ctx := context.Background()
	username := acctest.Slug("person")
	admin := acctest.Client(t)
	u, err := admin.Users.Create(ctx, &telescopev1.CreateUserRequest{User: &telescopev1.User{Username: username}})
	if err != nil {
		t.Fatalf("create user %s: %v", username, err)
	}
	t.Cleanup(func() {
		_, _ = admin.Users.SetActive(context.Background(), &telescopev1.SetUserActiveRequest{Username: username, Active: false, IgnoreManager: true})
	})
	p := &person{username: username}
	p.init(t)
	p.setPassword(t, u.GetInvite().GetCode())
	p.token = p.issueToken(t, acctest.Slug("own"))
	return p
}

func (p *person) init(t *testing.T) {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	p.base = strings.TrimRight(os.Getenv("TELESCOPE_SERVER"), "/")
	p.http = &http.Client{
		Jar:           jar,
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (p *person) csrf() string {
	u, _ := url.Parse(p.base)
	for _, c := range p.http.Jar.Cookies(u) {
		if c.Name == "csrftoken" {
			return c.Value
		}
	}
	return ""
}

func (p *person) setPassword(t *testing.T, code string) {
	t.Helper()
	resp, err := p.http.Get(p.base + "/login")
	if err != nil {
		t.Fatalf("GET /login: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	form := url.Values{
		"_csrf":            {p.csrf()},
		"username":         {p.username},
		"code":             {code},
		"new_password":     {personPassword},
		"confirm_password": {personPassword},
		"next":             {"/"},
	}
	req, err := http.NewRequest(http.MethodPost, p.base+"/set-password", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", p.base+"/set-password")
	resp, err = p.http.Do(req)
	if err != nil {
		t.Fatalf("POST /set-password: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /set-password: want 303, got %d: %.300s", resp.StatusCode, body)
	}
}

func (p *person) postJSON(t *testing.T, path string, payload any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, p.base+path, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRFToken", p.csrf())
	req.Header.Set("Referer", p.base+path)
	resp, err := p.http.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var env struct {
		Result bool            `json:"result"`
		Data   json.RawMessage `json:"data"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal(body, &env) != nil || !env.Result {
		t.Fatalf("POST %s: got %d: %.400s", path, resp.StatusCode, body)
	}
	return env.Data
}

func (p *person) issueToken(t *testing.T, slug string) string {
	t.Helper()
	data := p.postJSON(t, "/ui/v1/auth/api-tokens", map[string]any{"slug": slug, "name": "Terraform tests", "mode": "full", "scopes": []any{}})
	var tok struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(data, &tok); err != nil || tok.Token == "" {
		t.Fatalf("issue a token for %s: %.300s", p.username, data)
	}
	return tok.Token
}

func (p *person) client(t *testing.T) *client.Client {
	t.Helper()
	c, err := provider.Connect(context.Background(), p.base, p.token, false)
	if err != nil {
		t.Fatalf("connect as %s: %v", p.username, err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func (p *person) providerBlock() string {
	return fmt.Sprintf("provider \"telescope\" {\n  token = %q\n}\n", p.token)
}

func (p *person) grant(t *testing.T, name string) string {
	t.Helper()
	form := url.Values{
		"client_id":            {"telescopectl"},
		"scope":                {"mcp"},
		"resource":             {p.base + "/grpc"},
		"telescope_grant_name": {name},
	}
	resp, err := http.PostForm(p.base+"/oauth/device_authorization", form)
	if err != nil {
		t.Fatalf("POST /oauth/device_authorization: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var start struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
		Interval   int    `json:"interval"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal(body, &start) != nil || start.DeviceCode == "" {
		t.Fatalf("POST /oauth/device_authorization: got %d: %.300s", resp.StatusCode, body)
	}
	data := p.postJSON(t, "/ui/v1/oauth/device/lookup", map[string]string{"user_code": start.UserCode})
	var consent struct {
		Request struct {
			ID string `json:"id"`
		} `json:"request"`
	}
	if err := json.Unmarshal(data, &consent); err != nil || consent.Request.ID == "" {
		t.Fatalf("device lookup: %.300s", data)
	}
	p.postJSON(t, "/ui/v1/oauth/device/"+url.PathEscape(consent.Request.ID)+"/approve", map[string]any{"name": name, "set": "full"})
	time.Sleep(time.Duration(start.Interval)*time.Second + 500*time.Millisecond)
	resp, err = http.PostForm(p.base+"/oauth/token", url.Values{
		"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		"device_code": {start.DeviceCode},
		"client_id":   {"telescopectl"},
	})
	if err != nil {
		t.Fatalf("POST /oauth/token: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /oauth/token: got %d: %.300s", resp.StatusCode, body)
	}
	c := p.client(t)
	for g, err := range c.OAuthGrants.ListAll(context.Background(), &telescopev1.ListOAuthGrantsRequest{}) {
		if err != nil {
			t.Fatalf("list OAuth grants: %v", err)
		}
		if g.GetName() == name {
			return g.GetSlug()
		}
	}
	t.Fatalf("no OAuth grant named %q after the device flow", name)
	return ""
}
