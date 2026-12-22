package provider

import "testing"

func TestCheckServerVersion(t *testing.T) {
	cases := []struct {
		version string
		warns   bool
		fails   bool
	}{
		{version: MinServerVersion},
		{version: "1.10.0"},
		{version: "v2.0.0"},
		{version: "1.1.0", fails: true},
		{version: "0.9.9", fails: true},
		{version: "dev", warns: true},
		{version: "", warns: true},
		{version: "1.2.0-rc.1"},
		{version: "1.1.5-rc.1", warns: true},
		{version: "1.2.0+abc"},
		{version: "1.1.0+abc", fails: true},
		{version: "1.1.0+build-7", fails: true},
		{version: "1.1.5-rc.1+abc", warns: true},
		{version: "banana", fails: true},
	}
	for _, c := range cases {
		warning, err := checkServerVersion(c.version)
		if (err != nil) != c.fails {
			t.Errorf("%q: error %v, want a failure: %v", c.version, err, c.fails)
		}
		if (warning != "") != c.warns {
			t.Errorf("%q: warning %q, want a warning: %v", c.version, warning, c.warns)
		}
	}
}

func TestCheckTerraformVersion(t *testing.T) {
	for _, ok := range []string{"1.11.0", "1.11.4", "1.17.3", "2.0.0", "1.12.0-beta1", ""} {
		if err := checkTerraformVersion(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, old := range []string{"1.10.4", "1.5.7", "0.15.0"} {
		if err := checkTerraformVersion(old); err == nil {
			t.Errorf("%q: want an error", old)
		}
	}
}
