package operator

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/netcracker/qubership-maas/msg"
	maasv1 "github.com/netcracker/qubership-maas/operator/api/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	reasonRegistered            = "InstanceRegistered"
	reasonSecretError           = "SecretError"
	reasonHealthCheckFailed     = "HealthCheckFailed"
	reasonInvalidSpec           = "InvalidSpec"
	reasonDuplicateInstanceName = "DuplicateInstanceName"
	reasonDuplicateNamespace    = "DuplicateNamespace"
	phaseSucceeded              = "Succeeded"
	phaseBackingOff             = "BackingOff"
	phaseInvalidConfiguration   = "InvalidConfiguration"
	conditionReady              = "Ready"
	conditionStalled            = "Stalled"
)

func (r *KafkaReconciler) apply(ctx context.Context, cr *maasv1.KafkaInstance) (ctrl.Result, error) {
	if cr.DeletionTimestamp != nil && !cr.DeletionTimestamp.IsZero() {
		log.InfoC(ctx, "KafkaInstance %s/%s is terminating; delete handling is a later section", cr.Namespace, cr.Name)
		return ctrl.Result{}, nil
	}
	if r.Kafka == nil {
		return ctrl.Result{}, errors.New("kafka instance service is not configured")
	}
	loaded, revisions, err := readSecrets(ctx, r.Client, cr.Namespace, kafkaSecretNames(cr.Spec))
	if err != nil {
		return r.finishKafka(ctx, cr, failureDecision(err))
	}
	revisions[revisionKeyRefresh] = cr.Annotations[refreshAnnotation]
	mappedInstance, err := mapKafkaInstance(cr, loaded, cr.Namespace)
	if err != nil {
		return r.finishKafka(ctx, cr, failureDecision(err))
	}
	if skipApply(cr.Status, cr.Generation, revisions) {
		return ctrl.Result{RequeueAfter: r.resyncInterval()}, nil
	}
	existingInstances, err := r.Kafka.GetKafkaInstances(ctx)
	if err != nil {
		return r.finishKafka(ctx, cr, failureDecision(err))
	}
	instanceBinding := resolveKafkaInstance(
		listedInstances(existingInstances),
		cr.Namespace,
		cr.Name,
		kafkaHostKey(cr.Spec.Address.BootstrapServers),
	)
	if instanceBinding.failure != nil {
		return r.finishKafka(ctx, cr, stalledDecision(instanceBinding.failure, revisions))
	}
	mappedInstance.Id = instanceBinding.id
	if instanceBinding.currentDefault {
		mappedInstance.Default = true
	}
	var writeErr error
	switch instanceBinding.action {
	case registerInstance:
		_, writeErr = r.Kafka.Register(ctx, mappedInstance)
	case updateInstance:
		_, writeErr = r.Kafka.Update(ctx, mappedInstance)
	}
	if writeErr != nil {
		decision := failureDecision(writeErr)
		if !decision.transient {
			decision.revisions = revisions
		}
		return r.finishKafka(ctx, cr, decision)
	}
	return r.finishKafka(ctx, cr, successDecision(instanceBinding.id, revisions))
}

func (r *RabbitReconciler) apply(ctx context.Context, cr *maasv1.RabbitInstance) (ctrl.Result, error) {
	if cr.DeletionTimestamp != nil && !cr.DeletionTimestamp.IsZero() {
		log.InfoC(ctx, "RabbitInstance %s/%s is terminating; delete handling is a later section", cr.Namespace, cr.Name)
		return ctrl.Result{}, nil
	}
	if r.Rabbit == nil {
		return ctrl.Result{}, errors.New("rabbit instance service is not configured")
	}
	loaded, revisions, err := readSecrets(ctx, r.Client, cr.Namespace, []string{cr.Spec.CredentialsSecretRef.Name})
	if err != nil {
		return r.finishRabbit(ctx, cr, failureDecision(err))
	}
	revisions[revisionKeyRefresh] = cr.Annotations[refreshAnnotation]
	mappedInstance, err := mapRabbitInstance(cr, loaded, cr.Namespace)
	if err != nil {
		return r.finishRabbit(ctx, cr, failureDecision(err))
	}
	if skipApply(cr.Status, cr.Generation, revisions) {
		return ctrl.Result{RequeueAfter: r.resyncInterval()}, nil
	}
	existingInstances, err := r.Rabbit.GetRabbitInstances(ctx)
	if err != nil {
		return r.finishRabbit(ctx, cr, failureDecision(err))
	}
	instanceBinding := resolveRabbitInstance(
		listedInstances(existingInstances),
		cr.Namespace,
		cr.Name,
		rabbitURLKey(cr.Spec.AmqpURL),
	)
	if instanceBinding.failure != nil {
		return r.finishRabbit(ctx, cr, stalledDecision(instanceBinding.failure, revisions))
	}
	mappedInstance.Id = instanceBinding.id
	if instanceBinding.currentDefault {
		mappedInstance.Default = true
	}
	var writeErr error
	switch instanceBinding.action {
	case registerInstance:
		_, writeErr = r.Rabbit.Register(ctx, mappedInstance)
	case updateInstance:
		_, writeErr = r.Rabbit.Update(ctx, mappedInstance)
	}
	if writeErr != nil {
		decision := failureDecision(writeErr)
		if !decision.transient {
			decision.revisions = revisions
		}
		return r.finishRabbit(ctx, cr, decision)
	}
	return r.finishRabbit(ctx, cr, successDecision(instanceBinding.id, revisions))
}

// applyDecision is the status patch and the work-queue result for one reconcile.
type applyDecision struct {
	// reason is the Ready and Stalled condition reason, such as InstanceRegistered or SecretError.
	reason string
	// message is the Ready and Stalled condition message. Both conditions get the same text.
	message string
	// ready is the Ready condition status.
	ready metav1.ConditionStatus
	// stalled is the Stalled condition status. True means the spec will not succeed until it changes.
	stalled metav1.ConditionStatus
	// phase is status.phase: Succeeded, BackingOff, or InvalidConfiguration.
	phase string
	// transient returns message as an error so the rate limiter retries. RequeueAfter is then ignored.
	transient bool
	// resync queues another reconcile after the resync interval. Ignored when transient is set.
	resync bool
	// alias is the PostgreSQL instance id written to status.alias.
	alias string
	// setAlias writes alias. Left false on failure so an id already stored is kept.
	setAlias bool
	// revisions are Secret resourceVersions plus the refresh annotation, compared by skipApply.
	revisions map[string]string
	// stamp writes observedGeneration and secretRevisions. A transient failure leaves them unchanged.
	stamp bool
	// requestID is the new UUID stored in status.lastRequestId.
	requestID string
}

func successDecision(id string, revisions map[string]string) applyDecision {
	return applyDecision{
		reason:    reasonRegistered,
		message:   fmt.Sprintf("instance %q is registered", id),
		ready:     metav1.ConditionTrue,
		stalled:   metav1.ConditionFalse,
		phase:     phaseSucceeded,
		resync:    true,
		alias:     id,
		setAlias:  true,
		revisions: revisions,
		stamp:     true,
		requestID: uuid.NewString(),
	}
}

func stalledDecision(failure *applyFailure, revisions map[string]string) applyDecision {
	return applyDecision{
		reason:    failure.reason,
		message:   failure.message,
		ready:     metav1.ConditionFalse,
		stalled:   metav1.ConditionTrue,
		phase:     phaseInvalidConfiguration,
		revisions: revisions,
		stamp:     true,
		requestID: uuid.NewString(),
	}
}

func failureDecision(err error) applyDecision {
	decision := applyDecision{
		ready:     metav1.ConditionFalse,
		stalled:   metav1.ConditionFalse,
		phase:     phaseBackingOff,
		transient: true,
		requestID: uuid.NewString(),
		message:   "apply failed",
		reason:    reasonHealthCheckFailed,
	}
	var secretErr *secretError
	switch {
	case errors.As(err, &secretErr):
		decision.reason = reasonSecretError
		decision.message = secretErr.message
	case errors.Is(err, msg.BadRequest):
		decision.reason = reasonHealthCheckFailed
		decision.message = "health check failed"
	case errors.Is(err, msg.Conflict) && strings.Contains(err.Error(), "cr_namespace"):
		decision.reason = reasonDuplicateNamespace
		decision.message = err.Error()
		decision.stalled = metav1.ConditionTrue
		decision.phase = phaseInvalidConfiguration
		decision.transient = false
		decision.stamp = true
	case errors.Is(err, msg.Conflict) && strings.Contains(err.Error(), "already registered"):
		decision.reason = reasonDuplicateInstanceName
		decision.message = err.Error()
		decision.stalled = metav1.ConditionTrue
		decision.phase = phaseInvalidConfiguration
		decision.transient = false
		decision.stamp = true
	case errors.Is(err, msg.Conflict):
		decision.reason = reasonInvalidSpec
		decision.message = err.Error()
		decision.stalled = metav1.ConditionTrue
		decision.phase = phaseInvalidConfiguration
		decision.transient = false
		decision.stamp = true
	}
	return decision
}

func skipApply(status maasv1.OperatorStatus, generation int64, revisions map[string]string) bool {
	if status.ObservedGeneration != generation || !maps.Equal(status.SecretRevisions, revisions) {
		return false
	}
	ready := meta.FindStatusCondition(status.Conditions, conditionReady)
	return ready != nil && ready.Status == metav1.ConditionTrue && ready.Reason == reasonRegistered
}

func (r *KafkaReconciler) resyncInterval() time.Duration {
	if r.ResyncInterval > 0 {
		return r.ResyncInterval
	}
	return defaultResyncInterval
}

func (r *RabbitReconciler) resyncInterval() time.Duration {
	if r.ResyncInterval > 0 {
		return r.ResyncInterval
	}
	return defaultResyncInterval
}

func (r *KafkaReconciler) finishKafka(ctx context.Context, cr *maasv1.KafkaInstance, decision applyDecision) (ctrl.Result, error) {
	if err := patchStatus(ctx, r.Client, cr, &cr.Status, decision); err != nil {
		return ctrl.Result{}, err
	}
	return decision.result(r.resyncInterval())
}

func (r *RabbitReconciler) finishRabbit(ctx context.Context, cr *maasv1.RabbitInstance, decision applyDecision) (ctrl.Result, error) {
	if err := patchStatus(ctx, r.Client, cr, &cr.Status, decision); err != nil {
		return ctrl.Result{}, err
	}
	return decision.result(r.resyncInterval())
}

func (d applyDecision) result(resync time.Duration) (ctrl.Result, error) {
	if d.transient {
		return ctrl.Result{}, errors.New(d.message)
	}
	if d.resync {
		return ctrl.Result{RequeueAfter: resync}, nil
	}
	return ctrl.Result{}, nil
}

func patchStatus(ctx context.Context, writer client.Client, obj client.Object, status *maasv1.OperatorStatus, decision applyDecision) error {
	base := obj.DeepCopyObject().(client.Object)
	status.Phase = decision.phase
	status.LastRequestId = decision.requestID
	if decision.setAlias {
		status.Alias = decision.alias
	}
	if decision.stamp {
		status.ObservedGeneration = obj.GetGeneration()
		status.SecretRevisions = decision.revisions
	}
	now := metav1.Now()
	meta.SetStatusCondition(&status.Conditions, metav1.Condition{
		Type:               conditionReady,
		Status:             decision.ready,
		Reason:             decision.reason,
		Message:            decision.message,
		ObservedGeneration: obj.GetGeneration(),
		LastTransitionTime: now,
	})
	meta.SetStatusCondition(&status.Conditions, metav1.Condition{
		Type:               conditionStalled,
		Status:             decision.stalled,
		Reason:             decision.reason,
		Message:            decision.message,
		ObservedGeneration: obj.GetGeneration(),
		LastTransitionTime: now,
	})
	return writer.Status().Patch(ctx, obj, client.MergeFrom(base))
}
