package main

import (
	"context"
	"os"
	"time"

	"path/filepath"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/pprof"
	"github.com/netcracker/qubership-core-lib-go/v3/configloader"
	"github.com/netcracker/qubership-core-lib-go/v3/context-propagation/baseproviders"
	"github.com/netcracker/qubership-core-lib-go/v3/context-propagation/ctxmanager"
	"github.com/netcracker/qubership-core-lib-go/v3/logging"
	"github.com/netcracker/qubership-core-lib-go/v3/security"
	"github.com/netcracker/qubership-core-lib-go/v3/security/tokenverifier"
	"github.com/netcracker/qubership-maas/controller"
	controllerBluegreenV1 "github.com/netcracker/qubership-maas/controller/bluegreen/v1"
	controllerCompositeV1 "github.com/netcracker/qubership-maas/controller/composite/v1"
	controllerDeclarationsV1 "github.com/netcracker/qubership-maas/controller/declarations/v1"
	v1 "github.com/netcracker/qubership-maas/controller/v1"
	v2 "github.com/netcracker/qubership-maas/controller/v2"
	"github.com/netcracker/qubership-maas/dao"
	"github.com/netcracker/qubership-maas/dao/db"
	"github.com/netcracker/qubership-maas/dr"
	"github.com/netcracker/qubership-maas/eventbus"
	"github.com/netcracker/qubership-maas/keymanagement"
	"github.com/netcracker/qubership-maas/monitoring"
	"github.com/netcracker/qubership-maas/monitoring/discrepancy"
	"github.com/netcracker/qubership-maas/operator"
	"github.com/netcracker/qubership-maas/postdeploy"
	"github.com/netcracker/qubership-maas/router"
	"github.com/netcracker/qubership-maas/service/auth"
	"github.com/netcracker/qubership-maas/service/bg2"
	"github.com/netcracker/qubership-maas/service/bg2/domain"
	"github.com/netcracker/qubership-maas/service/bg_service"
	"github.com/netcracker/qubership-maas/service/cleanup"
	"github.com/netcracker/qubership-maas/service/composite"
	"github.com/netcracker/qubership-maas/service/configurator_service"
	"github.com/netcracker/qubership-maas/service/cr"
	"github.com/netcracker/qubership-maas/service/instance"
	"github.com/netcracker/qubership-maas/service/kafka"
	"github.com/netcracker/qubership-maas/service/kafka/helper"
	"github.com/netcracker/qubership-maas/service/rabbit_service"
	"github.com/netcracker/qubership-maas/service/tenant"
	"github.com/netcracker/qubership-maas/utils"
	"github.com/netcracker/qubership-maas/watchdog"
	"github.com/rcrowley/go-metrics"

	// swagger docs
	_ "github.com/netcracker/qubership-maas/docs"
)

var (
	log               logging.Logger
	requestIDKey      = struct{ name string }{name: "requestId"}
	ctx, globalCancel = context.WithCancel(context.WithValue(context.Background(), requestIDKey, ""))
)

const operatorStopTimeout = 10 * time.Second

func init() {
	configloader.InitWithSourcesArray(configloader.BasePropertySources())
	ctxmanager.Register(baseproviders.Get())
	log = logging.GetLogger("server")
}

//go:generate go run github.com/swaggo/swag/cmd/swag@v1.8.1 init --generalInfo /router/api.go --parseDependency --parseDepth 2
func main() {
	// sarama memory leak PSUPCLFRM-3634
	metrics.UseNilMetrics = true

	startPProf()

	healthCheckInterval := configloader.GetKoanf().Duration("health.check.interval")

	drMode := dr.ModeFromString(configloader.GetKoanf().String("execution.mode"))
	isProdMode := configloader.GetKoanf().Bool("production.mode")
	log.InfoC(ctx, "Initializing service with: execution.mode=%v, production.mode=%v", drMode, isProdMode)

	pg := createDao(ctx, drMode, healthCheckInterval)

	eventBus := eventbus.NewEventBus(eventbus.NewEventbusDao(pg))
	if err := eventBus.Start(ctx); err != nil {
		log.PanicC(ctx, "EventBus start failed: %v", err)
	}

	m2mAuthMode, err := security.ReadM2MAuthMode()
	if err != nil {
		log.PanicC(ctx, "%v", err)
	}
	audience := configloader.GetKoanf().String("kubernetes.m2m.audience")
	var oidcVerifier tokenverifier.Verifier
	switch m2mAuthMode {
	case security.M2MAuthModeHybrid, security.M2MAuthModeK8s:
		v, err := tokenverifier.NewKubernetesVerifier(ctx, audience)
		if err != nil {
			log.PanicC(ctx, "failed to create kubernetes oidc token verifier: %v", err)
		}
		oidcVerifier = v
	}

	compositeRegistrationService := composite.NewRegistrationService(composite.NewPGRegistrationDao(pg))
	keyManagementHelper := keymanagement.NewPlain()
	bgService := bg_service.NewBgService(bg_service.NewBgServiceDao(pg))
	domainDao := domain.NewBGDomainDao(pg)
	bgDomainService := domain.NewBGDomainService(domainDao)
	authService := auth.NewAuthService(auth.NewAuthDao(pg), compositeRegistrationService, bgDomainService, oidcVerifier)

	kafkaHelper := helper.CreateKafkaHelper(ctx)
	kafkaInstanceService := instance.NewKafkaInstanceService(instance.NewKafkaInstancesDao(pg, domainDao), kafkaHelper)
	rabbitInstanceService := instance.NewRabbitInstanceService(instance.NewRabbitInstancesDao(pg))
	instanceWatchdog := watchdog.NewBrokerInstancesMonitor(kafkaInstanceService, rabbitInstanceService, healthCheckInterval)
	instanceWatchdog.Start(ctx)

	auditService := monitoring.NewAuditor(monitoring.NewDao(pg), drMode, instanceWatchdog.GetStatus)
	rabbitService := rabbit_service.NewProdMode(
		rabbit_service.NewRabbitService(rabbit_service.NewRabbitServiceDao(pg, bgDomainService.FindByNamespace), rabbitInstanceService, keyManagementHelper, auditService, bgService, bgDomainService, authService),
		isProdMode,
	)
	kafkaService := kafka.NewProdMode(
		kafka.NewKafkaService(kafka.NewKafkaServiceDao(pg, bgDomainService.FindByNamespace), kafkaInstanceService, kafkaHelper, auditService, bgDomainService, eventBus, authService),
		isProdMode,
	)
	discrepancyMetricCollector := discrepancy.NewMetricCollector(
		kafkaInstanceService,
		kafkaService,
		kafkaHelper,
		rabbitInstanceService,
		rabbitService,
		discrepancy.DefaultRabbitHelperFactory,
		configloader.GetKoanf().Duration("discrepancy.metrics.interval"),
	)
	discrepancyMetricCollector.Start(ctx)

	tenantService := tenant.NewTenantService(tenant.NewTenantServiceDaoImpl(pg), kafkaService)
	configService := configurator_service.NewConfiguratorService(
		kafkaInstanceService,
		rabbitInstanceService,
		rabbitService,
		tenantService,
		kafkaService,
		bgService,
		bgDomainService,
		compositeRegistrationService,
	)
	bgManagerService := bg2.NewManager(bgDomainService, kafkaService, rabbitService)

	waitListDao := cr.NewPGWaitListDao(pg)
	customResourceProcessorService := cr.NewCustomResourceProcessorService(waitListDao, configService, kafkaService, rabbitService, bgDomainService)

	cleanupService := cleanup.NewNamespaceCleanupService(
		kafkaService.CleanupNamespace,
		rabbitService.CleanupNamespace,
		tenantService.DeleteTenantsByNamespace,
		auditService.CleanupData,
		bgService.CleanupNamespace,
		compositeRegistrationService.CleanupNamespace,
		kafkaInstanceService.DeleteKafkaInstanceDesignatorByNamespace,
		rabbitInstanceService.DeleteRabbitInstanceDesignatorByNamespace,
		customResourceProcessorService.CleanupNamespace,
	)

	controllers := router.ApiControllers{
		AccountController: controller.NewAccountController(authService),
		InstanceController: controller.NewInstanceController(kafkaInstanceService, rabbitInstanceService, authService, controller.OperatorSettings{
			Enabled:               configloader.GetKoanf().Bool("operator.enabled"),
			DefaultKafkaInstance:  configloader.GetKoanf().String("default.kafka.instance"),
			DefaultRabbitInstance: configloader.GetKoanf().String("default.rabbit.instance"),
		}),
		VHostController:                 controller.NewVHostController(rabbitService, authService),
		ConfiguratorController:          controller.NewConfiguratorController(configService, authService),
		GeneralController:               controller.NewGeneralController(cleanupService, authService, auditService),
		TopicController:                 controller.NewTopicController(kafkaService, authService),
		TopicControllerV1:               v1.NewTopicController(kafkaService, authService),
		TopicControllerV2:               v2.NewTopicController(kafkaService, authService),
		TenantController:                controller.NewTenantController(tenantService, authService),
		BgController:                    controller.NewBgController(bgService, authService),
		Bg2Controller:                   controllerBluegreenV1.NewController(bgManagerService),
		DiscrepancyController:           controller.NewDiscrepancyController(kafkaService),
		CustomResource:                  controllerDeclarationsV1.NewCustomResourceController(customResourceProcessorService),
		CompositeRegistrationController: controllerCompositeV1.NewRegistrationController(compositeRegistrationService),
	}

	if drMode.IsActive() {
		err := kafkaService.MigrateKafka(ctx)
		if err != nil {
			log.PanicC(ctx, "%s", err.Error())
		}
	}

	healthAggregator := watchdog.NewHealthAggregator(pg.IsAvailable, instanceWatchdog.All)
	app := router.CreateApi(ctx, controllers, healthAggregator, authService, m2mAuthMode)

	operatorStopped := make(chan struct{})
	shutdownDone := make(chan int, 1)
	utils.RegisterShutdownHook(func(code int) {
		// start shutdown
		if err := app.Shutdown(); err != nil {
			log.ErrorC(ctx, "MaaS error during server shutdown: %v", err)
		}
		globalCancel()
		// A reconcile still running would otherwise fail on a closed pool and mark its CR BackingOff.
		select {
		case <-operatorStopped:
		case <-time.After(operatorStopTimeout):
			log.WarnC(ctx, "MaaS operator did not stop within %s, closing the database anyway", operatorStopTimeout)
		}
		pg.Close()
		shutdownDone <- code
	})

	if drMode.IsActive() {
		log.InfoC(ctx, "Run postdeploy actions...")
		err := postdeploy.RunPostdeployScripts(ctx, authService, rabbitInstanceService, kafkaInstanceService)
		if err != nil {
			log.PanicC(ctx, "%s", err.Error())
		}
		log.InfoC(ctx, "Postdeploy actions finished")
	} else {
		log.InfoC(ctx, "Skip postdeploy actions due to dr mode in on")
	}

	koanf := configloader.GetKoanf()
	operatorEnabled := koanf.Bool("operator.enabled")
	if operatorEnabled && !drMode.IsActive() {
		log.InfoC(ctx, "MaaS operator is not started: DR standby must not write instance registrations")
	}
	operatorDone := operator.Start(ctx, operator.Config{
		Enabled:                operatorEnabled && drMode.IsActive(),
		CloudNamespace:         os.Getenv("CLOUD_NAMESPACE"),
		Kafka:                  kafkaInstanceService,
		Rabbit:                 rabbitInstanceService,
		ResyncInterval:         operator.DurationSetting(koanf.String("maas.instance.resync.interval"), 10*time.Minute),
		DefaultKafkaNamespace:  koanf.String("default.kafka.instance"),
		DefaultRabbitNamespace: koanf.String("default.rabbit.instance"),
		EventsEnabled:          koanf.Bool("k8s.events.enabled"),
	})
	go func() {
		<-operatorDone
		close(operatorStopped)
	}()

	serverBind := configloader.GetOrDefaultString("http.server.bind", ":8080")
	log.InfoC(ctx, "Starting server on %v", serverBind)
	if err := app.Listen(serverBind, fiber.ListenConfig{DisableStartupMessage: true}); err != nil {
		log.PanicC(ctx, "%s", err.Error())
	}

	// Closing the listener unblocks Listen before the shutdown hook finishes.
	exitCode := <-shutdownDone
	log.InfoC(ctx, "Server gracefully finished with exit code: %d", exitCode)
	os.Exit(exitCode)
}

func startPProf() {
	go func() {
		app := fiber.New(fiber.Config{})
		app.Use(pprof.New())
		log.Debugf("run pprof on 127.0.0.1:6060")
		err := app.Listen("127.0.0.1:6060", fiber.ListenConfig{DisableStartupMessage: true})
		if err != nil {
			log.Debugf("pprof server error: %v", err)
		}
	}()
}

func createDao(ctx context.Context, drMode dr.Mode, healthCheckInterval time.Duration) dao.BaseDao {
	configSection := configloader.GetKoanf()
	dbDir := filepath.Join(utils.MaasSecretsDir, "db")
	cipherDir := filepath.Join(utils.MaasSecretsDir, "cipher")
	dbFromFile := utils.SecretDirMounted(dbDir)
	cipherFromFile := utils.SecretDirMounted(cipherDir)

	addr, user, password, database, tlsEnabled, cipherKey := resolveDbSecrets(ctx, configSection, dbDir, cipherDir, dbFromFile, cipherFromFile)

	dbConfig := db.Config{
		Addr:          addr,
		User:          user,
		Password:      password,
		Database:      database,
		PoolSize:      configSection.Int("db.pool.size"),
		ConnectionTtl: configSection.Duration("db.connection.ttl"),
		DrMode:        drMode,
		TlsEnabled:    tlsEnabled,
		TlsSkipVerify: configSection.Bool("db.postgresql.tls.skipverify"),
		CipherKey:     cipherKey,
	}

	log.Info("Initialize dao with db: addr=%s, database=%s, poolSize=%d, tlsEnabled=%v", dbConfig.Addr, dbConfig.Database, dbConfig.PoolSize, dbConfig.TlsEnabled)
	daoInstance := dao.New(&dbConfig)

	if err := daoInstance.StartMonitor(ctx, healthCheckInterval); err != nil {
		log.PanicC(ctx, "error start db monitor: %v", err)
	}

	go func() {
		// give CPU a time for other tasks that have much higher priority that this shitty cache
		if !utils.CancelableSleep(ctx, 30*time.Second) {
			return
		}

		cacheEnabled := configSection.Bool("db.cache.enabled")
		if cacheEnabled && drMode.IsActive() {
			err := daoInstance.StartCache(ctx,
				configSection.Duration("db.cache.fullResyncInterval"),
			)
			if err != nil {
				log.ErrorC(ctx, "Error start cache: %s", err)
			}
		} else {
			log.InfoC(ctx, "Cache is in inactive state. Config cache enabled: '%t', DR mode: '%s'", cacheEnabled, drMode)
		}
	}()

	return daoInstance
}

// resolveDbSecrets returns DB connection and cipher values. When the db or cipher dir is mounted, secrets are required from files; otherwise config/env is used.
func resolveDbSecrets(ctx context.Context, configSection interface {
	String(string) string
	Bool(string) bool
	MustString(string) string
}, dbDir, cipherDir string, dbFromFile, cipherFromFile bool) (addr, user, password, database string, tlsEnabled bool, cipherKey string) {
	if dbFromFile {
		log.InfoC(ctx, "DB credentials: from file (dir %s)", dbDir)
		var err error
		addr, err = utils.ReadSecretFromFileRequired(utils.PathDbSecret("pg_address"))
		if err != nil {
			log.PanicC(ctx, "pg_address: %v", err)
		}
		user, err = utils.ReadSecretFromFileRequired(utils.PathDbSecret("username"))
		if err != nil {
			log.PanicC(ctx, "username: %v", err)
		}
		password, err = utils.ReadSecretFromFileRequired(utils.PathDbSecret("password"))
		if err != nil {
			log.PanicC(ctx, "password: %v", err)
		}
		database, err = utils.ReadSecretFromFileRequired(utils.PathDbSecret("dbname"))
		if err != nil {
			log.PanicC(ctx, "dbname: %v", err)
		}
		tlsEnabled, err = utils.ReadSecretBoolFromFileRequired(utils.PathDbSecret("tls"))
		if err != nil {
			log.PanicC(ctx, "tls: %v", err)
		}
	} else {
		log.InfoC(ctx, "DB credentials: from config/env")
		addr = configSection.String("db.postgresql.address")
		user = configSection.String("db.postgresql.username")
		password = configSection.String("db.postgresql.password")
		database = configSection.String("db.postgresql.database")
		tlsEnabled = configSection.Bool("db.postgresql.tls.enabled")
	}
	if cipherFromFile {
		log.InfoC(ctx, "Cipher key: from file (dir %s)", cipherDir)
		var err error
		cipherKey, err = utils.ReadSecretFromFileRequired(utils.PathCipherSecret("key"))
		if err != nil {
			log.PanicC(ctx, "cipher key: %v", err)
		}
	} else {
		log.InfoC(ctx, "Cipher key: from config/env")
		cipherKey = configSection.MustString("db.cipher.key")
	}
	return addr, user, password, database, tlsEnabled, cipherKey
}
