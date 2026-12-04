package operator

import (
	"context"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/util/workqueue"
	ctrl "sigs.k8s.io/controller-runtime"
)

const (
	defaultResyncInterval = 10 * time.Minute
	defaultBackoffBase    = time.Second
	defaultBackoffMax     = 5 * time.Minute
	backoffJitter         = 0.1
)

// DurationSetting parses a config value. An empty value uses fallback. An unparsable or
// non-positive value is logged and fallback is used.
func DurationSetting(raw string, fallback time.Duration) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(raw)
	if err != nil || parsed <= 0 {
		log.ErrorC(context.Background(), "invalid duration %q, using %s", raw, fallback)
		return fallback
	}
	return parsed
}

// newBackoffLimiter retries transient apply errors from 1s, doubling, capped at 5m, with 10% jitter.
func newBackoffLimiter() workqueue.TypedRateLimiter[ctrl.Request] {
	inner := workqueue.NewTypedItemExponentialFailureRateLimiter[ctrl.Request](defaultBackoffBase, defaultBackoffMax)
	return jitterLimiter{inner: inner, max: defaultBackoffMax}
}

type jitterLimiter struct {
	inner workqueue.TypedRateLimiter[ctrl.Request]
	max   time.Duration
}

func (j jitterLimiter) When(item ctrl.Request) time.Duration {
	delay := wait.Jitter(j.inner.When(item), backoffJitter)
	if delay > j.max {
		return j.max
	}
	return delay
}

func (j jitterLimiter) NumRequeues(item ctrl.Request) int {
	return j.inner.NumRequeues(item)
}

func (j jitterLimiter) Forget(item ctrl.Request) {
	j.inner.Forget(item)
}
