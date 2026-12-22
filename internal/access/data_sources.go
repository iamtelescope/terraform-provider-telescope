package access

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type accessDataSource struct {
	data *shared.Data
}

func (d *accessDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func dsResourceKindSchema() schema.StringAttribute {
	return schema.StringAttribute{
		Required:            true,
		MarkdownDescription: "The kind of resource: `global`, `connection`, `source` or `service_account`.",
		Validators:          []validator.String{stringvalidator.OneOf(resourceKinds...)},
	}
}

func dsResourceNameSchema() schema.StringAttribute {
	return schema.StringAttribute{
		Optional:            true,
		MarkdownDescription: "The slug of the connection, source or service account. Not set for `global`.",
	}
}

func dsResource(kind, name types.String, diags *diag.Diagnostics) *telescopev1.Resource {
	if err := checkResourceName(kind.ValueString(), optionalName(name)); err != nil {
		diags.AddError("Wrong resource", err.Error())
		return nil
	}
	return resourceProto(kind.ValueString(), optionalName(name))
}

type roleDataSource struct{ accessDataSource }

type roleDataModel struct {
	Kind         types.String `tfsdk:"kind"`
	Slug         types.String `tfsdk:"slug"`
	Name         types.String `tfsdk:"name"`
	Description  types.String `tfsdk:"description"`
	Permissions  types.Set    `tfsdk:"permissions"`
	Builtin      types.Bool   `tfsdk:"builtin"`
	BindingCount types.Int64  `tfsdk:"binding_count"`
	ManagedBy    types.String `tfsdk:"managed_by"`
}

func NewRoleDataSource() datasource.DataSource { return &roleDataSource{} }

func (d *roleDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role"
}

func (d *roleDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One role, built-in or custom.",
		Attributes: map[string]schema.Attribute{
			"kind": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The kind of resource the role is on: `global`, `connection`, `source` or `service_account`.",
				Validators:          []validator.String{stringvalidator.OneOf(roleKinds...)},
			},
			"slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The slug of the role, such as `tlsc-viewer`.",
			},
			"name":        schema.StringAttribute{Computed: true, MarkdownDescription: "The name for people."},
			"description": schema.StringAttribute{Computed: true, MarkdownDescription: "What the role is for."},
			"permissions": schema.SetAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "The permissions the role gives."},
			"builtin":     schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether Telescope defines the role itself."},
			"binding_count": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "The number of bindings of the role, on every resource of its kind.",
			},
			"managed_by": shared.DataSourceManagedBySchema(),
		},
	}
}

func (d *roleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m roleDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || d.data == nil {
		return
	}
	kind, _ := roleKind(m.Kind.ValueString())
	out, err := d.data.Client.Roles.Get(ctx, &telescopev1.GetRoleRequest{Kind: kind, Slug: m.Slug.ValueString()})
	if err != nil {
		shared.AddError(&resp.Diagnostics, fmt.Sprintf("read %s role %s", m.Kind.ValueString(), m.Slug.ValueString()), err)
		return
	}
	m.Name = types.StringValue(out.GetName())
	m.Description = types.StringValue(out.GetDescription())
	m.Permissions = shared.StringSet(ctx, out.GetPermissions(), &resp.Diagnostics)
	m.Builtin = types.BoolValue(out.GetBuiltin())
	m.BindingCount = types.Int64Value(int64(out.GetBindingCount()))
	m.ManagedBy = shared.Manager(out.Manager)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type permissionsDataSource struct{ accessDataSource }

type permissionsDataModel struct {
	Kind        types.String `tfsdk:"kind"`
	Permissions types.List   `tfsdk:"permissions"`
}

var permissionAttrTypes = map[string]attr.Type{
	"kind":        types.StringType,
	"name":        types.StringType,
	"description": types.StringType,
	"operations":  types.ListType{ElemType: types.StringType},
}

type permissionEntry struct {
	Kind        types.String `tfsdk:"kind"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Operations  types.List   `tfsdk:"operations"`
}

func NewPermissionsDataSource() datasource.DataSource { return &permissionsDataSource{} }

func (d *permissionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_permissions"
}

func (d *permissionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The permissions a role can give, as this server knows them.",
		Attributes: map[string]schema.Attribute{
			"kind": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only the permissions of this kind of resource: `global`, `connection`, `source` or `service_account`. Not set: all of them.",
				Validators:          []validator.String{stringvalidator.OneOf(roleKinds...)},
			},
			"permissions": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The permissions, by kind and then in the order of the catalog.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"kind":        schema.StringAttribute{Computed: true, MarkdownDescription: "The kind of resource it applies to."},
						"name":        schema.StringAttribute{Computed: true, MarkdownDescription: "The name, as a role lists it."},
						"description": schema.StringAttribute{Computed: true, MarkdownDescription: "What it allows, in a line."},
						"operations":  schema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Each operation it allows."},
					},
				},
			},
		},
	}
}

func (d *permissionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m permissionsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || d.data == nil {
		return
	}
	in := &telescopev1.ListPermissionsRequest{PageSize: listPageSize}
	if shared.Known(m.Kind) {
		kind, _ := roleKind(m.Kind.ValueString())
		in.Filter = fmt.Sprintf("kind = %q", kind.String())
	}
	list, err := shared.Collect(d.data.Client.Roles.ListPermissionsAll(ctx, in))
	if err != nil {
		shared.AddError(&resp.Diagnostics, "list the permissions", err)
		return
	}
	entries := make([]permissionEntry, 0, len(list))
	for _, p := range list {
		entries = append(entries, permissionEntry{
			Kind:        types.StringValue(resourceKindName(p.GetKind())),
			Name:        types.StringValue(p.GetName()),
			Description: types.StringValue(p.GetDescription()),
			Operations:  shared.StringListValue(ctx, p.GetOperations(), &resp.Diagnostics),
		})
	}
	l, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: permissionAttrTypes}, entries)
	resp.Diagnostics.Append(diags...)
	m.Permissions = l
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type groupDataSource struct{ accessDataSource }

type groupDataModel struct {
	Slug        types.String `tfsdk:"slug"`
	Name        types.String `tfsdk:"name"`
	OIDCManaged types.Bool   `tfsdk:"oidc_managed"`
	MemberCount types.Int64  `tfsdk:"member_count"`
	ManagedBy   types.String `tfsdk:"managed_by"`
}

func NewGroupDataSource() datasource.DataSource { return &groupDataSource{} }

func (d *groupDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group"
}

func (d *groupDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One group.",
		Attributes: map[string]schema.Attribute{
			"slug":         schema.StringAttribute{Required: true, MarkdownDescription: "The slug of the group."},
			"name":         schema.StringAttribute{Computed: true, MarkdownDescription: "The name for people."},
			"oidc_managed": schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether an OIDC provider sets the members at sign-in."},
			"member_count": schema.Int64Attribute{Computed: true, MarkdownDescription: "The number of members."},
			"managed_by":   shared.DataSourceManagedBySchema(),
		},
	}
}

func (d *groupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m groupDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || d.data == nil {
		return
	}
	out, err := d.data.Client.Groups.Get(ctx, &telescopev1.GetGroupRequest{Slug: m.Slug.ValueString()})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read group "+m.Slug.ValueString(), err)
		return
	}
	m.Name = types.StringValue(out.GetName())
	m.OIDCManaged = types.BoolValue(out.GetOidcManaged())
	m.MemberCount = types.Int64Value(int64(out.GetMemberCount()))
	m.ManagedBy = shared.Manager(out.Manager)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type groupMembersDataSource struct{ accessDataSource }

type groupMembersDataModel struct {
	Group   types.String `tfsdk:"group"`
	Members types.Set    `tfsdk:"members"`
}

func NewGroupMembersDataSource() datasource.DataSource { return &groupMembersDataSource{} }

func (d *groupMembersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group_members"
}

func (d *groupMembersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The members of one group.",
		Attributes: map[string]schema.Attribute{
			"group": schema.StringAttribute{Required: true, MarkdownDescription: "The slug of the group."},
			"members": schema.SetNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The members.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"kind": schema.StringAttribute{Computed: true, MarkdownDescription: "`user` or `service_account`."},
						"name": schema.StringAttribute{Computed: true, MarkdownDescription: "The username of a person, or the slug of a service account."},
					},
				},
			},
		},
	}
}

func (d *groupMembersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m groupMembersDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || d.data == nil {
		return
	}
	list, _, err := listMembers(ctx, d.data.Client, m.Group.ValueString(), "")
	if err != nil {
		shared.AddError(&resp.Diagnostics, "list the members of group "+m.Group.ValueString(), err)
		return
	}
	m.Members = memberSet(ctx, list, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type roleBindingsDataSource struct{ accessDataSource }

type roleBindingsDataModel struct {
	ResourceKind types.String `tfsdk:"resource_kind"`
	ResourceName types.String `tfsdk:"resource_name"`
	Bindings     types.Set    `tfsdk:"bindings"`
}

var boundAttrTypes = map[string]attr.Type{
	"subject_kind": types.StringType,
	"subject_name": types.StringType,
	"role":         types.StringType,
	"managed_by":   types.StringType,
}

type boundEntry struct {
	SubjectKind types.String `tfsdk:"subject_kind"`
	SubjectName types.String `tfsdk:"subject_name"`
	Role        types.String `tfsdk:"role"`
	ManagedBy   types.String `tfsdk:"managed_by"`
}

func NewRoleBindingsDataSource() datasource.DataSource { return &roleBindingsDataSource{} }

func (d *roleBindingsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role_bindings"
}

func (d *roleBindingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Every role binding on one resource.",
		Attributes: map[string]schema.Attribute{
			"resource_kind": dsResourceKindSchema(),
			"resource_name": dsResourceNameSchema(),
			"bindings": schema.SetNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The bindings.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"subject_kind": schema.StringAttribute{Computed: true, MarkdownDescription: "`user`, `group` or `service_account`."},
						"subject_name": schema.StringAttribute{Computed: true, MarkdownDescription: "The username, the slug of the group or the slug of the service account."},
						"role":         schema.StringAttribute{Computed: true, MarkdownDescription: "The slug of the role."},
						"managed_by":   schema.StringAttribute{Computed: true, MarkdownDescription: "The label of the tool that manages the grant; empty when none does."},
					},
				},
			},
		},
	}
}

func (d *roleBindingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m roleBindingsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || d.data == nil {
		return
	}
	res := dsResource(m.ResourceKind, m.ResourceName, &resp.Diagnostics)
	if res == nil {
		return
	}
	list, _, err := listBindings(ctx, d.data.Client, res, "")
	if err != nil {
		shared.AddError(&resp.Diagnostics, "list the role bindings of "+resourceID(m.ResourceKind.ValueString(), optionalName(m.ResourceName)), err)
		return
	}
	entries := make([]boundEntry, 0, len(list))
	for _, b := range list {
		entries = append(entries, boundEntry{
			SubjectKind: types.StringValue(subjectKindName(b.GetSubject().GetKind())),
			SubjectName: types.StringValue(b.GetSubject().GetName()),
			Role:        types.StringValue(b.GetRole()),
			ManagedBy:   types.StringValue(b.GetManager()),
		})
	}
	s, diags := types.SetValueFrom(ctx, types.ObjectType{AttrTypes: boundAttrTypes}, entries)
	resp.Diagnostics.Append(diags...)
	m.Bindings = s
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type grantableRolesDataSource struct{ accessDataSource }

type grantableRolesDataModel struct {
	ResourceKind types.String `tfsdk:"resource_kind"`
	ResourceName types.String `tfsdk:"resource_name"`
	Roles        types.List   `tfsdk:"roles"`
}

var grantableAttrTypes = map[string]attr.Type{
	"role":                types.StringType,
	"name":                types.StringType,
	"grantable":           types.BoolType,
	"missing_permissions": types.SetType{ElemType: types.StringType},
}

type grantableEntry struct {
	Role               types.String `tfsdk:"role"`
	Name               types.String `tfsdk:"name"`
	Grantable          types.Bool   `tfsdk:"grantable"`
	MissingPermissions types.Set    `tfsdk:"missing_permissions"`
}

func NewGrantableRolesDataSource() datasource.DataSource { return &grantableRolesDataSource{} }

func (d *grantableRolesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_grantable_roles"
}

func (d *grantableRolesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The roles of one resource, and which of them the provider's own token can grant there.",
		Attributes: map[string]schema.Attribute{
			"resource_kind": dsResourceKindSchema(),
			"resource_name": dsResourceNameSchema(),
			"roles": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The roles.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"role":      schema.StringAttribute{Computed: true, MarkdownDescription: "The slug of the role."},
						"name":      schema.StringAttribute{Computed: true, MarkdownDescription: "The name for people."},
						"grantable": schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the token can grant the role."},
						"missing_permissions": schema.SetAttribute{
							Computed:            true,
							ElementType:         types.StringType,
							MarkdownDescription: "The permissions of the role that the token does not hold on the resource.",
						},
					},
				},
			},
		},
	}
}

func (d *grantableRolesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m grantableRolesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || d.data == nil {
		return
	}
	res := dsResource(m.ResourceKind, m.ResourceName, &resp.Diagnostics)
	if res == nil {
		return
	}
	list, err := shared.Collect(d.data.Client.Access.ListGrantableAll(ctx, &telescopev1.ListGrantableRolesRequest{Resource: res, PageSize: listPageSize}))
	if err != nil {
		shared.AddError(&resp.Diagnostics, "list the grantable roles of "+resourceID(m.ResourceKind.ValueString(), optionalName(m.ResourceName)), err)
		return
	}
	entries := make([]grantableEntry, 0, len(list))
	for _, g := range list {
		entries = append(entries, grantableEntry{
			Role:               types.StringValue(g.GetRole()),
			Name:               types.StringValue(g.GetName()),
			Grantable:          types.BoolValue(g.GetGrantable()),
			MissingPermissions: shared.StringSet(ctx, g.GetMissingPermissions(), &resp.Diagnostics),
		})
	}
	l, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: grantableAttrTypes}, entries)
	resp.Diagnostics.Append(diags...)
	m.Roles = l
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type subjectsDataSource struct{ accessDataSource }

type subjectsDataModel struct {
	Kind     types.String `tfsdk:"kind"`
	Subjects types.List   `tfsdk:"subjects"`
}

var subjectAttrTypes = map[string]attr.Type{
	"kind":         types.StringType,
	"name":         types.StringType,
	"display_name": types.StringType,
}

type subjectEntry struct {
	Kind        types.String `tfsdk:"kind"`
	Name        types.String `tfsdk:"name"`
	DisplayName types.String `tfsdk:"display_name"`
}

func NewSubjectsDataSource() datasource.DataSource { return &subjectsDataSource{} }

func (d *subjectsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_subjects"
}

func (d *subjectsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Who a role can be granted to: the users, groups or service accounts.",
		Attributes: map[string]schema.Attribute{
			"kind": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "`user`, `group` or `service_account`.",
				Validators:          []validator.String{stringvalidator.OneOf(subjectKinds...)},
			},
			"subjects": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The subjects, by name.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"kind":         schema.StringAttribute{Computed: true, MarkdownDescription: "The kind of subject."},
						"name":         schema.StringAttribute{Computed: true, MarkdownDescription: "The username, or the slug of the group or service account."},
						"display_name": schema.StringAttribute{Computed: true, MarkdownDescription: "The full name of a person or the name of a group; empty for a service account."},
					},
				},
			},
		},
	}
}

func (d *subjectsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m subjectsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || d.data == nil {
		return
	}
	kind, _ := subjectKind(m.Kind.ValueString())
	list, err := shared.Collect(d.data.Client.Access.ListSubjectsAll(ctx, &telescopev1.ListSubjectsRequest{Kind: kind, PageSize: listPageSize}))
	if err != nil {
		shared.AddError(&resp.Diagnostics, "list the subjects", err)
		return
	}
	entries := make([]subjectEntry, 0, len(list))
	for _, s := range list {
		entries = append(entries, subjectEntry{
			Kind:        types.StringValue(subjectKindName(s.GetSubject().GetKind())),
			Name:        types.StringValue(s.GetSubject().GetName()),
			DisplayName: types.StringValue(s.GetDisplayName()),
		})
	}
	l, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: subjectAttrTypes}, entries)
	resp.Diagnostics.Append(diags...)
	m.Subjects = l
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
