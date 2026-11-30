package operator

import (
	ctrl "sigs.k8s.io/controller-runtime"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
)

const leaseName = "maas-operator-leader"

// ManagerOptions elects one watcher with Lease maas-operator-leader in cloudNamespace.
// The cache is cluster-wide. Metrics and probes are not bound, so they do not take Fiber's port.
func ManagerOptions(cloudNamespace string) ctrl.Options {
	return ctrl.Options{
		Scheme:                        Scheme(),
		LeaderElection:                true,
		LeaderElectionID:              leaseName,
		LeaderElectionNamespace:       cloudNamespace,
		LeaderElectionResourceLock:    "leases",
		LeaderElectionReleaseOnCancel: true,
		Metrics:                       metricsserver.Options{BindAddress: "0"},
		HealthProbeBindAddress:        "0",
	}
}
