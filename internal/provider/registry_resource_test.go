package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

const fakeProjectID = "c0ffee00-0000-4000-8000-000000000001"

// fakeAPI is an in-memory stand-in for the parts of the public API that the
// registry and Kubernetes cluster resources use.
type fakeAPI struct {
	mu sync.Mutex

	// registryState is "" while the registry is not enabled
	registryState string
	// registryPullsAvailable is false for a project without access to the
	// registry: the API then ignores registry_pulls and leaves it out of reads
	registryPullsAvailable bool

	// settledStatus, when set, makes a new cluster start as "creating" and
	// switch to this status on its first read
	settledStatus string

	clusters map[string]map[string]any
	// requests records "<method> <path> <body>" of every request that changes something
	requests []string
}

func newFakeAPI(t *testing.T, registryPullsAvailable bool) (*fakeAPI, string) {
	api := &fakeAPI{registryPullsAvailable: registryPullsAvailable, clusters: map[string]map[string]any{}}
	server := httptest.NewServer(http.HandlerFunc(api.serve))
	t.Cleanup(server.Close)
	return api, fmt.Sprintf(`
provider "epilayer" {
  endpoint         = %q
  token            = "test"
  polling_interval = "10ms"
}
`, server.URL)
}

func (api *fakeAPI) writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (api *fakeAPI) registry() map[string]any {
	return map[string]any{
		"state":             api.registryState,
		"login_server":      "cr.example.test",
		"repository_prefix": "cr.example.test/" + fakeProjectID,
		"docker_login":      "docker login cr.example.test -u token --password-stdin",
		"usage": map[string]any{
			"used_bytes":  1024,
			"limit_bytes": 10737418240,
			"updated_at":  "2026-12-01T10:00:00Z",
		},
		"created_at": "2026-12-01T09:00:00Z",
	}
}

func (api *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	api.mu.Lock()
	defer api.mu.Unlock()

	var body map[string]any
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if r.Method != http.MethodGet {
		raw, _ := json.Marshal(body)
		api.requests = append(api.requests, fmt.Sprintf("%s %s %s", r.Method, r.URL.Path, raw))
	}

	switch {
	case r.URL.Path == "/registry":
		api.serveRegistry(w, r)
	case r.URL.Path == "/kubernetes-clusters" && r.Method == http.MethodPost:
		id := fmt.Sprintf("cluster-%d", len(api.clusters)+1)
		cluster := map[string]any{
			"id":         id,
			"name":       body["name"],
			"network":    body["network"],
			"status":     "active",
			"deploy_csi": false,
			// The API always returns both
			"manage_load_balancers": true,
			"created_at":            "2026-12-01T09:00:00Z",
			"updated_at":            "2026-12-01T09:00:00Z",
		}
		if api.settledStatus != "" {
			cluster["status"] = "creating"
		}
		cluster["registry_pulls"] = api.registryPullsAvailable && body["registry_pulls"] == true
		api.clusters[id] = cluster
		api.writeJSON(w, http.StatusCreated, map[string]any{"cluster": api.publicCluster(cluster)})
	case strings.HasPrefix(r.URL.Path, "/kubernetes-clusters/"):
		cluster, ok := api.clusters[strings.TrimPrefix(r.URL.Path, "/kubernetes-clusters/")]
		if !ok {
			api.writeJSON(w, http.StatusNotFound, map[string]any{"code": "not_found", "message": "not found"})
			return
		}
		switch r.Method {
		case http.MethodGet:
			if cluster["status"] == "creating" {
				cluster["status"] = api.settledStatus
			}
		case http.MethodPut:
			if pulls, ok := body["registry_pulls"].(bool); ok && (api.registryPullsAvailable || !pulls) {
				cluster["registry_pulls"] = pulls
			}
		case http.MethodDelete:
			delete(api.clusters, cluster["id"].(string))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		api.writeJSON(w, http.StatusOK, map[string]any{"cluster": api.publicCluster(cluster)})
	default:
		w.WriteHeader(http.StatusNotImplemented)
	}
}

func (api *fakeAPI) publicCluster(cluster map[string]any) map[string]any {
	public := map[string]any{}
	for k, v := range cluster {
		public[k] = v
	}
	if !api.registryPullsAvailable && cluster["registry_pulls"] == false {
		delete(public, "registry_pulls")
	}
	return public
}

func (api *fakeAPI) serveRegistry(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		if api.registryState == "" {
			api.writeJSON(w, http.StatusNotFound, map[string]any{"code": "not_found", "message": "not found"})
			return
		}
		reg := api.registry()
		// The registry becomes ready after one poll
		api.registryState = "ready"
		api.writeJSON(w, http.StatusOK, map[string]any{"registry": reg})
	case http.MethodPut:
		status := http.StatusOK
		if api.registryState == "" {
			api.registryState = "provisioning"
			status = http.StatusCreated
		}
		api.writeJSON(w, status, map[string]any{"registry": api.registry()})
	case http.MethodDelete:
		api.registryState = ""
		w.WriteHeader(http.StatusNoContent)
	}
}

func (api *fakeAPI) changes() []string {
	api.mu.Lock()
	defer api.mu.Unlock()
	return append([]string(nil), api.requests...)
}

func testRegistryConfig(provider string, deletionProtection *bool) string {
	attr := ""
	if deletionProtection != nil {
		attr = fmt.Sprintf("deletion_protection = %t", *deletionProtection)
	}
	return provider + fmt.Sprintf(`
resource "epilayer_registry" "test" {
  %s
}
`, attr)
}

func TestRegistryResource(t *testing.T) {
	api, provider := newFakeAPI(t, true)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testRegistryConfig(provider, nil),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("epilayer_registry.test", "id", fakeProjectID),
					resource.TestCheckResourceAttr("epilayer_registry.test", "state", "ready"),
					resource.TestCheckResourceAttr("epilayer_registry.test", "deletion_protection", "true"),
					resource.TestCheckResourceAttr("epilayer_registry.test", "login_server", "cr.example.test"),
					resource.TestCheckResourceAttr("epilayer_registry.test", "repository_prefix", "cr.example.test/"+fakeProjectID),
					resource.TestCheckResourceAttr("epilayer_registry.test", "used_bytes", "1024"),
					resource.TestCheckResourceAttr("epilayer_registry.test", "limit_bytes", "10737418240"),
					resource.TestCheckResourceAttr("epilayer_registry.test", "usage_updated_at", "2026-12-01T10:00:00Z"),
					resource.TestCheckResourceAttr("epilayer_registry.test", "created_at", "2026-12-01T09:00:00Z"),
				),
			},
			{
				ResourceName:      "epilayer_registry.test",
				ImportState:       true,
				ImportStateId:     fakeProjectID,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"timeouts",
				},
			},
			// Destroying is refused while deletion_protection is on
			{
				Config:      provider,
				ExpectError: regexp.MustCompile(`(?s)Deletion Protection Enabled.*terraform untaint`),
			},
			{
				Config: testRegistryConfig(provider, pointer(false)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("epilayer_registry.test", "deletion_protection", "false"),
				),
			},
		},
		CheckDestroy: func(*terraform.State) error {
			api.mu.Lock()
			defer api.mu.Unlock()
			if api.registryState != "" {
				return fmt.Errorf("registry still enabled")
			}
			return nil
		},
	})
}

func TestRegistryResourceRefusesToAdoptAnEnabledRegistry(t *testing.T) {
	api, provider := newFakeAPI(t, true)
	api.registryState = "ready"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testRegistryConfig(provider, nil),
				ExpectError: regexp.MustCompile(`Registry Already Enabled`),
			},
		},
	})
}

func TestRegistryResourceRemovedWhenDisabledElsewhere(t *testing.T) {
	api, provider := newFakeAPI(t, true)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testRegistryConfig(provider, pointer(false)),
			},
			{
				PreConfig: func() {
					api.mu.Lock()
					api.registryState = ""
					api.mu.Unlock()
				},
				Config:             testRegistryConfig(provider, pointer(false)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func testClusterConfig(provider, registryPulls string) string {
	return provider + fmt.Sprintf(`
resource "epilayer_kubernetes_cluster" "test" {
  name    = "test"
  network = "network-1"
  %s
}
`, registryPulls)
}

func TestKubernetesClusterRegistryPulls(t *testing.T) {
	api, provider := newFakeAPI(t, true)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testClusterConfig(provider, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("epilayer_kubernetes_cluster.test", "registry_pulls", "false"),
					func(*terraform.State) error {
						// Left out when off, so API versions without the field accept the request
						if c := api.changes(); len(c) != 1 || strings.Contains(c[0], "registry_pulls") {
							return fmt.Errorf("unexpected requests %v", c)
						}
						return nil
					},
				),
			},
			{
				Config: testClusterConfig(provider, "registry_pulls = true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("epilayer_kubernetes_cluster.test", "registry_pulls", "true"),
					func(*terraform.State) error {
						c := api.changes()
						if len(c) != 2 || !strings.HasPrefix(c[1], "PUT /kubernetes-clusters/cluster-1 ") || !strings.Contains(c[1], `"registry_pulls":true`) {
							return fmt.Errorf("unexpected requests %v", c)
						}
						return nil
					},
				),
			},
			{
				ResourceName:            "epilayer_kubernetes_cluster.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"timeouts"},
			},
			{
				Config: testClusterConfig(provider, "registry_pulls = false"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("epilayer_kubernetes_cluster.test", "registry_pulls", "false"),
				),
			},
		},
	})
}

func TestKubernetesClusterRegistryPullsOnCreate(t *testing.T) {
	_, provider := newFakeAPI(t, true)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testClusterConfig(provider, "registry_pulls = true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("epilayer_kubernetes_cluster.test", "registry_pulls", "true"),
				),
			},
		},
	})
}

func TestKubernetesClusterRegistryPullsUnavailableOnCreate(t *testing.T) {
	_, provider := newFakeAPI(t, false)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testClusterConfig(provider, "registry_pulls = true"),
				ExpectError: regexp.MustCompile(`(?s)Registry Pulls Not Switched On.*terraform untaint`),
			},
		},
	})
}

func TestKubernetesClusterNetworkChangeReplaces(t *testing.T) {
	_, provider := newFakeAPI(t, true)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testClusterConfig(provider, ""),
			},
			{
				Config: strings.Replace(testClusterConfig(provider, ""), "network-1", "network-2", 1),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("epilayer_kubernetes_cluster.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.TestCheckResourceAttr("epilayer_kubernetes_cluster.test", "network", "network-2"),
			},
			{
				// Leaving network out keeps the cluster: a replacement would delete it and fail to create one
				Config: strings.Replace(testClusterConfig(provider, ""), `network = "network-1"`, "", 1),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("epilayer_kubernetes_cluster.test", plancheck.ResourceActionNoop),
					},
				},
				Check: resource.TestCheckResourceAttr("epilayer_kubernetes_cluster.test", "network", "network-2"),
			},
		},
	})
}

func TestKubernetesClusterUpdatePlansStatusUnknown(t *testing.T) {
	_, provider := newFakeAPI(t, true)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testClusterConfig(provider, ""),
			},
			{
				Config: testClusterConfig(provider, "registry_pulls = true"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("epilayer_kubernetes_cluster.test", plancheck.ResourceActionUpdate),
						plancheck.ExpectUnknownValue("epilayer_kubernetes_cluster.test", tfjsonpath.New("status")),
					},
				},
			},
		},
	})
}

func TestKubernetesClusterRegistryPullsUnavailableOnCreateWaitsForCluster(t *testing.T) {
	api, provider := newFakeAPI(t, false)
	api.settledStatus = "error"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testClusterConfig(provider, "registry_pulls = true"),
				ExpectError: regexp.MustCompile(`(?s)Provisioning Error.*Registry Pulls Not Switched On`),
			},
		},
	})
}

func TestKubernetesClusterRegistryPullsUnavailable(t *testing.T) {
	_, provider := newFakeAPI(t, false)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testClusterConfig(provider, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("epilayer_kubernetes_cluster.test", "registry_pulls", "false"),
				),
			},
			{
				Config:      testClusterConfig(provider, "registry_pulls = true"),
				ExpectError: regexp.MustCompile(`Registry Pulls Not Switched On`),
			},
		},
	})
}

// Acceptance tests against the real API. The project needs access to the
// registry, and must not have it enabled yet.

func TestAccRegistryResource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testRegistryConfig(providerConfig, nil),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("epilayer_registry.test", "state", "ready"),
					resource.TestCheckResourceAttr("epilayer_registry.test", "deletion_protection", "true"),
					resource.TestCheckResourceAttrSet("epilayer_registry.test", "login_server"),
					resource.TestCheckResourceAttrSet("epilayer_registry.test", "repository_prefix"),
				),
			},
			{
				ResourceName: "epilayer_registry.test",
				ImportState:  true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources["epilayer_registry.test"].Primary.ID, nil
				},
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					// Usage is measured every minute
					"used_bytes", "limit_bytes", "usage_updated_at", "timeouts",
				},
			},
			{
				Config: testRegistryConfig(providerConfig, pointer(false)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("epilayer_registry.test", "deletion_protection", "false"),
				),
			},
		},
	})
}

func TestAccKubernetesClusterRegistryPulls(t *testing.T) {
	config := func(registryPulls bool) string {
		return providerConfig + fmt.Sprintf(`
resource "epilayer_private_network" "test" {
  name    = "tf-acc-registry-pulls"
  cidr_v4 = "10.1.0.0/24"
}

resource "epilayer_kubernetes_cluster" "test" {
  name           = "tf-acc-registry-pulls"
  network        = epilayer_private_network.test.id
  registry_pulls = %t

  timeouts = {
    create = "%s"
  }
}
`, registryPulls, 30*time.Minute)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(true),
				Check:  resource.TestCheckResourceAttr("epilayer_kubernetes_cluster.test", "registry_pulls", "true"),
			},
			{
				Config: config(false),
				Check:  resource.TestCheckResourceAttr("epilayer_kubernetes_cluster.test", "registry_pulls", "false"),
			},
		},
	})
}
