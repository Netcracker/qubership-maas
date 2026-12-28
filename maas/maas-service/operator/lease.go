package operator

import (
	maasv1 "github.com/netcracker/qubership-maas/operator/api/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/fields"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
)

const leaseName = "maas-operator-leader"

// operatorNamespaceField is the selectable field on both instance CRDs.
const operatorNamespaceField = "spec.operatorNamespace"

// ManagerOptions elects one watcher with Lease maas-operator-leader in cloudNamespace.
// The cache is cluster-wide but holds only CRs whose spec.operatorNamespace is cloudNamespace.
// Secrets are never cached: a cached read would list and watch Secrets in every namespace,
// and the operator has only get on Secrets in broker namespaces.
// Metrics and probes are not bound, so they do not take Fiber's port.
func ManagerOptions(cloudNamespace string) ctrl.Options {
	claimed := cache.ByObject{Field: fields.OneTermEqualSelector(operatorNamespaceField, cloudNamespace)}
	return ctrl.Options{
		Scheme:                        Scheme(),
		LeaderElection:                true,
		LeaderElectionID:              leaseName,
		LeaderElectionNamespace:       cloudNamespace,
		LeaderElectionResourceLock:    "leases",
		LeaderElectionReleaseOnCancel: true,
		Metrics:                       metricsserver.Options{BindAddress: "0"},
		HealthProbeBindAddress:        "0",
		Cache: cache.Options{ByObject: map[client.Object]cache.ByObject{
			&maasv1.KafkaInstance{}:  claimed,
			&maasv1.RabbitInstance{}: claimed,
		}},
		Client: client.Options{Cache: &client.CacheOptions{DisableFor: []client.Object{&corev1.Secret{}}}},
	}
}
