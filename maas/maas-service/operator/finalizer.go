package operator

import (
	"context"

	maasv1 "github.com/netcracker/qubership-maas/operator/api/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

const instanceFinalizer = "maas.netcracker.com/instance"

func isDeleting(obj metav1.Object) bool {
	timestamp := obj.GetDeletionTimestamp()
	return timestamp != nil && !timestamp.IsZero()
}

// ensureFinalizer keeps the custom resource until delete hands the PostgreSQL row back to REST.
func ensureFinalizer(ctx context.Context, writer client.Client, obj client.Object) error {
	if controllerutil.ContainsFinalizer(obj, instanceFinalizer) {
		return nil
	}
	base := obj.DeepCopyObject().(client.Object)
	controllerutil.AddFinalizer(obj, instanceFinalizer)
	return writer.Patch(ctx, obj, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{}))
}

func removeFinalizer(ctx context.Context, writer client.Client, obj client.Object) error {
	if !controllerutil.ContainsFinalizer(obj, instanceFinalizer) {
		return nil
	}
	base := obj.DeepCopyObject().(client.Object)
	controllerutil.RemoveFinalizer(obj, instanceFinalizer)
	return writer.Patch(ctx, obj, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{}))
}

func (r *KafkaReconciler) releaseKafka(ctx context.Context, cr *maasv1.KafkaInstance) error {
	if !controllerutil.ContainsFinalizer(cr, instanceFinalizer) {
		return nil
	}
	stored, err := r.Kafka.GetKafkaInstances(ctx)
	if err != nil {
		return err
	}
	for _, instance := range listedInstances(stored) {
		if instance.CRNamespace == cr.Namespace && instance.CRName == cr.Name {
			log.InfoC(ctx, "KafkaInstance %s/%s: deleting, clearing ownership of instance %s", cr.Namespace, cr.Name, instance.Id)
			if err := r.Kafka.ClearOperatorOwnership(ctx, instance.Id); err != nil {
				return err
			}
			break
		}
	}
	if err := removeFinalizer(ctx, r.Client, cr); err != nil {
		return err
	}
	log.InfoC(ctx, "KafkaInstance %s/%s: finalizer removed, instance handed back to REST", cr.Namespace, cr.Name)
	return nil
}

func (r *RabbitReconciler) releaseRabbit(ctx context.Context, cr *maasv1.RabbitInstance) error {
	if !controllerutil.ContainsFinalizer(cr, instanceFinalizer) {
		return nil
	}
	stored, err := r.Rabbit.GetRabbitInstances(ctx)
	if err != nil {
		return err
	}
	for _, instance := range listedInstances(stored) {
		if instance.CRNamespace == cr.Namespace && instance.CRName == cr.Name {
			log.InfoC(ctx, "RabbitInstance %s/%s: deleting, clearing ownership of instance %s", cr.Namespace, cr.Name, instance.Id)
			if err := r.Rabbit.ClearOperatorOwnership(ctx, instance.Id); err != nil {
				return err
			}
			break
		}
	}
	if err := removeFinalizer(ctx, r.Client, cr); err != nil {
		return err
	}
	log.InfoC(ctx, "RabbitInstance %s/%s: finalizer removed, instance handed back to REST", cr.Namespace, cr.Name)
	return nil
}

func conditionUnchanged(status maasv1.OperatorStatus, condition metav1.Condition) bool {
	existing := meta.FindStatusCondition(status.Conditions, condition.Type)
	return existing != nil && existing.Status == condition.Status && existing.Reason == condition.Reason && existing.Message == condition.Message
}
