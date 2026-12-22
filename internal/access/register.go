package access

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

func Resources() []func() resource.Resource {
	return []func() resource.Resource{
		NewRoleResource,
		NewGroupResource,
		NewGroupMemberResource,
		NewGroupMembersResource,
		NewRoleBindingResource,
		NewRoleBindingsResource,
	}
}

func DataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewRoleDataSource,
		NewPermissionsDataSource,
		NewGroupDataSource,
		NewGroupMembersDataSource,
		NewRoleBindingsDataSource,
		NewGrantableRolesDataSource,
		NewSubjectsDataSource,
	}
}
