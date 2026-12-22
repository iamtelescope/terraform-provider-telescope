package limits_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/acctest"
)

func keepSystemGuardrails(t *testing.T) {
	t.Helper()
	c := acctest.Client(t)
	before, err := c.Guardrails.GetSystem(context.Background(), &telescopev1.GetSystemGuardrailsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		before.Etag = ""
		if before.Manager == nil {
			empty := ""
			before.Manager = &empty
		}
		_, err := c.Guardrails.UpdateSystem(context.Background(), &telescopev1.UpdateSystemGuardrailsRequest{
			SystemGuardrails: before,
			UpdateMask:       &fieldmaskpb.FieldMask{Paths: []string{"api_rate_per_user", "mcp_rate_per_user", "manager"}},
			IgnoreManager:    true,
		})
		if err != nil {
			t.Errorf("restore the system guardrails: %v", err)
		}
	})
}

func keepSystemSettings(t *testing.T) *telescopev1.SystemSettings {
	t.Helper()
	c := acctest.Client(t)
	before, err := c.SystemSettings.Get(context.Background(), &telescopev1.GetSystemSettingsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		restore := &telescopev1.SystemSettings{McpAccess: before.GetMcpAccess(), Manager: before.Manager}
		if restore.Manager == nil {
			empty := ""
			restore.Manager = &empty
		}
		_, err := c.SystemSettings.Update(context.Background(), &telescopev1.UpdateSystemSettingsRequest{
			SystemSettings: restore,
			UpdateMask:     &fieldmaskpb.FieldMask{Paths: []string{"mcp_access", "manager"}},
			IgnoreManager:  true,
		})
		if err != nil {
			t.Errorf("restore the system settings: %v", err)
		}
	})
	return before
}

func systemGuardrailsConfig(body string) string {
	return fmt.Sprintf(`
resource "telescope_system_guardrails" "this" {
  %s
}
`, body)
}

func TestAccSystemGuardrails(t *testing.T) {
	preCheck(t)
	keepSystemGuardrails(t)
	address := "telescope_system_guardrails.this"
	body := `
  api_rate_per_user = { requests = 5000, period = "60s" }
  mcp_rate_per_user = { requests = 600, period = "1h" }
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: systemGuardrailsConfig(body),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", "global"),
					resource.TestCheckResourceAttr(address, "api_rate_per_user.requests", "5000"),
					resource.TestCheckResourceAttr(address, "api_rate_per_user.period", "60s"),
					resource.TestCheckResourceAttr(address, "managed_by", acctest.ManagedBy),
				),
			},
			{Config: systemGuardrailsConfig(body), PlanOnly: true},
			{
				ResourceName:            address,
				ImportState:             true,
				ImportStateId:           "global",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"adopted_etag", "api_rate_per_user.period"},
			},
			{
				PreConfig: func() {
					_, err := acctest.Client(t).Guardrails.UpdateSystem(context.Background(), &telescopev1.UpdateSystemGuardrailsRequest{
						SystemGuardrails: &telescopev1.SystemGuardrails{
							ApiRatePerUser: &telescopev1.RateLimit{Requests: 4000, Period: durationpb.New(time.Minute)},
						},
						UpdateMask:    &fieldmaskpb.FieldMask{Paths: []string{"api_rate_per_user"}},
						IgnoreManager: true,
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: systemGuardrailsConfig(body),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(address, "api_rate_per_user.requests", "5000"),
			},
			{
				Config: systemGuardrailsConfig(`
  api_rate_per_user = { requests = 5000, period = "1m" }
`),
				Check: resource.TestCheckNoResourceAttr(address, "mcp_rate_per_user.requests"),
			},
		},
	})
}

func systemOverrideConfig(kind, name, body string) string {
	return fmt.Sprintf(`
resource "telescope_system_guardrail_override" "this" {
  subject_kind = %q
  subject_name = %q
  %s
}
`, kind, name, body)
}

func TestAccSystemGuardrailOverride(t *testing.T) {
	preCheck(t)
	user := makeUser(t)
	address := "telescope_system_guardrail_override.this"
	body := `
  api_rate_per_user = { requests = 100, period = "1m" }
  mcp_rate_per_user = { requests = 0 }
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: systemOverrideConfig("user", user, body),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", "user/"+user),
					resource.TestCheckResourceAttr(address, "mcp_rate_per_user.requests", "0"),
					resource.TestCheckNoResourceAttr(address, "mcp_rate_per_user.period"),
					resource.TestCheckResourceAttr(address, "managed_by", acctest.ManagedBy),
				),
			},
			{Config: systemOverrideConfig("user", user, body), PlanOnly: true},
			{
				ResourceName:      address,
				ImportState:       true,
				ImportStateId:     "user/" + user,
				ImportStateVerify: true,
			},
			{
				PreConfig: func() {
					_, err := acctest.Client(t).Guardrails.UpdateSystemOverride(context.Background(), &telescopev1.UpdateSystemGuardrailOverrideRequest{
						SystemGuardrailOverride: &telescopev1.SystemGuardrailOverride{
							Subject:        &telescopev1.Subject{Kind: telescopev1.SubjectKind_SUBJECT_KIND_USER, Name: user},
							ApiRatePerUser: &telescopev1.RateLimit{Requests: 3, Period: durationpb.New(time.Minute)},
						},
						UpdateMask:    &fieldmaskpb.FieldMask{Paths: []string{"api_rate_per_user"}},
						IgnoreManager: true,
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: systemOverrideConfig("user", user, body),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
				},
			},
		},
	})
}

func TestAccSystemGuardrailOverrideServiceAccountAndDataSources(t *testing.T) {
	preCheck(t)
	sa := makeServiceAccount(t)
	config := systemOverrideConfig("service_account", sa, `
  mcp_rate_per_user = { requests = 20, period = "1m" }
`) + `
data "telescope_system_guardrail_override" "this" {
  subject_kind = telescope_system_guardrail_override.this.subject_kind
  subject_name = telescope_system_guardrail_override.this.subject_name
}

data "telescope_system_guardrails" "this" {}

data "telescope_system_settings" "this" {}
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("telescope_system_guardrail_override.this", "id", "service_account/"+sa),
					resource.TestCheckResourceAttr("data.telescope_system_guardrail_override.this", "mcp_rate_per_user.requests", "20"),
					resource.TestCheckNoResourceAttr("data.telescope_system_guardrail_override.this", "api_rate_per_user.requests"),
					resource.TestCheckResourceAttr("data.telescope_system_guardrails.this", "id", "global"),
					resource.TestCheckResourceAttrSet("data.telescope_system_settings.this", "mcp_access"),
				),
			},
			{Config: config, PlanOnly: true},
		},
	})
}

func systemSettingsConfig(access string) string {
	return fmt.Sprintf(`
resource "telescope_system_settings" "this" {
  mcp_access = %q
}
`, access)
}

func TestAccSystemSettings(t *testing.T) {
	preCheck(t)
	keepSystemSettings(t)
	address := "telescope_system_settings.this"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: systemSettingsConfig("permission"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "id", "global"),
					resource.TestCheckResourceAttr(address, "mcp_access", "permission"),
					resource.TestCheckResourceAttr(address, "managed_by", acctest.ManagedBy),
				),
			},
			{Config: systemSettingsConfig("permission"), PlanOnly: true},
			{
				ResourceName:            address,
				ImportState:             true,
				ImportStateId:           "global",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"adopted_etag"},
			},
			{
				PreConfig: func() {
					_, err := acctest.Client(t).SystemSettings.Update(context.Background(), &telescopev1.UpdateSystemSettingsRequest{
						SystemSettings: &telescopev1.SystemSettings{McpAccess: telescopev1.McpAccess_MCP_ACCESS_OFF},
						UpdateMask:     &fieldmaskpb.FieldMask{Paths: []string{"mcp_access"}},
						IgnoreManager:  true,
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: systemSettingsConfig("permission"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)},
				},
			},
			{
				Config: systemSettingsConfig("everyone"),
				Check:  resource.TestCheckResourceAttr(address, "mcp_access", "everyone"),
			},
		},
	})
}
