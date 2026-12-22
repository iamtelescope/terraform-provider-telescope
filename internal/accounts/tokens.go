package accounts

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

var (
	plainFields     shared.Fields
	tokenFieldNames = shared.Fields{Names: map[string]string{"mode": "scopes"}}
)

var scopeKinds = []string{"global", "connection", "source", "service_account"}

type scopeModel struct {
	Kind        types.String `tfsdk:"kind"`
	Name        types.String `tfsdk:"name"`
	Permissions types.Set    `tfsdk:"permissions"`
}

type tokenFields struct {
	Slug       types.String         `tfsdk:"slug"`
	SlugPrefix types.String         `tfsdk:"slug_prefix"`
	Name       types.String         `tfsdk:"name"`
	Scopes     []scopeModel         `tfsdk:"scopes"`
	ExpireTime shared.SemanticValue `tfsdk:"expire_time"`
	Secret     types.String         `tfsdk:"secret"`
	Prefix     types.String         `tfsdk:"prefix"`
}

func tokenAttributes() map[string]schema.Attribute {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	return map[string]schema.Attribute{
		"slug": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "The address of the token, unique for its owner. Give exactly one of `slug` and `slug_prefix`. A change makes a new token.",
			Validators:          shared.SlugValidators(),
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplaceIfConfigured(), stringplanmodifier.UseStateForUnknown()},
		},
		"slug_prefix": schema.StringAttribute{
			Optional:            true,
			MarkdownDescription: "Make the slug from this prefix and a random tail, new for each generation of the token. Use it to rotate a token with `create_before_destroy`. Give exactly one of `slug` and `slug_prefix`.",
			Validators: []validator.String{stringvalidator.RegexMatches(slugPrefixPattern,
				"must be 1 to 56 characters of lowercase letters, digits and hyphens, and start with a letter")},
			PlanModifiers: replace,
		},
		"name": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The name people see. A change makes a new token: a token cannot be changed.",
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1), shared.Trimmed()},
			PlanModifiers:       replace,
		},
		"scopes": schema.ListNestedAttribute{
			Optional:            true,
			MarkdownDescription: "What the token may do. Without scopes the token has all the rights of its owner (full mode); with them, only the listed permissions on the listed objects. The order has no meaning. A change makes a new token.",
			Validators:          []validator.List{listvalidator.SizeAtLeast(1)},
			PlanModifiers:       []planmodifier.List{keepScopeOrder{}, listplanmodifier.RequiresReplace()},
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"kind": schema.StringAttribute{
						Required:            true,
						MarkdownDescription: "`global`, `connection`, `source` or `service_account`.",
						Validators:          []validator.String{stringvalidator.OneOf(scopeKinds...)},
					},
					"name": schema.StringAttribute{
						Optional:            true,
						Computed:            true,
						Default:             stringdefault.StaticString(""),
						MarkdownDescription: "The slug of the connection, source or service account; empty for `global`.",
					},
					"permissions": schema.SetAttribute{
						Required:            true,
						ElementType:         types.StringType,
						MarkdownDescription: "The permissions the token has on the object. The `telescope_token_permissions` data source lists them.",
					},
				},
			},
		},
		"expire_time": schema.StringAttribute{
			Optional:            true,
			CustomType:          shared.TimeType,
			MarkdownDescription: "When the token stops working, in RFC 3339 (`2027-01-01T00:00:00Z`). Not set: it never expires. A change makes a new token.",
			PlanModifiers:       []planmodifier.String{shared.KeepKind(shared.KindTime), stringplanmodifier.RequiresReplace()},
		},
		"secret": schema.StringAttribute{
			Computed:            true,
			Sensitive:           true,
			MarkdownDescription: "The token itself. Telescope shows it only once, when the token is made, so it is in the state only for a token that Terraform made: after an import it is empty. Whoever reads the state can use it.",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"prefix": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "The first characters of the token, which Telescope shows to tell tokens apart.",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
	}
}

type keepScopeOrder struct{}

func (keepScopeOrder) Description(context.Context) string {
	return "The order of the scopes has no meaning."
}

func (m keepScopeOrder) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (keepScopeOrder) PlanModifyList(_ context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if sameElements(req.StateValue, req.PlanValue) {
		resp.PlanValue = req.StateValue
	}
}

func sameElements(a, b types.List) bool {
	if !shared.Known(a) || !shared.Known(b) || len(a.Elements()) != len(b.Elements()) {
		return false
	}
	rest := slices.Clone(b.Elements())
	for _, e := range a.Elements() {
		i := slices.IndexFunc(rest, e.Equal)
		if i < 0 {
			return false
		}
		rest = slices.Delete(rest, i, i+1)
	}
	return true
}

func tokenConfigValidators() []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("slug"), path.MatchRoot("slug_prefix")),
	}
}

func (f tokenFields) toProto(ctx context.Context, slug string, diags *diag.Diagnostics) *telescopev1.Token {
	t := &telescopev1.Token{
		Slug:       slug,
		Name:       f.Name.ValueString(),
		Mode:       telescopev1.TokenMode_TOKEN_MODE_FULL,
		ExpireTime: shared.TimeToProto(f.ExpireTime, path.Root("expire_time"), diags),
	}
	if len(f.Scopes) > 0 {
		t.Mode = telescopev1.TokenMode_TOKEN_MODE_SCOPED
	}
	for i, s := range f.Scopes {
		kind, ok := shared.EnumValue(s.Kind.ValueString(), "RESOURCE_KIND_", telescopev1.ResourceKind_value)
		if !ok {
			diags.AddAttributeError(path.Root("scopes").AtListIndex(i).AtName("kind"), "Wrong kind", "Unknown scope kind "+s.Kind.ValueString())
			continue
		}
		t.Scopes = append(t.Scopes, &telescopev1.TokenScope{
			Kind:        telescopev1.ResourceKind(kind),
			Name:        s.Name.ValueString(),
			Permissions: shared.Strings(ctx, s.Permissions, diags),
		})
	}
	return t
}

func (f *tokenFields) fill(ctx context.Context, t *telescopev1.Token, diags *diag.Diagnostics) {
	f.Slug = types.StringValue(t.GetSlug())
	f.Name = types.StringValue(t.GetName())
	f.Prefix = types.StringValue(t.GetPrefix())
	f.ExpireTime = shared.TimeFromProto(t.GetExpireTime())
	if t.GetSecret() != "" {
		f.Secret = types.StringValue(t.GetSecret())
	}
	if f.Secret.IsUnknown() {
		f.Secret = types.StringNull()
	}
	if f.SlugPrefix.IsUnknown() {
		f.SlugPrefix = types.StringNull()
	}
	f.Scopes = nil
	if t.GetMode() != telescopev1.TokenMode_TOKEN_MODE_SCOPED {
		return
	}
	f.Scopes = []scopeModel{}
	for _, s := range t.GetScopes() {
		f.Scopes = append(f.Scopes, scopeModel{
			Kind:        types.StringValue(shared.EnumName(s.GetKind().String(), "RESOURCE_KIND_")),
			Name:        types.StringValue(s.GetName()),
			Permissions: shared.StringSet(ctx, s.GetPermissions(), diags),
		})
	}
}

func (f tokenFields) newSlug() (string, error) {
	if shared.Known(f.Slug) && f.Slug.ValueString() != "" {
		return f.Slug.ValueString(), nil
	}
	if !shared.Known(f.SlugPrefix) {
		return "", fmt.Errorf("give slug or slug_prefix")
	}
	return slugFromPrefix(f.SlugPrefix.ValueString())
}

func slugFilter(slug string) string {
	return "slug = \"" + slug + "\""
}

func findToken(tokens []*telescopev1.Token, slug string) *telescopev1.Token {
	for _, t := range tokens {
		if t.GetSlug() == slug {
			return t
		}
	}
	return nil
}
