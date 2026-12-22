package views_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/acctest"
)

func TestAccSavedViewOnAColumnAddedInTheSameRun(t *testing.T) {
	acctest.PreCheck(t)
	c := acctest.Client(t)
	conn := acctest.Slug("view-conn")
	if _, err := c.Connections.Create(context.Background(), &telescopev1.CreateConnectionRequest{Connection: &telescopev1.Connection{
		Slug: conn, Name: conn,
		Config: &telescopev1.Connection_Clickhouse{Clickhouse: &telescopev1.ClickHouseConnection{
			Host: "clickhouse.internal", Port: 9000, User: "telescope", Ssl: new(bool), Verify: new(bool),
		}},
	}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.Connections.Delete(context.Background(), &telescopev1.DeleteConnectionRequest{Slug: conn})
	})
	src := acctest.Slug("view-src")
	config := func(column, query string) string {
		return fmt.Sprintf(`
resource "telescope_source" "this" {
  slug            = %q
  name            = "App"
  connection_slug = %q
  clickhouse = {
    database               = "logs"
    table                  = "app"
    time_column            = "ts"
    default_chosen_columns = ["ts"]
    columns = {
      ts = { type = "DateTime64(3)" }
      %s = { type = "String" }
    }
  }
}

resource "telescope_saved_view" "this" {
  source = telescope_source.this.slug
  slug   = "errors"
  scope  = "source"
  name   = "Errors"
  query  = %q
}
`, src, conn, column, query)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: config("body", "body = 'x'")},
			{
				Config: config("message", "message = 'x'"),
				Check:  resource.TestCheckResourceAttr("telescope_saved_view.this", "query", "message = 'x'"),
			},
		},
	})
}

func TestAccSavedViewWithEmptyOptionalStrings(t *testing.T) {
	acctest.PreCheck(t)
	source := dockerSource(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "telescope_saved_view" "this" {
  source             = %q
  slug               = %q
  scope              = "source"
  name               = "Empty"
  description        = " spaces "
  columns            = ""
  graph_group_column = ""
}
`, source, acctest.Slug("view")),
			},
		},
	})
}

func TestAccSavedViewDataSource(t *testing.T) {
	acctest.PreCheck(t)
	source := dockerSource(t)
	slug := acctest.Slug("view")
	address := "data.telescope_saved_view.this"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{{
			Config: viewConfig(source, slug, "source", "Errors", "stream='stderr'", "now-1h") + `
data "telescope_saved_view" "this" {
  source = telescope_saved_view.this.source
  slug   = telescope_saved_view.this.slug
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(address, "id", source+"/"+slug),
				resource.TestCheckResourceAttr(address, "name", "Errors"),
				resource.TestCheckResourceAttr(address, "scope", "source"),
				resource.TestCheckResourceAttr(address, "query", "stream='stderr'"),
				resource.TestCheckResourceAttr(address, "start", "now-1h"),
				resource.TestCheckResourceAttr(address, "end", "now"),
				resource.TestCheckResourceAttr(address, "limit", "100"),
				resource.TestCheckResourceAttr(address, "managed_by", acctest.ManagedBy),
				resource.TestCheckResourceAttrSet(address, "owner"),
			),
		}},
	})
}
