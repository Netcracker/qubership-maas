package operator

import (
	"context"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/netcracker/qubership-maas/model"
	maasv1 "github.com/netcracker/qubership-maas/operator/api/v1"
	mock_instance "github.com/netcracker/qubership-maas/service/instance/mock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
)

func TestDeleteHandsKafkaRowBackWithoutUnregister(t *testing.T) {
	ctx := context.Background()
	now := metav1.Now()
	cr := plaintextKafka("kafka-main", "kafka-infra")
	cr.Finalizers = []string{instanceFinalizer}
	cr.DeletionTimestamp = &now
	cl := instanceClient(cr)
	svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	svc.EXPECT().GetKafkaInstances(gomock.Any()).Return(&[]model.KafkaInstance{{
		Id: "kafka-infra", CRNamespace: "kafka-infra", CRName: "kafka-main",
	}}, nil)
	svc.EXPECT().ClearOperatorOwnership(gomock.Any(), "kafka-infra").Return(nil)

	_, err := (&KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc}).
		Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.NoError(t, err)

	stored := &maasv1.KafkaInstance{}
	err = cl.Get(ctx, types.NamespacedName{Namespace: "kafka-infra", Name: "kafka-main"}, stored)
	require.True(t, apierrors.IsNotFound(err))
}

func TestDeleteHandsRabbitRowBackWithoutUnregister(t *testing.T) {
	ctx := context.Background()
	now := metav1.Now()
	cr := &maasv1.RabbitInstance{
		ObjectMeta: metav1.ObjectMeta{
			Name: "main", Namespace: "rabbit-infra",
			Finalizers: []string{instanceFinalizer}, DeletionTimestamp: &now,
		},
		Spec: maasv1.RabbitInstanceSpec{OperatorNamespace: "maas"},
	}
	cl := instanceClient(cr)
	svc := mock_instance.NewMockRabbitInstanceService(gomock.NewController(t))
	svc.EXPECT().GetRabbitInstances(gomock.Any()).Return(&[]model.RabbitInstance{{
		Id: "rabbit-infra", CRNamespace: "rabbit-infra", CRName: "main",
	}}, nil)
	svc.EXPECT().ClearOperatorOwnership(gomock.Any(), "rabbit-infra").Return(nil)

	_, err := (&RabbitReconciler{Client: cl, CloudNamespace: "maas", Rabbit: svc}).
		Reconcile(ctx, request("rabbit-infra", "main"))
	require.NoError(t, err)

	stored := &maasv1.RabbitInstance{}
	err = cl.Get(ctx, types.NamespacedName{Namespace: "rabbit-infra", Name: "main"}, stored)
	require.True(t, apierrors.IsNotFound(err))
}

func TestDeleteBeforeFinalizerPreventsOwnershipWrite(t *testing.T) {
	ctx := context.Background()
	t.Run("Kafka", func(t *testing.T) {
		cr := plaintextKafka("kafka-main", "kafka-infra")
		cl := instanceClient(cr)
		svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
		svc.EXPECT().GetKafkaInstances(gomock.Any()).DoAndReturn(func(context.Context) (*[]model.KafkaInstance, error) {
			require.NoError(t, cl.Delete(ctx, cr))
			return nil, nil
		})
		_, err := (&KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc}).Reconcile(ctx, request(cr.Namespace, cr.Name))
		require.True(t, apierrors.IsNotFound(err), "finalizer must fail before Register: %v", err)
	})
	t.Run("Rabbit", func(t *testing.T) {
		cr := rabbitCR()
		cl := instanceClient(cr, rabbitSecret())
		svc := mock_instance.NewMockRabbitInstanceService(gomock.NewController(t))
		svc.EXPECT().GetRabbitInstances(gomock.Any()).DoAndReturn(func(context.Context) (*[]model.RabbitInstance, error) {
			require.NoError(t, cl.Delete(ctx, cr))
			return nil, nil
		})
		_, err := (&RabbitReconciler{Client: cl, CloudNamespace: "maas", Rabbit: svc}).Reconcile(ctx, request(cr.Namespace, cr.Name))
		require.True(t, apierrors.IsNotFound(err), "finalizer must fail before Register: %v", err)
	})
}

func TestDefaultParamDoesNotFlipTheOtherNamespace(t *testing.T) {
	ctx := context.Background()
	cl := instanceClient(plaintextKafka("ns-a", "ns-a"), plaintextKafka("ns-b", "ns-b"))
	svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	svc.EXPECT().GetKafkaInstances(gomock.Any()).Return(&[]model.KafkaInstance{}, nil).AnyTimes()
	svc.EXPECT().Register(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, inst *model.KafkaInstance) (*model.KafkaInstance, error) {
		return inst, nil
	}).AnyTimes()
	gomock.InOrder(
		svc.EXPECT().GetDefault(gomock.Any()).Return(&model.KafkaInstance{Id: "ns-a", Default: true}, nil),
		svc.EXPECT().GetDefault(gomock.Any()).Return(&model.KafkaInstance{Id: "ns-b", Default: true}, nil),
	)
	svc.EXPECT().SetDefault(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, inst *model.KafkaInstance) (*model.KafkaInstance, error) {
		assert.Equal(t, "ns-a", inst.Id)
		return inst, nil
	})

	reconciler := &KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc, DefaultKafkaNamespace: "ns-a", ResyncInterval: time.Minute}
	_, err := reconciler.Reconcile(ctx, request("ns-b", "ns-b"))
	require.NoError(t, err)
	other := &maasv1.KafkaInstance{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "ns-b", Name: "ns-b"}, other))
	notDefault := meta.FindStatusCondition(other.Status.Conditions, conditionDefault)
	require.NotNil(t, notDefault)
	assert.Equal(t, reasonNotDefault, notDefault.Reason)
	assert.Contains(t, notDefault.Message, "ns-a")

	_, err = reconciler.Reconcile(ctx, request("ns-a", "ns-a"))
	require.NoError(t, err)
	named := &maasv1.KafkaInstance{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "ns-a", Name: "ns-a"}, named))
	configured := meta.FindStatusCondition(named.Status.Conditions, conditionDefault)
	require.NotNil(t, configured)
	assert.Equal(t, reasonConfigured, configured.Reason)
	assert.Equal(t, metav1.ConditionTrue, configured.Status)
}

func TestDeleteWithoutOwnedRowRemovesFinalizer(t *testing.T) {
	ctx := context.Background()
	now := metav1.Now()
	cr := plaintextKafka("kafka-main", "kafka-infra")
	cr.Finalizers = []string{instanceFinalizer}
	cr.DeletionTimestamp = &now
	cl := instanceClient(cr)
	svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	svc.EXPECT().GetKafkaInstances(gomock.Any()).Return(&[]model.KafkaInstance{}, nil)

	_, err := (&KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc}).
		Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.NoError(t, err)
	err = cl.Get(ctx, types.NamespacedName{Namespace: "kafka-infra", Name: "kafka-main"}, &maasv1.KafkaInstance{})
	require.True(t, apierrors.IsNotFound(err))
}

func TestEmptyDefaultParamDoesNotUnsetDefault(t *testing.T) {
	ctx := context.Background()
	cl := instanceClient(plaintextKafka("ns-a", "ns-a"), plaintextKafka("ns-b", "ns-b"))
	svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	svc.EXPECT().GetKafkaInstances(gomock.Any()).Return(&[]model.KafkaInstance{}, nil).AnyTimes()
	svc.EXPECT().Register(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, inst *model.KafkaInstance) (*model.KafkaInstance, error) {
		return inst, nil
	}).AnyTimes()
	expectKafkaDefault(svc, "ns-a")

	reconciler := &KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc, ResyncInterval: time.Minute}
	for _, namespace := range []string{"ns-a", "ns-b"} {
		_, err := reconciler.Reconcile(ctx, request(namespace, namespace))
		require.NoError(t, err)
	}

	stillDefault := &maasv1.KafkaInstance{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "ns-a", Name: "ns-a"}, stillDefault))
	assert.Equal(t, reasonForcedDefault, meta.FindStatusCondition(stillDefault.Status.Conditions, conditionDefault).Reason)
	other := &maasv1.KafkaInstance{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "ns-b", Name: "ns-b"}, other))
	assert.Equal(t, reasonNotDefault, meta.FindStatusCondition(other.Status.Conditions, conditionDefault).Reason)
}

func TestSkippedApplyStillAppliesNewDefaultParam(t *testing.T) {
	ctx := context.Background()
	cl := instanceClient(plaintextKafka("ns-a", "ns-a"))
	svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	rows := []model.KafkaInstance{}
	svc.EXPECT().GetKafkaInstances(gomock.Any()).Return(&rows, nil).AnyTimes()
	svc.EXPECT().Register(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, inst *model.KafkaInstance) (*model.KafkaInstance, error) {
		rows = []model.KafkaInstance{*inst}
		return inst, nil
	})
	svc.EXPECT().GetDefault(gomock.Any()).Return(&model.KafkaInstance{Id: "legacy", Default: true}, nil).Times(2)
	svc.EXPECT().SetDefault(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, inst *model.KafkaInstance) (*model.KafkaInstance, error) {
		assert.Equal(t, "ns-a", inst.Id)
		return inst, nil
	})

	reconciler := &KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc, ResyncInterval: time.Minute}
	_, err := reconciler.Reconcile(ctx, request("ns-a", "ns-a"))
	require.NoError(t, err)

	reconciler.DefaultKafkaNamespace = "ns-a"
	_, err = reconciler.Reconcile(ctx, request("ns-a", "ns-a"))
	require.NoError(t, err)
	stored := &maasv1.KafkaInstance{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "ns-a", Name: "ns-a"}, stored))
	assert.Equal(t, reasonConfigured, meta.FindStatusCondition(stored.Status.Conditions, conditionDefault).Reason)
}

func TestEventTypesFollowReasonChanges(t *testing.T) {
	ctx := context.Background()
	cr := saslKafka("kafka-main", "kafka-infra")
	secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "creds", Namespace: "kafka-infra"}, Data: map[string][]byte{secretKeyUsername: []byte("app")}}
	cl := instanceClient(cr, secret)
	svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	rows := []model.KafkaInstance{}
	svc.EXPECT().GetKafkaInstances(gomock.Any()).Return(&rows, nil).AnyTimes()
	svc.EXPECT().Register(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, inst *model.KafkaInstance) (*model.KafkaInstance, error) {
		rows = []model.KafkaInstance{*inst}
		return inst, nil
	})
	expectKafkaDefault(svc, "kafka-infra")
	events := &eventLog{}
	reconciler := &KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc, Recorder: events, ResyncInterval: time.Minute}

	_, err := reconciler.Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.Error(t, err)
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "kafka-infra", Name: "creds"}, secret))
	secret.Data[secretKeyPassword] = []byte("fixed")
	require.NoError(t, cl.Update(ctx, secret))
	_, err = reconciler.Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.NoError(t, err)
	_, err = reconciler.Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.NoError(t, err)

	assert.Equal(t, []recordedEvent{
		{eventType: corev1.EventTypeWarning, reason: reasonSecretError},
		{eventType: corev1.EventTypeNormal, reason: reasonRegistered},
	}, events.events)
}

func TestSecretErrorEventEmittedOnce(t *testing.T) {
	ctx := context.Background()
	cr := saslKafka("kafka-main", "kafka-infra")
	cl := instanceClient(cr, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "creds", Namespace: "kafka-infra"}, Data: map[string][]byte{secretKeyUsername: []byte("app")}})
	events := &eventLog{}
	reconciler := &KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: mock_instance.NewMockKafkaInstanceService(gomock.NewController(t)), Recorder: events}

	_, err := reconciler.Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.Error(t, err)
	_, err = reconciler.Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.Error(t, err)
	assert.Equal(t, []string{reasonSecretError}, eventReasons(events))
}

func TestEventsDisabledRecordsNothing(t *testing.T) {
	ctx := context.Background()
	cr := saslKafka("kafka-main", "kafka-infra")
	cl := instanceClient(cr, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "creds", Namespace: "kafka-infra"}, Data: map[string][]byte{secretKeyUsername: []byte("app")}})
	_, err := (&KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))}).
		Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.Error(t, err)
}

func TestRegisteredEventDoesNotMentionDefault(t *testing.T) {
	ctx := context.Background()
	cr := plaintextKafka("kafka-main", "kafka-infra")
	cl := instanceClient(cr)
	svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	svc.EXPECT().GetKafkaInstances(gomock.Any()).Return(&[]model.KafkaInstance{}, nil)
	svc.EXPECT().Register(gomock.Any(), gomock.Any()).Return(&model.KafkaInstance{Id: "kafka-infra"}, nil)
	expectKafkaDefault(svc, "kafka-infra")
	events := &eventLog{}

	_, err := (&KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc, Recorder: events, ResyncInterval: time.Minute}).
		Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.NoError(t, err)
	assert.Equal(t, []string{reasonRegistered}, eventReasons(events))
}

func TestStartDisabledDoesNotUnregister(t *testing.T) {
	svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	Start(context.Background(), Config{Enabled: false, Kafka: svc})
}

type eventLog struct {
	events []recordedEvent
}

type recordedEvent struct {
	eventType string
	reason    string
}

func (e *eventLog) Eventf(_, _ runtime.Object, eventType, reason, _, _ string, _ ...any) {
	e.events = append(e.events, recordedEvent{eventType: eventType, reason: reason})
}

func eventReasons(log *eventLog) []string {
	reasons := make([]string, 0, len(log.events))
	for _, event := range log.events {
		reasons = append(reasons, event.reason)
	}
	return reasons
}
