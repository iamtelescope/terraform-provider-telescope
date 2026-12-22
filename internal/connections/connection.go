package connections

import (
	"context"
	"math"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/objectvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/shared"
)

type connectionResource struct {
	data *shared.Data
}

var (
	_ resource.ResourceWithConfigure        = (*connectionResource)(nil)
	_ resource.ResourceWithImportState      = (*connectionResource)(nil)
	_ resource.ResourceWithModifyPlan       = (*connectionResource)(nil)
	_ resource.ResourceWithConfigValidators = (*connectionResource)(nil)
)

func NewConnectionResource() resource.Resource {
	return &connectionResource{}
}

func (r *connectionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_connection"
}

func optionalString(description string, validators ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:            true,
		Computed:            true,
		Default:             stringdefault.StaticString(""),
		MarkdownDescription: description,
		Validators:          validators,
	}
}

func writeOnly(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:            true,
		Sensitive:           true,
		WriteOnly:           true,
		MarkdownDescription: description + " Write-only: Terraform never keeps it in the state. An empty string clears the secret in Telescope; leaving the attribute out keeps what Telescope has.",
	}
}

func replaceOnKindChange() planmodifier.Object {
	return objectplanmodifier.RequiresReplaceIf(func(_ context.Context, req planmodifier.ObjectRequest, resp *objectplanmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace = req.StateValue.IsNull() != req.PlanValue.IsNull()
	}, "A change of the kind of the connection makes a new connection.", "A change of the kind of the connection makes a new connection.")
}

func serverSchema(product, port string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional:            true,
		MarkdownDescription: "A " + product + " connection. A change of the kind makes a new connection.",
		PlanModifiers:       []planmodifier.Object{replaceOnKindChange()},
		Attributes: map[string]schema.Attribute{
			"host": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The host name or address of the server.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"port": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: port,
				Validators:          []validator.Int64{int64validator.Between(1, 65535)},
			},
			"user": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The user Telescope connects as.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"ssl": schema.BoolAttribute{
				Required:            true,
				MarkdownDescription: "Connect over TLS.",
			},
			"verify": schema.BoolAttribute{
				Required:            true,
				MarkdownDescription: "Check the certificate of the server.",
			},
			"ca_cert":            optionalString("The CA certificate (PEM) that the certificate of the server must chain to."),
			"client_cert":        optionalString("The client certificate (PEM)."),
			"server_host_name":   optionalString("The name to check in the certificate of the server, when it differs from `host`."),
			"password_wo":        writeOnly("The password of `user`."),
			"client_cert_key_wo": writeOnly("The key (PEM) of `client_cert`."),
		},
	}
}

func (r *connectionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	branches := func(self string) []validator.Object {
		var others []path.Expression
		for _, b := range []string{branchCredentials, branchKubeconfig, branchInCluster} {
			if b != self {
				others = append(others, path.MatchRelative().AtParent().AtName(b))
			}
		}
		return []validator.Object{objectvalidator.ExactlyOneOf(others...)}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A connection to a ClickHouse, StarRocks, Docker or Kubernetes data source. Exactly one kind attribute is set. Secrets are write-only (`*_wo`): Terraform sends them and never keeps them in the state. Increase `secrets_wo_version` to send them again after a change in the configuration; a change of a secret made outside Terraform is seen on its own.",
		Attributes: map[string]schema.Attribute{
			"id": shared.IDSchema("The slug, the import ID."),
			"slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The address of the connection. A change makes a new connection.",
				Validators:          shared.SlugValidators(),
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The name people see.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1), shared.Trimmed()},
			},
			"description":  optionalString("What the connection is for.", shared.Trimmed()),
			kindClickHouse: serverSchema("ClickHouse", "The HTTP port of the server: usually `8443` with `ssl` and `8123` without. The native port (`9000`, `9440`) does not work."),
			kindStarRocks:  serverSchema("StarRocks", "The MySQL port of the frontend (FE), usually `9030`."),
			kindDocker: schema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "A Docker connection. A change of the kind makes a new connection.",
				PlanModifiers:       []planmodifier.Object{replaceOnKindChange()},
				Attributes: map[string]schema.Attribute{
					"address": schema.StringAttribute{
						Required:            true,
						MarkdownDescription: "The address of the Docker daemon, for example `unix:///var/run/docker.sock`.",
						Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
					},
				},
			},
			kindKubernetes: schema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "A Kubernetes connection. Exactly one of `credentials`, `kubeconfig` and `in_cluster` is set; a change between them is made in place. A change of the kind makes a new connection.",
				PlanModifiers:       []planmodifier.Object{replaceOnKindChange()},
				Attributes: map[string]schema.Attribute{
					"max_concurrent_requests": schema.Int64Attribute{
						Optional:            true,
						MarkdownDescription: "The most requests Telescope sends to the cluster at one time. Not set: the server default.",
						Validators:          []validator.Int64{int64validator.Between(1, math.MaxInt32)},
					},
					branchCredentials: schema.SingleNestedAttribute{
						Optional:            true,
						MarkdownDescription: "The address and the credentials of one cluster. Use a token, or a client certificate with its key.",
						Validators:          branches(branchCredentials),
						Attributes: map[string]schema.Attribute{
							"server": schema.StringAttribute{
								Required:            true,
								MarkdownDescription: "The `https://` address of the API server.",
								Validators:          []validator.String{stringvalidator.RegexMatches(httpsPattern, "must start with https://")},
							},
							"ca_data":            optionalString("The CA certificate (PEM) of the cluster."),
							"tls_server_name":    optionalString("The name to check in the certificate of the API server."),
							"client_cert_data":   optionalString("The client certificate (PEM)."),
							"token_wo":           writeOnly("The bearer token."),
							"client_key_data_wo": writeOnly("The key (PEM) of `client_cert_data`."),
						},
					},
					branchKubeconfig: schema.SingleNestedAttribute{
						Optional:            true,
						MarkdownDescription: "A kubeconfig: a file on the server (`path`, which the server config must allow) or its content (`content_wo`). Exactly one of them is set.",
						Validators:          branches(branchKubeconfig),
						Attributes: map[string]schema.Attribute{
							"path": optionalString("The path of a kubeconfig file on the Telescope server.",
								stringvalidator.ExactlyOneOf(path.MatchRelative().AtParent().AtName("content_wo"))),
							"context_filter": optionalString("A FlyQL filter that selects the contexts of the kubeconfig."),
							"content_wo":     writeOnly("The content of the kubeconfig."),
						},
					},
					branchInCluster: schema.SingleNestedAttribute{
						Optional:            true,
						MarkdownDescription: "The cluster Telescope runs in, with its service account: `in_cluster = {}`.",
						Validators:          branches(branchInCluster),
						Attributes:          map[string]schema.Attribute{},
					},
				},
			},
			"secrets_wo_version": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Change it to send every secret of the configuration again, for example after a new password. Terraform cannot see a change of a write-only value on its own.",
			},
			"secret_revisions": schema.MapAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "The revision of each secret stored in Telescope, as last read. It changes each time a secret gets a new value.",
			},
			"applied_secret_revisions": schema.MapAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "The revision of each secret after the last apply. When it differs from `secret_revisions`, the secret was changed outside Terraform, and the next apply sends the value of the configuration again.",
			},
			shared.ManagedByAttribute: shared.ManagedBySchema(),
		},
	}
}

func (r *connectionResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	var kinds []path.Expression
	for _, k := range []string{kindClickHouse, kindStarRocks, kindDocker, kindKubernetes} {
		kinds = append(kinds, path.MatchRoot(k))
	}
	return []resource.ConfigValidator{resourcevalidator.ExactlyOneOf(kinds...)}
}

func (r *connectionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = shared.Configured(req.ProviderData, &resp.Diagnostics)
}

func (r *connectionResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	shared.PlanManagedBy(ctx, r.data, &resp.Plan, &resp.Diagnostics)
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return
	}
	var state, plan, config connectionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if replaced(state, plan) {
		return
	}
	f := factsOf(ctx, state, plan, config, &resp.Diagnostics)
	p := planSecrets(f)
	addMissing(&resp.Diagnostics, plan.Slug.ValueString(), f.after, p.missing)
	for _, k := range p.drifted {
		resp.Diagnostics.AddAttributeWarning(secretAttribute(f.after, k), "Secret changed outside Terraform",
			"The secret "+k+" of connection "+plan.Slug.ValueString()+" got a new value in Telescope after the last apply. Apply sends the value of the configuration again.")
	}
	seen, applied := types.MapUnknown(types.StringType), types.MapUnknown(types.StringType)
	if !p.touches {
		seen, applied = state.SecretRevisions, state.AppliedSecretRevisions
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("secret_revisions"), seen)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("applied_secret_revisions"), applied)...)
}

func replaced(state, plan connectionModel) bool {
	if !plan.Slug.Equal(state.Slug) {
		return true
	}
	for _, k := range [][2]types.Object{
		{state.ClickHouse, plan.ClickHouse},
		{state.StarRocks, plan.StarRocks},
		{state.Docker, plan.Docker},
		{state.Kubernetes, plan.Kubernetes},
	} {
		if k[0].IsNull() != k[1].IsNull() {
			return true
		}
	}
	return false
}

func addMissing(diags *diag.Diagnostics, slug string, s shape, missing []string) {
	for _, k := range missing {
		a := secretAttribute(s, k)
		diags.AddAttributeError(a, "Secret needed",
			"The destination of connection "+slug+" changes, and Telescope never sends a stored secret to a new destination. Set "+a.String()+" in the configuration, or an empty string to clear the secret.")
	}
}

func (r *connectionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config connectionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	secrets := configSecrets(ctx, config, &resp.Diagnostics)
	send := createSecrets(shapeOf(ctx, plan, &resp.Diagnostics), secrets)
	in := plan.toProto(ctx, secretValues(send, secrets), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	in.Manager = r.data.Label()
	out, err := r.data.Client.Connections.Create(ctx, &telescopev1.CreateConnectionRequest{Connection: in})
	if err != nil {
		fieldNames.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "create connection "+plan.Slug.ValueString(), err)
		return
	}
	r.save(ctx, out, plan.SecretsWOVersion, nil, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *connectionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state connectionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.data.Client.Connections.Get(ctx, &telescopev1.GetConnectionRequest{Slug: state.Slug.ValueString()})
	if shared.Gone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		shared.AddError(&resp.Diagnostics, "read connection "+state.Slug.ValueString(), err)
		return
	}
	if !shared.SameObject(ctx, req.Private, "Connection "+out.GetSlug(), out.GetUid(), &resp.Diagnostics) {
		return
	}
	var applied map[string]string
	if !state.AppliedSecretRevisions.IsNull() && !state.AppliedSecretRevisions.IsUnknown() {
		applied = mapOf(ctx, state.AppliedSecretRevisions, &resp.Diagnostics)
	}
	r.save(ctx, out, state.SecretsWOVersion, applied, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *connectionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan, config connectionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	f := factsOf(ctx, state, plan, config, &resp.Diagnostics)
	p := planSecrets(f)
	addMissing(&resp.Diagnostics, plan.Slug.ValueString(), f.after, p.missing)
	in := plan.toProto(ctx, secretValues(p.send, f.config), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	in.Manager = r.data.Label()
	in.Etag = shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics)
	out, err := r.data.Client.Connections.Update(ctx, &telescopev1.UpdateConnectionRequest{
		Connection: in,
		UpdateMask: &fieldmaskpb.FieldMask{Paths: updatePaths(f.after, p.send)},
	})
	if err != nil {
		fieldNames.AddError(ctx, &resp.Diagnostics, req.Plan.Schema, "update connection "+plan.Slug.ValueString(), err)
		return
	}
	var applied map[string]string
	if !plan.AppliedSecretRevisions.IsUnknown() {
		applied = mapOf(ctx, plan.AppliedSecretRevisions, &resp.Diagnostics)
	}
	r.save(ctx, out, plan.SecretsWOVersion, applied, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *connectionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state connectionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.data.Client.Connections.Delete(ctx, &telescopev1.DeleteConnectionRequest{
		Slug:          state.Slug.ValueString(),
		Etag:          shared.GetPrivate(ctx, req.Private, shared.KeyEtag, &resp.Diagnostics),
		IgnoreManager: r.data.Owns(state.ManagedBy),
	})
	if err != nil && !shared.Gone(err) {
		shared.AddError(&resp.Diagnostics, "delete connection "+state.Slug.ValueString(), err)
	}
}

func (r *connectionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := shared.SplitID(req.ID, "slug")
	if err != nil {
		resp.Diagnostics.AddError("Wrong import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), parts[0])...)
}

func (r *connectionResource) save(ctx context.Context, out *telescopev1.Connection, version types.Int64, applied map[string]string, state shared.StateSetter, private shared.PrivateWriter, diags *diag.Diagnostics) {
	m := fromProto(ctx, out, diags)
	seen := revisionsOf(out)
	if applied == nil {
		applied = seen
	}
	m.SecretsWOVersion = version
	m.SecretRevisions = revisionMap(ctx, seen, diags)
	m.AppliedSecretRevisions = revisionMap(ctx, applied, diags)
	m.ManagedBy = shared.Manager(out.Manager)
	diags.Append(state.Set(ctx, &m)...)
	shared.Remember(ctx, private, out.GetEtag(), out.GetUid(), diags)
}

var httpsPattern = regexp.MustCompile(`^https://`)
