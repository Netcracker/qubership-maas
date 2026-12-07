package operator

import (
	"context"
	"fmt"

	"github.com/netcracker/qubership-maas/model"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	conditionDefault    = "Default"
	reasonConfigured    = "Configured"
	reasonForcedDefault = "ForcedDefault"
	reasonNotDefault    = "NotDefault"
)

// reconcileKafkaDefaultCondition calls SetDefault when DEFAULT_KAFKA_INSTANCE names this namespace,
// then returns the Default condition. Nil before any row is default.
func (r *KafkaReconciler) reconcileKafkaDefaultCondition(ctx context.Context, namespace, crInstanceID string) (*metav1.Condition, error) {
	if crInstanceID == "" {
		return nil, nil
	}
	currentDefaultInstance, err := r.Kafka.GetDefault(ctx)
	if err != nil {
		return nil, err
	}
	currentDefaultInstanceID := ""
	if currentDefaultInstance != nil {
		currentDefaultInstanceID = currentDefaultInstance.Id
	}
	if r.DefaultKafkaNamespace != "" && r.DefaultKafkaNamespace == namespace && currentDefaultInstanceID != crInstanceID {
		if _, err := r.Kafka.SetDefault(ctx, &model.KafkaInstance{Id: crInstanceID}); err != nil {
			return nil, err
		}
		log.InfoC(ctx, "KafkaInstance in namespace %s: instance %s set as default (DEFAULT_KAFKA_INSTANCE)", namespace, crInstanceID)
		currentDefaultInstanceID = crInstanceID
	}
	return defaultCondition(crInstanceID, namespace, r.DefaultKafkaNamespace, currentDefaultInstanceID), nil
}

// reconcileRabbitDefaultCondition calls SetDefault when DEFAULT_RABBIT_INSTANCE names this namespace,
// then returns the Default condition. Nil before any row is default.
func (r *RabbitReconciler) reconcileRabbitDefaultCondition(ctx context.Context, namespace, crInstanceID string) (*metav1.Condition, error) {
	if crInstanceID == "" {
		return nil, nil
	}
	currentDefaultInstance, err := r.Rabbit.GetDefault(ctx)
	if err != nil {
		return nil, err
	}
	currentDefaultInstanceID := ""
	if currentDefaultInstance != nil {
		currentDefaultInstanceID = currentDefaultInstance.Id
	}
	if r.DefaultRabbitNamespace != "" && r.DefaultRabbitNamespace == namespace && currentDefaultInstanceID != crInstanceID {
		if _, err := r.Rabbit.SetDefault(ctx, &model.RabbitInstance{Id: crInstanceID}); err != nil {
			return nil, err
		}
		log.InfoC(ctx, "RabbitInstance in namespace %s: instance %s set as default (DEFAULT_RABBIT_INSTANCE)", namespace, crInstanceID)
		currentDefaultInstanceID = crInstanceID
	}
	return defaultCondition(crInstanceID, namespace, r.DefaultRabbitNamespace, currentDefaultInstanceID), nil
}

// defaultCondition reports PostgreSQL's default. Configured means the param names this namespace.
// ForcedDefault means this row is default and the param does not. NotDefault names the other id.
func defaultCondition(crInstanceID, namespace, defaultInstanceNamespace, currentDefaultInstanceID string) *metav1.Condition {
	if currentDefaultInstanceID == "" {
		return nil
	}
	condition := &metav1.Condition{Type: conditionDefault}
	if currentDefaultInstanceID == crInstanceID {
		condition.Status = metav1.ConditionTrue
		if defaultInstanceNamespace != "" && defaultInstanceNamespace == namespace {
			condition.Reason = reasonConfigured
			condition.Message = fmt.Sprintf("namespace %q is the configured default", namespace)
			return condition
		}
		condition.Reason = reasonForcedDefault
		condition.Message = fmt.Sprintf("instance %q is the default", crInstanceID)
		return condition
	}
	condition.Status = metav1.ConditionFalse
	condition.Reason = reasonNotDefault
	condition.Message = fmt.Sprintf("instance %q is the default", currentDefaultInstanceID)
	return condition
}
