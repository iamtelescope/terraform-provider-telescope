package accounts

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type serviceAccountResource struct {
	data *shared.Data
}

type serviceAccountModel struct {
	ID          types.String `tfsdk:"id"`
	Slug        types.String `tfsdk:"slug"`
	Description types.String `tfsdk:"description"`
	Active      types.Bool   `tfsdk:"active"`
	ManagedBy   types.String `tfsdk:"managed_by"`
}

var (
	_ resource.ResourceWithConfigure   = (*serviceAccountResource)(nil)
	_ resource.ResourceWithImportState = (*serviceAccountResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*serviceAccountResource)(nil)
)

func NewServiceAccountResource() resource.Resource {
	return &serviceAccountResource{}
}

func (r *serviceAccountResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service_account"
}

func (r *serviceAccountResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A service account: an identity for a program, with API tokens of its own (`telescope_service_account_token`). Telescope makes the creator an owner of the account; manage who else may use it with `telescope_role_binding`.",
		Attributes: map[string]schema.Attribute{
			"id": shared.IDSchema("The slug of the service account, the import ID."),
			"slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The address of the service account; users and service accounts share these names. A change makes a new account.",
				Validators:          shared.SlugValidators(),
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
				MarkdownDescription: "What the account is for.",
				Validators:          []validator.String{shared.Trimmed()},
			},
			"active": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether the account works. A disabled account's tokens stop working until it is enabled again. Default: `true`.",
			},
			shared.ManagedByAttribute: shared.ManagedBySchema(),
		},
	}
}

func (r *serviceAccountResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (r *serviceAccountResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	shared.PlanManagedBy(ctx, r.data, &resp.Plan, &resp.Diagnostics)
}

func (r *serviceAccountResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan serviceAccountModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	slug := plan.Slug.ValueString()
	out, err := r.data.Client.ServiceAccounts.Create(ctx, &telescopev1.CreateServiceAccountRequest{ServiceAccount: &telescopev1.ServiceAccount{
		Slug:        slug,
		Description: plan.Description.ValueString(),
		Manager:     r.data.Label(),
	}})
	if err != nil {
		plainFields.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "create service account "+slug, err)
		return
	}
	if !plan.Active.ValueBool() {
		r.save(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
		active := false
		out, err = r.data.Client.ServiceAccounts.Update(ctx, &telescopev1.UpdateServiceAccountRequest{
			ServiceAccount: &telescopev1.ServiceAccount{Slug: slug, Active: &active, Etag: out.GetEtag(), Manager: r.data.Label()},
			UpdateMask:     &fieldmaskpb.FieldMask{Paths: []string{"active", "manager"}},
		})
		if err != nil {
			shared.AddError(&resp.Diagnostics, "disable service account "+slug, err)
			return
		}
	}
	r.save(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *serviceAccountResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state serviceAccountModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.data.Client.ServiceAccounts.Get(ctx, &telescopev1.GetServiceAccountRequest{Slug: state.Slug.ValueString()})
	if shared.Gone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read service account "+state.Slug.ValueString(), err)
		return
	}
	if !shared.SameObject(ctx, req.Private, "Service account "+out.GetSlug(), out.GetUid(), &resp.Diagnostics) {
		return
	}
	r.save(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *serviceAccountResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan serviceAccountModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	active := plan.Active.ValueBool()
	out, err := r.data.Client.ServiceAccounts.Update(ctx, &telescopev1.UpdateServiceAccountRequest{
		ServiceAccount: &telescopev1.ServiceAccount{
			Slug:        plan.Slug.ValueString(),
			Description: plan.Description.ValueString(),
			Active:      &active,
			Etag:        shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics),
			Manager:     r.data.Label(),
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"description", "active", "manager"}},
	})
	if err != nil {
		plainFields.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "update service account "+plan.Slug.ValueString(), err)
		return
	}
	r.save(ctx, out, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *serviceAccountResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state serviceAccountModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.data.Client.ServiceAccounts.Delete(ctx, &telescopev1.DeleteServiceAccountRequest{
		Slug:          state.Slug.ValueString(),
		Etag:          shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics),
		IgnoreManager: r.data.Owns(state.ManagedBy),
	})
	if err != nil && !shared.Gone(err) {
		shared.AddError(&resp.Diagnostics, "delete service account "+state.Slug.ValueString(), err)
	}
}

func (r *serviceAccountResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := shared.SplitID(req.ID, "slug")
	if err != nil {
		resp.Diagnostics.AddError("Wrong import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), parts[0])...)
}

func (r *serviceAccountResource) save(ctx context.Context, out *telescopev1.ServiceAccount, state shared.StateSetter, private shared.PrivateWriter, diags *diag.Diagnostics) {
	m := serviceAccountModel{
		ID:          types.StringValue(out.GetSlug()),
		Slug:        types.StringValue(out.GetSlug()),
		Description: types.StringValue(out.GetDescription()),
		Active:      types.BoolValue(out.Active == nil || out.GetActive()),
		ManagedBy:   shared.Manager(out.Manager),
	}
	diags.Append(state.Set(ctx, &m)...)
	shared.Remember(ctx, private, out.GetEtag(), out.GetUid(), diags)
}
