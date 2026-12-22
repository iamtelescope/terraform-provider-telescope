package accounts

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

func Resources() []func() resource.Resource {
	return []func() resource.Resource{
		NewUserResource,
		NewServiceAccountResource,
		NewServiceAccountTokenResource,
		NewTokenResource,
		NewOAuthGrantResource,
	}
}

func DataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewUserDataSource,
		NewServiceAccountDataSource,
		NewServiceAccountTokensDataSource,
		NewTokensDataSource,
		NewOAuthGrantDataSource,
		NewTokenPermissionsDataSource,
	}
}
