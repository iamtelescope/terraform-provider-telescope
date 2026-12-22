package limits_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/acctest"
)

func overrideConfig(conn, subjectKind, subjectName, body string) string {
	return fmt.Sprintf(`
resource "telescope_guardrail_override" "this" {
  resource_kind = "connection"
  resource_name = %q
  subject_kind  = %q
  subject_name  = %q
  %s
}
`, conn, subjectKind, subjectName, body)
}

func TestAccGuardrailOverride(t *testing.T) {
	preCheck(t)
	conn := makeConnection(t)
	user := makeUser(t)
	address := "telescope_guardrail_override.this"
	id := "connection/" + conn + "/user/" + user
	body := `
  max_concurrent_per_user = 0
  rate_per_user           = { requests = 0 }
  timeout                 = "2m"
  max_time_range          = "0s"
  bypass_shared           = true
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: overrideConfig(conn, "user", user, body),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", id),
					resource.TestCheckResourceAttr(address, "max_concurrent_per_user", "0"),
					resource.TestCheckResourceAttr(address, "rate_per_user.requests", "0"),
					resource.TestCheckNoResourceAttr(address, "rate_per_user.period"),
					resource.TestCheckResourceAttr(address, "max_time_range", "0s"),
					resource.TestCheckNoResourceAttr(address, "max_streams_per_user"),
					resource.TestCheckResourceAttr(address, "managed_by", acctest.ManagedBy),
				),
			},
			{Config: overrideConfig(conn, "user", user, body), PlanOnly: true},
			{
				ResourceName:      address,
				ImportState:       true,
				ImportStateId:     id,
				ImportStateVerify: true,
			},
			{
				PreConfig: func() {
					_, err := acctest.Client(t).Guardrails.UpdateOverride(context.Background(), &telescopev1.UpdateGuardrailOverrideRequest{
						GuardrailOverride: &telescopev1.GuardrailOverride{
							Resource:     &telescopev1.Resource{Kind: telescopev1.ResourceKind_RESOURCE_KIND_CONNECTION, Name: conn},
							Subject:      &telescopev1.Subject{Kind: telescopev1.SubjectKind_SUBJECT_KIND_USER, Name: user},
							BypassShared: false,
						},
						UpdateMask:    &fieldmaskpb.FieldMask{Paths: []string{"bypass_shared"}},
						IgnoreManager: true,
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: overrideConfig(conn, "user", user, body),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
				},
			},
			{
				Config: overrideConfig(conn, "user", user, `
  rate_per_user = { requests = 50, period = "1m" }
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "rate_per_user.period", "1m"),
					resource.TestCheckNoResourceAttr(address, "timeout"),
					resource.TestCheckResourceAttr(address, "bypass_shared", "false"),
				),
			},
			{
				PreConfig: func() {
					err := acctest.Client(t).Guardrails.DeleteOverride(context.Background(), &telescopev1.DeleteGuardrailOverrideRequest{
						Resource:      &telescopev1.Resource{Kind: telescopev1.ResourceKind_RESOURCE_KIND_CONNECTION, Name: conn},
						Subject:       &telescopev1.Subject{Kind: telescopev1.SubjectKind_SUBJECT_KIND_USER, Name: user},
						IgnoreManager: true,
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: overrideConfig(conn, "user", user, `
  rate_per_user = { requests = 50, period = "1m" }
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

func TestAccGuardrailOverrideServiceAccountAndDataSource(t *testing.T) {
	preCheck(t)
	conn := makeConnection(t)
	sa := makeServiceAccount(t)
	config := overrideConfig(conn, "service_account", sa, `
  max_streams_per_user = 4
`) + `
data "telescope_guardrail_override" "this" {
  resource_kind = telescope_guardrail_override.this.resource_kind
  resource_name = telescope_guardrail_override.this.resource_name
  subject_kind  = telescope_guardrail_override.this.subject_kind
  subject_name  = telescope_guardrail_override.this.subject_name
}
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("telescope_guardrail_override.this", "id", "connection/"+conn+"/service_account/"+sa),
					resource.TestCheckResourceAttr("data.telescope_guardrail_override.this", "max_streams_per_user", "4"),
					resource.TestCheckResourceAttr("data.telescope_guardrail_override.this", "managed_by", acctest.ManagedBy),
				),
			},
			{Config: config, PlanOnly: true},
		},
	})
}
