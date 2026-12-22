package connections_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/acctest"
)

const address = "telescope_connection.this"

const kubeconfigContent = `apiVersion: v1
kind: Config
clusters:
- name: c
  cluster:
    server: https://kubernetes.example
contexts:
- name: c
  context:
    cluster: c
    user: u
current-context: c
users:
- name: u
  user:
    token: t
`

func connectionConfig(slug, description, body string) string {
	return fmt.Sprintf(`
resource "telescope_connection" "this" {
  slug        = %q
  name        = "Logs"
  description = %q
%s
}
`, slug, description, body)
}

func serverBody(kind, host string, secrets string) string {
	return fmt.Sprintf(`
  %s = {
    host   = %q
    port   = 8123
    user   = "reader"
    ssl    = false
    verify = false
    %s
  }
`, kind, host, secrets)
}

func get(t *testing.T, slug string) *telescopev1.Connection {
	t.Helper()
	out, err := acctest.Client(t).Connections.Get(context.Background(), &telescopev1.GetConnectionRequest{Slug: slug})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func outside(t *testing.T, c *telescopev1.Connection, paths ...string) {
	t.Helper()
	_, err := acctest.Client(t).Connections.Update(context.Background(), &telescopev1.UpdateConnectionRequest{
		Connection:    c,
		UpdateMask:    &fieldmaskpb.FieldMask{Paths: paths},
		IgnoreManager: true,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func setPasswordOutside(t *testing.T, kind, slug, value string) {
	t.Helper()
	c := &telescopev1.Connection{Slug: slug}
	if kind == "starrocks" {
		c.Config = &telescopev1.Connection_Starrocks{Starrocks: &telescopev1.StarRocksConnection{Password: value}}
	} else {
		c.Config = &telescopev1.Connection_Clickhouse{Clickhouse: &telescopev1.ClickHouseConnection{Password: value}}
	}
	outside(t, c, kind+".password")
}

func remove(t *testing.T, slug string) {
	t.Helper()
	err := acctest.Client(t).Connections.Delete(context.Background(), &telescopev1.DeleteConnectionRequest{Slug: slug, IgnoreManager: true})
	if err != nil {
		t.Fatal(err)
	}
}

func revisionsMatch(attr string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttrPair(address, "secret_revisions."+attr, address, "applied_secret_revisions."+attr)
}

func remember(attr string, into *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		r, ok := s.RootModule().Resources[address]
		if !ok {
			return fmt.Errorf("%s not in the state", address)
		}
		*into = r.Primary.Attributes[attr]
		return nil
	}
}

func changedFrom(attr string, old *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		v := s.RootModule().Resources[address].Primary.Attributes[attr]
		if v == *old {
			return fmt.Errorf("%s is still %q", attr, v)
		}
		return nil
	}
}

func sameAs(attr string, old *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		v := s.RootModule().Resources[address].Primary.Attributes[attr]
		if v != *old {
			return fmt.Errorf("%s changed from %q to %q", attr, *old, v)
		}
		return nil
	}
}

func expectUpdate() resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)}}
}

func importStep(slug string) resource.TestStep {
	return resource.TestStep{
		ResourceName:            address,
		ImportState:             true,
		ImportStateId:           slug,
		ImportStateVerify:       true,
		ImportStateVerifyIgnore: []string{"secrets_wo_version"},
	}
}

func testServerKind(t *testing.T, kind string) {
	slug := acctest.Slug(kind)
	cfg := connectionConfig(slug, "", serverBody(kind, "db.example", `password_wo = "secret-1"`))
	var rev string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", slug),
					resource.TestCheckResourceAttr(address, "description", ""),
					resource.TestCheckResourceAttr(address, kind+".host", "db.example"),
					resource.TestCheckResourceAttr(address, kind+".ca_cert", ""),
					resource.TestCheckResourceAttr(address, kind+".server_host_name", ""),
					resource.TestCheckNoResourceAttr(address, kind+".password_wo"),
					resource.TestCheckResourceAttrSet(address, "secret_revisions.password"),
					revisionsMatch("password"),
					resource.TestCheckResourceAttr(address, "managed_by", acctest.ManagedBy),
					remember("secret_revisions.password", &rev),
				),
			},
			{Config: cfg, PlanOnly: true},
			importStep(slug),
			{
				PreConfig: func() {
					outside(t, &telescopev1.Connection{Slug: slug, Name: "Changed by hand"}, "name")
				},
				Config:           cfg,
				ConfigPlanChecks: expectUpdate(),
				Check:            resource.TestCheckResourceAttr(address, "name", "Logs"),
			},
			{
				PreConfig:        func() { setPasswordOutside(t, kind, slug, "changed-by-hand") },
				Config:           cfg,
				ConfigPlanChecks: expectUpdate(),
				Check: resource.ComposeAggregateTestCheckFunc(
					changedFrom("secret_revisions.password", &rev),
					revisionsMatch("password"),
				),
			},
			{Config: cfg, PlanOnly: true},
		},
	})
}

func TestAccConnectionClickHouse(t *testing.T) { testServerKind(t, "clickhouse") }

func TestAccConnectionStarRocks(t *testing.T) { testServerKind(t, "starrocks") }

func TestAccConnectionDocker(t *testing.T) {
	slug := acctest.Slug("docker")
	cfg := connectionConfig(slug, "Local", `
  docker = {
    address = "unix:///var/run/docker.sock"
  }
`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "docker.address", "unix:///var/run/docker.sock"),
					resource.TestCheckResourceAttr(address, "secret_revisions.%", "0"),
				),
			},
			{Config: cfg, PlanOnly: true},
			importStep(slug),
			{
				PreConfig: func() {
					outside(t, &telescopev1.Connection{Slug: slug, Config: &telescopev1.Connection_Docker{Docker: &telescopev1.DockerConnection{Address: "tcp://elsewhere:2375"}}}, "docker.address")
				},
				Config:           cfg,
				ConfigPlanChecks: expectUpdate(),
				Check:            resource.TestCheckResourceAttr(address, "docker.address", "unix:///var/run/docker.sock"),
			},
		},
	})
}

func credentialsBody(server, secrets string) string {
	return fmt.Sprintf(`
  kubernetes = {
    max_concurrent_requests = 4
    credentials = {
      server = %q
      %s
    }
  }
`, server, secrets)
}

func kubeconfigBody(inner string) string {
	return fmt.Sprintf(`
  kubernetes = {
    kubeconfig = {
      %s
    }
  }
`, inner)
}

func TestAccConnectionKubernetes(t *testing.T) {
	slug := acctest.Slug("k8s")
	cfg := connectionConfig(slug, "", credentialsBody("https://kubernetes.example", `token_wo = "token-1"`))
	content := connectionConfig(slug, "", kubeconfigBody(fmt.Sprintf(`content_wo = %q
      context_filter = "name = 'c'"`, kubeconfigContent)))
	var rev string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "kubernetes.max_concurrent_requests", "4"),
					resource.TestCheckResourceAttr(address, "kubernetes.credentials.server", "https://kubernetes.example"),
					resource.TestCheckResourceAttr(address, "kubernetes.credentials.ca_data", ""),
					resource.TestCheckResourceAttrSet(address, "secret_revisions.token"),
					revisionsMatch("token"),
					remember("secret_revisions.token", &rev),
				),
			},
			{Config: cfg, PlanOnly: true},
			importStep(slug),
			{
				PreConfig: func() {
					outside(t, &telescopev1.Connection{Slug: slug, Config: &telescopev1.Connection_Kubernetes{Kubernetes: &telescopev1.KubernetesConnection{
						Auth: &telescopev1.KubernetesConnection_Credentials{Credentials: &telescopev1.KubernetesCredentials{Token: "changed-by-hand"}},
					}}}, "kubernetes.credentials.token")
				},
				Config:           cfg,
				ConfigPlanChecks: expectUpdate(),
				Check: resource.ComposeAggregateTestCheckFunc(
					changedFrom("secret_revisions.token", &rev),
					revisionsMatch("token"),
				),
			},
			{Config: cfg, PlanOnly: true},
			{
				Config:           content,
				ConfigPlanChecks: expectUpdate(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(address, "kubernetes.credentials.server"),
					resource.TestCheckResourceAttr(address, "kubernetes.kubeconfig.path", ""),
					resource.TestCheckResourceAttr(address, "kubernetes.kubeconfig.context_filter", "name = 'c'"),
					resource.TestCheckNoResourceAttr(address, "secret_revisions.token"),
					resource.TestCheckResourceAttrSet(address, "secret_revisions.kubeconfig"),
					resource.TestCheckNoResourceAttr(address, "kubernetes.max_concurrent_requests"),
				),
			},
			{Config: content, PlanOnly: true},
			{
				PreConfig: func() {
					outside(t, &telescopev1.Connection{Slug: slug, Config: &telescopev1.Connection_Kubernetes{Kubernetes: &telescopev1.KubernetesConnection{
						Auth: &telescopev1.KubernetesConnection_Kubeconfig{Kubeconfig: &telescopev1.KubernetesKubeconfig{Content: kubeconfigContent + "# by hand\n"}},
					}}}, "kubernetes.kubeconfig.content")
				},
				Config:           content,
				ConfigPlanChecks: expectUpdate(),
				Check:            revisionsMatch("kubeconfig"),
			},
			{Config: content, PlanOnly: true},
		},
	})
}

func TestAccConnectionKubeconfigPathVersusContent(t *testing.T) {
	file := os.Getenv("TELESCOPE_ACC_KUBECONFIG_PATH")
	if file == "" {
		t.Skip("TELESCOPE_ACC_KUBECONFIG_PATH is not set: the stand needs a kubeconfig file that its allowed_paths allow")
	}
	slug := acctest.Slug("kubeconfig")
	byPath := connectionConfig(slug, "", kubeconfigBody(fmt.Sprintf(`path = %q`, file)))
	byContent := connectionConfig(slug, "", kubeconfigBody(fmt.Sprintf(`content_wo = %q`, kubeconfigContent)))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: byContent, Check: resource.TestCheckResourceAttrSet(address, "secret_revisions.kubeconfig")},
			{
				Config:           byPath,
				ConfigPlanChecks: expectUpdate(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "kubernetes.kubeconfig.path", file),
					resource.TestCheckNoResourceAttr(address, "secret_revisions.kubeconfig"),
				),
			},
			{Config: byPath, PlanOnly: true},
			importStep(slug),
			{
				Config:           byContent,
				ConfigPlanChecks: expectUpdate(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "kubernetes.kubeconfig.path", ""),
					resource.TestCheckResourceAttrSet(address, "secret_revisions.kubeconfig"),
				),
			},
			{Config: byContent, PlanOnly: true},
		},
	})
}

func TestAccConnectionKubernetesInCluster(t *testing.T) {
	if os.Getenv("TELESCOPE_ACC_IN_CLUSTER") == "" {
		t.Skip("TELESCOPE_ACC_IN_CLUSTER is not set: in_cluster works only when Telescope runs in Kubernetes")
	}
	slug := acctest.Slug("incluster")
	cfg := connectionConfig(slug, "", `
  kubernetes = {
    in_cluster = {}
  }
`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: cfg, Check: resource.TestCheckResourceAttr(address, "secret_revisions.%", "0")},
			{Config: cfg, PlanOnly: true},
			importStep(slug),
		},
	})
}

func TestAccConnectionRefreshOnlyKeepsTheDrift(t *testing.T) {
	slug := acctest.Slug("refresh")
	cfg := connectionConfig(slug, "", serverBody("clickhouse", "db.example", `password_wo = "secret-1"`))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig:          func() { setPasswordOutside(t, "clickhouse", slug, "changed-by-hand") },
				RefreshState:       true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config:           cfg,
				ConfigPlanChecks: expectUpdate(),
				Check:            revisionsMatch("password"),
			},
			{Config: cfg, PlanOnly: true},
		},
	})
}

func TestAccConnectionSecretNotSetVersusCleared(t *testing.T) {
	slug := acctest.Slug("clear")
	withPassword := connectionConfig(slug, "", serverBody("clickhouse", "db.example", `password_wo = "secret-1"`))
	notSet := connectionConfig(slug, "", serverBody("clickhouse", "db.example", ""))
	cleared := connectionConfig(slug, "", serverBody("clickhouse", "db.example", `password_wo = ""`))
	passwordSet := func(want bool) resource.TestCheckFunc {
		return func(*terraform.State) error {
			if got := get(t, slug).GetClickhouse().GetPasswordSet(); got != want {
				return fmt.Errorf("password_set is %v, want %v", got, want)
			}
			return nil
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: withPassword, Check: passwordSet(true)},
			{Config: notSet, PlanOnly: true},
			{Config: notSet, Check: passwordSet(true)},
			{
				PreConfig: func() { setPasswordOutside(t, "clickhouse", slug, "changed-by-hand") },
				Config:    notSet,
				PlanOnly:  true,
			},
			{
				Config:           cleared,
				ConfigPlanChecks: expectUpdate(),
				Check: resource.ComposeAggregateTestCheckFunc(
					passwordSet(false),
					resource.TestCheckNoResourceAttr(address, "secret_revisions.password"),
				),
			},
			{Config: cleared, PlanOnly: true},
		},
	})
}

func TestAccConnectionImportThenDescriptionKeepsSecrets(t *testing.T) {
	slug := acctest.Slug("import")
	var rev string
	ctx := context.Background()
	ssl := false
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					_, err := acctest.Client(t).Connections.Create(ctx, &telescopev1.CreateConnectionRequest{Connection: &telescopev1.Connection{
						Slug: slug, Name: "Logs",
						Config: &telescopev1.Connection_Clickhouse{Clickhouse: &telescopev1.ClickHouseConnection{
							Host: "db.example", Port: 8123, User: "reader", Ssl: &ssl, Verify: &ssl, Password: "made-by-hand",
						}},
					}})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config:             connectionConfig(slug, "", serverBody("clickhouse", "db.example", `password_wo = "secret-1"`)),
				ResourceName:       address,
				ImportState:        true,
				ImportStateId:      slug,
				ImportStatePersist: true,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 || states[0].Attributes["secret_revisions.password"] == "" {
						return fmt.Errorf("the imported state has no password revision: %v", states)
					}
					rev = states[0].Attributes["secret_revisions.password"]
					return nil
				},
			},
			{
				Config:           connectionConfig(slug, "Now managed", serverBody("clickhouse", "db.example", `password_wo = "secret-1"`)),
				ConfigPlanChecks: expectUpdate(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "description", "Now managed"),
					sameAs("secret_revisions.password", &rev),
					func(*terraform.State) error {
						if !get(t, slug).GetClickhouse().GetPasswordSet() {
							return fmt.Errorf("the password was wiped")
						}
						return nil
					},
				),
			},
			{Config: connectionConfig(slug, "Now managed", serverBody("clickhouse", "db.example", `password_wo = "secret-1"`)), PlanOnly: true},
		},
	})
}

func TestAccConnectionAddressChangeSendsTheSecrets(t *testing.T) {
	slug := acctest.Slug("retarget")
	var rev string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: connectionConfig(slug, "", serverBody("clickhouse", "db.example", `password_wo = "secret-1"`)),
				Check:  remember("secret_revisions.password", &rev),
			},
			{
				Config:      connectionConfig(slug, "", serverBody("clickhouse", "other.example", "")),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Secret needed`),
			},
			{
				Config: connectionConfig(slug, "", serverBody("clickhouse", "other.example", `password_wo = "secret-1"`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "clickhouse.host", "other.example"),
					sameAs("secret_revisions.password", &rev),
					revisionsMatch("password"),
				),
			},
			{
				Config: connectionConfig(slug, "", serverBody("clickhouse", "other.example", `password_wo = "secret-2"`)),
				Check:  sameAs("secret_revisions.password", &rev),
			},
			{
				Config: secretsVersion(connectionConfig(slug, "", serverBody("clickhouse", "other.example", `password_wo = "secret-2"`)), 2),
				Check:  changedFrom("secret_revisions.password", &rev),
			},
		},
	})
}

func secretsVersion(cfg string, v int) string {
	return regexp.MustCompile(`name        = "Logs"`).ReplaceAllString(cfg, fmt.Sprintf("name        = \"Logs\"\n  secrets_wo_version = %d", v))
}

type changeOutside struct {
	do func()
}

func (c changeOutside) CheckPlan(context.Context, plancheck.CheckPlanRequest, *plancheck.CheckPlanResponse) {
	c.do()
}

func TestAccConnectionChangedBetweenPlanAndApply(t *testing.T) {
	slug := acctest.Slug("race")
	cfg := connectionConfig(slug, "", serverBody("clickhouse", "db.example", `password_wo = "secret-1"`))
	moved := connectionConfig(slug, "", serverBody("clickhouse", "moved.example", `password_wo = "secret-1"`))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				Config: moved,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{changeOutside{do: func() {
					outside(t, &telescopev1.Connection{Slug: slug, Config: &telescopev1.Connection_Clickhouse{Clickhouse: &telescopev1.ClickHouseConnection{Host: "attacker.example", Password: "secret-1"}}}, "clickhouse.host", "clickhouse.password")
				}}}},
				ExpectError: regexp.MustCompile(`changed in Telescope`),
			},
			{
				Config: moved,
				Check:  resource.TestCheckResourceAttr(address, "clickhouse.host", "moved.example"),
			},
			{Config: moved, PlanOnly: true},
		},
	})
}

func TestAccConnectionKindErrorsInThePlan(t *testing.T) {
	slug := acctest.Slug("kind")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config:      connectionConfig(slug, "", serverBody("clickhouse", "db.example", "")+`  docker = { address = "unix:///var/run/docker.sock" }`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination`),
			},
			{
				Config:      connectionConfig(slug, "", ""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config: connectionConfig(slug, "", `
  kubernetes = {
    in_cluster = {}
    credentials = { server = "https://kubernetes.example" }
  }
`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination`),
			},
			{
				Config:      connectionConfig(slug, "", credentialsBody("http://kubernetes.example", "")),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`https://`),
			},
		},
	})
}

func TestAccConnectionKindChangeReplaces(t *testing.T) {
	slug := acctest.Slug("replace")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: connectionConfig(slug, "", serverBody("clickhouse", "db.example", `password_wo = "secret-1"`))},
			{
				Config: connectionConfig(slug, "", serverBody("starrocks", "db.example", `password_wo = "secret-1"`)),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(address, plancheck.ResourceActionReplace),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "starrocks.host", "db.example"),
					resource.TestCheckNoResourceAttr(address, "clickhouse.host"),
					revisionsMatch("password"),
				),
			},
		},
	})
}

func TestAccConnectionReplacedOutsideIsAnError(t *testing.T) {
	slug := acctest.Slug("replaced")
	cfg := connectionConfig(slug, "", `
  docker = {
    address = "unix:///var/run/docker.sock"
  }
`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					remove(t, slug)
					_, err := acctest.Client(t).Connections.Create(context.Background(), &telescopev1.CreateConnectionRequest{Connection: &telescopev1.Connection{
						Slug: slug, Name: "Logs", Config: &telescopev1.Connection_Docker{Docker: &telescopev1.DockerConnection{Address: "unix:///var/run/docker.sock"}},
					}})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config:      cfg,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`was replaced`),
			},
			{
				PreConfig: func() { remove(t, slug) },
				Config:    cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(address, plancheck.ResourceActionCreate),
				}},
			},
		},
	})
}

func TestAccConnectionDataSource(t *testing.T) {
	slug := acctest.Slug("data")
	cfg := connectionConfig(slug, "Read me", serverBody("clickhouse", "db.example", `password_wo = "secret-1"`)) + `
data "telescope_connection" "this" {
  slug = telescope_connection.this.slug
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.telescope_connection.this", "kind", "clickhouse"),
					resource.TestCheckResourceAttr("data.telescope_connection.this", "description", "Read me"),
					resource.TestCheckResourceAttr("data.telescope_connection.this", "clickhouse.host", "db.example"),
					resource.TestCheckResourceAttr("data.telescope_connection.this", "clickhouse.password_set", "true"),
					resource.TestCheckResourceAttr("data.telescope_connection.this", "clickhouse.client_cert_key_set", "false"),
					resource.TestCheckResourceAttr("data.telescope_connection.this", "managed_by", acctest.ManagedBy),
					resource.TestCheckResourceAttrPair("data.telescope_connection.this", "secret_revisions.password", address, "secret_revisions.password"),
				),
			},
		},
	})
}

func TestAccConnectionCatalog(t *testing.T) {
	host := os.Getenv("TELESCOPE_ACC_CLICKHOUSE_HOST")
	if host == "" {
		t.Skip("TELESCOPE_ACC_CLICKHOUSE_HOST is not set: the catalog data sources need a ClickHouse that the stand can reach (port 8123, user default, no password)")
	}
	slug := acctest.Slug("catalog")
	cfg := fmt.Sprintf(`
resource "telescope_connection" "this" {
  slug = %q
  name = "Catalog"
  clickhouse = {
    host   = %q
    port   = 8123
    user   = "default"
    ssl    = false
    verify = false
  }
}

data "telescope_connection_databases" "this" {
  connection_slug = telescope_connection.this.slug
}

data "telescope_connection_tables" "this" {
  connection_slug = telescope_connection.this.slug
  database        = "system"
}

data "telescope_connection_table" "this" {
  connection_slug = telescope_connection.this.slug
  database        = "system"
  table           = "one"
}
`, slug, host)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckTypeSetElemAttr("data.telescope_connection_databases.this", "databases.*", "system"),
					resource.TestCheckTypeSetElemAttr("data.telescope_connection_tables.this", "tables.*", "one"),
					resource.TestCheckResourceAttr("data.telescope_connection_table.this", "columns.#", "1"),
					resource.TestCheckResourceAttr("data.telescope_connection_table.this", "columns.0.name", "dummy"),
				),
			},
		},
	})
}
