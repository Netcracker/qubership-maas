package operator

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	maasv1 "github.com/netcracker/qubership-maas/api/v1"
	"github.com/netcracker/qubership-maas/model"
)

type stubTenantService struct {
	err       error
	namespace string
	body      string
}

func (s *stubTenantService) ApplyTenants(ctx context.Context, reqBody string) ([]model.SyncTenantsResp, error) {
	s.namespace = model.RequestContextOf(ctx).Namespace
	s.body = reqBody
	return nil, s.err
}

func reconcileTenant(t *testing.T, operatorNamespace string, service *stubTenantService) (*maasv1.MaaSTenant, error) {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, maasv1.AddToScheme(scheme))
	key := types.NamespacedName{Namespace: "app", Name: "acme"}
	tenant := &maasv1.MaaSTenant{
		ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name, Generation: 1},
		Spec:       maasv1.MaaSTenantSpec{OperatorNamespace: operatorNamespace, TenantName: "acme", ExternalID: "ext-1"},
	}
	k8s := fake.NewClientBuilder().WithScheme(scheme).WithObjects(tenant).WithStatusSubresource(tenant).Build()
	reconciler := &MaaSTenantReconciler{Client: k8s, Tenants: service, MyNamespace: "maas"}

	_, err := reconciler.Reconcile(context.Background(), ctrl.Request{NamespacedName: key})

	stored := &maasv1.MaaSTenant{}
	require.NoError(t, k8s.Get(context.Background(), key, stored))
	return stored, err
}

func TestReconcileRegistersTenantAndReportsReady(t *testing.T) {
	service := &stubTenantService{}

	stored, err := reconcileTenant(t, "maas", service)

	require.NoError(t, err)
	assert.Equal(t, "app", service.namespace)
	assert.JSONEq(t, `[{"name":"acme","externalId":"ext-1"}]`, service.body)
	assert.Empty(t, stored.Finalizers)
	assert.Equal(t, maasv1.PhaseSucceeded, stored.Status.Phase)
	assert.Equal(t, int64(1), stored.Status.ObservedGeneration)
	assert.True(t, apimeta.IsStatusConditionTrue(stored.Status.Conditions, maasv1.ConditionReady))
	assert.True(t, apimeta.IsStatusConditionFalse(stored.Status.Conditions, maasv1.ConditionStalled))
}

func TestReconcileReportsNotReadyWhenRegistrationFails(t *testing.T) {
	failure := errors.New("kafka is unavailable")

	stored, err := reconcileTenant(t, "maas", &stubTenantService{err: failure})

	require.ErrorIs(t, err, failure)
	assert.Equal(t, maasv1.PhaseBackingOff, stored.Status.Phase)
	assert.Zero(t, stored.Status.ObservedGeneration)
	ready := apimeta.FindStatusCondition(stored.Status.Conditions, maasv1.ConditionReady)
	require.NotNil(t, ready)
	assert.Equal(t, metav1.ConditionFalse, ready.Status)
	assert.Equal(t, reasonTenantRegistrationFailed, ready.Reason)
}

func TestReconcileSkipsTenantOfAnotherOperator(t *testing.T) {
	service := &stubTenantService{}

	stored, err := reconcileTenant(t, "other", service)

	require.NoError(t, err)
	assert.Empty(t, service.body)
	assert.Empty(t, stored.Status.Conditions)
}

func TestReconcileIgnoresTenantThatIsGone(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, maasv1.AddToScheme(scheme))
	k8s := fake.NewClientBuilder().WithScheme(scheme).Build()
	service := &stubTenantService{}
	reconciler := &MaaSTenantReconciler{Client: k8s, Tenants: service, MyNamespace: "maas"}

	_, err := reconciler.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: "app", Name: "gone"},
	})

	require.NoError(t, err)
	assert.Empty(t, service.body)
}

func TestReconcileReturnsStatusWriteError(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, maasv1.AddToScheme(scheme))
	tenant := &maasv1.MaaSTenant{
		ObjectMeta: metav1.ObjectMeta{Namespace: "app", Name: "acme", Generation: 1},
		Spec:       maasv1.MaaSTenantSpec{OperatorNamespace: "maas", TenantName: "acme", ExternalID: "ext-1"},
	}
	statusWriteErr := errors.New("status write rejected")
	base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(tenant).WithStatusSubresource(tenant).Build()
	k8s := interceptor.NewClient(base, interceptor.Funcs{
		SubResourcePatch: func(ctx context.Context, c client.Client, _ string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
			return statusWriteErr
		},
	})
	reconciler := &MaaSTenantReconciler{Client: k8s, Tenants: &stubTenantService{}, MyNamespace: "maas"}

	_, err := reconciler.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: "app", Name: "acme"},
	})

	require.ErrorIs(t, err, statusWriteErr)
}
