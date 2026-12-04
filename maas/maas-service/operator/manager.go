package operator

import (
	"context"
	"errors"
	"time"

	"github.com/netcracker/qubership-core-lib-go/v3/logging"
	maasv1 "github.com/netcracker/qubership-maas/operator/api/v1"
	"github.com/netcracker/qubership-maas/service/instance"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
)

var log = logging.GetLogger("operator")

// Config starts the in-process operator.
type Config struct {
	// Enabled is OPERATOR_ENABLED. False starts nothing.
	Enabled bool
	// CloudNamespace is CLOUD_NAMESPACE. The Lease is created there, and a CR is claimed
	// only when spec.operatorNamespace equals it.
	CloudNamespace         string
	Kafka                  instance.KafkaInstanceService
	Rabbit                 instance.RabbitInstanceService
	ResyncInterval         time.Duration
	DefaultKafkaNamespace  string
	DefaultRabbitNamespace string
	EventsEnabled          bool
}

// Scheme contains the instance CRDs and the built-in kinds the leader election client needs.
func Scheme() *runtime.Scheme {
	s := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(s))
	utilruntime.Must(maasv1.AddToScheme(s))
	return s
}

// runManager is replaced by tests. Production calls run.
var runManager = run

// Start launches the manager in the background when the operator is enabled.
// The call returns immediately. A manager failure is logged and does not stop HTTP.
func Start(ctx context.Context, cfg Config) {
	if !cfg.Enabled {
		log.InfoC(ctx, "MaaS operator is disabled")
		return
	}
	go func() {
		if err := runManager(ctx, cfg); err != nil && !errors.Is(err, context.Canceled) {
			log.ErrorC(ctx, "MaaS operator manager stopped: %v", err)
		}
	}()
}

func run(ctx context.Context, cfg Config) error {
	if cfg.CloudNamespace == "" {
		return errors.New("CLOUD_NAMESPACE is empty; the operator Lease needs a namespace")
	}
	restConfig, err := ctrl.GetConfig()
	if err != nil {
		return err
	}
	mgr, err := ctrl.NewManager(restConfig, ManagerOptions(cfg.CloudNamespace))
	if err != nil {
		return err
	}
	var recorder events.EventRecorder
	if cfg.EventsEnabled {
		recorder = mgr.GetEventRecorder("maas-operator")
	}
	if err := (&KafkaReconciler{
		Client:                mgr.GetClient(),
		CloudNamespace:        cfg.CloudNamespace,
		Kafka:                 cfg.Kafka,
		ResyncInterval:        cfg.ResyncInterval,
		RateLimiter:           newBackoffLimiter(),
		DefaultKafkaNamespace: cfg.DefaultKafkaNamespace,
		Recorder:              recorder,
	}).SetupWithManager(mgr); err != nil {
		return err
	}
	if err := (&RabbitReconciler{
		Client:                 mgr.GetClient(),
		CloudNamespace:         cfg.CloudNamespace,
		Rabbit:                 cfg.Rabbit,
		ResyncInterval:         cfg.ResyncInterval,
		RateLimiter:            newBackoffLimiter(),
		DefaultRabbitNamespace: cfg.DefaultRabbitNamespace,
		Recorder:               recorder,
	}).SetupWithManager(mgr); err != nil {
		return err
	}
	log.InfoC(ctx, "MaaS operator manager starting; only the %s leader watches", leaseName)
	return mgr.Start(ctx)
}
