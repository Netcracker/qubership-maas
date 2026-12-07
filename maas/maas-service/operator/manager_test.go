package operator

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/golang/mock/gomock"
	"github.com/netcracker/qubership-core-lib-go/v3/configloader"
	"github.com/netcracker/qubership-maas/controller"
	"github.com/netcracker/qubership-maas/model"
	maasv1 "github.com/netcracker/qubership-maas/operator/api/v1"
	mock_instance "github.com/netcracker/qubership-maas/service/instance/mock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"strings"
)

func TestManagerOptionsLeaderOnly(t *testing.T) {
	opts := ManagerOptions("maas-core")
	assert.True(t, opts.LeaderElection)
	assert.Equal(t, "maas-operator-leader", opts.LeaderElectionID)
	assert.Equal(t, "maas-core", opts.LeaderElectionNamespace)
	assert.Equal(t, "0", opts.Metrics.BindAddress)
	assert.Nil(t, opts.Cache.DefaultNamespaces, "watch stays cluster-wide")

	require.Len(t, opts.Cache.ByObject, 2)
	for obj, byObject := range opts.Cache.ByObject {
		require.NotNil(t, byObject.Field, "%T", obj)
		assert.Equal(t, "spec.operatorNamespace=maas-core", byObject.Field.String(), "%T", obj)
	}
	require.NotNil(t, opts.Client.Cache)
	require.Len(t, opts.Client.Cache.DisableFor, 1)
	assert.IsType(t, &corev1.Secret{}, opts.Client.Cache.DisableFor[0], "Secrets are read directly, never listed")
}

func TestWatchReconcilesSpecAnnotationAndDeleteNotStatus(t *testing.T) {
	predicates := instanceWatchPredicates()
	require.Len(t, predicates, 1)
	filter := predicates[0]

	previous := &maasv1.KafkaInstance{}
	previous.Generation = 1

	specChanged := previous.DeepCopy()
	specChanged.Generation = 2
	assert.True(t, filter.Update(event.UpdateEvent{ObjectOld: previous, ObjectNew: specChanged}))

	annotated := previous.DeepCopy()
	annotated.Annotations = map[string]string{refreshAnnotation: "1"}
	assert.True(t, filter.Update(event.UpdateEvent{ObjectOld: previous, ObjectNew: annotated}))

	deleting := previous.DeepCopy()
	now := metav1.Now()
	deleting.SetDeletionTimestamp(&now)
	assert.True(t, filter.Update(event.UpdateEvent{ObjectOld: previous, ObjectNew: deleting}))

	statusOnly := previous.DeepCopy()
	statusOnly.Status.Phase = phaseSucceeded
	assert.False(t, filter.Update(event.UpdateEvent{ObjectOld: previous, ObjectNew: statusOnly}))
}

func TestStartDisabledStartsNothing(t *testing.T) {
	called := false
	restore := swapRun(func(context.Context, Config) error {
		called = true
		return nil
	})
	defer restore()

	done := Start(context.Background(), Config{Enabled: false, CloudNamespace: "maas-core"})
	assertClosed(t, done)
	assert.False(t, called)
}

func TestStartEnabledRunsManager(t *testing.T) {
	ran := make(chan Config, 1)
	restore := swapRun(func(_ context.Context, cfg Config) error {
		ran <- cfg
		return nil
	})
	defer restore()

	done := Start(context.Background(), Config{Enabled: true, CloudNamespace: "maas-core"})
	select {
	case cfg := <-ran:
		assert.Equal(t, "maas-core", cfg.CloudNamespace)
	case <-time.After(time.Second):
		t.Fatal("enabled operator did not start the manager")
	}
	assertClosed(t, done)
}

func TestManagerFailureIsRestartedUntilContextEnds(t *testing.T) {
	calls := make(chan struct{}, 10)
	restore := swapRun(func(context.Context, Config) error {
		calls <- struct{}{}
		return errors.New("apiserver unavailable")
	})
	defer restore()
	previousDelay := restartDelay
	restartDelay = time.Millisecond
	defer func() { restartDelay = previousDelay }()

	ctx, cancel := context.WithCancel(context.Background())
	done := Start(ctx, Config{Enabled: true, CloudNamespace: "maas-core"})
	for range 2 {
		select {
		case <-calls:
		case <-time.After(time.Second):
			t.Fatal("failed manager was not restarted")
		}
	}
	cancel()
	assertClosed(t, done)
}

func assertClosed(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("operator done channel was not closed")
	}
}

func TestReconcileSkipsForeignClaimWithoutPatch(t *testing.T) {
	ctx := context.Background()
	scheme := Scheme()
	kafka := &maasv1.KafkaInstance{
		ObjectMeta: metav1.ObjectMeta{Name: "kafka-main", Namespace: "team-foo"},
		Spec:       maasv1.KafkaInstanceSpec{OperatorNamespace: "other-maas"},
	}
	rabbit := &maasv1.RabbitInstance{
		ObjectMeta: metav1.ObjectMeta{Name: "rabbit-main", Namespace: "team-foo"},
		Spec:       maasv1.RabbitInstanceSpec{OperatorNamespace: "other-maas"},
	}
	base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(kafka, rabbit).Build()
	writing := &denyWriteClient{Client: base, t: t}

	kafkaResult, err := (&KafkaReconciler{Client: writing, CloudNamespace: "maas-core"}).
		Reconcile(ctx, ctrl.Request{NamespacedName: types.NamespacedName{Name: "kafka-main", Namespace: "team-foo"}})
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, kafkaResult)

	rabbitResult, err := (&RabbitReconciler{Client: writing, CloudNamespace: "maas-core"}).
		Reconcile(ctx, ctrl.Request{NamespacedName: types.NamespacedName{Name: "rabbit-main", Namespace: "team-foo"}})
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, rabbitResult)
	assert.Zero(t, writing.writes)
}

func TestReconcileClaimedDoesNotPatchSpec(t *testing.T) {
	ctx := context.Background()
	scheme := Scheme()
	kafka := &maasv1.KafkaInstance{
		ObjectMeta: metav1.ObjectMeta{Name: "kafka-main", Namespace: "kafka-infra"},
		Spec:       maasv1.KafkaInstanceSpec{OperatorNamespace: "maas-core", Address: maasv1.KafkaAddress{Protocol: "PLAINTEXT", BootstrapServers: []string{"kafka:9092"}}},
	}
	base := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&maasv1.KafkaInstance{}).WithObjects(kafka).Build()
	mockCtrl := gomock.NewController(t)
	svc := mock_instance.NewMockKafkaInstanceService(mockCtrl)
	svc.EXPECT().GetKafkaInstances(gomock.Any()).Return(&[]model.KafkaInstance{}, nil)
	svc.EXPECT().Register(gomock.Any(), gomock.Any()).Return(&model.KafkaInstance{Id: "kafka-infra"}, nil)
	svc.EXPECT().GetDefault(gomock.Any()).Return(&model.KafkaInstance{Id: "kafka-infra", Default: true}, nil)

	result, err := (&KafkaReconciler{Client: base, CloudNamespace: "maas-core", Kafka: svc, ResyncInterval: time.Minute}).
		Reconcile(ctx, ctrl.Request{NamespacedName: types.NamespacedName{Name: "kafka-main", Namespace: "kafka-infra"}})
	require.NoError(t, err)
	assert.Equal(t, time.Minute, result.RequeueAfter)

	stored := &maasv1.KafkaInstance{}
	require.NoError(t, base.Get(ctx, types.NamespacedName{Name: "kafka-main", Namespace: "kafka-infra"}, stored))
	assert.Equal(t, "PLAINTEXT", stored.Spec.Address.Protocol)
	assert.Equal(t, "kafka-infra", stored.Status.Alias)
}

func TestOperatorEnabledEnvReachesRestLock(t *testing.T) {
	t.Setenv("OPERATOR_ENABLED", "true")
	configloader.InitWithSourcesArray(configloader.BasePropertySources(configloader.YamlPropertySourceParams{
		ConfigFilePath: "../application.yaml",
	}))
	require.True(t, configloader.GetKoanf().Bool("operator.enabled"))

	mockCtrl := gomock.NewController(t)
	kafka := mock_instance.NewMockKafkaInstanceService(mockCtrl)
	kafka.EXPECT().GetById(gomock.Any(), "kafka-main").Return(&model.KafkaInstance{
		Id:                "kafka-main",
		InstanceOwnership: model.InstanceOwnership{CRNamespace: "infra", CRName: "main"},
	}, nil)

	c := controller.NewInstanceController(kafka, nil, nil, controller.OperatorSettings{
		Enabled: configloader.GetKoanf().Bool("operator.enabled"),
	})
	app := fiber.New(fiber.Config{ErrorHandler: controller.TmfErrorHandler})
	app.Post("/instance", c.UpdateKafkaInstance)
	body := `{"id": "kafka-main", "addresses": {"PLAINTEXT": ["kafka:9092"]}, "maasProtocol": "PLAINTEXT",
		"credentials": {"admin": [{"type": "SCRAM", "username": "a", "password": "plain:a"}], "client": [{"type": "SCRAM", "username": "c", "password": "plain:c"}]}}`
	resp, err := app.Test(httptest.NewRequest("POST", "/instance", strings.NewReader(body)))
	require.NoError(t, err)
	assert.Equal(t, http.StatusConflict, resp.StatusCode)
}

func TestRunRequiresCloudNamespace(t *testing.T) {
	err := run(context.Background(), Config{Enabled: true})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "CLOUD_NAMESPACE")
}

func TestRunWithoutKubeconfigFails(t *testing.T) {
	t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "missing"))
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	require.Error(t, run(context.Background(), Config{Enabled: true, CloudNamespace: "maas-core"}))
}

func TestRunReturnsWhenApiserverUnreachable(t *testing.T) {
	kubeconfig := filepath.Join(t.TempDir(), "config")
	require.NoError(t, os.WriteFile(kubeconfig, []byte(`apiVersion: v1
kind: Config
clusters:
- name: unreachable
  cluster:
    server: https://127.0.0.1:1
contexts:
- name: unreachable
  context:
    cluster: unreachable
    user: test
current-context: unreachable
users:
- name: test
  user:
    token: test
`), 0o600))
	t.Setenv("KUBECONFIG", kubeconfig)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- run(ctx, Config{Enabled: true, CloudNamespace: "maas-core", EventsEnabled: true})
	}()
	select {
	case err := <-done:
		assert.Error(t, err, "the field-selected cache needs the REST mapping, so Start retries this")
	case <-time.After(30 * time.Second):
		t.Fatal("manager did not return")
	}
}

func swapRun(next func(context.Context, Config) error) func() {
	previous := runManager
	runManager = next
	return func() { runManager = previous }
}

type denyWriteClient struct {
	client.Client
	t      *testing.T
	writes int
}

func (c *denyWriteClient) Update(context.Context, client.Object, ...client.UpdateOption) error {
	c.writes++
	c.t.Errorf("reconcile wrote the object")
	return nil
}

func (c *denyWriteClient) Patch(context.Context, client.Object, client.Patch, ...client.PatchOption) error {
	c.writes++
	c.t.Errorf("reconcile patched the object")
	return nil
}

func (c *denyWriteClient) Status() client.StatusWriter {
	return denyStatus{c}
}

type denyStatus struct{ parent *denyWriteClient }

func (s denyStatus) Create(context.Context, client.Object, client.Object, ...client.SubResourceCreateOption) error {
	s.parent.writes++
	s.parent.t.Errorf("reconcile created status")
	return nil
}

func (s denyStatus) Update(context.Context, client.Object, ...client.SubResourceUpdateOption) error {
	s.parent.writes++
	s.parent.t.Errorf("reconcile updated status")
	return nil
}

func (s denyStatus) Patch(context.Context, client.Object, client.Patch, ...client.SubResourcePatchOption) error {
	s.parent.writes++
	s.parent.t.Errorf("reconcile patched status")
	return nil
}

func (s denyStatus) Apply(context.Context, runtime.ApplyConfiguration, ...client.SubResourceApplyOption) error {
	s.parent.writes++
	s.parent.t.Errorf("reconcile applied status")
	return nil
}
