package connections_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/config"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/acctest"
)

const vaultGuide = "../../examples/guides/connection-secrets/vault/main.tf"

func writeVaultSecret(t *testing.T, addr, token, path, password string) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"data": map[string]string{"password": password}})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(addr, "/")+"/v1/secret/data/"+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Vault-Token", token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		t.Fatalf("write the secret to Vault: %s", resp.Status)
	}
}

func nowhereInState(secret string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, m := range s.Modules {
			for name, r := range m.Resources {
				if r.Primary == nil {
					continue
				}
				for k, v := range r.Primary.Attributes {
					if strings.Contains(v, secret) {
						return fmt.Errorf("the password is in the state: %s.%s", name, k)
					}
				}
			}
		}
		return nil
	}
}

func TestAccConnectionSecretsGuideVault(t *testing.T) {
	addr := os.Getenv("TELESCOPE_ACC_VAULT_ADDR")
	if addr == "" {
		t.Skip("TELESCOPE_ACC_VAULT_ADDR is not set: the Vault guide runs only against a Vault dev server")
	}
	acctest.PreCheck(t)
	token := os.Getenv("TELESCOPE_ACC_VAULT_TOKEN")
	if token == "" {
		token = "root"
	}
	t.Setenv("VAULT_ADDR", addr)
	t.Setenv("VAULT_TOKEN", token)

	guide, err := os.ReadFile(vaultGuide)
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(string(guide), "variable ")
	if start < 0 {
		t.Fatal("the guide has no variables")
	}
	guide = guide[start:]
	slug := acctest.Slug("vault")
	path := "telescope/" + slug
	first := "first-" + tfacctest.RandString(24)
	second := "second-" + tfacctest.RandString(24)
	vars := func(version int) config.Variables {
		return config.Variables{
			"slug":             config.StringVariable(slug),
			"clickhouse_host":  config.StringVariable("clickhouse.invalid"),
			"vault_secret":     config.StringVariable(path),
			"password_version": config.IntegerVariable(version),
		}
	}
	const guideAddress = "telescope_connection.logs"
	var rev string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		ExternalProviders:        map[string]resource.ExternalProvider{"vault": {Source: "hashicorp/vault", VersionConstraint: ">= 4.7"}},
		CheckDestroy: func(*terraform.State) error {
			_, err := acctest.Client(t).Connections.Get(context.Background(), &telescopev1.GetConnectionRequest{Slug: slug})
			if err == nil {
				return fmt.Errorf("connection %s still exists", slug)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				PreConfig:       func() { writeVaultSecret(t, addr, token, path, first) },
				Config:          string(guide),
				ConfigVariables: vars(1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(guideAddress, "secret_revisions.password"),
					resource.TestCheckNoResourceAttr(guideAddress, "clickhouse.password_wo"),
					nowhereInState(first),
					rememberAt(guideAddress, "secret_revisions.password", &rev),
				),
			},
			{
				Config:          string(guide),
				ConfigVariables: vars(1),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				PreConfig:       func() { writeVaultSecret(t, addr, token, path, second) },
				Config:          string(guide),
				ConfigVariables: vars(2),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(guideAddress, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					nowhereInState(first),
					nowhereInState(second),
					func(s *terraform.State) error {
						if v := s.RootModule().Resources[guideAddress].Primary.Attributes["secret_revisions.password"]; v == rev {
							return fmt.Errorf("the password revision is still %q: the new password was not sent", v)
						}
						return nil
					},
				),
			},
		},
	})
}

func rememberAt(addr, attr string, into *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		r, ok := s.RootModule().Resources[addr]
		if !ok {
			return fmt.Errorf("%s not in the state", addr)
		}
		*into = r.Primary.Attributes[attr]
		return nil
	}
}
