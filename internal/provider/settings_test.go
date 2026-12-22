package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestResolveTakesTheBlockOverTheEnvironment(t *testing.T) {
	m := providerModel{
		Server:    types.StringValue("https://block.example.com/"),
		Token:     types.StringValue("tlsc_block"),
		Plaintext: types.BoolNull(),
		ManagedBy: types.StringNull(),
	}
	s, err := resolve(m, env(map[string]string{envServer: "https://env.example.com", envToken: "tlsc_env"}))
	if err != nil {
		t.Fatal(err)
	}
	if s.Server != "https://block.example.com" || s.Token != "tlsc_block" {
		t.Fatalf("got %+v", s)
	}
	if s.ManagedBy != "terraform" || s.Plaintext {
		t.Fatalf("defaults: got %+v", s)
	}
}

func TestResolveFallsBackToTheEnvironment(t *testing.T) {
	m := providerModel{Server: types.StringNull(), Token: types.StringNull(), Plaintext: types.BoolNull(), ManagedBy: types.StringValue("terraform:github.com/acme/infra")}
	s, err := resolve(m, env(map[string]string{envServer: "http://localhost:9899", envToken: "tlsc_env"}))
	if err != nil {
		t.Fatal(err)
	}
	if s.Server != "http://localhost:9899" || s.Token != "tlsc_env" || s.ManagedBy != "terraform:github.com/acme/infra" {
		t.Fatalf("got %+v", s)
	}
}

func TestResolveRefuses(t *testing.T) {
	null := providerModel{Server: types.StringNull(), Token: types.StringNull(), Plaintext: types.BoolNull(), ManagedBy: types.StringNull()}
	cases := []struct {
		name      string
		model     providerModel
		env       map[string]string
		attribute string
	}{
		{"no server", null, map[string]string{envToken: "t"}, "server"},
		{"no token", null, map[string]string{envServer: "https://t.example.com"}, "token"},
		{"plain http far away", null, map[string]string{envServer: "http://t.example.com", envToken: "t"}, "server"},
		{"a query in the address", null, map[string]string{envServer: "https://t.example.com/?a=b", envToken: "t"}, "server"},
		{"an empty label", withLabel(null, ""), map[string]string{envServer: "https://t.example.com", envToken: "t"}, "managed_by"},
		{"a label with a space at the end", withLabel(null, "terraform "), map[string]string{envServer: "https://t.example.com", envToken: "t"}, "managed_by"},
		{"a label with a control character", withLabel(null, "terra\x1bform"), map[string]string{envServer: "https://t.example.com", envToken: "t"}, "managed_by"},
		{"a label with a zero-width space", withLabel(null, "terra\u200bform"), map[string]string{envServer: "https://t.example.com", envToken: "t"}, "managed_by"},
		{"a label too long", withLabel(null, strings.Repeat("x", 129)), map[string]string{envServer: "https://t.example.com", envToken: "t"}, "managed_by"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := resolve(c.model, env(c.env))
			se, ok := err.(*settingError)
			if !ok {
				t.Fatalf("want a settingError, got %v", err)
			}
			if se.Attribute != c.attribute {
				t.Fatalf("want %s, got %s: %v", c.attribute, se.Attribute, se)
			}
		})
	}
}

func withLabel(m providerModel, label string) providerModel {
	m.ManagedBy = types.StringValue(label)
	return m
}

func TestParseGRPC(t *testing.T) {
	cases := []struct {
		raw       string
		plaintext bool
		want      target
		fails     bool
	}{
		{raw: "https://grpc.example.com", want: target{Addr: "grpc.example.com:443"}},
		{raw: "https://grpc.example.com:9900/", want: target{Addr: "grpc.example.com:9900"}},
		{raw: "http://localhost:9900", want: target{Addr: "localhost:9900", Insecure: true}},
		{raw: "http://127.0.0.1:9900", want: target{Addr: "127.0.0.1:9900", Insecure: true}},
		{raw: "http://[::1]:9900", want: target{Addr: "[::1]:9900", Insecure: true}},
		{raw: "http://grpc.example.com:9900", fails: true},
		{raw: "http://grpc.example.com:9900", plaintext: true, want: target{Addr: "grpc.example.com:9900", Insecure: true}},
		{raw: "grpc://grpc.example.com:9900", fails: true},
		{raw: "https://grpc.example.com/path", fails: true},
		{raw: "", fails: true},
	}
	for _, c := range cases {
		got, err := parseGRPC(c.raw, c.plaintext)
		if c.fails {
			if err == nil {
				t.Errorf("%q: want an error, got %+v", c.raw, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%q: got %+v, %v; want %+v", c.raw, got, err, c.want)
		}
	}
}
