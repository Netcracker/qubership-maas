package helper

import (
	"context"
	"errors"
	"github.com/IBM/sarama"
	"github.com/golang/mock/gomock"
	"github.com/netcracker/qubership-maas/model"
	mock_sarama "github.com/netcracker/qubership-maas/service/kafka/helper/mock"
	_assert "github.com/stretchr/testify/assert"
	"testing"
	"time"
)

const (
	TestNamespace = "test-namespace"
	TestKafka     = "test_kafka"
	TestKafkaAddr = "test-kafka:9092"
	TestTopicName = "test-namespace.test.topic"
)

var (
	ctx            = context.Background()
	assert         *_assert.Assertions
	mockCtrl       *gomock.Controller
	clusterAdmin   *mock_sarama.MockClusterAdmin
	saramaClient   *mock_sarama.MockSaramaClient
	helper         *HelperImpl
	kafkaInstance  *model.KafkaInstance
	topic          *model.TopicRegistration
	expectedTopic  *model.TopicRegistrationRespDto
	metadata       []*sarama.TopicMetadata
	topicResource  sarama.ConfigResource
	configs        []sarama.ConfigEntry
	TestClassifier = model.Classifier{Name: "test.topic", Namespace: "test-namespace"}
)

func initTest(t *testing.T) {
	assert = _assert.New(t)
	mockCtrl = gomock.NewController(t)
	clusterAdmin = mock_sarama.NewMockClusterAdmin(mockCtrl)
	saramaClient = mock_sarama.NewMockSaramaClient(mockCtrl)
	helper = &HelperImpl{
		KafkaClientTimeout:   0 * time.Nanosecond,
		TopicDeletionTimeout: 50 * time.Millisecond,
		client:               saramaClient,
	}
	kafkaInstance = &model.KafkaInstance{
		Id:           TestKafka,
		Addresses:    map[model.KafkaProtocol][]string{model.Plaintext: {TestKafkaAddr}},
		MaasProtocol: model.Plaintext,
	}
	topic = &model.TopicRegistration{
		Classifier:  &TestClassifier,
		Topic:       TestTopicName,
		Instance:    TestKafka,
		Namespace:   TestNamespace,
		InstanceRef: kafkaInstance,
	}
	var numPartitions int32 = 2
	var replicationFactor int16 = 2
	flushMs := "1000"
	actualSettings := &model.TopicSettings{
		NumPartitions:     &numPartitions,
		ReplicationFactor: &replicationFactor,
		ReplicaAssignment: map[int32][]int32{0: {0, 1}, 1: {0, 1}},
		Configs:           map[string]*string{"flush.ms": &flushMs},
	}
	expectedTopic = &model.TopicRegistrationRespDto{
		Addresses:         map[model.KafkaProtocol][]string{model.Plaintext: {TestKafkaAddr}},
		Name:              TestTopicName,
		Classifier:        TestClassifier,
		Namespace:         TestNamespace,
		Instance:          TestKafka,
		InstanceRef:       kafkaInstance,
		RequestedSettings: topic.GetSettings(),
		ActualSettings:    actualSettings,
	}
	metadata = []*sarama.TopicMetadata{{
		Err:        0,
		Name:       TestTopicName,
		IsInternal: false,
		Partitions: []*sarama.PartitionMetadata{
			{ID: 0, Replicas: []int32{0, 1}},
			{ID: 1, Replicas: []int32{0, 1}},
		}}}
	topicResource = sarama.ConfigResource{
		Type: sarama.TopicResource,
		Name: TestTopicName,
	}
	configs = []sarama.ConfigEntry{{Name: "flush.ms", Value: "1000"}}
}

func expectDescribeTopicConfigs(configs []sarama.ConfigEntry) *gomock.Call {
	return clusterAdmin.EXPECT().
		DescribeConfigs(
			gomock.Eq([]*sarama.ConfigResource{&topicResource}),
			gomock.Eq(sarama.DescribeConfigsOptions{}),
		).
		Return([]*sarama.ConfigResourceResult{{
			Type:    sarama.TopicResource,
			Name:    TestTopicName,
			Configs: configs,
		}}, nil)
}

func TestCreateTopicWithDefaults(t *testing.T) {
	initTest(t)
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			CreateTopic(gomock.Eq(TestTopicName), gomock.Eq(buildTopicDetail(topic)), false).
			Return(nil).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{TestTopicName})).
			Return(metadata, nil).
			Times(1),
		expectDescribeTopicConfigs(configs).
			Times(1),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
	)

	result, err := helper.CreateTopic(ctx, topic)
	assert.Nil(err)
	assert.Equal(*expectedTopic, *result)
}

func TestCreateTopicWithSettings(t *testing.T) {
	initTest(t)
	customFlushMs := "100"
	var numPartitions int32 = 3
	var replicationFactor int16 = 3
	settings := &model.TopicSettings{
		NumPartitions:     &numPartitions,
		ReplicationFactor: &replicationFactor,
		ReplicaAssignment: map[int32][]int32{0: {0, 1, 2}, 1: {2, 0, 1}, 2: {0, 1, 2}},
		Configs:           map[string]*string{"flush.ms": &customFlushMs},
	}
	topic.SetSettings(settings)
	expectedTopic.RequestedSettings = settings
	expectedTopic.ActualSettings = settings
	configs = []sarama.ConfigEntry{{Name: "flush.ms", Value: "100"}}
	metadata = []*sarama.TopicMetadata{{
		Err:        0,
		Name:       TestTopicName,
		IsInternal: false,
		Partitions: []*sarama.PartitionMetadata{
			{ID: 0, Replicas: []int32{0, 1, 2}},
			{ID: 1, Replicas: []int32{2, 0, 1}},
			{ID: 2, Replicas: []int32{0, 1, 2}},
		}}}
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			CreateTopic(gomock.Eq(TestTopicName), gomock.Eq(buildTopicDetail(topic)), false).
			Return(nil).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{TestTopicName})).
			Return(metadata, nil).
			Times(1),
		expectDescribeTopicConfigs(configs).
			Times(1),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
	)

	result, err := helper.CreateTopic(ctx, topic)
	assert.Nil(err)
	assert.Equal(*expectedTopic, *result)
}

func TestUpdateTopicSettings(t *testing.T) {
	initTest(t)

	configsBefore := []sarama.ConfigEntry{{Name: "flush.ms", Value: "100"}}
	metadataBefore := []*sarama.TopicMetadata{{
		Err:        0,
		Name:       TestTopicName,
		IsInternal: false,
		Partitions: []*sarama.PartitionMetadata{
			{ID: 0, Replicas: []int32{0, 1}},
			{ID: 1, Replicas: []int32{2, 0}},
		}}}

	configsAfter := []sarama.ConfigEntry{{Name: "flush.ms", Value: "1000"}}
	metadataAfter := []*sarama.TopicMetadata{{
		Err:        0,
		Name:       TestTopicName,
		IsInternal: false,
		Partitions: []*sarama.PartitionMetadata{
			{ID: 0, Replicas: []int32{0, 1, 2}},
			{ID: 1, Replicas: []int32{2, 0, 1}},
			{ID: 2, Replicas: []int32{2, 0, 1}},
		}}}

	flushMs := "1000"
	var numPartitions int32 = 3
	var replicationFactor int16 = 3
	settings := &model.TopicSettings{
		NumPartitions:     &numPartitions,
		ReplicationFactor: &replicationFactor,
		ReplicaAssignment: map[int32][]int32{0: {0, 1, 2}, 1: {2, 0, 1}, 2: {2, 0, 1}},
		Configs:           map[string]*string{"flush.ms": &flushMs},
	}
	expectedTopic.RequestedSettings = settings
	expectedTopic.ActualSettings = nil

	partitionAssignment := buildPartitionAssignment(1, settings.ReplicaAssignment)
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{TestTopicName})).
			Return(metadataBefore, nil).
			MinTimes(1),
		expectDescribeTopicConfigs(configsBefore).
			MinTimes(1),
		clusterAdmin.EXPECT().
			AlterConfig(sarama.TopicResource, gomock.Eq(TestTopicName), expectedTopic.RequestedSettings.Configs, false).
			Return(nil).
			Times(1),
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			CreatePartitions(gomock.Eq(TestTopicName), gomock.Eq(int32(3)), gomock.Eq(partitionAssignment), false).
			Return(nil).
			Times(1),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{TestTopicName})).
			Return(metadataAfter, nil).
			MinTimes(1),
		expectDescribeTopicConfigs(configsAfter).
			MinTimes(1),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
	)

	err := helper.UpdateTopicSettings(ctx, expectedTopic)
	assert.Nil(err)
	assert.Equal(*expectedTopic.RequestedSettings, *expectedTopic.ActualSettings)
}

func TestUpdateTopicSettingsNoChanges(t *testing.T) {
	initTest(t)
	expectedTopic.RequestedSettings = expectedTopic.ActualSettings
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{TestTopicName})).
			Return(metadata, nil).
			Times(1),
		expectDescribeTopicConfigs(configs).
			Times(1),
		clusterAdmin.EXPECT().
			AlterConfig(sarama.TopicResource, gomock.Eq(TestTopicName), gomock.Any(), gomock.Any()).
			Return(nil).
			Times(0),
		clusterAdmin.EXPECT().
			CreatePartitions(gomock.Eq(TestTopicName), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(nil).
			Times(0),
		clusterAdmin.EXPECT().
			AlterPartitionReassignments(gomock.Eq(TestTopicName), gomock.Any()).
			Return(nil).
			Times(0),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
	)

	err := helper.UpdateTopicSettings(ctx, expectedTopic)
	assert.Nil(err)
}

func TestUpdateTopicSettingsShouldRetry(t *testing.T) {
	initTest(t)
	expectedTopic.RequestedSettings = expectedTopic.ActualSettings
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{TestTopicName})).
			Return(nil, errors.New("some error")).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{TestTopicName})).
			Return(metadata, nil).
			Times(1),
		expectDescribeTopicConfigs(configs).
			Times(1),
		clusterAdmin.EXPECT().
			AlterConfig(sarama.TopicResource, gomock.Eq(TestTopicName), gomock.Any(), gomock.Any()).
			Return(nil).
			Times(0),
		clusterAdmin.EXPECT().
			CreatePartitions(gomock.Eq(TestTopicName), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(nil).
			Times(0),
		clusterAdmin.EXPECT().
			AlterPartitionReassignments(gomock.Eq(TestTopicName), gomock.Any()).
			Return(nil).
			Times(0),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
	)
	oldTopicUpdateTimeout := helper.KafkaClientTimeout
	helper.KafkaClientTimeout = 10 * time.Second
	defer func() {
		helper.KafkaClientTimeout = oldTopicUpdateTimeout
	}()
	err := helper.UpdateTopicSettings(ctx, expectedTopic)
	assert.Nil(err)

}

func TestDeleteTopic(t *testing.T) {
	initTest(t)
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			DeleteTopic(gomock.Eq(TestTopicName)).
			Return(nil).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{TestTopicName})).
			Return([]*sarama.TopicMetadata{{Name: TestTopicName, Err: sarama.ErrUnknownTopicOrPartition}}, nil).
			Times(1),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
	)

	err := helper.DeleteTopic(ctx, topic)
	assert.Nil(err)
}

func TestDeleteTopic_TopicNotFound(t *testing.T) {
	initTest(t)
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			DeleteTopic(gomock.Eq(TestTopicName)).
			Return(sarama.ErrUnknownTopicOrPartition).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{TestTopicName})).
			Return([]*sarama.TopicMetadata{{Name: TestTopicName, Err: sarama.ErrUnknownTopicOrPartition}}, nil).
			Times(1),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
	)

	err := helper.DeleteTopic(ctx, topic)
	assert.Nil(err)
}

func TestDeleteTopics_Batch(t *testing.T) {
	initTest(t)
	second := *topic
	second.Topic = TestTopicName + "-2"
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			DeleteTopic(gomock.Eq(TestTopicName)).
			Return(nil).
			Times(1),
		clusterAdmin.EXPECT().
			DeleteTopic(gomock.Eq(second.Topic)).
			Return(nil).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{TestTopicName, second.Topic})).
			Return([]*sarama.TopicMetadata{
				{Name: TestTopicName, Err: sarama.ErrUnknownTopicOrPartition},
				{Name: second.Topic, Err: sarama.ErrUnknownTopicOrPartition},
			}, nil).
			Times(1),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
	)

	err := helper.DeleteTopics(ctx, []*model.TopicRegistration{topic, &second})
	assert.NoError(err)
}

func TestDeleteTopics_AlreadyGone(t *testing.T) {
	initTest(t)
	second := *topic
	second.Topic = TestTopicName + "-2"
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			DeleteTopic(gomock.Eq(TestTopicName)).
			Return(sarama.ErrUnknownTopicOrPartition).
			Times(1),
		clusterAdmin.EXPECT().
			DeleteTopic(gomock.Eq(second.Topic)).
			Return(sarama.ErrUnknownTopicOrPartition).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{TestTopicName, second.Topic})).
			Return([]*sarama.TopicMetadata{
				{Name: TestTopicName, Err: sarama.ErrUnknownTopicOrPartition},
				{Name: second.Topic, Err: sarama.ErrUnknownTopicOrPartition},
			}, nil).
			Times(1),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
	)

	err := helper.DeleteTopics(ctx, []*model.TopicRegistration{topic, &second})
	assert.NoError(err)
}

func TestDeleteTopics_WaitsUntilGone(t *testing.T) {
	initTest(t)
	helper.TopicDeletionTimeout = 3 * time.Second
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil),
		clusterAdmin.EXPECT().DeleteTopic(TestTopicName).Return(nil),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{TestTopicName})).
			Return([]*sarama.TopicMetadata{{Name: TestTopicName, Err: sarama.ErrNoError}}, nil),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{TestTopicName})).
			Return([]*sarama.TopicMetadata{{Name: TestTopicName, Err: sarama.ErrUnknownTopicOrPartition}}, nil),
		clusterAdmin.EXPECT().Close().Return(nil),
	)

	err := helper.DeleteTopics(ctx, []*model.TopicRegistration{topic})
	assert.NoError(err)
}

func TestDeleteTopics_SharedTimeout(t *testing.T) {
	initTest(t)
	second := *topic
	second.Topic = TestTopicName + "-2"
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			DeleteTopic(gomock.Eq(TestTopicName)).
			Return(nil).
			Times(1),
		clusterAdmin.EXPECT().
			DeleteTopic(gomock.Eq(second.Topic)).
			Return(nil).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{TestTopicName, second.Topic})).
			Return([]*sarama.TopicMetadata{
				{Name: TestTopicName, Err: sarama.ErrNoError},
				{Name: second.Topic, Err: sarama.ErrNoError},
			}, nil).
			Times(1),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
	)

	err := helper.DeleteTopics(ctx, []*model.TopicRegistration{topic, &second})
	assert.ErrorContains(err, "topic deletion timed out")
	assert.ErrorContains(err, TestTopicName)
	assert.ErrorContains(err, second.Topic)
}

func TestDeleteTopic_ReportsFailure(t *testing.T) {
	initTest(t)
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil),
		clusterAdmin.EXPECT().
			DeleteTopic(gomock.Eq(TestTopicName)).
			Return(errors.New("boom")),
		clusterAdmin.EXPECT().
			Close().
			Return(nil),
	)

	err := helper.DeleteTopic(ctx, topic)
	assert.ErrorContains(err, "unexepcted error during topic deletion")
}

func TestDeleteTopics_EmptyAndExternallyManaged(t *testing.T) {
	initTest(t)
	err := helper.DeleteTopics(ctx, nil)
	assert.NoError(err)

	topic.ExternallyManaged = true
	err = helper.DeleteTopics(ctx, []*model.TopicRegistration{topic})
	assert.NoError(err)
}

func TestDeleteTopicsOnInstance_Empty(t *testing.T) {
	initTest(t)
	failed, err := helper.deleteTopicsOnInstance(ctx, nil, nil)
	assert.Nil(failed)
	assert.NoError(err)
	failed, err = helper.deleteTopicsOnInstance(ctx, nil, []*model.TopicRegistration{})
	assert.Nil(failed)
	assert.NoError(err)
}

func TestDeleteTopics_AdminConnectError(t *testing.T) {
	initTest(t)
	saramaClient.EXPECT().
		NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
		Return(nil, errors.New("connect"))

	err := helper.DeleteTopics(ctx, []*model.TopicRegistration{topic})
	assert.ErrorContains(err, "kafka admin client for instance")
	assert.ErrorContains(err, "connect")
}

func TestDeleteTopics_StopsOnFirstDeleteError(t *testing.T) {
	initTest(t)
	second := *topic
	second.Topic = TestTopicName + "-2"
	third := *topic
	third.Topic = TestTopicName + "-3"
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil),
		clusterAdmin.EXPECT().DeleteTopic(TestTopicName).Return(nil),
		clusterAdmin.EXPECT().DeleteTopic(second.Topic).Return(errors.New("boom")),
		clusterAdmin.EXPECT().Close().Return(nil),
	)

	err := helper.DeleteTopics(ctx, []*model.TopicRegistration{topic, &second, &third})
	assert.ErrorContains(err, "unexepcted error during topic deletion")
}

func TestDeleteTopics_DeleteErrorKinds(t *testing.T) {
	initTest(t)
	disabled := *topic
	disabled.Topic = "disabled"
	invalid := *topic
	invalid.Topic = "invalid"
	unexpected := *topic
	unexpected.Topic = "unexpected"

	saramaClient.EXPECT().
		NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
		Return(clusterAdmin, nil).
		Times(3)
	clusterAdmin.EXPECT().DeleteTopic("disabled").Return(sarama.ErrTopicDeletionDisabled)
	clusterAdmin.EXPECT().DeleteTopic("invalid").Return(sarama.ErrInvalidRequest)
	clusterAdmin.EXPECT().DeleteTopic("unexpected").Return(errors.New("boom"))
	clusterAdmin.EXPECT().Close().Return(nil).Times(3)

	err := helper.DeleteTopics(ctx, []*model.TopicRegistration{&disabled, &invalid})
	assert.ErrorIs(err, ErrTopicDeletionDisabled)

	err = helper.DeleteTopics(ctx, []*model.TopicRegistration{&invalid, &unexpected})
	assert.ErrorIs(err, ErrInvalidDeleteRequest)

	err = helper.DeleteTopics(ctx, []*model.TopicRegistration{&unexpected})
	assert.ErrorContains(err, "unexepcted error during topic deletion")
}

func TestDeleteTopics_CloseAndDescribeErrors(t *testing.T) {
	initTest(t)
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil),
		clusterAdmin.EXPECT().DeleteTopic(TestTopicName).Return(nil),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{TestTopicName})).
			Return(nil, errors.New("describe")),
		clusterAdmin.EXPECT().Close().Return(errors.New("close")),
	)

	err := helper.DeleteTopics(ctx, []*model.TopicRegistration{topic})
	assert.ErrorContains(err, "describe")
}

func TestNewHelperImpl_DefaultDeletionTimeout(t *testing.T) {
	assertion := _assert.New(t)
	withDefault := NewHelperImpl(time.Second, 0)
	assertion.Equal(defaultTopicDeletionTimeout, withDefault.TopicDeletionTimeout)

	configured := NewHelperImpl(time.Second, 5*time.Minute)
	assertion.Equal(5*time.Minute, configured.TopicDeletionTimeout)
}

func TestPropagateConfigsToTopicDetail(t *testing.T) {
	assertion := _assert.New(t)

	var numPartitions int32 = 2
	var replicationFactor int16 = 2
	var replicaAssignment = map[int32][]int32{0: {0, 1, 2}, 1: {0, 1, 2}}
	flushMs := "10000"
	configs := map[string]*string{
		"flush.ms":                            &flushMs,
		"confluent.key.subject.name.strategy": nil,
	}
	topic := &model.TopicRegistration{
		Classifier: &model.Classifier{Name: "myName", Namespace: "local"},
		Topic:      "local.__default.myName",
		Instance:   "localKafka",
		Namespace:  "local",
		TopicSettings: model.TopicSettings{
			NumPartitions:     &numPartitions,
			ReplicationFactor: &replicationFactor,
			ReplicaAssignment: replicaAssignment,
			Configs:           configs,
		},
	}

	topicDetail := buildTopicDetail(topic)

	assertion.Equal(*topic.NumPartitions, topicDetail.NumPartitions)
	assertion.Equal(*topic.ReplicationFactor, topicDetail.ReplicationFactor)
	assertion.Equal(topic.ReplicaAssignment, topicDetail.ReplicaAssignment)
	assertion.Equal(topic.Configs, topicDetail.ConfigEntries)
}

func TestDefaultConfigsForTopicDetail(t *testing.T) {
	assertion := _assert.New(t)

	topic := &model.TopicRegistration{
		Classifier: &model.Classifier{Name: "myName", Namespace: "local"},
		Topic:      "local.__default.myName",
		Instance:   "localKafka",
		Namespace:  "local",
		TopicSettings: model.TopicSettings{
			NumPartitions:     nil,
			MinNumPartitions:  nil,
			ReplicationFactor: nil,
			ReplicaAssignment: nil,
			Configs:           nil,
		},
	}

	topicDetail := buildTopicDetail(topic)

	assertion.Equal(int32(-1), topicDetail.NumPartitions)
	assertion.Equal(int16(-1), topicDetail.ReplicationFactor)
	assertion.Empty(topicDetail.ReplicaAssignment)
	assertion.Empty(topicDetail.ConfigEntries)
}

func TestBuildPartitionAssignment(t *testing.T) {
	assertion := _assert.New(t)

	topic := &model.TopicRegistration{
		Classifier: &model.Classifier{Name: "myName", Namespace: "local"},
		Topic:      "local.__default.myName",
		Instance:   "localKafka",
		Namespace:  "local",
		TopicSettings: model.TopicSettings{
			NumPartitions:     nil,
			MinNumPartitions:  nil,
			ReplicationFactor: nil,
			ReplicaAssignment: nil,
			Configs:           nil,
		},
	}

	assignment := buildPartitionAssignment(0, topic.ReplicaAssignment)
	assertion.Empty(assignment)
	assignment = buildPartitionAssignment(5, topic.ReplicaAssignment)
	assertion.Empty(assignment)

	topic.ReplicaAssignment = map[int32][]int32{0: {1, 2}, 1: {1, 2}, 2: {2, 1}}
	assignment = buildPartitionAssignment(0, topic.ReplicaAssignment)
	assertion.Empty(assignment)
	assignment = buildPartitionAssignment(3, topic.ReplicaAssignment)
	assertion.Equal([][]int32{0: {1, 2}, 1: {1, 2}, 2: {2, 1}}, assignment)
	assignment = buildPartitionAssignment(1, topic.ReplicaAssignment)
	assertion.Equal([][]int32{0: {2, 1}}, assignment)
}

func TestIsTopicExistingOnKafka_True(t *testing.T) {
	initTest(t)
	var returnedTopicMetadata = &sarama.TopicMetadata{
		Err:        0,
		Name:       topic.Topic,
		IsInternal: false,
		Partitions: nil,
	}
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{topic.Topic})).
			Return([]*sarama.TopicMetadata{returnedTopicMetadata}, nil).
			Times(1),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
	)

	result, err := helper.DoesTopicExistOnKafka(ctx, kafkaInstance, topic.Topic)
	assert.Nil(err)
	assert.True(result)
}

func TestIsTopicExistingOnKafka_False(t *testing.T) {
	initTest(t)
	var returnedTopicMetadata = &sarama.TopicMetadata{
		Err:        3,
		Name:       topic.Topic,
		IsInternal: false,
		Partitions: nil,
	}
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{topic.Topic})).
			Return([]*sarama.TopicMetadata{returnedTopicMetadata}, nil).
			Times(1),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
	)

	result, err := helper.DoesTopicExistOnKafka(ctx, kafkaInstance, topic.Topic)
	assert.Nil(err)
	assert.False(result)
}

func TestIsTopicExistingOnKafka_Error(t *testing.T) {
	initTest(t)
	var returnedTopicMetadata = &sarama.TopicMetadata{
		Err:        1,
		Name:       topic.Topic,
		IsInternal: false,
		Partitions: nil,
	}
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{topic.Topic})).
			Return([]*sarama.TopicMetadata{returnedTopicMetadata}, nil).
			Times(1),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
	)

	result, err := helper.DoesTopicExistOnKafka(ctx, kafkaInstance, topic.Topic)
	assert.NotNil(err)
	assert.False(result)
}

func TestCheckHealth_WithoutClientCredentials(t *testing.T) {
	initTest(t)
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{dummyNonExistenceTopic})).
			Return([]*sarama.TopicMetadata{{Name: dummyNonExistenceTopic, Err: sarama.ErrUnknownTopicOrPartition}}, nil).
			Times(1),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
	)

	err := helper.CheckHealth(ctx, kafkaInstance)
	assert.Nil(err)
}

func TestCheckHealth_WithClientCredentials(t *testing.T) {
	initTest(t)
	kafkaInstance.Credentials = map[model.KafkaRole][]model.KafkaCredentials{
		model.Admin:  {{AuthType: model.PlainAuth, Username: "admin", Password: "plain:admin-pass"}},
		model.Client: {{AuthType: model.PlainAuth, Username: "client", Password: "plain:client-pass"}},
	}
	kafkaClient := &closerStub{}
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{dummyNonExistenceTopic})).
			Return([]*sarama.TopicMetadata{{Name: dummyNonExistenceTopic, Err: sarama.ErrUnknownTopicOrPartition}}, nil).
			Times(1),
		saramaClient.EXPECT().
			NewClient(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(kafkaClient, nil).
			Times(1),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
	)

	err := helper.CheckHealth(ctx, kafkaInstance)
	assert.Nil(err)
	assert.True(kafkaClient.closed)
}

func TestCheckHealth_ClientCredentialsFail(t *testing.T) {
	initTest(t)
	kafkaInstance.Credentials = map[model.KafkaRole][]model.KafkaCredentials{
		model.Client: {{AuthType: model.PlainAuth, Username: "client", Password: "plain:wrong"}},
	}
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{dummyNonExistenceTopic})).
			Return([]*sarama.TopicMetadata{{Name: dummyNonExistenceTopic, Err: sarama.ErrUnknownTopicOrPartition}}, nil).
			Times(1),
		saramaClient.EXPECT().
			NewClient(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(nil, errors.New("SASL authentication failed")).
			Times(1),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
	)

	err := helper.CheckHealth(ctx, kafkaInstance)
	assert.NotNil(err)
	assert.Contains(err.Error(), "SASL authentication failed")
}

func TestCheckHealth_ClientCredentialsConfigError(t *testing.T) {
	initTest(t)
	kafkaInstance.Credentials = map[model.KafkaRole][]model.KafkaCredentials{
		model.Client: {{AuthType: "oauth"}},
	}
	gomock.InOrder(
		saramaClient.EXPECT().
			NewClusterAdmin(gomock.Eq([]string{TestKafkaAddr}), &VersionMatcher{Expected: sarama.V2_8_0_0.String()}).
			Return(clusterAdmin, nil).
			Times(1),
		clusterAdmin.EXPECT().
			DescribeTopics(gomock.Eq([]string{dummyNonExistenceTopic})).
			Return([]*sarama.TopicMetadata{{Name: dummyNonExistenceTopic, Err: sarama.ErrUnknownTopicOrPartition}}, nil).
			Times(1),
		clusterAdmin.EXPECT().
			Close().
			Return(nil).
			Times(1),
	)

	err := helper.CheckHealth(ctx, kafkaInstance)
	assert.NotNil(err)
	assert.Contains(err.Error(), "not supported")
}

func TestBuildConfigUsesAlterConfigsV1CompatibleVersion(t *testing.T) {
	initTest(t)

	config, err := helper.buildConfig(ctx, kafkaInstance, model.Admin)

	assert.NoError(err)
	assert.Equal(sarama.V2_7_0_0, config.Version)
}

type closerStub struct {
	closed bool
}

func (c *closerStub) Close() error {
	c.closed = true
	return nil
}

type VersionMatcher struct {
	Expected string
}

func (matcher *VersionMatcher) Matches(x interface{}) bool {
	return x.(*sarama.Config).Version == saramaProtocolVersion
}

// String describes what the matcher matches.
func (matcher *VersionMatcher) String() string {
	return "Kafka versions in sarama config must use the AlterConfigs v1-compatible version"
}
