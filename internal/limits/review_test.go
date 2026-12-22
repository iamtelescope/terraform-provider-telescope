package limits_test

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

func TestAccGuardrailsOtherSpellingOfADurationIsNoChangeAfterImport(t *testing.T) {
	preCheck(t)
	conn := makeConnection(t)
	body := `
  timeout        = "60s"
  max_time_range = "1440m"
  rate           = { requests = 10, period = "60s" }
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					c := acctest.Client(t)
					scope := &telescopev1.Resource{Kind: telescopev1.ResourceKind_RESOURCE_KIND_CONNECTION, Name: conn}
					manager := acctest.ManagedBy
					_, err := c.Guardrails.Update(context.Background(), &telescopev1.UpdateGuardrailsRequest{
						Guardrails: &telescopev1.Guardrails{
							Resource: scope, Manager: &manager,
							Timeout: seconds(60), MaxTimeRange: seconds(86400),
							Rate: &telescopev1.RateLimit{Requests: 10, Period: seconds(60)},
						},
						UpdateMask: mask("timeout", "max_time_range", "rate", "manager"),
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: fmt.Sprintf(`
import {
  to = telescope_guardrails.this
  id = "connection/%s"
}
`, conn) + guardrailsConfig("connection", conn, body),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("telescope_guardrails.this", plancheck.ResourceActionNoop)},
				},
			},
		},
	})
}

func TestAccGuardrailsRateFromAnUnknownValue(t *testing.T) {
	preCheck(t)
	conn := makeConnection(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: `
resource "terraform_data" "rate" {
  input = { requests = 10, period = "1m" }
}
` + guardrailsConfig("connection", conn, `
  timeout = "30s"
  rate    = terraform_data.rate.output
`),
				Check: resource.TestCheckResourceAttr("telescope_guardrails.this", "rate.requests", "10"),
			},
		},
	})
}

func TestAccOverrideRateFromAnUnknownValue(t *testing.T) {
	preCheck(t)
	conn, sa := makeConnection(t), makeServiceAccount(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terraform_data" "rate" {
  input = { requests = 10, period = "1m" }
}

resource "telescope_guardrail_override" "this" {
  resource_kind = "connection"
  resource_name = %q
  subject_kind  = "service_account"
  subject_name  = %q
  rate_per_user = terraform_data.rate.output
}
`, conn, sa),
				Check: resource.TestCheckResourceAttr("telescope_guardrail_override.this", "rate_per_user.requests", "10"),
			},
		},
	})
}

func TestAccSystemOverrideRateFromAnUnknownValue(t *testing.T) {
	preCheck(t)
	sa := makeServiceAccount(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "terraform_data" "rate" {
  input = { requests = 5000, period = "1m" }
}

resource "telescope_system_guardrail_override" "this" {
  subject_kind      = "service_account"
  subject_name      = %q
  api_rate_per_user = terraform_data.rate.output
}
`, sa),
				Check: resource.TestCheckResourceAttr("telescope_system_guardrail_override.this", "api_rate_per_user.requests", "5000"),
			},
		},
	})
}

func TestAccGuardrailsRefuseANumberTheServerCannotHold(t *testing.T) {
	preCheck(t)
	conn := makeConnection(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config:      guardrailsConfig("connection", conn, "timeout = \"30s\"\n max_stream_bytes_per_minute = 5000000000"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`2147483647`),
			},
			{
				Config:      guardrailsConfig("connection", conn, "timeout = \"30s\"\n rate = { requests = 5000000000, period = \"1m\" }"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`2147483647`),
			},
		},
	})
}

type betweenPlanAndApply func()

func (f betweenPlanAndApply) CheckPlan(context.Context, plancheck.CheckPlanRequest, *plancheck.CheckPlanResponse) {
	f()
}

func TestAccGuardrailsCreateRefusesValuesChangedAfterThePlan(t *testing.T) {
	preCheck(t)
	conn := makeConnection(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: guardrailsConfig("connection", conn, `  timeout = "30s"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{betweenPlanAndApply(func() {
						_, err := acctest.Client(t).Guardrails.Update(context.Background(), &telescopev1.UpdateGuardrailsRequest{
							Guardrails: &telescopev1.Guardrails{
								Resource: &telescopev1.Resource{Kind: telescopev1.ResourceKind_RESOURCE_KIND_CONNECTION, Name: conn},
								Timeout:  seconds(77),
							},
							UpdateMask: mask("timeout"),
						})
						if err != nil {
							t.Error(err)
						}
					})},
				},
				ExpectError: regexp.MustCompile(`(?s)inconsistent\s+final\s+plan.*adopted_etag`),
			},
		},
	})
}

func TestAccGuardrailsDestroyLeavesTheLabelOfAnotherTool(t *testing.T) {
	preCheck(t)
	conn := makeConnection(t)
	scope := &telescopev1.Resource{Kind: telescopev1.ResourceKind_RESOURCE_KIND_CONNECTION, Name: conn}
	config := guardrailsConfig("connection", conn, `timeout = "30s"`)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					other := "pulumi"
					_, err := acctest.Client(t).Guardrails.Update(context.Background(), &telescopev1.UpdateGuardrailsRequest{
						Guardrails:    &telescopev1.Guardrails{Resource: scope, Manager: &other},
						UpdateMask:    &fieldmaskpb.FieldMask{Paths: []string{"manager"}},
						IgnoreManager: true,
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config:  config,
				Destroy: true,
			},
		},
	})
	out, err := acctest.Client(t).Guardrails.Get(context.Background(), &telescopev1.GetGuardrailsRequest{Resource: scope})
	if err != nil {
		t.Fatal(err)
	}
	if out.GetManager() != "pulumi" {
		t.Errorf("destroy must leave the label of another tool, got %q", out.GetManager())
	}
}
