package provider

import (
	"context"
	"strings"
	"time"

	"github.com/epilayer-public/epilayer-go"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type RegistryResourceModel struct {
	// Id The ID of the project the registry belongs to.
	Id types.String `tfsdk:"id"`

	// DeletionProtection Whether destroying the registry is refused.
	DeletionProtection types.Bool `tfsdk:"deletion_protection"`

	// State The registry state.
	State types.String `tfsdk:"state"`

	// LoginServer Host to log in to, e.g. with docker login.
	LoginServer types.String `tfsdk:"login_server"`

	// RepositoryPrefix Every repository of the project is `<repository_prefix>/<repository>`.
	RepositoryPrefix types.String `tfsdk:"repository_prefix"`

	// DockerLogin Command to log in with a personal access token or service user token.
	DockerLogin types.String `tfsdk:"docker_login"`

	// UsedBytes Bytes stored.
	UsedBytes types.Int64 `tfsdk:"used_bytes"`

	// LimitBytes The `registry-storage` quota in bytes.
	LimitBytes types.Int64 `tfsdk:"limit_bytes"`

	// UsageUpdatedAt When the usage was last measured.
	UsageUpdatedAt types.String `tfsdk:"usage_updated_at"`

	// CreatedAt When the registry was enabled.
	CreatedAt types.String `tfsdk:"created_at"`

	// Timeouts The resource timeouts
	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

func (data *RegistryResourceModel) PopulateFromClientResponse(ctx context.Context, registry *epilayer.Registry) (diag diag.Diagnostics) {
	// The prefix is `<login_server>/<project ID>`
	data.Id = types.StringValue(strings.TrimPrefix(registry.RepositoryPrefix, registry.LoginServer+"/"))
	data.State = types.StringValue(string(registry.State))
	data.LoginServer = types.StringValue(registry.LoginServer)
	data.RepositoryPrefix = types.StringValue(registry.RepositoryPrefix)
	data.DockerLogin = types.StringValue(registry.DockerLogin)
	data.UsedBytes = types.Int64PointerValue(registry.Usage.UsedBytes)
	data.LimitBytes = types.Int64PointerValue(registry.Usage.LimitBytes)
	data.UsageUpdatedAt = timeStringOrNull(registry.Usage.UpdatedAt)
	data.CreatedAt = timeStringOrNull(registry.CreatedAt)

	return
}

func timeStringOrNull(t *time.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Format(time.RFC3339))
}
