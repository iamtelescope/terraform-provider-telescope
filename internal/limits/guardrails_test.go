package limits_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/acctest"
)

func guardrailsConfig(kind, name, body string) string {
	return fmt.Sprintf(`
resource "telescope_guardrails" "this" {
  resource_kind = %q
  resource_name = %q
  %s
}
`, kind, name, body)
}

func TestAccGuardrailsConnection(t *testing.T) {
	preCheck(t)
	conn := makeConnection(t)
	address := "telescope_guardrails.this"
	full := `
  timeout        = "30s"
  max_concurrent = 5
  rate           = { requests = 10, period = "60s" }
  max_time_range = "24h"
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		CheckDestroy: func(*terraform.State) error {
			out, err := acctest.Client(t).Guardrails.Get(context.Background(), &telescopev1.GetGuardrailsRequest{
				Resource: &telescopev1.Resource{Kind: telescopev1.ResourceKind_RESOURCE_KIND_CONNECTION, Name: conn},
			})
			if err != nil {
				return err
			}
			if out.GetManager() != "" {
				return fmt.Errorf("destroy left the label %q", out.GetManager())
			}
			if out.GetMaxConcurrent() != 3 {
				return fmt.Errorf("destroy must keep the values, max_concurrent = %d", out.GetMaxConcurrent())
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: guardrailsConfig("connection", conn, full),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", "connection/"+conn),
					resource.TestCheckResourceAttr(address, "timeout", "30s"),
					resource.TestCheckResourceAttr(address, "rate.period", "60s"),
					resource.TestCheckNoResourceAttr(address, "max_streams"),
					resource.TestCheckResourceAttr(address, "managed_by", acctest.ManagedBy),
					resource.TestCheckResourceAttrSet(address, "adopted_etag"),
				),
			},
			{
				Config:   guardrailsConfig("connection", conn, full),
				PlanOnly: true,
			},
			{
				ResourceName:            address,
				ImportState:             true,
				ImportStateId:           "connection/" + conn,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"adopted_etag", "rate.period"},
			},
			{
				Config:          guardrailsConfig("connection", conn, strings.Replace(full, `"60s"`, `"1m"`, 1)),
				ResourceName:    address,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				ImportStateId:   "connection/" + conn,
			},
			{
				PreConfig: func() {
					nine := int32(9)
					_, err := acctest.Client(t).Guardrails.Update(context.Background(), &telescopev1.UpdateGuardrailsRequest{
						Guardrails: &telescopev1.Guardrails{
							Resource:      &telescopev1.Resource{Kind: telescopev1.ResourceKind_RESOURCE_KIND_CONNECTION, Name: conn},
							MaxConcurrent: &nine,
						},
						UpdateMask:    &fieldmaskpb.FieldMask{Paths: []string{"max_concurrent"}},
						IgnoreManager: true,
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: guardrailsConfig("connection", conn, full),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(address, "max_concurrent", "5"),
			},
			{
				Config: guardrailsConfig("connection", conn, `
  timeout        = "1m"
  max_concurrent = 3
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(address, "rate.requests"),
					resource.TestCheckNoResourceAttr(address, "max_time_range"),
					resource.TestCheckResourceAttr(address, "max_concurrent", "3"),
				),
			},
		},
	})
}

func TestAccGuardrailsSourceAdopted(t *testing.T) {
	preCheck(t)
	src := makeSource(t, makeConnection(t))
	address := "telescope_guardrails.this"
	body := `
  timeout                 = "45s"
  max_concurrent_per_user = 4
  rate_per_user           = { requests = 100, period = "1h" }
  max_streams_per_user    = 2
  max_stream_targets      = 20
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: guardrailsConfig("source", src, body),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", "source/"+src),
					resource.TestCheckResourceAttr(address, "max_concurrent_per_user", "4"),
					resource.TestCheckResourceAttr(address, "rate_per_user.requests", "100"),
				),
			},
			{Config: guardrailsConfig("source", src, body), PlanOnly: true},
			{
				ResourceName:            address,
				ImportState:             true,
				ImportStateId:           "source/" + src,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"adopted_etag"},
			},
			{
				PreConfig: func() {
					_, err := acctest.Client(t).Guardrails.Update(context.Background(), &telescopev1.UpdateGuardrailsRequest{
						Guardrails: &telescopev1.Guardrails{
							Resource: &telescopev1.Resource{Kind: telescopev1.ResourceKind_RESOURCE_KIND_SOURCE, Name: src},
							Timeout:  durationpb.New(90 * time.Second),
						},
						UpdateMask:    &fieldmaskpb.FieldMask{Paths: []string{"timeout"}},
						IgnoreManager: true,
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: guardrailsConfig("source", src, body),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
				},
			},
		},
	})
}

func TestAccGuardrailsSourceCreatedInTheSameRun(t *testing.T) {
	preCheck(t)
	conn := makeConnection(t)
	slug := acctest.Slug("lim-src")
	config := fmt.Sprintf(`
resource "telescope_source" "this" {
  slug            = %q
  name            = "Containers"
  connection_slug = %q
  docker          = {}
}

resource "telescope_guardrails" "this" {
  resource_kind        = "source"
  resource_name        = telescope_source.this.slug
  timeout              = "20s"
  max_streams_per_user = 1
}
`, slug, conn)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("telescope_guardrails.this", "timeout", "20s"),
					resource.TestCheckResourceAttrSet("telescope_guardrails.this", "adopted_etag"),
					resource.TestCheckNoResourceAttr("telescope_guardrails.this", "max_concurrent_per_user"),
				),
			},
			{Config: config, PlanOnly: true},
		},
	})
}

func guardrailsDataConfig(conn string) string {
	return fmt.Sprintf(`
data "telescope_guardrails" "this" {
  resource_kind = "connection"
  resource_name = %q
}
`, conn)
}

func TestAccGuardrailsDataSource(t *testing.T) {
	preCheck(t)
	conn := makeConnection(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: guardrailsDataConfig(conn),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.telescope_guardrails.this", "id", "connection/"+conn),
					resource.TestCheckResourceAttr("data.telescope_guardrails.this", "timeout", "1m"),
					resource.TestCheckNoResourceAttr("data.telescope_guardrails.this", "max_concurrent"),
				),
			},
		},
	})
}
