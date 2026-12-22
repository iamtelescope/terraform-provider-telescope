package limits

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

func Resources() []func() resource.Resource {
	return []func() resource.Resource{
		NewGuardrailsResource,
		NewOverrideResource,
		NewSystemGuardrailsResource,
		NewSystemOverrideResource,
		NewSystemSettingsResource,
	}
}

func DataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewGuardrailsDataSource,
		NewOverrideDataSource,
		NewSystemGuardrailsDataSource,
		NewSystemOverrideDataSource,
		NewSystemSettingsDataSource,
	}
}
