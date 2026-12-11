package provider

import (
	"context"
	"time"

	"github.com/epilayer-public/epilayer-go"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/datasource/timeouts"
	resourcetimeouts "github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type KubernetesClusterResourceModel struct {
	CreatedAt types.String `tfsdk:"created_at"`

	// DeployCsi Whether the CSI driver is deployed to this cluster.
	DeployCsi types.Bool `tfsdk:"deploy_csi"`

	// ManageLoadBalancers Whether the cluster automatically provisions load balancers for Services of type LoadBalancer.
	ManageLoadBalancers types.Bool `tfsdk:"manage_load_balancers"`

	// Id The unique ID of the Kubernetes cluster.
	Id types.String `tfsdk:"id"`

	// Name The human-readable name for the Kubernetes cluster.
	Name types.String `tfsdk:"name"`

	// Network The network ID for the cluster.
	Network types.String `tfsdk:"network"`

	// RegistryPulls Whether worker nodes pull from the project's registry without imagePullSecrets.
	RegistryPulls types.Bool `tfsdk:"registry_pulls"`

	// Status The Kubernetes cluster status.
	Status types.String `tfsdk:"status"`

	UpdatedAt types.String `tfsdk:"updated_at"`

	// Timeouts The resource timeouts
	Timeouts resourcetimeouts.Value `tfsdk:"timeouts"`
}

func (data *KubernetesClusterResourceModel) PopulateFromClientResponse(ctx context.Context, cluster *epilayer.KubernetesCluster) (diag diag.Diagnostics) {
	data.CreatedAt = types.StringValue(cluster.CreatedAt.Format(time.RFC3339))
	if cluster.DeployCsi != nil {
		data.DeployCsi = types.BoolValue(*cluster.DeployCsi)
	} else {
		data.DeployCsi = types.BoolNull()
	}
	if cluster.ManageLoadBalancers != nil {
		data.ManageLoadBalancers = types.BoolValue(*cluster.ManageLoadBalancers)
	} else {
		data.ManageLoadBalancers = types.BoolNull()
	}
	data.Id = types.StringValue(cluster.Id)
	data.Name = types.StringValue(cluster.Name)
	data.RegistryPulls = registryPullsFromClientResponse(cluster)
	data.Status = types.StringValue(string(cluster.Status))
	data.UpdatedAt = types.StringValue(cluster.UpdatedAt.Format(time.RFC3339))

	if cluster.Network != nil {
		data.Network = types.StringValue(*cluster.Network)
	} else {
		data.Network = types.StringNull()
	}

	return
}

type KubernetesClusterDataSourceModel struct {
	// Id The unique ID of the Kubernetes cluster.
	Id types.String `tfsdk:"id"`

	// Name The human-readable name for the Kubernetes cluster.
	Name types.String `tfsdk:"name"`

	// Network The network ID for the cluster.
	Network types.String `tfsdk:"network"`

	// DeployCsi Whether the CSI driver is deployed to this cluster.
	DeployCsi types.Bool `tfsdk:"deploy_csi"`

	// ManageLoadBalancers Whether the cluster automatically provisions load balancers for Services of type LoadBalancer.
	ManageLoadBalancers types.Bool `tfsdk:"manage_load_balancers"`

	// RegistryPulls Whether worker nodes pull from the project's registry without imagePullSecrets.
	RegistryPulls types.Bool `tfsdk:"registry_pulls"`

	// Status The Kubernetes cluster status.
	Status types.String `tfsdk:"status"`

	CreatedAt types.String `tfsdk:"created_at"`
	UpdatedAt types.String `tfsdk:"updated_at"`

	// Kubeconfig The kubeconfig for accessing the Kubernetes cluster.
	Kubeconfig types.String `tfsdk:"kubeconfig"`

	// JoinCommand The join command for worker nodes to join the cluster.
	JoinCommand types.String `tfsdk:"join_command"`

	// Timeouts The data source timeouts
	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

func (data *KubernetesClusterDataSourceModel) PopulateFromClientResponse(ctx context.Context, cluster *epilayer.KubernetesCluster) (diag diag.Diagnostics) {
	data.CreatedAt = types.StringValue(cluster.CreatedAt.Format(time.RFC3339))
	if cluster.DeployCsi != nil {
		data.DeployCsi = types.BoolValue(*cluster.DeployCsi)
	} else {
		data.DeployCsi = types.BoolNull()
	}
	if cluster.ManageLoadBalancers != nil {
		data.ManageLoadBalancers = types.BoolValue(*cluster.ManageLoadBalancers)
	} else {
		data.ManageLoadBalancers = types.BoolNull()
	}
	data.Id = types.StringValue(cluster.Id)
	data.Name = types.StringValue(cluster.Name)
	data.RegistryPulls = registryPullsFromClientResponse(cluster)
	data.Status = types.StringValue(string(cluster.Status))
	data.UpdatedAt = types.StringValue(cluster.UpdatedAt.Format(time.RFC3339))

	if cluster.Network != nil {
		data.Network = types.StringValue(*cluster.Network)
	} else {
		data.Network = types.StringNull()
	}

	return
}

// registryPullsFromClientResponse reads registry_pulls, which the API leaves out
// when it is off and the project has no access to the registry.
func registryPullsFromClientResponse(cluster *epilayer.KubernetesCluster) types.Bool {
	return types.BoolValue(cluster.RegistryPulls != nil && *cluster.RegistryPulls)
}

// registryPullsApplied tells whether the API switched registry pulls on when
// planned: it ignores the field for projects without access to the registry.
func registryPullsApplied(planned, applied types.Bool) bool {
	return !planned.ValueBool() || applied.ValueBool()
}

const (
	registryPullsDescription = "Whether worker nodes pull images from the project's container registry (`<repository_prefix>/...` of `epilayer_registry`) without imagePullSecrets, in every namespace. " +
		"Switching it on applies only to worker nodes created afterwards: replace existing worker nodes (e.g. with a new node pool) to apply it to them. " +
		"Switching it off stops these pulls on every worker node at once. Has no effect until the project's registry is enabled."
	registryPullsNotAppliedMessage = "The API did not switch registry_pulls on: the container registry is not available for this project yet. " +
		"If this happened while creating the cluster, Terraform marked it tainted and would replace it on the next apply: " +
		"remove registry_pulls or set it to false, and run `terraform untaint` on the cluster to keep it."
	registryPullsDataSourceDescription = "Whether worker nodes pull images from the project's container registry without imagePullSecrets."
)

func (data *KubernetesClusterDataSourceModel) PopulateCredentialsFromClientResponse(ctx context.Context, creds *epilayer.K8sClusterCredentialsResponse) (diag diag.Diagnostics) {
	data.Kubeconfig = types.StringValue(creds.Kubeconfig)

	if creds.JoinCommand != nil {
		data.JoinCommand = types.StringValue(*creds.JoinCommand)
	} else {
		data.JoinCommand = types.StringNull()
	}

	return
}
