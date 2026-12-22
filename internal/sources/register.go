package sources

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

func Resources() []func() resource.Resource {
	return []func() resource.Resource{NewSourceResource}
}

func DataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{NewSourceDataSource}
}
