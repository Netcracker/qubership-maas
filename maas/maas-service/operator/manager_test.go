package operator

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/netcracker/qubership-core-lib-go/v3/configloader"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/rest"
)

func initConfig(t *testing.T) {
	t.Helper()
	configloader.InitWithSourcesArray(configloader.BasePropertySources(configloader.YamlPropertySourceParams{
		ConfigFilePath: "../application.yaml",
	}))
}

func TestEnabledFollowsOperatorEnabledSetting(t *testing.T) {
	initConfig(t)
	assert.False(t, Enabled(), "the operator is disabled by default")

	t.Setenv("OPERATOR_ENABLED", "true")
	initConfig(t)
	assert.True(t, Enabled())
}

func TestStartRequiresCloudNamespace(t *testing.T) {
	t.Setenv("CLOUD_NAMESPACE", "")

	err := Start(context.Background(), &stubTenantService{})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "CLOUD_NAMESPACE")
}

func TestStartFailsWithoutKubernetesConfig(t *testing.T) {
	t.Setenv("CLOUD_NAMESPACE", "maas")
	t.Setenv("KUBECONFIG", t.TempDir()+"/missing")
	t.Setenv("KUBERNETES_SERVICE_HOST", "")

	err := Start(context.Background(), &stubTenantService{})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "Kubernetes config")
}

// fakeDiscovery answers the discovery requests the manager makes at start-up,
// so the MaaSTenant resource is known without a real API server.
func fakeDiscovery(t *testing.T) *httptest.Server {
	t.Helper()
	responses := map[string]string{
		"/api":    `{"kind":"APIVersions","versions":["v1"]}`,
		"/api/v1": `{"kind":"APIResourceList","groupVersion":"v1","resources":[]}`,
		"/apis": `{"kind":"APIGroupList","apiVersion":"v1","groups":[{"name":"maas.netcracker.com",` +
			`"versions":[{"groupVersion":"maas.netcracker.com/v1","version":"v1"}],` +
			`"preferredVersion":{"groupVersion":"maas.netcracker.com/v1","version":"v1"}}]}`,
		"/apis/maas.netcracker.com/v1": `{"kind":"APIResourceList","groupVersion":"maas.netcracker.com/v1",` +
			`"resources":[{"name":"maastenants","singularName":"maastenant","namespaced":true,"kind":"MaaSTenant",` +
			`"verbs":["get","list","watch"]}]}`,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := responses[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestStartRegistersTheMaaSTenantController(t *testing.T) {
	server := fakeDiscovery(t)
	ctx, cancel := context.WithCancel(context.Background())
	// Cancelled before start: the manager's background run ends at once.
	cancel()

	err := start(ctx, &rest.Config{Host: server.URL}, "maas", &stubTenantService{})

	require.NoError(t, err)
}

func TestNewManagerFailsWhenApiServerIsUnreachable(t *testing.T) {
	_, err := newManager(&rest.Config{Host: "http://127.0.0.1:1"}, "maas")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "operator manager")
}
