# Enable the container registry of the project
resource "epilayer_registry" "example" {
  # Destroying the registry deletes every image in it. Set this to false and
  # apply before destroying it.
  deletion_protection = true
}

# Log in with a personal access token or service user token on stdin, e.g.
#   echo "$EPILAYER_TOKEN" | docker login <login_server> -u token --password-stdin
# and push images to <repository_prefix>/<repository>:<tag>.
output "registry_login_server" {
  value = epilayer_registry.example.login_server
}

output "registry_repository_prefix" {
  value = epilayer_registry.example.repository_prefix
}
