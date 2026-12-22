package shared

import (
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/iamtelescope/telescope/api/client"
)

type Data struct {
	Client        *client.Client
	Server        string
	ManagedBy     string
	ServerVersion string
	ServerCommit  string
}

func (d *Data) Label() *string {
	v := d.ManagedBy
	return &v
}

func (d *Data) Owns(managedBy types.String) bool {
	return d != nil && managedBy.ValueString() == d.ManagedBy
}

func Configured(providerData any, diags *diag.Diagnostics) *Data {
	if providerData == nil {
		return nil
	}
	d, ok := providerData.(*Data)
	if !ok {
		diags.AddError("Wrong provider data", fmt.Sprintf("Expected *shared.Data, got %T. This is a bug in the provider.", providerData))
		return nil
	}
	return d
}

func AddError(diags *diag.Diagnostics, action string, err error) {
	summary, detail := Explain(action, err)
	diags.AddError(summary, detail)
}

func EnumName(value, prefix string) string {
	if !strings.HasPrefix(value, prefix) {
		return ""
	}
	name := strings.ToLower(strings.TrimPrefix(value, prefix))
	if name == "unspecified" {
		return ""
	}
	return name
}

func EnumValue(name, prefix string, values map[string]int32) (int32, bool) {
	if name == "" || strings.EqualFold(name, "unspecified") {
		return 0, false
	}
	v, ok := values[prefix+strings.ToUpper(name)]
	return v, ok
}

func EnumNames(prefix string, names map[int32]string) []string {
	var out []string
	for _, full := range names {
		if n := EnumName(full, prefix); n != "" {
			out = append(out, n)
		}
	}
	sortStrings(out)
	return out
}
