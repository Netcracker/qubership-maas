package operator

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/netcracker/qubership-core-lib-go/v3/logging"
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
	if r.Kafka == nil {
		return ctrl.Result{}, errors.New("kafka instance service is not configured")
	}
	if isDeleting(cr) {
		if err := r.releaseKafka(ctx, cr); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}
	loadedSecretsMap, secretResourceVersions, err := readSecrets(ctx, r.Client, cr.Namespace, kafkaSecretNames(cr.Spec))
	if err != nil {
		return r.finishKafka(ctx, cr, failureDecision(err))
	}
	secretResourceVersions[revisionKeyRefresh] = cr.Annotations[refreshAnnotation]
	mappedInstanceRegistration, err := mapKafkaCrToInstanceRegistration(cr, loadedSecretsMap, cr.Namespace)
	if err != nil {
		return r.finishKafka(ctx, cr, failureDecision(err))
	}
	existingInstances, listErr := r.Kafka.GetKafkaInstances(ctx)
	if skipApply(cr.Status, cr.Generation, secretResourceVersions) {
		if listErr != nil {
			// The CR is applied; a database blip must not mark it BackingOff.
			return ctrl.Result{}, listErr
		}
		driftFields := kafkaRowDrift(listedInstances(existingInstances), cr, mappedInstanceRegistration)
		if len(driftFields) == 0 {
			// DEFAULT_KAFKA_INSTANCE can change on the MaaS process without a custom resource change.
			if err := r.refreshKafkaDefault(ctx, cr); err != nil {
				return ctrl.Result{}, err
			}
			return ctrl.Result{RequeueAfter: r.resyncInterval()}, nil
		}
		log.WarnC(ctx, "KafkaInstance %s/%s: row differs from custom resource (%s), applying again", cr.Namespace, cr.Name, strings.Join(driftFields, ","))
	}
	if listErr != nil {
		return r.finishKafka(ctx, cr, failureDecision(listErr))
	}
	instanceBinding := resolveKafkaInstance(
		listedInstances(existingInstances),
		cr.Namespace,
		cr.Name,
		kafkaHostKey(cr.Spec.Address.BootstrapServers),
	)
	if instanceBinding.failure != nil {
		return r.finishKafka(ctx, cr, resolveFailureDecision(instanceBinding.failure, secretResourceVersions))
	}
	mappedInstanceRegistration.Id = instanceBinding.instanceID
	if instanceBinding.currentDefault {
		mappedInstanceRegistration.Default = true
	}
	if err := ensureFinalizer(ctx, r.Client, cr); err != nil {
		return ctrl.Result{}, err
	}
	var writeErr error
	switch instanceBinding.action {
	case registerInstance:
		log.InfoC(ctx, "KafkaInstance %s/%s: apply generation=%d action=register instance=%s", cr.Namespace, cr.Name, cr.Generation, instanceBinding.instanceID)
		_, writeErr = r.Kafka.Register(ctx, mappedInstanceRegistration)
	case updateInstance:
		log.InfoC(ctx, "KafkaInstance %s/%s: apply generation=%d action=update instance=%s", cr.Namespace, cr.Name, cr.Generation, instanceBinding.instanceID)
		_, writeErr = r.Kafka.Update(ctx, mappedInstanceRegistration)
	}
	if writeErr != nil {
		decision := failureDecision(writeErr)
		if !decision.transient {
			decision.secretResourceVersions = secretResourceVersions
		}
		return r.finishKafka(ctx, cr, decision)
	}
	defaultCondition, err := r.reconcileKafkaDefaultCondition(ctx, cr.Namespace, instanceBinding.instanceID)
	if err != nil {
		return ctrl.Result{}, err
	}
	decision := successDecision(instanceBinding.instanceID, secretResourceVersions)
	decision.defaultCondition = defaultCondition
	return r.finishKafka(ctx, cr, decision)
}

func (r *RabbitReconciler) apply(ctx context.Context, cr *maasv1.RabbitInstance) (ctrl.Result, error) {
	if r.Rabbit == nil {
		return ctrl.Result{}, errors.New("rabbit instance service is not configured")
	}
	if isDeleting(cr) {
		if err := r.releaseRabbit(ctx, cr); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}
	loadedSecretsMap, secretResourceVersions, err := readSecrets(ctx, r.Client, cr.Namespace, []string{cr.Spec.CredentialsSecretRef.Name})
	if err != nil {
		return r.finishRabbit(ctx, cr, failureDecision(err))
	}
	secretResourceVersions[revisionKeyRefresh] = cr.Annotations[refreshAnnotation]
	mappedInstanceRegistration, err := mapRabbitCrToInstanceRegistration(cr, loadedSecretsMap, cr.Namespace)
	if err != nil {
		return r.finishRabbit(ctx, cr, failureDecision(err))
	}
	existingInstances, listErr := r.Rabbit.GetRabbitInstances(ctx)
	if skipApply(cr.Status, cr.Generation, secretResourceVersions) {
		if listErr != nil {
			// The CR is applied; a database blip must not mark it BackingOff.
			return ctrl.Result{}, listErr
		}
		driftFields := rabbitRowDrift(listedInstances(existingInstances), cr, mappedInstanceRegistration)
		if len(driftFields) == 0 {
			// DEFAULT_RABBIT_INSTANCE can change on the MaaS process without a custom resource change.
			if err := r.refreshRabbitDefault(ctx, cr); err != nil {
				return ctrl.Result{}, err
			}
			return ctrl.Result{RequeueAfter: r.resyncInterval()}, nil
		}
		log.WarnC(ctx, "RabbitInstance %s/%s: row differs from custom resource (%s), applying again", cr.Namespace, cr.Name, strings.Join(driftFields, ","))
	}
	if listErr != nil {
		return r.finishRabbit(ctx, cr, failureDecision(listErr))
	}
	instanceBinding := resolveRabbitInstance(
		listedInstances(existingInstances),
		cr.Namespace,
		cr.Name,
		rabbitURLKey(cr.Spec.AmqpURL),
	)
	if instanceBinding.failure != nil {
		return r.finishRabbit(ctx, cr, resolveFailureDecision(instanceBinding.failure, secretResourceVersions))
	}
	mappedInstanceRegistration.Id = instanceBinding.instanceID
	if instanceBinding.currentDefault {
		mappedInstanceRegistration.Default = true
	}
	if err := ensureFinalizer(ctx, r.Client, cr); err != nil {
		return ctrl.Result{}, err
	}
	var writeErr error
	switch instanceBinding.action {
	case registerInstance:
		log.InfoC(ctx, "RabbitInstance %s/%s: apply generation=%d action=register instance=%s", cr.Namespace, cr.Name, cr.Generation, instanceBinding.instanceID)
		_, writeErr = r.Rabbit.Register(ctx, mappedInstanceRegistration)
	case updateInstance:
		log.InfoC(ctx, "RabbitInstance %s/%s: apply generation=%d action=update instance=%s", cr.Namespace, cr.Name, cr.Generation, instanceBinding.instanceID)
		_, writeErr = r.Rabbit.Update(ctx, mappedInstanceRegistration)
	}
	if writeErr != nil {
		decision := failureDecision(writeErr)
		if !decision.transient {
			decision.secretResourceVersions = secretResourceVersions
		}
		return r.finishRabbit(ctx, cr, decision)
	}
	defaultCondition, err := r.reconcileRabbitDefaultCondition(ctx, cr.Namespace, instanceBinding.instanceID)
	if err != nil {
		return ctrl.Result{}, err
	}
	decision := successDecision(instanceBinding.instanceID, secretResourceVersions)
	decision.defaultCondition = defaultCondition
	return r.finishRabbit(ctx, cr, decision)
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
	// secretResourceVersions are Secret resourceVersions plus the refresh annotation, compared by skipApply.
	secretResourceVersions map[string]string
	// stamp writes observedGeneration and secretRevisions. A transient failure leaves them unchanged.
	stamp bool
	// defaultCondition is the Default status condition. Nil before any row is default.
	defaultCondition *metav1.Condition
}

func successDecision(instanceID string, secretResourceVersions map[string]string) applyDecision {
	return applyDecision{
		reason:                 reasonRegistered,
		message:                fmt.Sprintf("instance %q is registered", instanceID),
		ready:                  metav1.ConditionTrue,
		stalled:                metav1.ConditionFalse,
		phase:                  phaseSucceeded,
		resync:                 true,
		alias:                  instanceID,
		setAlias:               true,
		secretResourceVersions: secretResourceVersions,
		stamp:                  true,
	}
}

func resolveFailureDecision(failure *applyFailure, secretResourceVersions map[string]string) applyDecision {
	if !failure.stalled {
		return retryDecision(failure.reason, failure.message)
	}
	return stalledDecision(failure, secretResourceVersions)
}

// retryDecision backs off and retries without stamping, like a transient error.
func retryDecision(reason, message string) applyDecision {
	return applyDecision{
		reason:    reason,
		message:   message,
		ready:     metav1.ConditionFalse,
		stalled:   metav1.ConditionFalse,
		phase:     phaseBackingOff,
		transient: true,
	}
}

func stalledDecision(failure *applyFailure, secretResourceVersions map[string]string) applyDecision {
	return applyDecision{
		reason:                 failure.reason,
		message:                failure.message,
		ready:                  metav1.ConditionFalse,
		stalled:                metav1.ConditionTrue,
		phase:                  phaseInvalidConfiguration,
		secretResourceVersions: secretResourceVersions,
		stamp:                  true,
	}
}

func failureDecision(err error) applyDecision {
	decision := applyDecision{
		ready:     metav1.ConditionFalse,
		stalled:   metav1.ConditionFalse,
		phase:     phaseBackingOff,
		transient: true,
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

func skipApply(status maasv1.OperatorStatus, generation int64, secretResourceVersions map[string]string) bool {
	if status.ObservedGeneration != generation || !maps.Equal(status.SecretRevisions, secretResourceVersions) {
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

func (r *KafkaReconciler) refreshKafkaDefault(ctx context.Context, cr *maasv1.KafkaInstance) error {
	defaultCondition, err := r.reconcileKafkaDefaultCondition(ctx, cr.Namespace, cr.Status.Alias)
	if err != nil || defaultCondition == nil || conditionUnchanged(cr.Status, *defaultCondition) {
		return err
	}
	return patchDefaultCondition(ctx, r.Client, cr, &cr.Status, *defaultCondition)
}

func (r *RabbitReconciler) refreshRabbitDefault(ctx context.Context, cr *maasv1.RabbitInstance) error {
	defaultCondition, err := r.reconcileRabbitDefaultCondition(ctx, cr.Namespace, cr.Status.Alias)
	if err != nil || defaultCondition == nil || conditionUnchanged(cr.Status, *defaultCondition) {
		return err
	}
	return patchDefaultCondition(ctx, r.Client, cr, &cr.Status, *defaultCondition)
}

func (r *KafkaReconciler) finishKafka(ctx context.Context, cr *maasv1.KafkaInstance, decision applyDecision) (ctrl.Result, error) {
	previous := readyReason(cr.Status)
	if err := patchStatus(ctx, r.Client, cr, &cr.Status, decision); err != nil {
		return ctrl.Result{}, err
	}
	logResult(ctx, "KafkaInstance", cr, previous, decision)
	emitInstanceEvent(r.Recorder, cr, previous, decision)
	return decision.result(r.resyncInterval())
}

func (r *RabbitReconciler) finishRabbit(ctx context.Context, cr *maasv1.RabbitInstance, decision applyDecision) (ctrl.Result, error) {
	previous := readyReason(cr.Status)
	if err := patchStatus(ctx, r.Client, cr, &cr.Status, decision); err != nil {
		return ctrl.Result{}, err
	}
	logResult(ctx, "RabbitInstance", cr, previous, decision)
	emitInstanceEvent(r.Recorder, cr, previous, decision)
	return decision.result(r.resyncInterval())
}

// logResult logs every successful write and every new failure reason. A retry with the
// reason already in status is not logged again; Reconcile logs the returned error.
func logResult(ctx context.Context, kind string, cr client.Object, previousReason string, decision applyDecision) {
	switch {
	case decision.reason == reasonRegistered:
		log.InfoC(ctx, "%s %s/%s: %s %s instance=%s", kind, cr.GetNamespace(), cr.GetName(), decision.phase, decision.reason, decision.alias)
	case decision.stalled == metav1.ConditionTrue || decision.reason != previousReason:
		log.WarnC(ctx, "%s %s/%s: %s %s: %s", kind, cr.GetNamespace(), cr.GetName(), decision.phase, decision.reason, decision.message)
	}
}

func readyReason(status maasv1.OperatorStatus) string {
	ready := meta.FindStatusCondition(status.Conditions, conditionReady)
	if ready == nil {
		return ""
	}
	return ready.Reason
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
	status.LastRequestId, _ = ctx.Value(logging.RequestIdContextName).(string)
	if decision.setAlias {
		status.Alias = decision.alias
	}
	if decision.stamp {
		status.ObservedGeneration = obj.GetGeneration()
		status.SecretRevisions = decision.secretResourceVersions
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
	if decision.defaultCondition != nil {
		meta.SetStatusCondition(&status.Conditions, metav1.Condition{
			Type:               decision.defaultCondition.Type,
			Status:             decision.defaultCondition.Status,
			Reason:             decision.defaultCondition.Reason,
			Message:            decision.defaultCondition.Message,
			ObservedGeneration: obj.GetGeneration(),
			LastTransitionTime: now,
		})
	}
	return writer.Status().Patch(ctx, obj, client.MergeFrom(base))
}

func patchDefaultCondition(ctx context.Context, writer client.Client, obj client.Object, status *maasv1.OperatorStatus, condition metav1.Condition) error {
	base := obj.DeepCopyObject().(client.Object)
	meta.SetStatusCondition(&status.Conditions, metav1.Condition{
		Type:               condition.Type,
		Status:             condition.Status,
		Reason:             condition.Reason,
		Message:            condition.Message,
		ObservedGeneration: obj.GetGeneration(),
		LastTransitionTime: metav1.Now(),
	})
	return writer.Status().Patch(ctx, obj, client.MergeFrom(base))
}
