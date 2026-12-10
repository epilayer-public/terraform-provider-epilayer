# Create a private network for the Kubernetes cluster
resource "epilayer_private_network" "cluster_network" {
  name    = "k8s-network"
  cidr_v4 = "10.1.0.0/24"
}

# Create a Kubernetes cluster with a private network
resource "epilayer_kubernetes_cluster" "example" {
  name    = "my-k8s-cluster"
  network = epilayer_private_network.cluster_network.id
}

# Access cluster credentials via the data source
data "epilayer_kubernetes_cluster" "example" {
  id = epilayer_kubernetes_cluster.example.id
}

# Output the kubeconfig (mark as sensitive)
output "kubeconfig" {
  value     = data.epilayer_kubernetes_cluster.example.kubeconfig
  sensitive = true
}

# A cluster whose worker nodes pull images from the project's registry
# without imagePullSecrets, in every namespace
resource "epilayer_registry" "registry" {}

resource "epilayer_kubernetes_cluster" "pulls_from_registry" {
  name           = "my-k8s-cluster-with-registry"
  network        = epilayer_private_network.cluster_network.id
  registry_pulls = true
}

# Pods then use images such as "${epilayer_registry.registry.repository_prefix}/app:v1"
