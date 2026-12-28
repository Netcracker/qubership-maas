package operator

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	maasv1 "github.com/netcracker/qubership-maas/api/v1"
	"github.com/netcracker/qubership-maas/model"
)

const (
	reasonTenantRegistered         = "TenantRegistered"
	reasonTenantRegistrationFailed = "TenantRegistrationFailed"
)

// TenantService is the part of the tenant service the controller needs.
type TenantService interface {
	ApplyTenants(ctx context.Context, reqBody string) ([]model.SyncTenantsResp, error)
}

// TenantReconciler registers Tenant resources in MaaS.
//
// MVP scope: it registers the tenant and reports Ready. It adds no finalizer and
// performs no spec validation, so deleting a Tenant removes nothing from MaaS.
type TenantReconciler struct {
	client.Client
	Tenants     TenantService
	MyNamespace string
}

func (r *TenantReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	tenant := &maasv1.Tenant{}
	if err := r.Get(ctx, req.NamespacedName, tenant); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if tenant.Spec.OperatorNamespace != r.MyNamespace {
		return ctrl.Result{}, nil
	}

	original := tenant.DeepCopy()
	tenant.Status.LastRequestID = uuid.NewString()

	registrationErr := r.register(ctx, tenant)
	if registrationErr != nil {
		log.ErrorC(ctx, "Failed to register Tenant %s: %v", req.NamespacedName, registrationErr)
		tenant.Status.Phase = maasv1.PhaseBackingOff
		setConditions(tenant, metav1.ConditionFalse, reasonTenantRegistrationFailed, registrationErr.Error())
	} else {
		tenant.Status.Phase = maasv1.PhaseSucceeded
		tenant.Status.ObservedGeneration = tenant.Generation
		setConditions(tenant, metav1.ConditionTrue, reasonTenantRegistered, "")
	}

	if err := r.Status().Patch(ctx, tenant, client.MergeFrom(original)); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	// A returned error makes controller-runtime retry with backoff.
	return ctrl.Result{}, registrationErr
}

// register applies the tenant through the same logic as the synchronize-tenants REST API.
func (r *TenantReconciler) register(ctx context.Context, tenant *maasv1.Tenant) error {
	body, err := json.Marshal([]map[string]string{{
		"name":       tenant.Spec.TenantName,
		"externalId": tenant.Spec.ExternalID,
	}})
	if err != nil {
		return err
	}
	ctx = model.WithRequestContext(ctx, &model.RequestContext{Namespace: tenant.Namespace})
	_, err = r.Tenants.ApplyTenants(ctx, string(body))
	return err
}

func setConditions(tenant *maasv1.Tenant, ready metav1.ConditionStatus, reason, message string) {
	apimeta.SetStatusCondition(&tenant.Status.Conditions, metav1.Condition{
		Type:               maasv1.ConditionReady,
		Status:             ready,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: tenant.Generation,
	})
	apimeta.SetStatusCondition(&tenant.Status.Conditions, metav1.Condition{
		Type:               maasv1.ConditionStalled,
		Status:             metav1.ConditionFalse,
		Reason:             reason,
		ObservedGeneration: tenant.Generation,
	})
}

// SetupWithManager registers the Tenant controller with the manager.
func (r *TenantReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&maasv1.Tenant{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Named("tenant").
		Complete(r)
}
