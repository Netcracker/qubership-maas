package operator

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/netcracker/qubership-maas/dao"
	"github.com/netcracker/qubership-maas/model"
	maasv1 "github.com/netcracker/qubership-maas/operator/api/v1"
	"github.com/netcracker/qubership-maas/service/instance"
	mock_instance "github.com/netcracker/qubership-maas/service/instance/mock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKafkaRowDrift(t *testing.T) {
	cr := plaintextKafka("kafka-main", "kafka-infra")
	cr.Status.Alias = "kafka-infra"
	mapped, err := mapKafkaCrToInstanceRegistration(cr, nil, "kafka-infra")
	require.NoError(t, err)

	tests := []struct {
		name   string
		change func(row *model.KafkaInstance)
		rows   func(row model.KafkaInstance) []model.KafkaInstance
		want   []string
	}{
		{name: "matching row", want: nil},
		{name: "empty credentials map equals none", change: func(row *model.KafkaInstance) {
			row.Credentials = map[model.KafkaRole][]model.KafkaCredentials{}
		}},
		{name: "default flag is ignored", change: func(row *model.KafkaInstance) { row.Default = true }},
		{name: "row deleted", rows: func(model.KafkaInstance) []model.KafkaInstance { return nil }, want: []string{"row"}},
		{name: "ownership cleared", change: func(row *model.KafkaInstance) { row.CRNamespace, row.CRName = "", "" }, want: []string{"row"}},
		{name: "owned by another CR name", change: func(row *model.KafkaInstance) { row.CRName = "other" }, want: []string{"row"}},
		{name: "different id", change: func(row *model.KafkaInstance) { row.Id = "rest-id" }, want: []string{"id"}},
		{name: "protocol", change: func(row *model.KafkaInstance) { row.MaasProtocol = "SSL" }, want: []string{"maasProtocol"}},
		{name: "addresses", change: func(row *model.KafkaInstance) {
			row.Addresses = map[model.KafkaProtocol][]string{"PLAINTEXT": {"other:9092"}}
		}, want: []string{"addresses"}},
		{name: "ca cert", change: func(row *model.KafkaInstance) { row.CACert = "pem" }, want: []string{"caCert"}},
		{name: "credentials and address", change: func(row *model.KafkaInstance) {
			row.Addresses = nil
			row.Credentials = map[model.KafkaRole][]model.KafkaCredentials{model.Admin: {{AuthType: model.SCRAMAuth}}}
		}, want: []string{"addresses", "credentials"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row := *mapped
			row.Id = "kafka-infra"
			if tt.change != nil {
				tt.change(&row)
			}
			rows := []model.KafkaInstance{row}
			if tt.rows != nil {
				rows = tt.rows(row)
			}
			assert.Equal(t, tt.want, kafkaRowDrift(rows, cr, mapped))
		})
	}
}

func TestRabbitRowDrift(t *testing.T) {
	cr := rabbitCR()
	cr.Status.Alias = "rabbit-infra"
	mapped := &model.RabbitInstance{
		ApiUrl:            "http://rabbit:15672",
		AmqpUrl:           "amqp://rabbit:5672",
		User:              "guest",
		Password:          "plain:guest-secret",
		InstanceOwnership: model.InstanceOwnership{CRNamespace: "rabbit-infra", CRName: "main"},
	}

	tests := []struct {
		name   string
		change func(row *model.RabbitInstance)
		want   []string
	}{
		{name: "matching row"},
		{name: "trailing slash is not drift", change: func(row *model.RabbitInstance) {
			row.ApiUrl += "/"
			row.AmqpUrl += "/"
		}},
		{name: "ownership cleared", change: func(row *model.RabbitInstance) { row.CRNamespace = "" }, want: []string{"row"}},
		{name: "different id", change: func(row *model.RabbitInstance) { row.Id = "rest-id" }, want: []string{"id"}},
		{name: "api url", change: func(row *model.RabbitInstance) { row.ApiUrl = "http://other:15672" }, want: []string{"apiUrl"}},
		{name: "amqp url", change: func(row *model.RabbitInstance) { row.AmqpUrl = "amqp://other:5672" }, want: []string{"amqpUrl"}},
		{name: "user and password", change: func(row *model.RabbitInstance) {
			row.User = "admin"
			row.Password = "plain:changed"
		}, want: []string{"user", "password"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row := *mapped
			row.Id = "rabbit-infra"
			row.FillDefaults()
			if tt.change != nil {
				tt.change(&row)
			}
			assert.Equal(t, tt.want, rabbitRowDrift([]model.RabbitInstance{row}, cr, mapped))
		})
	}
	assert.Equal(t, []string{"row"}, rabbitRowDrift(nil, cr, mapped))
}

func TestResyncRepairsKafkaRowChangedOutsideOperator(t *testing.T) {
	ctx := context.Background()
	cl := instanceClient(plaintextKafka("kafka-main", "kafka-infra"))
	svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	rows := []model.KafkaInstance{}
	svc.EXPECT().GetKafkaInstances(gomock.Any()).Return(&rows, nil).AnyTimes()
	registered := 0
	svc.EXPECT().Register(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, inst *model.KafkaInstance) (*model.KafkaInstance, error) {
		registered++
		rows = []model.KafkaInstance{*inst}
		return inst, nil
	}).Times(2)
	updated := 0
	svc.EXPECT().Update(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, inst *model.KafkaInstance) (*model.KafkaInstance, error) {
		updated++
		rows = []model.KafkaInstance{*inst}
		return inst, nil
	}).Times(1)
	expectKafkaDefault(svc, "kafka-infra")
	reconciler := &KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc, ResyncInterval: time.Minute}
	reconcileKafka := func() string {
		t.Helper()
		_, err := reconciler.Reconcile(ctx, request("kafka-infra", "kafka-main"))
		require.NoError(t, err)
		stored := &maasv1.KafkaInstance{}
		require.NoError(t, cl.Get(ctx, request("kafka-infra", "kafka-main").NamespacedName, stored))
		return stored.Status.LastRequestId
	}

	first := reconcileKafka()
	assert.Equal(t, first, reconcileKafka(), "a matching row is skipped")
	assert.Zero(t, updated)

	rows[0].Addresses = map[model.KafkaProtocol][]string{"PLAINTEXT": {"tampered:9092"}}
	repaired := reconcileKafka()
	assert.NotEqual(t, first, repaired)
	assert.Equal(t, 1, updated)
	assert.Equal(t, []string{"kafka:9092"}, rows[0].Addresses["PLAINTEXT"])

	rows = []model.KafkaInstance{}
	assert.NotEqual(t, repaired, reconcileKafka())
	assert.Equal(t, 2, registered, "a deleted row is registered again")
}

func TestResyncRepairsRabbitRowChangedOutsideOperator(t *testing.T) {
	ctx := context.Background()
	dao.WithSharedDao(t, func(db *dao.BaseDaoImpl) {
		cl := instanceClient(rabbitCR(), rabbitSecret())
		rabbitDAO := instance.NewRabbitInstancesDao(db)
		healthChecks := 0
		svc := instance.NewRabbitInstanceServiceWithHealthChecker(rabbitDAO, func(*model.RabbitInstance) error {
			healthChecks++
			return nil
		})
		reconciler := &RabbitReconciler{Client: cl, CloudNamespace: "maas", Rabbit: svc, ResyncInterval: time.Minute}

		for range 2 {
			_, err := reconciler.Reconcile(ctx, request("rabbit-infra", "main"))
			require.NoError(t, err)
		}
		assert.Equal(t, 1, healthChecks, "the persisted /api suffix does not cause a second write")
		row, err := rabbitDAO.GetInstanceById(ctx, "rabbit-infra")
		require.NoError(t, err)
		require.NotNil(t, row)
		assert.Equal(t, "http://rabbit:15672/api", row.ApiUrl)

		row.Password = "plain:tampered"
		_, err = rabbitDAO.UpdateInstanceRegistration(ctx, row)
		require.NoError(t, err)
		_, err = reconciler.Reconcile(ctx, request("rabbit-infra", "main"))
		require.NoError(t, err)
		assert.Equal(t, 2, healthChecks)
		row, err = rabbitDAO.GetInstanceById(ctx, "rabbit-infra")
		require.NoError(t, err)
		require.NotNil(t, row)
		assert.Equal(t, "plain:guest-secret", row.Password)
	})
}

func TestResyncListErrorKeepsAppliedStatus(t *testing.T) {
	ctx := context.Background()
	cl := instanceClient(plaintextKafka("kafka-main", "kafka-infra"))
	svc := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	rows := []model.KafkaInstance{}
	listErr := error(nil)
	svc.EXPECT().GetKafkaInstances(gomock.Any()).DoAndReturn(func(context.Context) (*[]model.KafkaInstance, error) {
		return &rows, listErr
	}).AnyTimes()
	svc.EXPECT().Register(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, inst *model.KafkaInstance) (*model.KafkaInstance, error) {
		rows = []model.KafkaInstance{*inst}
		return inst, nil
	})
	expectKafkaDefault(svc, "kafka-infra")
	reconciler := &KafkaReconciler{Client: cl, CloudNamespace: "maas", Kafka: svc, ResyncInterval: time.Minute}
	_, err := reconciler.Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.NoError(t, err)

	listErr = errors.New("database unavailable")
	_, err = reconciler.Reconcile(ctx, request("kafka-infra", "kafka-main"))
	require.ErrorIs(t, err, listErr)
	stored := &maasv1.KafkaInstance{}
	require.NoError(t, cl.Get(ctx, request("kafka-infra", "kafka-main").NamespacedName, stored))
	assert.Equal(t, phaseSucceeded, stored.Status.Phase)
}
