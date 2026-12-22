package provider

import (
	"errors"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

var errEmptyPermissions = errors.New("the token of the stand has no permissions")

var accProviders = map[string]func() (tfprotov6.ProviderServer, error){
	"telescope": providerserver.NewProtocol6WithError(New("test")()),
}

func accPreCheck(t *testing.T) {
	t.Helper()
	for _, name := range []string{envServer, envToken} {
		if os.Getenv(name) == "" {
			t.Fatalf("%s must be set for acceptance tests: run make stand-up, then make testacc", name)
		}
	}
}

func TestAccOldTerraformIsRefused(t *testing.T) {
	if os.Getenv("TELESCOPE_ACC_OLD_TERRAFORM") == "" {
		t.Skip("runs only with a Terraform older than " + MinTerraformVersion + " and TELESCOPE_ACC_OLD_TERRAFORM=1")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accProviders,
		Steps: []resource.TestStep{
			{
				Config:      `data "telescope_server_version" "this" {}`,
				ExpectError: regexp.MustCompile(`needs ` + regexp.QuoteMeta(MinTerraformVersion) + ` or newer`),
			},
		},
	})
}

func TestAccDataSourcesReadTheServerAndTheToken(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accProviders,
		Steps: []resource.TestStep{
			{
				Config: `
data "telescope_server_version" "this" {}
data "telescope_current_identity" "this" {}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.telescope_server_version.this", "version"),
					resource.TestCheckResourceAttr("data.telescope_current_identity.this", "kind", "service_account"),
					resource.TestCheckResourceAttr("data.telescope_current_identity.this", "name", "terraform-acc"),
					resource.TestCheckResourceAttr("data.telescope_current_identity.this", "oauth_grant", ""),
					resource.TestCheckResourceAttrWith("data.telescope_current_identity.this", "permissions.#", func(v string) error {
						if v == "0" {
							return errEmptyPermissions
						}
						return nil
					}),
				),
			},
		},
	})
}

func TestAccAWrongTokenIsRefused(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accProviders,
		Steps: []resource.TestStep{
			{
				Config: `
provider "telescope" {
  token = "tlsc_not_a_real_token"
}

data "telescope_current_identity" "this" {}
`,
				ExpectError: regexp.MustCompile(`refused the token`),
			},
		},
	})
}

func TestAccAWrongLabelIsRefusedBeforeTheServerIsCalled(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accProviders,
		Steps: []resource.TestStep{
			{
				Config: `
provider "telescope" {
  managed_by = " terraform"
}

data "telescope_server_version" "this" {}
`,
				ExpectError: regexp.MustCompile(`must not start or end with a space`),
			},
		},
	})
}
