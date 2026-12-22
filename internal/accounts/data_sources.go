package accounts

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type accountsDataSource struct {
	data *shared.Data
}

func (d *accountsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func protoTime(t string) types.String {
	if t == "" {
		return types.StringNull()
	}
	return types.StringValue(t)
}

type userDataSource struct{ accountsDataSource }

type userDataModel struct {
	Username         types.String `tfsdk:"username"`
	FirstName        types.String `tfsdk:"first_name"`
	LastName         types.String `tfsdk:"last_name"`
	Active           types.Bool   `tfsdk:"active"`
	Provider         types.String `tfsdk:"auth_provider"`
	InvitePending    types.Bool   `tfsdk:"invite_pending"`
	InviteExpireTime types.String `tfsdk:"invite_expire_time"`
	LastLoginTime    types.String `tfsdk:"last_login_time"`
	ManagedBy        types.String `tfsdk:"managed_by"`
}

func NewUserDataSource() datasource.DataSource { return &userDataSource{} }

func (d *userDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (d *userDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One user. The invite code is never shown here.",
		Attributes: map[string]schema.Attribute{
			"username":           schema.StringAttribute{Required: true, MarkdownDescription: "The name the person signs in with."},
			"first_name":         schema.StringAttribute{Computed: true, MarkdownDescription: "The first name."},
			"last_name":          schema.StringAttribute{Computed: true, MarkdownDescription: "The last name."},
			"active":             schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the person can sign in."},
			"auth_provider":      schema.StringAttribute{Computed: true, MarkdownDescription: "How the person signs in: `local`, `github` or the name of an OIDC provider."},
			"invite_pending":     schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether an invite is open: the person has not set a password, and the invite has not expired."},
			"invite_expire_time": schema.StringAttribute{Computed: true, MarkdownDescription: "When the open invite expires; null when there is none."},
			"last_login_time":    schema.StringAttribute{Computed: true, MarkdownDescription: "When the person last signed in; null when never."},
			"managed_by":         shared.DataSourceManagedBySchema(),
		},
	}
}

func (d *userDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m userDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || d.data == nil {
		return
	}
	out, err := d.data.Client.Users.Get(ctx, &telescopev1.GetUserRequest{Username: m.Username.ValueString()})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read user "+m.Username.ValueString(), err)
		return
	}
	inv := out.GetInvite()
	open := inv != nil && !inv.GetExpired()
	m.FirstName = types.StringValue(out.GetFirstName())
	m.LastName = types.StringValue(out.GetLastName())
	m.Active = types.BoolValue(out.GetActive())
	m.Provider = types.StringValue(out.GetProvider())
	m.InvitePending = types.BoolValue(open)
	m.InviteExpireTime = types.StringNull()
	if open {
		m.InviteExpireTime = protoTime(timeID(inv.GetExpireTime()))
	}
	m.LastLoginTime = protoTime(timeID(out.GetLastLoginTime()))
	m.ManagedBy = shared.Manager(out.Manager)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type serviceAccountDataSource struct{ accountsDataSource }

type serviceAccountDataModel struct {
	Slug        types.String `tfsdk:"slug"`
	Description types.String `tfsdk:"description"`
	Active      types.Bool   `tfsdk:"active"`
	Creator     types.String `tfsdk:"creator"`
	TokenCount  types.Int64  `tfsdk:"token_count"`
	LastUseTime types.String `tfsdk:"last_use_time"`
	Permissions types.Set    `tfsdk:"permissions"`
	ManagedBy   types.String `tfsdk:"managed_by"`
}

func NewServiceAccountDataSource() datasource.DataSource { return &serviceAccountDataSource{} }

func (d *serviceAccountDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service_account"
}

func (d *serviceAccountDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One service account.",
		Attributes: map[string]schema.Attribute{
			"slug":          schema.StringAttribute{Required: true, MarkdownDescription: "The slug of the service account."},
			"description":   schema.StringAttribute{Computed: true, MarkdownDescription: "What the account is for."},
			"active":        schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the account works."},
			"creator":       schema.StringAttribute{Computed: true, MarkdownDescription: "Who made the account."},
			"token_count":   schema.Int64Attribute{Computed: true, MarkdownDescription: "The number of API tokens of the account."},
			"last_use_time": schema.StringAttribute{Computed: true, MarkdownDescription: "When a token of the account was last used; null when never."},
			"permissions":   schema.SetAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "What the provider's token may do with the account."},
			"managed_by":    shared.DataSourceManagedBySchema(),
		},
	}
}

func (d *serviceAccountDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m serviceAccountDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || d.data == nil {
		return
	}
	out, err := d.data.Client.ServiceAccounts.Get(ctx, &telescopev1.GetServiceAccountRequest{Slug: m.Slug.ValueString()})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read service account "+m.Slug.ValueString(), err)
		return
	}
	m.Description = types.StringValue(out.GetDescription())
	m.Active = types.BoolValue(out.Active == nil || out.GetActive())
	m.Creator = types.StringValue(out.GetCreator())
	m.TokenCount = types.Int64Value(int64(out.GetTokenCount()))
	m.LastUseTime = protoTime(timeID(out.GetLastUseTime()))
	m.Permissions = shared.StringSet(ctx, out.GetPermissions(), &resp.Diagnostics)
	m.ManagedBy = shared.Manager(out.Manager)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type tokenScopeData struct {
	Kind        types.String `tfsdk:"kind"`
	Name        types.String `tfsdk:"name"`
	Permissions types.Set    `tfsdk:"permissions"`
}

type tokenData struct {
	Slug        types.String     `tfsdk:"slug"`
	Name        types.String     `tfsdk:"name"`
	Prefix      types.String     `tfsdk:"prefix"`
	Mode        types.String     `tfsdk:"mode"`
	Scopes      []tokenScopeData `tfsdk:"scopes"`
	ExpireTime  types.String     `tfsdk:"expire_time"`
	CreateTime  types.String     `tfsdk:"create_time"`
	LastUseTime types.String     `tfsdk:"last_use_time"`
}

func tokenListSchema() schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Computed:            true,
		MarkdownDescription: "The tokens, without their secrets.",
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"slug":   schema.StringAttribute{Computed: true, MarkdownDescription: "The address of the token."},
				"name":   schema.StringAttribute{Computed: true, MarkdownDescription: "The name people see."},
				"prefix": schema.StringAttribute{Computed: true, MarkdownDescription: "The first characters of the token."},
				"mode":   schema.StringAttribute{Computed: true, MarkdownDescription: "`full`: all the rights of the owner; `scoped`: only those in `scopes`."},
				"scopes": schema.ListNestedAttribute{
					Computed:            true,
					MarkdownDescription: "What a scoped token may do.",
					NestedObject: schema.NestedAttributeObject{
						Attributes: map[string]schema.Attribute{
							"kind":        schema.StringAttribute{Computed: true, MarkdownDescription: "`global`, `connection`, `source` or `service_account`."},
							"name":        schema.StringAttribute{Computed: true, MarkdownDescription: "The slug of the object; empty for `global`."},
							"permissions": schema.SetAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "The permissions on the object."},
						},
					},
				},
				"expire_time":   schema.StringAttribute{Computed: true, MarkdownDescription: "When the token stops working; null when never."},
				"create_time":   schema.StringAttribute{Computed: true, MarkdownDescription: "When the token was made."},
				"last_use_time": schema.StringAttribute{Computed: true, MarkdownDescription: "When the token was last used; null when never."},
			},
		},
	}
}

func tokensData(ctx context.Context, tokens []*telescopev1.Token, diags *diag.Diagnostics) []tokenData {
	out := make([]tokenData, 0, len(tokens))
	for _, t := range tokens {
		td := tokenData{
			Slug:        types.StringValue(t.GetSlug()),
			Name:        types.StringValue(t.GetName()),
			Prefix:      types.StringValue(t.GetPrefix()),
			Mode:        types.StringValue(shared.EnumName(t.GetMode().String(), "TOKEN_MODE_")),
			Scopes:      []tokenScopeData{},
			ExpireTime:  protoTime(timeID(t.GetExpireTime())),
			CreateTime:  protoTime(timeID(t.GetCreateTime())),
			LastUseTime: protoTime(timeID(t.GetLastUseTime())),
		}
		for _, s := range t.GetScopes() {
			td.Scopes = append(td.Scopes, tokenScopeData{
				Kind:        types.StringValue(shared.EnumName(s.GetKind().String(), "RESOURCE_KIND_")),
				Name:        types.StringValue(s.GetName()),
				Permissions: shared.StringSet(ctx, s.GetPermissions(), diags),
			})
		}
		out = append(out, td)
	}
	return out
}

type tokensDataSource struct{ accountsDataSource }

type tokensDataModel struct {
	Tokens []tokenData `tfsdk:"tokens"`
}

func NewTokensDataSource() datasource.DataSource { return &tokensDataSource{} }

func (d *tokensDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tokens"
}

func (d *tokensDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The personal API tokens of the identity the provider works as, without their secrets. Only a person has personal tokens.",
		Attributes: map[string]schema.Attribute{
			"tokens": tokenListSchema(),
		},
	}
}

func (d *tokensDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.data == nil {
		return
	}
	all, err := shared.Collect(d.data.Client.Tokens.ListAll(ctx, &telescopev1.ListTokensRequest{}))
	if err != nil {
		shared.AddError(&resp.Diagnostics, "list tokens", err)
		return
	}
	m := tokensDataModel{Tokens: tokensData(ctx, all, &resp.Diagnostics)}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type serviceAccountTokensDataSource struct{ accountsDataSource }

type serviceAccountTokensDataModel struct {
	ServiceAccount types.String `tfsdk:"service_account"`
	Tokens         []tokenData  `tfsdk:"tokens"`
}

func NewServiceAccountTokensDataSource() datasource.DataSource {
	return &serviceAccountTokensDataSource{}
}

func (d *serviceAccountTokensDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service_account_tokens"
}

func (d *serviceAccountTokensDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The API tokens of one service account, without their secrets.",
		Attributes: map[string]schema.Attribute{
			"service_account": schema.StringAttribute{Required: true, MarkdownDescription: "The slug of the service account."},
			"tokens":          tokenListSchema(),
		},
	}
}

func (d *serviceAccountTokensDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m serviceAccountTokensDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || d.data == nil {
		return
	}
	account := m.ServiceAccount.ValueString()
	all, err := shared.Collect(d.data.Client.ServiceAccounts.ListTokensAll(ctx, &telescopev1.ListServiceAccountTokensRequest{ServiceAccount: account}))
	if err != nil {
		shared.AddError(&resp.Diagnostics, "list the tokens of service account "+account, err)
		return
	}
	m.Tokens = tokensData(ctx, all, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type oauthGrantDataSource struct{ accountsDataSource }

type oauthGrantDataModel struct {
	Slug              types.String `tfsdk:"slug"`
	Name              types.String `tfsdk:"name"`
	Set               types.String `tfsdk:"set"`
	RawQuery          types.Bool   `tfsdk:"raw_query"`
	Sources           types.Set    `tfsdk:"sources"`
	ClientID          types.String `tfsdk:"client_id"`
	ClientKind        types.String `tfsdk:"client_kind"`
	ExpireTime        types.String `tfsdk:"expire_time"`
	RefreshExpireTime types.String `tfsdk:"refresh_expire_time"`
	CreateTime        types.String `tfsdk:"create_time"`
	LastUseTime       types.String `tfsdk:"last_use_time"`
}

func NewOAuthGrantDataSource() datasource.DataSource { return &oauthGrantDataSource{} }

func (d *oauthGrantDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oauth_grant"
}

func (d *oauthGrantDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One OAuth grant of the identity the provider works as.",
		Attributes: map[string]schema.Attribute{
			"slug":                schema.StringAttribute{Required: true, MarkdownDescription: "The slug of the grant."},
			"name":                schema.StringAttribute{Computed: true, MarkdownDescription: "The name people see."},
			"set":                 schema.StringAttribute{Computed: true, MarkdownDescription: "`explore`, `manage` or `full`."},
			"raw_query":           schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the client may run raw queries."},
			"sources":             schema.SetAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "The sources the client may read; empty means all."},
			"client_id":           schema.StringAttribute{Computed: true, MarkdownDescription: "The OAuth client."},
			"client_kind":         schema.StringAttribute{Computed: true, MarkdownDescription: "`cli`, `local_mcp` or `mcp`."},
			"expire_time":         schema.StringAttribute{Computed: true, MarkdownDescription: "When the grant ends."},
			"refresh_expire_time": schema.StringAttribute{Computed: true, MarkdownDescription: "When the refresh token of the grant ends."},
			"create_time":         schema.StringAttribute{Computed: true, MarkdownDescription: "When the person made the grant."},
			"last_use_time":       schema.StringAttribute{Computed: true, MarkdownDescription: "When the client last used the grant; null when never."},
		},
	}
}

func (d *oauthGrantDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m oauthGrantDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || d.data == nil {
		return
	}
	out, err := d.data.Client.OAuthGrants.Get(ctx, &telescopev1.GetOAuthGrantRequest{Slug: m.Slug.ValueString()})
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read OAuth grant "+m.Slug.ValueString(), err)
		return
	}
	m.Name = types.StringValue(out.GetName())
	m.Set = types.StringValue(shared.EnumName(out.GetSet().String(), grantSetPrefix))
	m.RawQuery = types.BoolValue(out.GetRawQuery())
	m.Sources = shared.StringSet(ctx, out.GetSources(), &resp.Diagnostics)
	m.ClientID = types.StringValue(out.GetClientId())
	m.ClientKind = types.StringValue(shared.EnumName(out.GetClientKind().String(), clientKindPrefix))
	m.ExpireTime = protoTime(timeID(out.GetExpireTime()))
	m.RefreshExpireTime = protoTime(timeID(out.GetRefreshExpireTime()))
	m.CreateTime = protoTime(timeID(out.GetCreateTime()))
	m.LastUseTime = protoTime(timeID(out.GetLastUseTime()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type tokenPermissionsDataSource struct{ accountsDataSource }

type tokenPermissionData struct {
	Kind        types.String `tfsdk:"kind"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
}

type tokenPermissionsDataModel struct {
	Kind        types.String          `tfsdk:"kind"`
	Permissions []tokenPermissionData `tfsdk:"permissions"`
}

func NewTokenPermissionsDataSource() datasource.DataSource { return &tokenPermissionsDataSource{} }

func (d *tokenPermissionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_token_permissions"
}

func (d *tokenPermissionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The permissions that a scope of a token can give.",
		Attributes: map[string]schema.Attribute{
			"kind": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only the permissions of this kind: `global`, `connection`, `source` or `service_account`. Not set: all.",
				Validators:          []validator.String{stringvalidator.OneOf(scopeKinds...)},
			},
			"permissions": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The permissions, sorted by kind and name.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"kind":        schema.StringAttribute{Computed: true, MarkdownDescription: "The kind of object."},
						"name":        schema.StringAttribute{Computed: true, MarkdownDescription: "The name of the permission."},
						"description": schema.StringAttribute{Computed: true, MarkdownDescription: "What it allows."},
					},
				},
			},
		},
	}
}

func (d *tokenPermissionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m tokenPermissionsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || d.data == nil {
		return
	}
	all, err := shared.Collect(d.data.Client.Tokens.ListPermissionsAll(ctx, &telescopev1.ListTokenPermissionsRequest{}))
	if err != nil {
		shared.AddError(&resp.Diagnostics, "list token permissions", err)
		return
	}
	m.Permissions = tokenPermissions(all, m.Kind.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func tokenPermissions(all []*telescopev1.TokenPermission, kind string) []tokenPermissionData {
	out := []tokenPermissionData{}
	for _, p := range all {
		k := shared.EnumName(p.GetKind().String(), "RESOURCE_KIND_")
		if kind != "" && k != kind {
			continue
		}
		out = append(out, tokenPermissionData{
			Kind:        types.StringValue(k),
			Name:        types.StringValue(p.GetName()),
			Description: types.StringValue(p.GetDescription()),
		})
	}
	sortPermissions(out)
	return out
}
