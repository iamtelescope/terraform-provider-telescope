package connections

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

func Resources() []func() resource.Resource {
	return []func() resource.Resource{
		NewConnectionResource,
	}
}

func DataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewConnectionDataSource,
		NewDatabasesDataSource,
		NewTablesDataSource,
		NewTableDataSource,
	}
}
