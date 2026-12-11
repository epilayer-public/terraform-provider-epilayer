package provider

import (
	"context"
	"net/http"

	"github.com/epilayer-public/epilayer-go"
	"github.com/epilayer-public/terraform-provider-epilayer/internal/defaultplanmodifier"
	"github.com/epilayer-public/terraform-provider-epilayer/internal/resourceenhancer"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces
var (
	_ resource.Resource                = &RegistryResource{}
	_ resource.ResourceWithConfigure   = &RegistryResource{}
	_ resource.ResourceWithImportState = &RegistryResource{}
)

func NewRegistryResource() resource.Resource {
	return &RegistryResource{}
}

// RegistryResource defines the resource implementation.
type RegistryResource struct {
	ResourceWithClient
	ResourceWithTimeout
}

func (r *RegistryResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_registry"
}

func (r *RegistryResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The container registry of the provider's project. A project has at most one registry: creating this resource enables it, " +
			"destroying it disables it and deletes every image in it, which cannot be undone. " +
			"Storage is billed and limited by the project's `registry-storage` quota.",

		Attributes: map[string]schema.Attribute{
			"id": resourceenhancer.Attribute(ctx, schema.StringAttribute{
				MarkdownDescription: "The ID of the project the registry belongs to.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			}),
			"deletion_protection": resourceenhancer.Attribute(ctx, schema.BoolAttribute{
				MarkdownDescription: "Whether Terraform refuses to destroy the registry. Destroying it deletes every image in it, " +
					"so set this to `false` and apply before destroying or replacing it.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.Bool{
					defaultplanmodifier.Bool(true),
				},
			}),
			"state": resourceenhancer.Attribute(ctx, schema.StringAttribute{
				MarkdownDescription: "The registry state, `ready` once it can be used.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			}),
			"login_server": resourceenhancer.Attribute(ctx, schema.StringAttribute{
				MarkdownDescription: "The host to log in to, e.g. with `docker login`.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			}),
			"repository_prefix": resourceenhancer.Attribute(ctx, schema.StringAttribute{
				MarkdownDescription: "The prefix of every repository of the project: images are `<repository_prefix>/<repository>:<tag>`.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			}),
			"docker_login": resourceenhancer.Attribute(ctx, schema.StringAttribute{
				MarkdownDescription: "The command to log in with a personal access token or service user token on stdin.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			}),
			"used_bytes": schema.Int64Attribute{
				MarkdownDescription: "The bytes stored, approximate and measured every minute. Null until first measured.",
				Computed:            true,
			},
			"limit_bytes": schema.Int64Attribute{
				MarkdownDescription: "The project's `registry-storage` quota in bytes (`-1` is unlimited). Null without a quota.",
				Computed:            true,
			},
			"usage_updated_at": schema.StringAttribute{
				MarkdownDescription: "The timestamp when the usage was last measured in RFC 3339.",
				Computed:            true,
			},
			"created_at": resourceenhancer.Attribute(ctx, schema.StringAttribute{
				MarkdownDescription: "The timestamp when the registry was enabled in RFC 3339.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			}),

			// Internal
			"timeouts": timeouts.AttributesAll(ctx),
		},
	}
}

// readRegistry returns the project's registry, or nil if it is not enabled.
func (r *RegistryResource) readRegistry(ctx context.Context, verb string) (*epilayer.Registry, diag.Diagnostics) {
	var diags diag.Diagnostics

	response, err := r.client.GetRegistryWithResponse(ctx)
	if err != nil {
		diags.AddError("Client Error", generateErrorMessage(verb, err))
		return nil, diags
	}

	if response.StatusCode() == http.StatusNotFound {
		return nil, diags
	}

	if response.JSON200 == nil {
		diags.AddError("Client Error", generateClientErrorMessage(verb, ErrorResponse{
			Body:         response.Body,
			HTTPResponse: response.HTTPResponse,
			Error:        response.JSONDefault,
		}))
		return nil, diags
	}

	return &response.JSON200.Registry, diags
}

func (r *RegistryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data RegistryResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ctx, cancel, diag := r.ContextWithTimeout(ctx, data.Timeouts.Create)
	if diag != nil {
		resp.Diagnostics.Append(diag...)
		return
	}
	defer cancel()

	response, err := r.client.EnableRegistryWithResponse(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", generateErrorMessage("enable registry", err))
		return
	}

	if response.JSON200 != nil {
		// Taking over a registry enabled elsewhere would let a destroy delete images Terraform never managed
		resp.Diagnostics.AddError("Registry Already Enabled",
			"The registry of this project is already enabled. Import it into the Terraform state with `terraform import` instead.")
		return
	}

	registryResponse := response.JSON201
	if registryResponse == nil {
		resp.Diagnostics.AddError("Client Error", generateClientErrorMessage("enable registry", ErrorResponse{
			Body:         response.Body,
			HTTPResponse: response.HTTPResponse,
			Error:        response.JSONDefault,
		}))
		return
	}

	resp.Diagnostics.Append(data.PopulateFromClientResponse(ctx, &registryResponse.Registry)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Trace(ctx, "enabled the registry")

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if registryResponse.Registry.State == epilayer.RegistryStateReady {
		return
	}

	for {
		err := r.client.PollingWait(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Polling Error", generateErrorMessage("polling registry", err))
			return
		}

		tflog.Trace(ctx, "polling the registry")

		registry, diags := r.readRegistry(ctx, "polling registry")
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		if registry == nil {
			resp.Diagnostics.AddError("Provisioning Error", "The registry was disabled while it was being enabled.")
			return
		}

		resp.Diagnostics.Append(data.PopulateFromClientResponse(ctx, registry)...)
		if resp.Diagnostics.HasError() {
			return
		}

		resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
		if resp.Diagnostics.HasError() {
			return
		}

		if registry.State == epilayer.RegistryStateReady {
			return
		}
		if registry.State == epilayer.RegistryStateDeleting {
			resp.Diagnostics.AddError("Provisioning Error", "The registry is being disabled.")
			return
		}
	}
}

func (r *RegistryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data RegistryResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ctx, cancel, diag := r.ContextWithTimeout(ctx, data.Timeouts.Read)
	if diag != nil {
		resp.Diagnostics.Append(diag...)
		return
	}
	defer cancel()

	registry, diags := r.readRegistry(ctx, "read registry")
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if registry == nil || registry.State == epilayer.RegistryStateDeleting {
		tflog.Trace(ctx, "the registry is not enabled, removing it from the state")
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(data.PopulateFromClientResponse(ctx, registry)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Trace(ctx, "read the registry")

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update only changes deletion_protection and the timeouts, which live in the
// Terraform state alone; it refreshes the computed attributes.
func (r *RegistryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data RegistryResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ctx, cancel, diag := r.ContextWithTimeout(ctx, data.Timeouts.Update)
	if diag != nil {
		resp.Diagnostics.Append(diag...)
		return
	}
	defer cancel()

	registry, diags := r.readRegistry(ctx, "update registry")
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if registry == nil {
		resp.Diagnostics.AddError("Client Error", "The registry of this project is no longer enabled.")
		return
	}

	resp.Diagnostics.Append(data.PopulateFromClientResponse(ctx, registry)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Trace(ctx, "updated the registry")

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *RegistryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data RegistryResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if data.DeletionProtection.IsNull() || data.DeletionProtection.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("deletion_protection"), "Deletion Protection Enabled",
			"Destroying the registry deletes every image in it, which cannot be undone, and deletion_protection is on. "+
				"Set deletion_protection = false and apply before destroying it. "+
				"If Terraform plans to replace the registry because it is tainted (enabling it failed or timed out), "+
				"run `terraform untaint` on it instead: a replace would delete every image too.")
		return
	}

	ctx, cancel, diag := r.ContextWithTimeout(ctx, data.Timeouts.Delete)
	if diag != nil {
		resp.Diagnostics.Append(diag...)
		return
	}
	defer cancel()

	response, err := r.client.DisableRegistryWithResponse(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", generateErrorMessage("disable registry", err))
		return
	}

	if response.StatusCode() != http.StatusNoContent && response.StatusCode() != http.StatusNotFound {
		resp.Diagnostics.AddError("Client Error", generateClientErrorMessage("disable registry", ErrorResponse{
			Body:         response.Body,
			HTTPResponse: response.HTTPResponse,
			Error:        response.JSONDefault,
		}))
		return
	}

	for {
		registry, diags := r.readRegistry(ctx, "polling registry")
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() || registry == nil {
			return
		}

		tflog.Trace(ctx, "polling the registry")

		err := r.client.PollingWait(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Polling Error", generateErrorMessage("polling registry", err))
			return
		}
	}
}

func (r *RegistryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("deletion_protection"), true)...)
}
