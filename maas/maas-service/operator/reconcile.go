package operator

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/netcracker/qubership-core-lib-go/v3/logging"
	maasv1 "github.com/netcracker/qubership-maas/operator/api/v1"
	"github.com/netcracker/qubership-maas/service/instance"
	"k8s.io/client-go/util/workqueue"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
)

// instanceWatchPredicates reconciles a spec change, the refresh annotation, and the
// start of deletion. A status-only update is ignored, so a stall or a retryable error
// is not reconciled again until the spec or maas.netcracker.com/refresh changes.
func instanceWatchPredicates() []predicate.Predicate {
	return []predicate.Predicate{
		predicate.Or(
			predicate.GenerationChangedPredicate{},
			predicate.AnnotationChangedPredicate{},
			predicate.Funcs{UpdateFunc: deletionStarted},
		),
	}
}

func deletionStarted(e event.UpdateEvent) bool {
	if e.ObjectOld == nil || e.ObjectNew == nil {
		return false
	}
	return e.ObjectOld.GetDeletionTimestamp().IsZero() && !e.ObjectNew.GetDeletionTimestamp().IsZero()
}

// KafkaReconciler watches KafkaInstance cluster-wide and registers or updates the PostgreSQL row.
type KafkaReconciler struct {
	client.Client
	CloudNamespace        string
	Kafka                 instance.KafkaInstanceService
	ResyncInterval        time.Duration
	RateLimiter           workqueue.TypedRateLimiter[ctrl.Request]
	DefaultKafkaNamespace string
	Recorder              instanceEventRecorder
}

func (r *KafkaReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var instance maasv1.KafkaInstance
	if err := r.Get(ctx, req.NamespacedName, &instance); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if skipUnclaimed(instance.Spec.OperatorNamespace, r.CloudNamespace) {
		log.InfoC(ctx, "skip KafkaInstance %s/%s: operatorNamespace %q is not %q",
			req.Namespace, req.Name, instance.Spec.OperatorNamespace, r.CloudNamespace)
		return ctrl.Result{}, nil
	}
	ctx = context.WithValue(ctx, logging.RequestIdContextName, "operator-"+uuid.NewString()) //nolint:staticcheck // the MaaS log format reads the request id from this string key
	result, err := r.apply(ctx, &instance)
	if err != nil {
		log.ErrorC(ctx, "KafkaInstance %s/%s: reconcile failed: %v", req.Namespace, req.Name, err)
	}
	return result, err
}

// SetupWithManager watches every namespace with instanceWatchPredicates.
func (r *KafkaReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return completeInstanceWatch(mgr, &maasv1.KafkaInstance{}, r, r.RateLimiter)
}

// RabbitReconciler watches RabbitInstance cluster-wide and registers or updates the PostgreSQL row.
type RabbitReconciler struct {
	client.Client
	CloudNamespace         string
	Rabbit                 instance.RabbitInstanceService
	ResyncInterval         time.Duration
	RateLimiter            workqueue.TypedRateLimiter[ctrl.Request]
	DefaultRabbitNamespace string
	Recorder               instanceEventRecorder
}

func (r *RabbitReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var instance maasv1.RabbitInstance
	if err := r.Get(ctx, req.NamespacedName, &instance); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if skipUnclaimed(instance.Spec.OperatorNamespace, r.CloudNamespace) {
		log.InfoC(ctx, "skip RabbitInstance %s/%s: operatorNamespace %q is not %q",
			req.Namespace, req.Name, instance.Spec.OperatorNamespace, r.CloudNamespace)
		return ctrl.Result{}, nil
	}
	ctx = context.WithValue(ctx, logging.RequestIdContextName, "operator-"+uuid.NewString()) //nolint:staticcheck // the MaaS log format reads the request id from this string key
	result, err := r.apply(ctx, &instance)
	if err != nil {
		log.ErrorC(ctx, "RabbitInstance %s/%s: reconcile failed: %v", req.Namespace, req.Name, err)
	}
	return result, err
}

// SetupWithManager watches every namespace with instanceWatchPredicates.
func (r *RabbitReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return completeInstanceWatch(mgr, &maasv1.RabbitInstance{}, r, r.RateLimiter)
}

func completeInstanceWatch(mgr ctrl.Manager, object client.Object, reconciler reconcileFunc, limiter workqueue.TypedRateLimiter[ctrl.Request]) error {
	builder := ctrl.NewControllerManagedBy(mgr).For(object)
	for _, p := range instanceWatchPredicates() {
		builder = builder.WithEventFilter(p)
	}
	if limiter != nil {
		builder = builder.WithOptions(controller.TypedOptions[ctrl.Request]{RateLimiter: limiter})
	}
	return builder.Complete(reconciler)
}

// reconcileFunc is the controller-runtime reconciler Complete accepts.
type reconcileFunc interface {
	Reconcile(context.Context, ctrl.Request) (ctrl.Result, error)
}

func skipUnclaimed(operatorNamespace, cloudNamespace string) bool {
	return operatorNamespace != cloudNamespace
}
