package instance

import (
	"context"
	"testing"

	"github.com/netcracker/qubership-maas/dao"
	"github.com/netcracker/qubership-maas/model"
	"github.com/netcracker/qubership-maas/service/bg2/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The operator resync compares these fields with the custom resource. A field that does not
// read back as written would make every resync apply again.

func TestKafkaOperatorRowReadsBackUnchanged(t *testing.T) {
	ctx := context.Background()
	dao.WithSharedDao(t, func(baseDao *dao.BaseDaoImpl) {
		kafkaDao := NewKafkaInstancesDao(baseDao, domain.NewBGDomainDao(baseDao))
		written := &model.KafkaInstance{
			Id:           "kafka-infra",
			MaasProtocol: "SASL_SSL",
			Addresses:    map[model.KafkaProtocol][]string{"SASL_SSL": {"kafka-0:9093", "kafka-1:9093"}},
			CACert:       "ca-pem",
			Credentials: map[model.KafkaRole][]model.KafkaCredentials{
				model.Admin:  {{AuthType: model.SCRAMAuth, Username: "admin", Password: "plain:admin-secret"}},
				model.Client: {{AuthType: model.SCRAMAuth, Username: "app", Password: "plain:app-secret"}},
			},
			InstanceOwnership: model.InstanceOwnership{CRNamespace: "kafka-infra", CRName: "kafka-main"},
		}
		_, err := kafkaDao.InsertInstanceRegistration(ctx, written)
		require.NoError(t, err)
		_, err = kafkaDao.InsertInstanceRegistration(ctx, &model.KafkaInstance{
			Id:                "plain",
			MaasProtocol:      "PLAINTEXT",
			Addresses:         map[model.KafkaProtocol][]string{"PLAINTEXT": {"plain:9092"}},
			InstanceOwnership: model.InstanceOwnership{CRNamespace: "plain-infra", CRName: "plain"},
		})
		require.NoError(t, err)

		rows, err := kafkaDao.GetKafkaInstanceRegistrations(ctx)
		require.NoError(t, err)
		byID := map[string]model.KafkaInstance{}
		for _, row := range *rows {
			byID[row.Id] = row
		}
		stored := byID["kafka-infra"]
		assert.Equal(t, written.MaasProtocol, stored.MaasProtocol)
		assert.Equal(t, written.Addresses, stored.Addresses)
		assert.Equal(t, written.CACert, stored.CACert)
		assert.Equal(t, written.Credentials, stored.Credentials)
		assert.Equal(t, written.InstanceOwnership, stored.InstanceOwnership)
		assert.Empty(t, byID["plain"].Credentials, "no credentials read back as empty")
	})
}

func TestRabbitOperatorRowReadsBackUnchanged(t *testing.T) {
	ctx := context.Background()
	dao.WithSharedDao(t, func(baseDao *dao.BaseDaoImpl) {
		rabbitDao := NewRabbitInstancesDao(baseDao)
		written := &model.RabbitInstance{
			Id:                "rabbit-infra",
			ApiUrl:            "http://rabbit:15672",
			AmqpUrl:           "amqp://rabbit:5672",
			User:              "guest",
			Password:          "plain:guest-secret",
			InstanceOwnership: model.InstanceOwnership{CRNamespace: "rabbit-infra", CRName: "main"},
		}
		_, err := rabbitDao.InsertInstanceRegistration(ctx, written)
		require.NoError(t, err)

		rows, err := rabbitDao.GetRabbitInstanceRegistrations(ctx)
		require.NoError(t, err)
		require.Len(t, *rows, 1)
		stored := (*rows)[0]
		assert.Equal(t, written.ApiUrl, stored.ApiUrl)
		assert.Equal(t, written.AmqpUrl, stored.AmqpUrl)
		assert.Equal(t, written.User, stored.User)
		assert.Equal(t, written.Password, stored.Password)
		assert.Equal(t, written.InstanceOwnership, stored.InstanceOwnership)
	})
}
