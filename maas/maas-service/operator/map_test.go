package operator

import (
	"testing"

	"github.com/netcracker/qubership-maas/model"
	maasv1 "github.com/netcracker/qubership-maas/operator/api/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestMapKafkaMatchesTopicResponseShape(t *testing.T) {
	cr := &maasv1.KafkaInstance{
		ObjectMeta: metav1.ObjectMeta{Name: "main", Namespace: "kafka-infra"},
		Spec: maasv1.KafkaInstanceSpec{
			OperatorNamespace: "maas",
			Address: maasv1.KafkaAddress{
				Protocol:         "SASL_SSL",
				SaslMechanism:    "SCRAM",
				BootstrapServers: []string{"kafka.kafka-infra:9093"},
				CaCertSecretRef:  &maasv1.SecretNameRef{Name: "ca"},
			},
			Credentials: maasv1.KafkaCredentials{
				Admin:  maasv1.KafkaCredential{CredentialsSecretRef: &maasv1.SecretNameRef{Name: "admin"}},
				Client: maasv1.KafkaCredential{CredentialsSecretRef: &maasv1.SecretNameRef{Name: "client"}},
			},
		},
	}
	loadedSecretsMap := map[string]secretData{
		"ca":     {values: map[string]string{secretKeyCA: "CERT"}},
		"admin":  {values: map[string]string{secretKeyUsername: "admin", secretKeyPassword: "admin-secret"}},
		"client": {values: map[string]string{secretKeyUsername: "app-client", secretKeyPassword: "client-secret"}},
	}
	mappedInstanceRegistration, err := mapKafkaCrToInstanceRegistration(cr, loadedSecretsMap, "kafka-infra")
	require.NoError(t, err)
	assert.False(t, mappedInstanceRegistration.Default)
	assert.Equal(t, model.SaslSsl, mappedInstanceRegistration.MaasProtocol)
	assert.Equal(t, []string{"kafka.kafka-infra:9093"}, mappedInstanceRegistration.Addresses[model.SaslSsl])
	assert.Equal(t, "plain:admin-secret", mappedInstanceRegistration.Credentials[model.Admin][0].Password)
	assert.Equal(t, model.SCRAMAuth, mappedInstanceRegistration.Credentials[model.Client][0].AuthType)

	rest := &model.KafkaInstance{
		Id:           "kafka-infra",
		MaasProtocol: model.SaslSsl,
		CACert:       "CERT",
		Addresses:    map[model.KafkaProtocol][]string{model.SaslSsl: {"kafka.kafka-infra:9093"}},
		Credentials: map[model.KafkaRole][]model.KafkaCredentials{
			model.Admin:  {{AuthType: model.SCRAMAuth, Username: "admin", Password: "plain:admin-secret"}},
			model.Client: {{AuthType: model.SCRAMAuth, Username: "app-client", Password: "plain:client-secret"}},
		},
	}
	classifier := &model.Classifier{Name: "orders", Namespace: "app"}
	fromCR := (&model.TopicRegistration{Topic: "orders", Namespace: "app", Classifier: classifier, InstanceRef: mappedInstanceRegistration}).ToResponseDto()
	fromREST := (&model.TopicRegistration{Topic: "orders", Namespace: "app", Classifier: classifier, InstanceRef: rest}).ToResponseDto()
	assert.Equal(t, fromREST.Addresses, fromCR.Addresses)
	assert.Equal(t, fromREST.CACert, fromCR.CACert)
	assert.Equal(t, fromREST.Credentials, fromCR.Credentials)
	_, adminInResponse := fromCR.Credentials[model.Admin]
	assert.False(t, adminInResponse)
}

func TestMapKafkaPlaintextHasNoCredentials(t *testing.T) {
	cr := &maasv1.KafkaInstance{
		ObjectMeta: metav1.ObjectMeta{Name: "main", Namespace: "kafka-infra"},
		Spec: maasv1.KafkaInstanceSpec{
			Address: maasv1.KafkaAddress{Protocol: "PLAINTEXT", BootstrapServers: []string{"b:9092", "a:9092"}},
		},
	}
	mappedInstanceRegistration, err := mapKafkaCrToInstanceRegistration(cr, nil, "kafka-infra")
	require.NoError(t, err)
	assert.Nil(t, mappedInstanceRegistration.Credentials)
	assert.Equal(t, "a\nb", kafkaHostKey(cr.Spec.Address.BootstrapServers))
}

func TestMapRabbitCopiesUsernameAndPlainPassword(t *testing.T) {
	cr := &maasv1.RabbitInstance{
		ObjectMeta: metav1.ObjectMeta{Name: "main", Namespace: "rabbit-infra"},
		Spec: maasv1.RabbitInstanceSpec{
			ApiURL:               "http://rabbit:15672",
			AmqpURL:              "amqp://rabbit:5672",
			CredentialsSecretRef: maasv1.SecretNameRef{Name: "rabbit"},
		},
	}
	mappedInstanceRegistration, err := mapRabbitCrToInstanceRegistration(cr, map[string]secretData{
		"rabbit": {values: map[string]string{secretKeyUsername: "guest", secretKeyPassword: "guest-secret"}},
	}, "rabbit-infra")
	require.NoError(t, err)
	assert.False(t, mappedInstanceRegistration.Default)
	assert.Equal(t, "guest", mappedInstanceRegistration.User)
	assert.Equal(t, "plain:guest-secret", mappedInstanceRegistration.Password)
}

func TestSecretValueNamesTheKeyAndNotTheValue(t *testing.T) {
	_, err := secretValue(map[string]secretData{
		"kafka-admin": {values: map[string]string{secretKeyUsername: "app", secretKeyPassword: ""}},
	}, "kafka-admin", secretKeyPassword)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "kafka-admin")
	assert.Contains(t, err.Error(), secretKeyPassword)
	assert.NotContains(t, err.Error(), "app")
}

func TestResolveKafkaNameAndURL(t *testing.T) {
	owned := []model.KafkaInstance{{
		Id: "kept", CRNamespace: "kafka-infra", CRName: "main", Default: true,
		Addresses: map[model.KafkaProtocol][]string{model.Plaintext: {"kafka-old:9092"}},
	}}
	instanceBinding := resolveKafkaInstance(owned, "kafka-infra", "main", kafkaHostKey([]string{"kafka-new:9092"}))
	assert.Equal(t, updateInstance, instanceBinding.action)
	assert.Equal(t, "kept", instanceBinding.instanceID)
	assert.True(t, instanceBinding.currentDefault)
	assert.Nil(t, instanceBinding.failure)

	otherName := resolveKafkaInstance(owned, "kafka-infra", "other", kafkaHostKey([]string{"kafka-new:9092"}))
	require.NotNil(t, otherName.failure)
	assert.Equal(t, reasonDuplicateNamespace, otherName.failure.reason)
	assert.Contains(t, otherName.failure.message, "main")

	unmanaged := []model.KafkaInstance{{
		Id: "customer-external-kafka",
		Addresses: map[model.KafkaProtocol][]string{
			model.SaslSsl:   {"kafka.kafka-infra:9093"},
			model.Plaintext: {"kafka.kafka-infra:9092"},
		},
	}}
	adopt := resolveKafkaInstance(unmanaged, "team-foo", "team-foo", kafkaHostKey([]string{"kafka.kafka-infra:9093"}))
	assert.Equal(t, updateInstance, adopt.action)
	assert.Equal(t, "customer-external-kafka", adopt.instanceID)

	claimed := []model.KafkaInstance{{
		Id: "other", CRNamespace: "kafka-infra", CRName: "main",
		Addresses: map[model.KafkaProtocol][]string{model.SaslSsl: {"kafka.kafka-infra:9093"}},
	}}
	deny := resolveKafkaInstance(claimed, "team-foo", "team-foo", kafkaHostKey([]string{"kafka.kafka-infra:9093"}))
	require.NotNil(t, deny.failure)
	assert.Equal(t, reasonInvalidSpec, deny.failure.reason)

	fresh := resolveKafkaInstance(nil, "kafka-infra", "main", kafkaHostKey([]string{"kafka:9092"}))
	assert.Equal(t, registerInstance, fresh.action)
	assert.Equal(t, "kafka-infra", fresh.instanceID)

	takenID := []model.KafkaInstance{{
		Id:        "kafka-infra",
		Addresses: map[model.KafkaProtocol][]string{model.Plaintext: {"legacy:9092"}},
	}}
	duplicateID := resolveKafkaInstance(takenID, "kafka-infra", "main", kafkaHostKey([]string{"kafka:9092"}))
	require.NotNil(t, duplicateID.failure)
	assert.Equal(t, reasonDuplicateInstanceName, duplicateID.failure.reason)
}

func TestKafkaHostKeyIgnoresPortOrderAndCase(t *testing.T) {
	assert.Equal(t, kafkaHostKey([]string{"B:9092", "a:9093"}), kafkaHostKey([]string{"b:1", "A"}))
	assert.Equal(t, kafkaHostKey([]string{"a:9092"}), kafkaInstanceHostKey(map[model.KafkaProtocol][]string{model.SaslSsl: {"a:9093"}}))
	assert.NotEqual(t, kafkaHostKey([]string{"a:9092"}), kafkaHostKey([]string{"a:9092", "b:9092"}))

	subset := []model.KafkaInstance{{
		Id:        "two-brokers",
		Addresses: map[model.KafkaProtocol][]string{model.Plaintext: {"a:9092", "b:9092"}},
	}}
	noAdopt := resolveKafkaInstance(subset, "kafka-infra", "main", kafkaHostKey([]string{"a:9092"}))
	assert.Equal(t, registerInstance, noAdopt.action)
	assert.Equal(t, "kafka-infra", noAdopt.instanceID)
}

func TestResolveRabbitNameAndURL(t *testing.T) {
	owned := []model.RabbitInstance{{Id: "kept", CRNamespace: "rabbit-infra", CRName: "main", AmqpUrl: "amqp://old:5672", Default: true}}
	update := resolveRabbitInstance(owned, "rabbit-infra", "main", rabbitURLKey("amqp://new:5672"))
	assert.Equal(t, updateInstance, update.action)
	assert.Equal(t, "kept", update.instanceID)
	assert.True(t, update.currentDefault)

	otherName := resolveRabbitInstance(owned, "rabbit-infra", "other", rabbitURLKey("amqp://new:5672"))
	require.NotNil(t, otherName.failure)
	assert.Equal(t, reasonDuplicateNamespace, otherName.failure.reason)

	unmanaged := []model.RabbitInstance{{Id: "customer-rabbit", AmqpUrl: "amqp://rabbit:5672/"}}
	adopt := resolveRabbitInstance(unmanaged, "team-foo", "team-foo", rabbitURLKey(" amqp://rabbit:5672 "))
	assert.Equal(t, updateInstance, adopt.action)
	assert.Equal(t, "customer-rabbit", adopt.instanceID)

	claimed := []model.RabbitInstance{{Id: "other", CRNamespace: "rabbit-infra", CRName: "main", AmqpUrl: "amqp://rabbit:5672"}}
	deny := resolveRabbitInstance(claimed, "team-foo", "team-foo", rabbitURLKey("amqp://rabbit:5672"))
	require.NotNil(t, deny.failure)
	assert.Equal(t, reasonInvalidSpec, deny.failure.reason)
	assert.Contains(t, deny.failure.message, "amqp://rabbit:5672")

	takenID := []model.RabbitInstance{{Id: "rabbit-infra", AmqpUrl: "amqp://legacy:5672"}}
	duplicateID := resolveRabbitInstance(takenID, "rabbit-infra", "main", rabbitURLKey("amqp://rabbit:5672"))
	require.NotNil(t, duplicateID.failure)
	assert.Equal(t, reasonDuplicateInstanceName, duplicateID.failure.reason)

	fresh := resolveRabbitInstance(nil, "rabbit-infra", "main", rabbitURLKey("amqp://rabbit:5672"))
	assert.Equal(t, registerInstance, fresh.action)
	assert.Equal(t, "rabbit-infra", fresh.instanceID)
}
