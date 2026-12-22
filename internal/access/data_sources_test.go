package access_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/iamtelescope/terraform-provider-telescope/internal/acctest"
)

func TestAccRoleDataSources(t *testing.T) {
	user := makeUser(t)
	sa := makeServiceAccount(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.Providers,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "telescope_role" "viewer" {
  kind = "connection"
  slug = "tlsc-viewer"
}

data "telescope_permissions" "connection" {
  kind = "connection"
}

data "telescope_grantable_roles" "sa" {
  resource_kind = "service_account"
  resource_name = %q
}

data "telescope_subjects" "users" {
  kind = "user"
}

output "user_listed" {
  value = contains([for s in data.telescope_subjects.users.subjects : s.name], %q)
}
`, sa, user),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.telescope_role.viewer", "builtin", "true"),
					resource.TestCheckTypeSetElemAttr("data.telescope_role.viewer", "permissions.*", "read"),
					resource.TestCheckTypeSetElemNestedAttrs("data.telescope_permissions.connection", "permissions.*", map[string]string{"kind": "connection", "name": "read"}),
					resource.TestCheckTypeSetElemNestedAttrs("data.telescope_grantable_roles.sa", "roles.*", map[string]string{"role": "tlsc-viewer", "grantable": "true"}),
					resource.TestCheckOutput("user_listed", "true"),
				),
			},
			{
				Config: `
data "telescope_role" "missing" {
  kind = "connection"
  slug = "tf-no-such-role"
}
`,
				ExpectError: regexp.MustCompile(`.`),
			},
		},
	})
}
