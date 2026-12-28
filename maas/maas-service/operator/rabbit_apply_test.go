package operator

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/netcracker/qubership-maas/model"
	"github.com/netcracker/qubership-maas/msg"
	maasv1 "github.com/netcracker/qubership-maas/operator/api/v1"
	mock_instance "github.com/netcracker/qubership-maas/service/instance/mock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestRabbitApplySecretErrorBacksOff(t *testing.T) {
	ctx := context.Background()
	cl := instanceClient(rabbitCR())
	reconciler := &RabbitReconciler{Client: cl, CloudNamespace: "maas", Rabbit: mock_instance.NewMockRabbitInstanceService(gomock.NewController(t))}

	_, err := reconciler.Reconcile(ctx, request("rabbit-infra", "main"))
	require.Error(t, err)
	stored := storedRabbit(t, cl)
	assert.Equal(t, reasonSecretError, meta.FindStatusCondition(stored.Status.Conditions, conditionReady).Reason)
	assert.Equal(t, phaseBackingOff, stored.Status.Phase)
}

func TestRabbitApplyWriteFailures(t *testing.T) {
	tests := []struct {
		name       string
		writeErr   error
		wantReason string
		wantError  bool
	}{
		{name: "health check", writeErr: fmt.Errorf("unhealthy: %w", msg.BadRequest), wantReason: reasonHealthCheckFailed, wantError: true},
		{name: "url conflict", writeErr: fmt.Errorf("amqp url already used: %w", msg.Conflict), wantReason: reasonInvalidSpec},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			cl := instanceClient(rabbitCR(), rabbitSecret())
			svc := mock_instance.NewMockRabbitInstanceService(gomock.NewController(t))
			svc.EXPECT().GetRabbitInstances(gomock.Any()).Return(&[]model.RabbitInstance{}, nil)
			svc.EXPECT().Register(gomock.Any(), gomock.Any()).Return(nil, tt.writeErr)

			_, err := (&RabbitReconciler{Client: cl, CloudNamespace: "maas", Rabbit: svc}).Reconcile(ctx, request("rabbit-infra", "main"))
			assert.Equal(t, tt.wantError, err != nil)
			stored := storedRabbit(t, cl)
			assert.Equal(t, tt.wantReason, meta.FindStatusCondition(stored.Status.Conditions, conditionReady).Reason)
			assert.Empty(t, stored.Status.Alias)
		})
	}
}

func TestRabbitApplyOverwritesSameNamespace(t *testing.T) {
	ctx := context.Background()
	cl := instanceClient(rabbitCR(), rabbitSecret())
	svc := mock_instance.NewMockRabbitInstanceService(gomock.NewController(t))
	svc.EXPECT().GetRabbitInstances(gomock.Any()).Return(&[]model.RabbitInstance{{Id: "kept", CRNamespace: "rabbit-infra"}}, nil)
	svc.EXPECT().Update(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, inst *model.RabbitInstance) (*model.RabbitInstance, error) {
		assert.Equal(t, "kept", inst.Id)
		assert.Equal(t, "rabbit-infra", inst.CRNamespace)
		return inst, nil
	})
	svc.EXPECT().GetDefault(gomock.Any()).Return(&model.RabbitInstance{Id: "kept", Default: true}, nil)

	_, err := (&RabbitReconciler{Client: cl, CloudNamespace: "maas", Rabbit: svc}).Reconcile(ctx, request("rabbit-infra", "main"))
	require.NoError(t, err)
	stored := storedRabbit(t, cl)
	assert.Equal(t, "kept", stored.Status.Alias)
	assert.Equal(t, reasonRegistered, meta.FindStatusCondition(stored.Status.Conditions, conditionReady).Reason)
}

func TestRabbitSkippedApplyStillAppliesNewDefaultParam(t *testing.T) {
	ctx := context.Background()
	cl := instanceClient(rabbitCR(), rabbitSecret())
	svc := mock_instance.NewMockRabbitInstanceService(gomock.NewController(t))
	rows := []model.RabbitInstance{{Id: "rabbit-infra", CRNamespace: "rabbit-infra", Default: true}}
	svc.EXPECT().GetRabbitInstances(gomock.Any()).Return(&rows, nil).Times(2)
	svc.EXPECT().Update(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, inst *model.RabbitInstance) (*model.RabbitInstance, error) {
		assert.True(t, inst.Default, "update keeps the stored default flag")
		inst.FillDefaults()
		rows = []model.RabbitInstance{*inst}
		return inst, nil
	})
	svc.EXPECT().GetDefault(gomock.Any()).Return(&model.RabbitInstance{Id: "legacy", Default: true}, nil).Times(2)
	svc.EXPECT().SetDefault(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, inst *model.RabbitInstance) (*model.RabbitInstance, error) {
		assert.Equal(t, "rabbit-infra", inst.Id)
		return inst, nil
	})

	reconciler := &RabbitReconciler{Client: cl, CloudNamespace: "maas", Rabbit: svc, ResyncInterval: time.Minute}
	_, err := reconciler.Reconcile(ctx, request("rabbit-infra", "main"))
	require.NoError(t, err)
	assert.Equal(t, reasonNotDefault, meta.FindStatusCondition(storedRabbit(t, cl).Status.Conditions, conditionDefault).Reason)

	reconciler.DefaultRabbitNamespace = "rabbit-infra"
	result, err := reconciler.Reconcile(ctx, request("rabbit-infra", "main"))
	require.NoError(t, err)
	assert.Equal(t, time.Minute, result.RequeueAfter)
	assert.Equal(t, reasonConfigured, meta.FindStatusCondition(storedRabbit(t, cl).Status.Conditions, conditionDefault).Reason)
}

func TestRabbitDefaultLookupErrorIsRetried(t *testing.T) {
	ctx := context.Background()
	cl := instanceClient(rabbitCR(), rabbitSecret())
	svc := mock_instance.NewMockRabbitInstanceService(gomock.NewController(t))
	svc.EXPECT().GetRabbitInstances(gomock.Any()).Return(&[]model.RabbitInstance{}, nil)
	svc.EXPECT().Register(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, inst *model.RabbitInstance) (*model.RabbitInstance, error) {
		return inst, nil
	})
	svc.EXPECT().GetDefault(gomock.Any()).Return(nil, errors.New("database unavailable"))

	_, err := (&RabbitReconciler{Client: cl, CloudNamespace: "maas", Rabbit: svc}).Reconcile(ctx, request("rabbit-infra", "main"))
	require.Error(t, err)
}

func TestRabbitListErrorBacksOff(t *testing.T) {
	ctx := context.Background()
	cl := instanceClient(rabbitCR(), rabbitSecret())
	svc := mock_instance.NewMockRabbitInstanceService(gomock.NewController(t))
	svc.EXPECT().GetRabbitInstances(gomock.Any()).Return(nil, errors.New("database unavailable"))

	_, err := (&RabbitReconciler{Client: cl, CloudNamespace: "maas", Rabbit: svc}).Reconcile(ctx, request("rabbit-infra", "main"))
	require.Error(t, err)
	assert.Equal(t, phaseBackingOff, storedRabbit(t, cl).Status.Phase)
}

func TestRabbitDeleteListErrorKeepsFinalizer(t *testing.T) {
	ctx := context.Background()
	now := metav1.Now()
	cr := rabbitCR()
	cr.Finalizers = []string{instanceFinalizer}
	cr.DeletionTimestamp = &now
	cl := instanceClient(cr)
	svc := mock_instance.NewMockRabbitInstanceService(gomock.NewController(t))
	svc.EXPECT().GetRabbitInstances(gomock.Any()).Return(nil, errors.New("database unavailable"))

	_, err := (&RabbitReconciler{Client: cl, CloudNamespace: "maas", Rabbit: svc}).Reconcile(ctx, request("rabbit-infra", "main"))
	require.Error(t, err)
	assert.Contains(t, storedRabbit(t, cl).Finalizers, instanceFinalizer)
}

func TestReleaseWithoutFinalizerDoesNothing(t *testing.T) {
	ctx := context.Background()
	kafkaReconciler := &KafkaReconciler{Kafka: mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))}
	require.NoError(t, kafkaReconciler.releaseKafka(ctx, plaintextKafka("kafka-main", "kafka-infra")))
	rabbitReconciler := &RabbitReconciler{Rabbit: mock_instance.NewMockRabbitInstanceService(gomock.NewController(t))}
	require.NoError(t, rabbitReconciler.releaseRabbit(ctx, rabbitCR()))
}

func TestReconcileWithoutServiceFails(t *testing.T) {
	ctx := context.Background()
	cl := instanceClient(plaintextKafka("kafka-main", "kafka-infra"), rabbitCR())
	_, err := (&KafkaReconciler{Client: cl, CloudNamespace: "maas"}).Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.Error(t, err)
	_, err = (&RabbitReconciler{Client: cl, CloudNamespace: "maas"}).Reconcile(ctx, request("rabbit-infra", "main"))
	require.Error(t, err)
}

func TestReconcileMissingCustomResourceIsIgnored(t *testing.T) {
	ctx := context.Background()
	cl := instanceClient()
	result, err := (&KafkaReconciler{Client: cl}).Reconcile(ctx, request("kafka-infra", "gone"))
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	result, err = (&RabbitReconciler{Client: cl}).Reconcile(ctx, request("rabbit-infra", "gone"))
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
}

func TestResyncIntervalDefaults(t *testing.T) {
	assert.Equal(t, defaultResyncInterval, (&KafkaReconciler{}).resyncInterval())
	assert.Equal(t, defaultResyncInterval, (&RabbitReconciler{}).resyncInterval())
	assert.Equal(t, time.Minute, (&RabbitReconciler{ResyncInterval: time.Minute}).resyncInterval())
}

func TestBackoffForgetResetsRequeues(t *testing.T) {
	limiter := newBackoffLimiter()
	item := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "kafka-infra", Name: "main"}}
	limiter.When(item)
	limiter.When(item)
	assert.Equal(t, 2, limiter.NumRequeues(item))
	limiter.Forget(item)
	assert.Zero(t, limiter.NumRequeues(item))
}

func rabbitCR() *maasv1.RabbitInstance {
	return &maasv1.RabbitInstance{
		ObjectMeta: metav1.ObjectMeta{Name: "main", Namespace: "rabbit-infra"},
		Spec: maasv1.RabbitInstanceSpec{
			OperatorNamespace:    "maas",
			ApiURL:               "http://rabbit:15672",
			AmqpURL:              "amqp://rabbit:5672",
			CredentialsSecretRef: maasv1.SecretNameRef{Name: "rabbit"},
		},
	}
}

func rabbitSecret() *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "rabbit", Namespace: "rabbit-infra"},
		Data:       map[string][]byte{secretKeyUsername: []byte("guest"), secretKeyPassword: []byte("guest-secret")},
	}
}

func storedRabbit(t *testing.T, cl client.Client) *maasv1.RabbitInstance {
	t.Helper()
	stored := &maasv1.RabbitInstance{}
	require.NoError(t, cl.Get(context.Background(), types.NamespacedName{Namespace: "rabbit-infra", Name: "main"}, stored))
	return stored
}
