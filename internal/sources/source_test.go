package sources_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/acctest"
)

const address = "telescope_source.this"

func connection(t *testing.T, kind string) string {
	t.Helper()
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("acceptance tests run only with " + resource.EnvTfAcc)
	}
	c := acctest.Client(t)
	slug := acctest.Slug("conn")
	off := false
	conn := &telescopev1.Connection{Slug: slug, Name: slug}
	switch kind {
	case "clickhouse":
		conn.Config = &telescopev1.Connection_Clickhouse{Clickhouse: &telescopev1.ClickHouseConnection{Host: "clickhouse.invalid", Port: 8123, User: "default", Ssl: &off, Verify: &off}}
	case "starrocks":
		conn.Config = &telescopev1.Connection_Starrocks{Starrocks: &telescopev1.StarRocksConnection{Host: "starrocks.invalid", Port: 9030, User: "root", Ssl: &off, Verify: &off}}
	case "docker":
		conn.Config = &telescopev1.Connection_Docker{Docker: &telescopev1.DockerConnection{Address: "unix:///var/run/docker.sock"}}
	case "kubernetes":
		conn.Config = &telescopev1.Connection_Kubernetes{Kubernetes: &telescopev1.KubernetesConnection{
			Auth: &telescopev1.KubernetesConnection_Credentials{Credentials: &telescopev1.KubernetesCredentials{Server: "https://kubernetes.invalid:6443", Token: "not-a-real-token"}},
		}}
	}
	if _, err := c.Connections.Create(context.Background(), &telescopev1.CreateConnectionRequest{Connection: conn}); err != nil {
		t.Fatalf("create connection %s: %v", kind, err)
	}
	t.Cleanup(func() {
		if err := c.Connections.Delete(context.Background(), &telescopev1.DeleteConnectionRequest{Slug: slug, IgnoreManager: true}); err != nil {
			t.Errorf("delete connection %s: %v", slug, err)
		}
	})
	return slug
}

func renameOutside(t *testing.T, slug, name string) func() {
	return func() {
		_, err := acctest.Client(t).Sources.Update(context.Background(), &telescopev1.UpdateSourceRequest{
			Source:        &telescopev1.Source{Slug: slug, Name: name},
			UpdateMask:    &fieldmaskpb.FieldMask{Paths: []string{"name"}},
			IgnoreManager: true,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func expectUpdate() resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
	}
}

func clickhouseConfig(slug, conn, extra string) string {
	return fmt.Sprintf(`
resource "telescope_source" "this" {
  slug            = %q
  name            = "Logs"
  connection_slug = %q
  %s
  clickhouse = {
    database        = "logs"
    table           = "events"
    time_column     = "ts"
    date_column     = "day"
    severity_column = "level"
    columns = {
      ts    = { type = "DateTime64(3)" }
      day   = { type = "Date" }
      level = { type = "LowCardinality(String)", autocomplete = true, values = ["info", "error"] }
      host  = { type = "String", facet = true, description = "The host name" }
      body  = { type = "String", display_name = "Message" }
    }
    default_chosen_columns = ["level", "body"]
    scope = [
      { column = "host", required = true, list = ["a", "b"] },
    ]
    graph_window = "1h"
  }
}
`, slug, conn, extra)
}

func TestAccSourceClickHouse(t *testing.T) {
	conn := connection(t, "clickhouse")
	slug := acctest.Slug("src")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: clickhouseConfig(slug, conn, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", slug),
					resource.TestCheckResourceAttr(address, "type", "logs"),
					resource.TestCheckResourceAttr(address, "description", ""),
					resource.TestCheckResourceAttr(address, "execute_query_on_open", "true"),
					resource.TestCheckResourceAttr(address, "managed_by", acctest.ManagedBy),
					resource.TestCheckResourceAttr(address, "clickhouse.columns.%", "5"),
					resource.TestCheckResourceAttr(address, "clickhouse.columns.ts.values.#", "0"),
					resource.TestCheckResourceAttr(address, "clickhouse.scope.0.list.#", "2"),
					resource.TestCheckResourceAttr(address, "clickhouse.graph_window", "1h"),
					resource.TestCheckResourceAttr(address, "clickhouse.graph_parallel_queries", "0"),
				),
			},
			{
				Config:   clickhouseConfig(slug, conn, ""),
				PlanOnly: true,
			},
			{
				ResourceName:      address,
				ImportState:       true,
				ImportStateId:     slug,
				ImportStateVerify: true,
			},
			{
				PreConfig:        renameOutside(t, slug, "Changed by hand"),
				Config:           clickhouseConfig(slug, conn, ""),
				ConfigPlanChecks: expectUpdate(),
				Check:            resource.TestCheckResourceAttr(address, "name", "Logs"),
			},
			{
				PreConfig:          renameOutside(t, slug, "Renamed again"),
				RefreshState:       true,
				ExpectNonEmptyPlan: true,
				Check:              resource.TestCheckResourceAttr(address, "name", "Renamed again"),
			},
			{
				Config:           clickhouseConfig(slug, conn, ""),
				ConfigPlanChecks: expectUpdate(),
			},
			{
				Config: clickhouseConfig(slug, conn, `description = "Our events"
  execute_query_on_open = false`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "description", "Our events"),
					resource.TestCheckResourceAttr(address, "execute_query_on_open", "false"),
				),
			},
			{
				Config:           clickhouseConfig(slug, conn, ""),
				ConfigPlanChecks: expectUpdate(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "description", ""),
					resource.TestCheckResourceAttr(address, "execute_query_on_open", "true"),
				),
			},
			{
				Config:   clickhouseConfig(slug, conn, ""),
				PlanOnly: true,
			},
		},
	})
}

func TestAccSourceClickHouseGeneric(t *testing.T) {
	conn := connection(t, "clickhouse")
	slug := acctest.Slug("src")
	config := fmt.Sprintf(`
resource "telescope_source" "this" {
  slug            = %q
  name            = "Orders"
  connection_slug = %q
  type            = "generic"
  clickhouse = {
    database = "shop"
    table    = "orders"
    settings = "max_threads=2"
    columns = {
      id    = { type = "UInt64" }
      total = { type = "Decimal(10, 2)" }
    }
    default_chosen_columns = ["id", "total"]
    graph_parallel_queries = 2
  }
}
`, slug, conn)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "type", "generic"),
					resource.TestCheckResourceAttr(address, "clickhouse.time_column", ""),
					resource.TestCheckNoResourceAttr(address, "clickhouse.graph_window"),
					resource.TestCheckResourceAttr(address, "clickhouse.scope.#", "0"),
				),
			},
			{Config: config, PlanOnly: true},
			{ResourceName: address, ImportState: true, ImportStateId: slug, ImportStateVerify: true},
			{PreConfig: renameOutside(t, slug, "Changed by hand"), Config: config, ConfigPlanChecks: expectUpdate()},
		},
	})
}

func TestAccSourceStarRocks(t *testing.T) {
	conn := connection(t, "starrocks")
	slug := acctest.Slug("src")
	config := fmt.Sprintf(`
resource "telescope_source" "this" {
  slug            = %q
  name            = "StarRocks logs"
  connection_slug = %q
  starrocks = {
    catalog     = "default_catalog"
    database    = "logs"
    table       = "events"
    time_column = "ts"
    columns = {
      ts   = { type = "DATETIME" }
      body = { type = "VARCHAR(65533)" }
    }
    default_chosen_columns = ["body"]
    graph_window           = "5m"
  }
}
`, slug, conn)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "starrocks.catalog", "default_catalog"),
					resource.TestCheckResourceAttr(address, "starrocks.severity_column", ""),
				),
			},
			{Config: config, PlanOnly: true},
			{ResourceName: address, ImportState: true, ImportStateId: slug, ImportStateVerify: true},
			{PreConfig: renameOutside(t, slug, "Changed by hand"), Config: config, ConfigPlanChecks: expectUpdate()},
		},
	})
}

func dockerConfig(slug, conn, inner string) string {
	return fmt.Sprintf(`
resource "telescope_source" "this" {
  slug            = %q
  name            = "Containers"
  connection_slug = %q
  docker = {
    %s
  }
}
`, slug, conn, inner)
}

func TestAccSourceDocker(t *testing.T) {
	conn := connection(t, "docker")
	slug := acctest.Slug("src")
	full := `column_descriptions = { body = "The log line" }
    severity_rules = {
      extract = [
        { type = "json", path = ["level"] },
        { type = "regex", pattern = "\\[(\\w+)\\]", group = 1 },
      ]
      remap = [{ pattern = "^warn$", value = "warning", case_insensitive = true }]
    }`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: dockerConfig(slug, conn, full),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "docker.default_chosen_columns.#", "3"),
					resource.TestCheckResourceAttr(address, "docker.column_descriptions.%", "1"),
					resource.TestCheckResourceAttr(address, "docker.column_descriptions.body", "The log line"),
					resource.TestCheckResourceAttr(address, "docker.severity_rules.extract.#", "2"),
					resource.TestCheckResourceAttr(address, "execute_query_on_open", "true"),
				),
			},
			{Config: dockerConfig(slug, conn, full), PlanOnly: true},
			{
				ResourceName:            address,
				ImportState:             true,
				ImportStateId:           slug,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"docker.column_descriptions"},
			},
			{PreConfig: renameOutside(t, slug, "Changed by hand"), Config: dockerConfig(slug, conn, full), ConfigPlanChecks: expectUpdate()},
			{
				Config:           dockerConfig(slug, conn, `default_chosen_columns = ["body"]`),
				ConfigPlanChecks: expectUpdate(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(address, "docker.column_descriptions"),
					resource.TestCheckNoResourceAttr(address, "docker.severity_rules"),
					resource.TestCheckResourceAttr(address, "docker.default_chosen_columns.#", "1"),
				),
			},
			{Config: dockerConfig(slug, conn, `default_chosen_columns = ["body"]`), PlanOnly: true},
		},
	})
}

func TestAccSourceRowFilterDocker(t *testing.T) {
	conn := connection(t, "docker")
	slug := acctest.Slug("src")
	filter := func(value string) string {
		return dockerConfig(slug, conn, fmt.Sprintf("row_filter = %q", value))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: filter(`container_name = "api"`),
				Check:  resource.TestCheckResourceAttr(address, "docker.row_filter", `container_name = "api"`),
			},
			{Config: filter(`container_name = "api"`), PlanOnly: true},
			{ResourceName: address, ImportState: true, ImportStateId: slug, ImportStateVerify: true},
			{
				Config:           filter(`container_name = "web"`),
				ConfigPlanChecks: expectUpdate(),
				Check:            resource.TestCheckResourceAttr(address, "docker.row_filter", `container_name = "web"`),
			},
			{Config: filter(`container_name = "web`), ExpectError: regexp.MustCompile(`unclosed string`)},
			{Config: filter(` container_name = "web"`), PlanOnly: true, ExpectError: regexp.MustCompile(`Spaces around the value`)},
			{
				Config:           dockerConfig(slug, conn, ""),
				ConfigPlanChecks: expectUpdate(),
				Check:            resource.TestCheckResourceAttr(address, "docker.row_filter", ""),
			},
			{Config: dockerConfig(slug, conn, ""), PlanOnly: true},
		},
	})
}

func TestAccSourceRowFilterIsCheckedByTheDatabase(t *testing.T) {
	conn := connection(t, "clickhouse")
	config := fmt.Sprintf(`
resource "telescope_source" "this" {
  slug            = %q
  name            = "Logs"
  connection_slug = %q
  clickhouse = {
    database               = "logs"
    table                  = "events"
    time_column            = "ts"
    row_filter             = "tenant_id = 10"
    columns                = { ts = { type = "DateTime" } }
    default_chosen_columns = ["ts"]
  }
}
`, acctest.Slug("src"), conn)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps:                    []resource.TestStep{{Config: config, ExpectError: regexp.MustCompile(`could\s+not\s+be\s+reached`)}},
	})
}

func TestAccSourceKubernetes(t *testing.T) {
	conn := connection(t, "kubernetes")
	slug := acctest.Slug("src")
	config := fmt.Sprintf(`
resource "telescope_source" "this" {
  slug            = %q
  name            = "Pods"
  connection_slug = %q
  kubernetes = {
    namespace          = "default"
    pod_label_selector = "app=web"
    max_streams        = 20
    row_filter         = "container = \"api\""
  }
}
`, slug, conn)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "execute_query_on_open", "false"),
					resource.TestCheckResourceAttr(address, "kubernetes.default_chosen_columns.0", "pod"),
					resource.TestCheckResourceAttr(address, "kubernetes.max_streams", "20"),
					resource.TestCheckResourceAttr(address, "kubernetes.row_filter", `container = "api"`),
					resource.TestCheckNoResourceAttr(address, "kubernetes.column_descriptions"),
				),
			},
			{Config: config, PlanOnly: true},
			{ResourceName: address, ImportState: true, ImportStateId: slug, ImportStateVerify: true},
			{PreConfig: renameOutside(t, slug, "Changed by hand"), Config: config, ConfigPlanChecks: expectUpdate()},
		},
	})
}

func TestAccSourceImportThenDescription(t *testing.T) {
	conn := connection(t, "docker")
	slug := acctest.Slug("src")
	create := func() {
		_, err := acctest.Client(t).Sources.Create(context.Background(), &telescopev1.CreateSourceRequest{Source: &telescopev1.Source{
			Slug: slug, Name: "Containers", Connection: conn,
			Config: &telescopev1.Source_Docker{Docker: &telescopev1.DockerSource{ColumnDescriptions: map[string]string{"body": "Written in the UI"}}},
		}})
		if err != nil {
			t.Fatal(err)
		}
	}
	base := dockerConfig(slug, conn, "")
	described := fmt.Sprintf(`
resource "telescope_source" "this" {
  slug            = %q
  name            = "Containers"
  connection_slug = %q
  description     = "Local containers"
  docker          = {}
}
`, slug, conn)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				PreConfig:          create,
				Config:             base,
				ResourceName:       address,
				ImportState:        true,
				ImportStateId:      slug,
				ImportStatePersist: true,
			},
			{
				Config: described,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(address, tfjsonpath.New("description"), knownvalue.StringExact("Local containers")),
						plancheck.ExpectKnownValue(address, tfjsonpath.New("managed_by"), knownvalue.StringExact(acctest.ManagedBy)),
					},
				},
			},
			{Config: described, PlanOnly: true},
			{
				RefreshState: true,
				Check: func(*terraform.State) error {
					out, err := acctest.Client(t).Sources.Get(context.Background(), &telescopev1.GetSourceRequest{Slug: slug})
					if err != nil {
						return err
					}
					if got := out.GetDocker().GetColumnDescriptions()["body"]; got != "Written in the UI" {
						return fmt.Errorf("the update changed the description to %q", got)
					}
					return nil
				},
			},
		},
	})
}

func TestAccSourceKindErrorsInPlan(t *testing.T) {
	cases := map[string]struct {
		config string
		err    string
	}{
		"generic docker": {`
resource "telescope_source" "this" {
  slug            = "tf-never-made"
  name            = "Never"
  connection_slug = "no-such-connection"
  type            = "generic"
  docker          = {}
}`, `only for clickhouse and starrocks`},
		"two kinds": {`
resource "telescope_source" "this" {
  slug            = "tf-never-made"
  name            = "Never"
  connection_slug = "no-such-connection"
  docker          = {}
  kubernetes      = {}
}`, `(?s)Invalid Attribute Combination`},
		"no kind": {`
resource "telescope_source" "this" {
  slug            = "tf-never-made"
  name            = "Never"
  connection_slug = "no-such-connection"
}`, `(?s)Missing Attribute Configuration`},
		"logs without time column": {`
resource "telescope_source" "this" {
  slug            = "tf-never-made"
  name            = "Never"
  connection_slug = "no-such-connection"
  clickhouse = {
    database               = "db"
    table                  = "t"
    columns                = { body = { type = "String" } }
    default_chosen_columns = ["body"]
  }
}`, `needs time_column`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { acctest.PreCheck(t) },
				ProtoV6ProviderFactories: acctest.Providers,
				Steps: []resource.TestStep{
					{Config: tc.config, PlanOnly: true, ExpectError: regexp.MustCompile(tc.err)},
				},
			})
		})
	}
}

func TestAccSourceKindChangeReplaces(t *testing.T) {
	docker := connection(t, "docker")
	kube := connection(t, "kubernetes")
	slug := acctest.Slug("src")
	kubeConfig := fmt.Sprintf(`
resource "telescope_source" "this" {
  slug            = %q
  name            = "Containers"
  connection_slug = %q
  kubernetes      = {}
}
`, slug, kube)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: dockerConfig(slug, docker, "")},
			{
				Config: kubeConfig,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.TestCheckResourceAttr(address, "execute_query_on_open", "false"),
			},
		},
	})
}

func TestAccSourceDataSource(t *testing.T) {
	conn := connection(t, "clickhouse")
	slug := acctest.Slug("src")
	config := clickhouseConfig(slug, conn, "") + `
data "telescope_source" "this" {
  slug = telescope_source.this.slug
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.telescope_source.this", "kind", "clickhouse"),
					resource.TestCheckResourceAttr("data.telescope_source.this", "type", "logs"),
					resource.TestCheckResourceAttr("data.telescope_source.this", "connection_slug", conn),
					resource.TestCheckResourceAttr("data.telescope_source.this", "time_column", "ts"),
					resource.TestCheckResourceAttr("data.telescope_source.this", "columns.#", "5"),
					resource.TestCheckResourceAttr("data.telescope_source.this", "managed_by", acctest.ManagedBy),
				),
			},
		},
	})
}
