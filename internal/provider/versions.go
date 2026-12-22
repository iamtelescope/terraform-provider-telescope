package provider

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	MinServerVersion    = "1.2.0"
	MinTerraformVersion = "1.11.0"
)

type semver [3]int

func parseVersion(raw string) (semver, string, bool) {
	v := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	v, _, _ = strings.Cut(v, "+")
	v, pre, _ := strings.Cut(v, "-")
	parts := strings.Split(v, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return semver{}, "", false
	}
	var out semver
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return semver{}, "", false
		}
		out[i] = n
	}
	return out, pre, true
}

func (a semver) less(b semver) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

func checkServerVersion(raw string) (warning string, err error) {
	if raw == "" || raw == "dev" {
		return fmt.Sprintf("Telescope reports the version %q: a build that is not a release. This provider needs %s or newer, and cannot check it here.", raw, MinServerVersion), nil
	}
	v, pre, ok := parseVersion(raw)
	if !ok {
		return "", fmt.Errorf("Telescope reports the version %q, which is not a version like %s", raw, MinServerVersion)
	}
	min, _, _ := parseVersion(MinServerVersion)
	if pre != "" {
		if v.less(min) {
			return fmt.Sprintf("Telescope %s is a pre-release older than %s, which this provider needs. Some resources may not work.", raw, MinServerVersion), nil
		}
		return "", nil
	}
	if v.less(min) {
		return "", fmt.Errorf("Telescope %s is too old: this provider needs Telescope %s or newer. Upgrade the server, or use an older version of the provider", raw, MinServerVersion)
	}
	return "", nil
}

func checkTerraformVersion(raw string) error {
	if raw == "" {
		return nil
	}
	v, _, ok := parseVersion(raw)
	if !ok {
		return nil
	}
	min, _, _ := parseVersion(MinTerraformVersion)
	if v.less(min) {
		return fmt.Errorf("Terraform or OpenTofu %s is too old: this provider needs %s or newer, because it keeps secrets out of the state with write-only arguments", raw, MinTerraformVersion)
	}
	return nil
}
