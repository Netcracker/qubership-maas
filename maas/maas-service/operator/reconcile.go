package operator

import (
	"context"
	"time"

	maasv1 "github.com/netcracker/qubership-maas/operator/api/v1"
	"github.com/netcracker/qubership-maas/service/instance"
	"k8s.io/client-go/util/workqueue"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
)

// instanceWatchPredicates is empty on purpose. A GenerationChangedPredicate would drop
// the maas.netcracker.com/refresh annotation, which does not bump metadata.generation.
func instanceWatchPredicates() []predicate.Predicate {
	return nil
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
	return r.apply(ctx, &instance)
}

// SetupWithManager watches every namespace. No generation predicate, so a refresh annotation enqueues a reconcile.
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
	return r.apply(ctx, &instance)
}

// SetupWithManager watches every namespace. No generation predicate, so a refresh annotation enqueues a reconcile.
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
