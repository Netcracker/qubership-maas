package operator

import (
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// instanceEventRecorder emits Ready and Stalled reasons. A nil recorder means events are off.
type instanceEventRecorder interface {
	Eventf(regarding runtime.Object, related runtime.Object, eventtype, reason, action, note string, args ...any)
}

func emitInstanceEvent(recorder instanceEventRecorder, obj client.Object, previousReason string, decision applyDecision) {
	if recorder == nil || decision.reason == "" || decision.reason == previousReason {
		return
	}
	eventType := corev1.EventTypeWarning
	if decision.reason == reasonRegistered {
		eventType = corev1.EventTypeNormal
	}
	recorder.Eventf(obj, nil, eventType, decision.reason, decision.reason, decision.message)
}
