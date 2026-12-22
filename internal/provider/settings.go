package provider

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	envServer        = "TELESCOPE_SERVER"
	envToken         = "TELESCOPE_TOKEN"
	defaultManagedBy = "terraform"
	maxManagedBy     = 128
)

type providerModel struct {
	Server    types.String `tfsdk:"server"`
	Token     types.String `tfsdk:"token"`
	Plaintext types.Bool   `tfsdk:"plaintext"`
	ManagedBy types.String `tfsdk:"managed_by"`
}

type settings struct {
	Server    string
	Token     string
	Plaintext bool
	ManagedBy string
}

type settingError struct {
	Attribute string
	Summary   string
	Detail    string
}

func (e *settingError) Error() string {
	return e.Summary + ": " + e.Detail
}

func resolve(m providerModel, getenv func(string) string) (settings, error) {
	s := settings{
		Server:    pick(m.Server, getenv(envServer)),
		Token:     pick(m.Token, getenv(envToken)),
		Plaintext: m.Plaintext.ValueBool(),
		ManagedBy: defaultManagedBy,
	}
	if !m.ManagedBy.IsNull() && !m.ManagedBy.IsUnknown() {
		s.ManagedBy = m.ManagedBy.ValueString()
	}
	if s.Server == "" {
		return settings{}, &settingError{Attribute: "server", Summary: "No Telescope address",
			Detail: "Set server in the provider block, or the " + envServer + " environment variable, to the address of Telescope, such as https://telescope.example.com."}
	}
	server, err := normalizeServer(s.Server)
	if err != nil {
		return settings{}, &settingError{Attribute: "server", Summary: "Wrong Telescope address", Detail: err.Error()}
	}
	s.Server = server
	if s.Token == "" {
		return settings{}, &settingError{Attribute: "token", Summary: "No Telescope token",
			Detail: "Set token in the provider block, or the " + envToken + " environment variable, to an API token of Telescope."}
	}
	if err := checkLabel(s.ManagedBy); err != nil {
		return settings{}, &settingError{Attribute: "managed_by", Summary: "Wrong managed_by", Detail: err.Error()}
	}
	return s, nil
}

func pick(v types.String, env string) string {
	if !v.IsNull() && !v.IsUnknown() && v.ValueString() != "" {
		return v.ValueString()
	}
	return env
}

func checkLabel(v string) error {
	if v == "" {
		return errors.New("must not be empty: Telescope uses it to tell that Terraform manages an object")
	}
	if utf8.RuneCountInString(v) > maxManagedBy {
		return fmt.Errorf("must be at most %d characters", maxManagedBy)
	}
	if strings.TrimSpace(v) != v {
		return errors.New("must not start or end with a space")
	}
	for _, r := range v {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || invisible(r) {
			return errors.New("must not contain control or invisible characters")
		}
	}
	return nil
}

func invisible(r rune) bool {
	switch r {
	case 0x00a0, 0x200b, 0x200c, 0x200d, 0x2060, 0xfeff:
		return true
	}
	return false
}

func normalizeServer(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%q is not an address like https://telescope.example.com", raw)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%q must be scheme://host[:port][/path] and nothing more", raw)
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && loopback(u.Hostname()):
	default:
		return "", fmt.Errorf("%q: the address must be https, or http on a loopback address", raw)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u.String(), nil
}

type target struct {
	Addr     string
	Insecure bool
}

func parseGRPC(raw string, plaintext bool) (target, error) {
	if raw == "" {
		return target{}, errors.New("the server does not name its gRPC address: grpc.public_url is not set there")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return target{}, fmt.Errorf("the gRPC address %q is not a URL: %w", raw, err)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return target{}, fmt.Errorf("the gRPC address %q must be scheme://host:port and nothing more", raw)
	}
	host := u.Hostname()
	if host == "" {
		return target{}, fmt.Errorf("the gRPC address %q has no host", raw)
	}
	port := u.Port()
	switch u.Scheme {
	case "https":
		if port == "" {
			port = "443"
		}
		return target{Addr: net.JoinHostPort(host, port)}, nil
	case "http":
		if !loopback(host) && !plaintext {
			return target{}, fmt.Errorf("the gRPC address %q is plain http on an address that is not loopback; the token would go in clear text. Set plaintext = true to allow it", raw)
		}
		if port == "" {
			port = "80"
		}
		return target{Addr: net.JoinHostPort(host, port), Insecure: true}, nil
	}
	return target{}, fmt.Errorf("the gRPC address %q must be https, or http on a loopback address", raw)
}

func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
