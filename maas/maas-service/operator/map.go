package operator

import (
	"net"
	"reflect"
	"slices"
	"strings"

	"github.com/netcracker/qubership-maas/model"
	maasv1 "github.com/netcracker/qubership-maas/operator/api/v1"
)

// mapKafkaCrToInstanceRegistration builds the REST/PostgreSQL registration from a claimed CR.
// Default stays false; the caller copies an existing row's default flag before Update so the DAO accepts it.
func mapKafkaCrToInstanceRegistration(cr *maasv1.KafkaInstance, loadedSecretsMap map[string]secretData, instanceID string) (*model.KafkaInstance, error) {
	protocol := model.KafkaProtocol(cr.Spec.Address.Protocol)
	instance := &model.KafkaInstance{
		Id:           instanceID,
		Default:      false,
		MaasProtocol: protocol,
		Addresses:    map[model.KafkaProtocol][]string{protocol: append([]string(nil), cr.Spec.Address.BootstrapServers...)},
		InstanceOwnership: model.InstanceOwnership{
			CRNamespace: cr.Namespace,
		},
	}
	if ref := cr.Spec.Address.CaCertSecretRef; ref != nil {
		cert, err := secretPEMValue(loadedSecretsMap, ref.Name, secretKeyCA)
		if err != nil {
			return nil, err
		}
		instance.CACert = cert
	}
	admin, err := mapKafkaCredential(cr.Spec.Address, cr.Spec.Credentials.Admin, loadedSecretsMap, secretKeyAdminUsername, secretKeyAdminPassword)
	if err != nil {
		return nil, err
	}
	clientCredential, err := mapKafkaCredential(cr.Spec.Address, cr.Spec.Credentials.Client, loadedSecretsMap, secretKeyClientUsername, secretKeyClientPassword)
	if err != nil {
		return nil, err
	}
	if admin != nil || clientCredential != nil {
		instance.Credentials = map[model.KafkaRole][]model.KafkaCredentials{}
		if admin != nil {
			instance.Credentials[model.Admin] = []model.KafkaCredentials{*admin}
		}
		if clientCredential != nil {
			instance.Credentials[model.Client] = []model.KafkaCredentials{*clientCredential}
		}
	}
	return instance, nil
}

func mapKafkaCredential(address maasv1.KafkaAddress, kafkaCredential maasv1.KafkaCredential, loadedSecretsMap map[string]secretData, usernameKey, passwordKey string) (*model.KafkaCredentials, error) {
	certRef := kafkaCredential.ClientCertSecretRef
	authType, credentialNeeded := kafkaAuthType(address.Protocol, address.SaslMechanism, certRef != nil)
	if !credentialNeeded {
		return nil, nil
	}
	mappedCredential := &model.KafkaCredentials{AuthType: authType}
	if address.SaslMechanism != "" {
		if kafkaCredential.CredentialsSecretRef == nil {
			return nil, &secretError{message: "credentials Secret is required"}
		}
		secretName := kafkaCredential.CredentialsSecretRef.Name
		username, err := secretValue(loadedSecretsMap, secretName, usernameKey)
		if err != nil {
			return nil, err
		}
		password, err := secretValue(loadedSecretsMap, secretName, passwordKey)
		if err != nil {
			return nil, err
		}
		mappedCredential.Username = username
		mappedCredential.Password = "plain:" + password
	}
	if certRef != nil {
		clientKey, err := secretPEMValue(loadedSecretsMap, certRef.Name, secretKeyTLSKey)
		if err != nil {
			return nil, err
		}
		clientCertificate, err := secretPEMValue(loadedSecretsMap, certRef.Name, secretKeyTLSCert)
		if err != nil {
			return nil, err
		}
		mappedCredential.ClientKey = clientKey
		mappedCredential.ClientCert = clientCertificate
	}
	return mappedCredential, nil
}

func kafkaAuthType(protocol, mechanism string, clientCert bool) (model.AuthType, bool) {
	switch protocol {
	case string(model.Plaintext):
		return "", false
	case string(model.SaslPlaintext):
		if mechanism == "PLAIN" {
			return model.PlainAuth, true
		}
		return model.SCRAMAuth, true
	case string(model.Ssl):
		if clientCert {
			return model.SslCertAuth, true
		}
		return "", false
	case string(model.SaslSsl):
		switch {
		case mechanism == "PLAIN" && clientCert:
			return model.SslCertPlusPlain, true
		case mechanism == "PLAIN":
			return model.PlainAuth, true
		case clientCert:
			return model.SslCertPlusSCRAM, true
		default:
			return model.SCRAMAuth, true
		}
	default:
		return "", false
	}
}

// mapRabbitCrToInstanceRegistration builds the REST/PostgreSQL registration from a claimed CR.
// Default stays false; the caller copies an existing row's default flag before Update so the DAO accepts it.
func mapRabbitCrToInstanceRegistration(cr *maasv1.RabbitInstance, loadedSecretsMap map[string]secretData, instanceID string) (*model.RabbitInstance, error) {
	secretName := cr.Spec.CredentialsSecretRef.Name
	username, err := secretValue(loadedSecretsMap, secretName, secretKeyUsername)
	if err != nil {
		return nil, err
	}
	password, err := secretValue(loadedSecretsMap, secretName, secretKeyPassword)
	if err != nil {
		return nil, err
	}
	return &model.RabbitInstance{
		Id:       instanceID,
		ApiUrl:   cr.Spec.ApiURL,
		AmqpUrl:  cr.Spec.AmqpURL,
		User:     username,
		Password: "plain:" + password,
		Default:  false,
		InstanceOwnership: model.InstanceOwnership{
			CRNamespace: cr.Namespace,
		},
	}, nil
}

func kafkaSecretNames(spec maasv1.KafkaInstanceSpec) []string {
	var names []string
	if spec.Address.CaCertSecretRef != nil {
		names = append(names, spec.Address.CaCertSecretRef.Name)
	}
	for _, credential := range []maasv1.KafkaCredential{spec.Credentials.Admin, spec.Credentials.Client} {
		if credential.CredentialsSecretRef != nil {
			names = append(names, credential.CredentialsSecretRef.Name)
		}
		if credential.ClientCertSecretRef != nil {
			names = append(names, credential.ClientCertSecretRef.Name)
		}
	}
	return names
}

// kafkaHostKey is the set of bootstrap hosts with the port stripped. Order does not matter.
func kafkaHostKey(servers []string) string {
	hosts := make([]string, 0, len(servers))
	for _, server := range servers {
		host := brokerHost(server)
		if host == "" {
			continue
		}
		hosts = append(hosts, host)
	}
	slices.Sort(hosts)
	return strings.Join(slices.Compact(hosts), "\n")
}

func kafkaInstanceHostKey(addresses map[model.KafkaProtocol][]string) string {
	var servers []string
	for _, list := range addresses {
		servers = append(servers, list...)
	}
	return kafkaHostKey(servers)
}

func brokerHost(server string) string {
	server = strings.TrimSpace(server)
	if host, _, err := net.SplitHostPort(server); err == nil {
		return strings.ToLower(host)
	}
	return strings.ToLower(server)
}

func rabbitURLKey(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

// kafkaRowDrift returns the names of fields where the row owned by cr no longer matches mapped,
// or nil when they match. Default is left to the Default condition.
func kafkaRowDrift(rows []model.KafkaInstance, cr *maasv1.KafkaInstance, mapped *model.KafkaInstance) []string {
	for _, row := range rows {
		if row.CRNamespace != cr.Namespace {
			continue
		}
		if row.Id != cr.Status.Alias {
			return []string{"id"}
		}
		var fields []string
		if row.MaasProtocol != mapped.MaasProtocol {
			fields = append(fields, "maasProtocol")
		}
		if !sameOrBothEmpty(row.Addresses, mapped.Addresses) {
			fields = append(fields, "addresses")
		}
		if row.CACert != mapped.CACert {
			fields = append(fields, "caCert")
		}
		if !sameOrBothEmpty(row.Credentials, mapped.Credentials) {
			fields = append(fields, "credentials")
		}
		return fields
	}
	return []string{"row"}
}

// rabbitRowDrift is kafkaRowDrift for RabbitInstance. The desired API URL is normalized
// as it would be by the instance service before persistence.
func rabbitRowDrift(rows []model.RabbitInstance, cr *maasv1.RabbitInstance, mapped *model.RabbitInstance) []string {
	desired := *mapped
	desired.FillDefaults()
	for _, row := range rows {
		if row.CRNamespace != cr.Namespace {
			continue
		}
		if row.Id != cr.Status.Alias {
			return []string{"id"}
		}
		var fields []string
		if rabbitURLKey(row.ApiUrl) != rabbitURLKey(desired.ApiUrl) {
			fields = append(fields, "apiUrl")
		}
		if rabbitURLKey(row.AmqpUrl) != rabbitURLKey(mapped.AmqpUrl) {
			fields = append(fields, "amqpUrl")
		}
		if row.User != mapped.User {
			fields = append(fields, "user")
		}
		if row.Password != mapped.Password {
			fields = append(fields, "password")
		}
		return fields
	}
	return []string{"row"}
}

func sameOrBothEmpty[K comparable, V any](stored, mapped map[K]V) bool {
	if len(stored) == 0 && len(mapped) == 0 {
		return true
	}
	return reflect.DeepEqual(stored, mapped)
}
