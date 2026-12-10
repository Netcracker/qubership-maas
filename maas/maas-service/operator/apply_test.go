package operator

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/netcracker/qubership-core-lib-go/v3/logging"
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
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestApplyRegistersAndSetsAlias(t *testing.T) {
	ctx := context.Background()
	cr := plaintextKafka("kafka-main", "kafka-infra")
	cl := instanceClient(cr)
	svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	svc.EXPECT().GetKafkaInstances(gomock.Any()).Return(&[]model.KafkaInstance{}, nil)
	var registerCtx context.Context
	svc.EXPECT().Register(gomock.Any(), gomock.Any()).DoAndReturn(func(callCtx context.Context, inst *model.KafkaInstance) (*model.KafkaInstance, error) {
		registerCtx = callCtx
		assert.Equal(t, "kafka-infra", inst.Id)
		assert.False(t, inst.Default)
		assert.Equal(t, "kafka-infra", inst.CRNamespace)
		return inst, nil
	})
	expectKafkaDefault(svc, "kafka-infra")

	result, err := (&KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc, ResyncInterval: time.Minute}).
		Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.NoError(t, err)
	assert.Equal(t, time.Minute, result.RequeueAfter)

	stored := &maasv1.KafkaInstance{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "kafka-infra", Name: "kafka-main"}, stored))
	assert.Equal(t, "kafka-infra", stored.Status.Alias)
	assert.Equal(t, phaseSucceeded, stored.Status.Phase)
	assert.True(t, strings.HasPrefix(stored.Status.LastRequestId, "operator-"))
	assert.Equal(t, stored.Status.LastRequestId, registerCtx.Value(logging.RequestIdContextName), "log lines and status share the request id")
	ready := meta.FindStatusCondition(stored.Status.Conditions, conditionReady)
	require.NotNil(t, ready)
	assert.Equal(t, reasonRegistered, ready.Reason)
	stalled := meta.FindStatusCondition(stored.Status.Conditions, conditionStalled)
	require.NotNil(t, stalled)
	assert.Equal(t, metav1.ConditionFalse, stalled.Status)
	assert.Contains(t, stored.Finalizers, instanceFinalizer)
	def := meta.FindStatusCondition(stored.Status.Conditions, conditionDefault)
	require.NotNil(t, def)
	assert.Equal(t, reasonForcedDefault, def.Reason)
	assert.Equal(t, metav1.ConditionTrue, def.Status)
}

func TestApplySecretErrorKeepsAliasEmpty(t *testing.T) {
	ctx := context.Background()
	cr := saslKafka("kafka-main", "kafka-infra")
	cl := instanceClient(cr, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "creds", Namespace: "kafka-infra"}, Data: kafkaBrokerSecretData("app", "")})
	svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))

	_, err := (&KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc}).
		Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "app")
	assert.Contains(t, err.Error(), secretKeyAdminPassword)

	stored := &maasv1.KafkaInstance{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "kafka-infra", Name: "kafka-main"}, stored))
	assert.Empty(t, stored.Status.Alias)
	assert.Equal(t, reasonSecretError, meta.FindStatusCondition(stored.Status.Conditions, conditionReady).Reason)
	assert.Equal(t, metav1.ConditionFalse, meta.FindStatusCondition(stored.Status.Conditions, conditionStalled).Status)
	assert.Equal(t, phaseBackingOff, stored.Status.Phase)
	assert.Empty(t, stored.Finalizers)
	assert.Nil(t, meta.FindStatusCondition(stored.Status.Conditions, conditionDefault))
}

func TestApplyHealthCheckFailedDoesNotDropAPreviousRow(t *testing.T) {
	ctx := context.Background()
	cr := plaintextKafka("kafka-main", "kafka-infra")
	cl := instanceClient(cr)
	svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	svc.EXPECT().GetKafkaInstances(gomock.Any()).Return(&[]model.KafkaInstance{{
		Id: "kafka-infra", CRNamespace: "kafka-infra",
		Addresses: map[model.KafkaProtocol][]string{model.Plaintext: {"kafka:9092"}},
	}}, nil)
	svc.EXPECT().Update(gomock.Any(), gomock.Any()).Return(nil, fmt.Errorf("unable to check health of instance: password=plain:hidden: %w", msg.BadRequest))

	_, err := (&KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc}).Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.Error(t, err)
	assert.Equal(t, "health check failed", err.Error())
	assert.NotContains(t, err.Error(), "hidden")

	stored := &maasv1.KafkaInstance{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "kafka-infra", Name: "kafka-main"}, stored))
	assert.Equal(t, reasonHealthCheckFailed, meta.FindStatusCondition(stored.Status.Conditions, conditionReady).Reason)
	assert.Equal(t, metav1.ConditionFalse, meta.FindStatusCondition(stored.Status.Conditions, conditionStalled).Status)
}

func TestApplyOverwritesSameNamespace(t *testing.T) {
	ctx := context.Background()
	cr := plaintextKafka("other", "kafka-infra")
	cl := instanceClient(cr)
	svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	svc.EXPECT().GetKafkaInstances(gomock.Any()).Return(&[]model.KafkaInstance{{
		Id: "kept", CRNamespace: "kafka-infra",
	}}, nil)
	svc.EXPECT().Update(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, inst *model.KafkaInstance) (*model.KafkaInstance, error) {
		assert.Equal(t, "kept", inst.Id)
		assert.Equal(t, "kafka-infra", inst.CRNamespace)
		return inst, nil
	})
	expectKafkaDefault(svc, "kept")

	_, err := (&KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc, ResyncInterval: time.Minute}).
		Reconcile(ctx, request("kafka-infra", "other"))
	require.NoError(t, err)

	stored := &maasv1.KafkaInstance{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "kafka-infra", Name: "other"}, stored))
	assert.Equal(t, "kept", stored.Status.Alias)
	assert.Equal(t, reasonRegistered, meta.FindStatusCondition(stored.Status.Conditions, conditionReady).Reason)
}

func TestApplyAdoptsUnmanagedRow(t *testing.T) {
	ctx := context.Background()
	cr := plaintextKafka("team-foo", "team-foo")
	cr.Spec.Address.BootstrapServers = []string{"kafka.prod.example.com:9093"}
	cl := instanceClient(cr)
	svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	svc.EXPECT().GetKafkaInstances(gomock.Any()).Return(&[]model.KafkaInstance{{
		Id:        "customer-external-kafka",
		Addresses: map[model.KafkaProtocol][]string{model.Plaintext: {"kafka.prod.example.com:9093"}},
	}}, nil)
	svc.EXPECT().Update(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, inst *model.KafkaInstance) (*model.KafkaInstance, error) {
		assert.Equal(t, "customer-external-kafka", inst.Id)
		assert.Equal(t, "team-foo", inst.CRNamespace)
		return inst, nil
	})
	expectKafkaDefault(svc, "customer-external-kafka")

	_, err := (&KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc, ResyncInterval: time.Minute}).
		Reconcile(ctx, request("team-foo", "team-foo"))
	require.NoError(t, err)
	stored := &maasv1.KafkaInstance{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "team-foo", Name: "team-foo"}, stored))
	assert.Equal(t, "customer-external-kafka", stored.Status.Alias)
}

func TestApplySkipThenRefreshThenRotation(t *testing.T) {
	ctx := context.Background()
	cr := saslKafka("kafka-main", "kafka-infra")
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "creds", Namespace: "kafka-infra"},
		Data:       kafkaBrokerSecretData("app", "one"),
	}
	cl := instanceClient(cr, secret)
	svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	var instances []model.KafkaInstance
	svc.EXPECT().GetKafkaInstances(gomock.Any()).DoAndReturn(func(context.Context) (*[]model.KafkaInstance, error) {
		copied := append([]model.KafkaInstance(nil), instances...)
		return &copied, nil
	}).AnyTimes()
	svc.EXPECT().Register(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, inst *model.KafkaInstance) (*model.KafkaInstance, error) {
		assert.Equal(t, "plain:one", inst.Credentials[model.Client][0].Password)
		instances = []model.KafkaInstance{*inst}
		return inst, nil
	})
	updated := 0
	svc.EXPECT().Update(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, inst *model.KafkaInstance) (*model.KafkaInstance, error) {
		updated++
		instances = []model.KafkaInstance{*inst}
		return inst, nil
	}).AnyTimes()
	expectKafkaDefault(svc, "kafka-infra")

	reconciler := &KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc, ResyncInterval: time.Minute}
	_, err := reconciler.Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.NoError(t, err)
	stored := &maasv1.KafkaInstance{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "kafka-infra", Name: "kafka-main"}, stored))
	registerRequestID := stored.Status.LastRequestId
	_, err = reconciler.Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.NoError(t, err)
	assert.Zero(t, updated, "unchanged Ready instance skips apply")

	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "kafka-infra", Name: "kafka-main"}, stored))
	assert.Equal(t, registerRequestID, stored.Status.LastRequestId, "a skip writes no status")
	if stored.Annotations == nil {
		stored.Annotations = map[string]string{}
	}
	stored.Annotations[refreshAnnotation] = "now"
	require.NoError(t, cl.Update(ctx, stored))
	_, err = reconciler.Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.NoError(t, err)
	assert.Equal(t, 1, updated)
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "kafka-infra", Name: "kafka-main"}, stored))
	assert.NotEqual(t, registerRequestID, stored.Status.LastRequestId, "every apply gets a new request id")

	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "kafka-infra", Name: "creds"}, secret))
	secret.Data[secretKeyAdminPassword] = []byte("two")
	secret.Data[secretKeyClientPassword] = []byte("two")
	require.NoError(t, cl.Update(ctx, secret))
	_, err = reconciler.Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.NoError(t, err)
	assert.Equal(t, 2, updated)
	assert.Equal(t, "plain:two", instances[0].Credentials[model.Client][0].Password)
}

func TestApplyStallStampsAndRetryableErrorDoesNot(t *testing.T) {
	ctx := context.Background()
	stalledCR := plaintextKafka("other", "kafka-infra")
	stalledCR.Generation = 3
	cl := instanceClient(stalledCR)
	svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	svc.EXPECT().GetKafkaInstances(gomock.Any()).Return(&[]model.KafkaInstance{{Id: "kafka-infra"}}, nil)
	_, err := (&KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc}).Reconcile(ctx, request("kafka-infra", "other"))
	require.NoError(t, err)
	stored := &maasv1.KafkaInstance{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "kafka-infra", Name: "other"}, stored))
	assert.Equal(t, int64(3), stored.Status.ObservedGeneration)

	failingCR := plaintextKafka("kafka-main", "kafka-infra")
	failingCR.Generation = 3
	cl = instanceClient(failingCR)
	svc = mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	svc.EXPECT().GetKafkaInstances(gomock.Any()).Return(&[]model.KafkaInstance{}, nil)
	svc.EXPECT().Register(gomock.Any(), gomock.Any()).Return(nil, fmt.Errorf("unable to check health of instance: %w", msg.BadRequest))
	_, err = (&KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc}).Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.Error(t, err)
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "kafka-infra", Name: "kafka-main"}, stored))
	assert.Zero(t, stored.Status.ObservedGeneration)
	assert.Empty(t, stored.Status.SecretRevisions)
}

func TestApplyRegistersRabbit(t *testing.T) {
	ctx := context.Background()
	cr := &maasv1.RabbitInstance{
		ObjectMeta: metav1.ObjectMeta{Name: "main", Namespace: "rabbit-infra"},
		Spec: maasv1.RabbitInstanceSpec{
			OperatorNamespace:    "maas",
			ApiURL:               "http://rabbit:15672",
			AmqpURL:              "amqp://rabbit:5672",
			CredentialsSecretRef: maasv1.SecretNameRef{Name: "rabbit"},
		},
	}
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "rabbit", Namespace: "rabbit-infra"},
		Data:       map[string][]byte{secretKeyUsername: []byte("guest"), secretKeyPassword: []byte("guest-secret")},
	}
	cl := instanceClient(cr, secret)
	svc := mock_instance.NewMockRabbitInstanceService(gomock.NewController(t))
	svc.EXPECT().GetRabbitInstances(gomock.Any()).Return(&[]model.RabbitInstance{}, nil)
	var registerCtx context.Context
	svc.EXPECT().Register(gomock.Any(), gomock.Any()).DoAndReturn(func(callCtx context.Context, inst *model.RabbitInstance) (*model.RabbitInstance, error) {
		registerCtx = callCtx
		assert.Equal(t, "rabbit-infra", inst.Id)
		assert.Equal(t, "guest", inst.User)
		assert.Equal(t, "rabbit-infra", inst.CRNamespace)
		return inst, nil
	})
	svc.EXPECT().GetDefault(gomock.Any()).Return(&model.RabbitInstance{Id: "rabbit-infra", Default: true}, nil)

	result, err := (&RabbitReconciler{Client: cl, CloudNamespace: "maas", Rabbit: svc, ResyncInterval: time.Minute}).
		Reconcile(ctx, request("rabbit-infra", "main"))
	require.NoError(t, err)
	assert.Equal(t, time.Minute, result.RequeueAfter)

	stored := &maasv1.RabbitInstance{}
	require.NoError(t, cl.Get(ctx, types.NamespacedName{Namespace: "rabbit-infra", Name: "main"}, stored))
	assert.Equal(t, "rabbit-infra", stored.Status.Alias)
	assert.Equal(t, reasonRegistered, meta.FindStatusCondition(stored.Status.Conditions, conditionReady).Reason)
	assert.True(t, strings.HasPrefix(stored.Status.LastRequestId, "operator-"))
	assert.Equal(t, stored.Status.LastRequestId, registerCtx.Value(logging.RequestIdContextName))
	assert.Equal(t, reasonForcedDefault, meta.FindStatusCondition(stored.Status.Conditions, conditionDefault).Reason)
	assert.Contains(t, stored.Finalizers, instanceFinalizer)
	assert.NotEmpty(t, stored.Status.SecretRevisions["rabbit"])
}

func TestApplyConflictMapsToInvalidSpec(t *testing.T) {
	decision := failureDecision(fmt.Errorf("constraint violation: addresses already used: %w", msg.Conflict))
	assert.Equal(t, reasonInvalidSpec, decision.reason)
	assert.False(t, decision.transient)

	namespaceRace := failureDecision(fmt.Errorf("constraint violation: cr_namespace `infra' is already claimed: %w", msg.Conflict))
	assert.Equal(t, reasonDuplicateNamespace, namespaceRace.reason)

	idRace := failureDecision(fmt.Errorf("constraint violation: Instance with id=kafka-infra already registered: %w", msg.Conflict))
	assert.Equal(t, reasonDuplicateInstanceName, idRace.reason)
}

func TestBackoffDoublesAndCaps(t *testing.T) {
	limiter := newBackoffLimiter()
	item := ctrl.Request{}
	first := limiter.When(item)
	assert.GreaterOrEqual(t, first, time.Second)
	assert.LessOrEqual(t, first, time.Second+100*time.Millisecond)
	second := limiter.When(item)
	assert.GreaterOrEqual(t, second, 2*time.Second)
	assert.LessOrEqual(t, second, 2*time.Second+200*time.Millisecond)
	for range 10 {
		limiter.When(item)
	}
	assert.Equal(t, 5*time.Minute, limiter.When(item))
}

func TestDurationSettingRejectsGarbage(t *testing.T) {
	assert.Equal(t, 10*time.Minute, DurationSetting("", 10*time.Minute))
	assert.Equal(t, 10*time.Minute, DurationSetting("nope", 10*time.Minute))
	assert.Equal(t, 10*time.Minute, DurationSetting("0s", 10*time.Minute))
	assert.Equal(t, 2*time.Minute, DurationSetting("2m", 10*time.Minute))
}

func kafkaBrokerSecretData(username, password string) map[string][]byte {
	data := map[string][]byte{
		secretKeyAdminUsername:  []byte(username),
		secretKeyClientUsername: []byte(username),
	}
	if password != "" {
		data[secretKeyAdminPassword] = []byte(password)
		data[secretKeyClientPassword] = []byte(password)
	}
	return data
}

func plaintextKafka(name, namespace string) *maasv1.KafkaInstance {
	return &maasv1.KafkaInstance{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: maasv1.KafkaInstanceSpec{
			OperatorNamespace: "maas",
			Address:           maasv1.KafkaAddress{Protocol: "PLAINTEXT", BootstrapServers: []string{"kafka:9092"}},
		},
	}
}

func saslKafka(name, namespace string) *maasv1.KafkaInstance {
	ref := &maasv1.SecretNameRef{Name: "creds"}
	return &maasv1.KafkaInstance{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: maasv1.KafkaInstanceSpec{
			OperatorNamespace: "maas",
			Address:           maasv1.KafkaAddress{Protocol: "SASL_PLAINTEXT", SaslMechanism: "PLAIN", BootstrapServers: []string{"kafka:9092"}},
			Credentials: maasv1.KafkaCredentials{
				Admin:  maasv1.KafkaCredential{CredentialsSecretRef: ref},
				Client: maasv1.KafkaCredential{CredentialsSecretRef: ref},
			},
		},
	}
}

func instanceClient(objects ...client.Object) client.Client {
	return fake.NewClientBuilder().WithScheme(Scheme()).
		WithStatusSubresource(&maasv1.KafkaInstance{}, &maasv1.RabbitInstance{}).
		WithObjects(objects...).Build()
}

func expectKafkaDefault(svc *mock_instance.MockKafkaInstanceService, id string) {
	svc.EXPECT().GetDefault(gomock.Any()).Return(&model.KafkaInstance{Id: id, Default: true}, nil).AnyTimes()
}

func request(namespace, name string) ctrl.Request {
	return ctrl.Request{NamespacedName: types.NamespacedName{Namespace: namespace, Name: name}}
}
