// Package operator runs the in-process Kubernetes operator of maas-service.
package operator

import (
	"context"
	"fmt"
	"os"

	"github.com/netcracker/qubership-core-lib-go/v3/configloader"
	"github.com/netcracker/qubership-core-lib-go/v3/logging"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	maasv1 "github.com/netcracker/qubership-maas/api/v1"
)

// leaseName matches the Lease described by the operator Role in the Helm chart.
const leaseName = "maas-operator-leader"

var log = logging.GetLogger("maas-operator")

// Enabled reports whether the in-process operator is enabled (OPERATOR_ENABLED).
func Enabled() bool {
	return configloader.GetKoanf().Bool("operator.enabled")
}

// Start runs the operator in the background until ctx is cancelled. Only the
// replica holding the leader Lease reconciles MaaSTenant resources assigned to
// the MaaS namespace.
func Start(ctx context.Context, tenantService TenantService) error {
	cloudNamespace := os.Getenv("CLOUD_NAMESPACE")
	if cloudNamespace == "" {
		return fmt.Errorf("CLOUD_NAMESPACE env var is not set")
	}
	restConfig, err := ctrl.GetConfig()
	if err != nil {
		return fmt.Errorf("create Kubernetes config: %w", err)
	}
	return start(ctx, restConfig, cloudNamespace, tenantService)
}

func start(ctx context.Context, restConfig *rest.Config, cloudNamespace string, tenantService TenantService) error {
	mgr, err := newManager(restConfig, cloudNamespace)
	if err != nil {
		return err
	}
	reconciler := &MaaSTenantReconciler{Client: mgr.GetClient(), Tenants: tenantService, MyNamespace: cloudNamespace}
	if err := reconciler.SetupWithManager(mgr); err != nil {
		return fmt.Errorf("register MaaSTenant controller: %w", err)
	}

	go func() {
		if err := mgr.Start(ctx); err != nil {
			log.ErrorC(ctx, "Operator manager stopped: %v", err)
		}
	}()
	log.InfoC(ctx, "MaaS operator started in namespace %s", cloudNamespace)
	return nil
}

// newManager creates the manager that caches only MaaSTenant resources assigned
// to cloudNamespace and elects its leader in that namespace.
func newManager(restConfig *rest.Config, cloudNamespace string) (ctrl.Manager, error) {
	scheme := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(maasv1.AddToScheme(scheme))

	mgr, err := ctrl.NewManager(restConfig, ctrl.Options{
		Scheme:                        scheme,
		Metrics:                       metricsserver.Options{BindAddress: "0"},
		HealthProbeBindAddress:        "0",
		LeaderElection:                true,
		LeaderElectionID:              leaseName,
		LeaderElectionNamespace:       cloudNamespace,
		LeaderElectionReleaseOnCancel: true,
		Cache: cache.Options{
			ByObject: map[client.Object]cache.ByObject{
				&maasv1.MaaSTenant{}: {Field: fields.OneTermEqualSelector("spec.operatorNamespace", cloudNamespace)},
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("create operator manager: %w", err)
	}
	return mgr, nil
}
