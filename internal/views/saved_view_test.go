package views_test

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/acctest"
)

func dockerSource(t *testing.T) string {
	t.Helper()
	c := acctest.Client(t)
	ctx := context.Background()
	conn := acctest.Slug("view-conn")
	src := acctest.Slug("view-src")
	_, err := c.Connections.Create(ctx, &telescopev1.CreateConnectionRequest{Connection: &telescopev1.Connection{
		Slug: conn, Name: conn,
		Config: &telescopev1.Connection_Docker{Docker: &telescopev1.DockerConnection{Address: "unix:///var/run/docker.sock"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Sources.Create(ctx, &telescopev1.CreateSourceRequest{Source: &telescopev1.Source{
		Slug: src, Name: src, Connection: conn,
		Config: &telescopev1.Source_Docker{Docker: &telescopev1.DockerSource{}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.Sources.Delete(ctx, &telescopev1.DeleteSourceRequest{Slug: src})
		_ = c.Connections.Delete(ctx, &telescopev1.DeleteConnectionRequest{Slug: conn})
	})
	return src
}

func viewConfig(source, slug, scope, name, query, start string) string {
	return fmt.Sprintf(`
resource "telescope_saved_view" "this" {
  source = %q
  slug   = %q
  scope  = %q
  name   = %q
  query  = %q
  start  = %q
  end    = "now"
  limit  = 100
}
`, source, slug, scope, name, query, start)
}

func TestAccSavedView(t *testing.T) {
	acctest.PreCheck(t)
	source := dockerSource(t)
	slug := acctest.Slug("view")
	address := "telescope_saved_view.this"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: viewConfig(source, slug, "source", "Errors", "stream='stderr'", "2025-01-01T10:00:00+02:00"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", source+"/"+slug),
					resource.TestCheckResourceAttr(address, "start", "2025-01-01T10:00:00+02:00"),
					resource.TestCheckResourceAttr(address, "shared", "false"),
					resource.TestCheckResourceAttr(address, "managed_by", acctest.ManagedBy),
					resource.TestCheckResourceAttrSet(address, "owner"),
				),
			},
			{
				Config:   viewConfig(source, slug, "source", "Errors", "stream='stderr'", "2025-01-01T10:00:00+02:00"),
				PlanOnly: true,
			},
			{
				ResourceName:            address,
				ImportState:             true,
				ImportStateId:           source + "/" + slug,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"start"},
			},
			{
				PreConfig: func() {
					c := acctest.Client(t)
					_, err := c.SavedViews.Update(context.Background(), &telescopev1.UpdateSavedViewRequest{
						Source:        source,
						SavedView:     &telescopev1.SavedView{Slug: slug, Name: "Changed by hand"},
						UpdateMask:    &fieldmaskpb.FieldMask{Paths: []string{"name"}},
						IgnoreManager: true,
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: viewConfig(source, slug, "source", "Errors", "stream='stderr'", "2025-01-01T10:00:00+02:00"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
				},
			},
			{
				Config: viewConfig(source, slug, "personal", "Mine", "", "now-1h"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "scope", "personal"),
					resource.TestCheckResourceAttr(address, "start", "now-1h"),
				),
			},
		},
	})
}

func TestAccSavedViewRefusesABadQueryInThePlan(t *testing.T) {
	acctest.PreCheck(t)
	source := dockerSource(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config:      viewConfig(source, acctest.Slug("view"), "source", "Broken", "stream=='", "now-1h"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Wrong query`),
			},
		},
	})
}

func TestAccSavedViewRefusesABadTimeInThePlan(t *testing.T) {
	acctest.PreCheck(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config:      viewConfig("any-source", "any-view", "source", "Broken", "", "yesterday"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Wrong time`),
			},
		},
	})
}
