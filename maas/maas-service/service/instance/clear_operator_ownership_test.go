package instance

import (
	"context"
	"errors"
	"testing"

	"github.com/golang/mock/gomock"
	"github.com/netcracker/qubership-maas/model"
	mock_instance "github.com/netcracker/qubership-maas/service/instance/mock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKafkaClearOperatorOwnershipNotifiesListeners(t *testing.T) {
	ctx := context.Background()
	dao := mock_instance.NewMockKafkaInstancesDao(gomock.NewController(t))
	dao.EXPECT().ClearOperatorOwnership(gomock.Any(), "kafka-infra").Return(nil)
	dao.EXPECT().GetInstanceById(gomock.Any(), "kafka-infra").Return(&model.KafkaInstance{Id: "kafka-infra"}, nil)
	service := NewKafkaInstanceServiceWithHealthChecker(dao, nil, nil).(*KafkaInstanceServiceImpl)
	var notified []string
	service.AddInstanceUpdateCallback(func(_ context.Context, instance *model.KafkaInstance) {
		notified = append(notified, instance.Id)
	})

	require.NoError(t, service.ClearOperatorOwnership(ctx, "kafka-infra"))
	assert.Equal(t, []string{"kafka-infra"}, notified)
}

func TestKafkaClearOperatorOwnershipErrors(t *testing.T) {
	ctx := context.Background()
	dao := mock_instance.NewMockKafkaInstancesDao(gomock.NewController(t))
	dao.EXPECT().ClearOperatorOwnership(gomock.Any(), "kafka-infra").Return(errors.New("database unavailable"))
	require.Error(t, NewKafkaInstanceServiceWithHealthChecker(dao, nil, nil).ClearOperatorOwnership(ctx, "kafka-infra"))

	dao = mock_instance.NewMockKafkaInstancesDao(gomock.NewController(t))
	dao.EXPECT().ClearOperatorOwnership(gomock.Any(), "gone").Return(nil)
	dao.EXPECT().GetInstanceById(gomock.Any(), "gone").Return(nil, nil)
	require.NoError(t, NewKafkaInstanceServiceWithHealthChecker(dao, nil, nil).ClearOperatorOwnership(ctx, "gone"))
}

func TestRabbitClearOperatorOwnershipNotifiesListeners(t *testing.T) {
	ctx := context.Background()
	dao := mock_instance.NewMockRabbitInstancesDao(gomock.NewController(t))
	dao.EXPECT().ClearOperatorOwnership(gomock.Any(), "rabbit-infra").Return(nil)
	dao.EXPECT().GetInstanceById(gomock.Any(), "rabbit-infra").Return(&model.RabbitInstance{Id: "rabbit-infra"}, nil)
	service := NewRabbitInstanceServiceWithHealthChecker(dao, nil).(*RabbitInstanceServiceImpl)
	var notified []string
	service.AddInstanceUpdateCallback(func(_ context.Context, instance *model.RabbitInstance) {
		notified = append(notified, instance.Id)
	})

	require.NoError(t, service.ClearOperatorOwnership(ctx, "rabbit-infra"))
	assert.Equal(t, []string{"rabbit-infra"}, notified)
}

func TestRabbitClearOperatorOwnershipErrors(t *testing.T) {
	ctx := context.Background()
	dao := mock_instance.NewMockRabbitInstancesDao(gomock.NewController(t))
	dao.EXPECT().ClearOperatorOwnership(gomock.Any(), "rabbit-infra").Return(errors.New("database unavailable"))
	require.Error(t, NewRabbitInstanceServiceWithHealthChecker(dao, nil).ClearOperatorOwnership(ctx, "rabbit-infra"))

	dao = mock_instance.NewMockRabbitInstancesDao(gomock.NewController(t))
	dao.EXPECT().ClearOperatorOwnership(gomock.Any(), "gone").Return(nil)
	dao.EXPECT().GetInstanceById(gomock.Any(), "gone").Return(nil, nil)
	require.NoError(t, NewRabbitInstanceServiceWithHealthChecker(dao, nil).ClearOperatorOwnership(ctx, "gone"))
}
