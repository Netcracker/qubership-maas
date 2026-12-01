package operator

import (
	"net"
	"sort"
	"strings"

	"github.com/netcracker/qubership-maas/model"
	maasv1 "github.com/netcracker/qubership-maas/operator/api/v1"
)

// mapKafkaInstance builds the REST/PostgreSQL model from a claimed CR. Default stays false;
// the caller copies an existing row's default flag before Update so the DAO accepts it.
func mapKafkaInstance(cr *maasv1.KafkaInstance, loaded map[string]secretData, id string) (*model.KafkaInstance, error) {
	protocol := model.KafkaProtocol(cr.Spec.Address.Protocol)
	instance := &model.KafkaInstance{
		Id:           id,
		Default:      false,
		MaasProtocol: protocol,
		Addresses:    map[model.KafkaProtocol][]string{protocol: append([]string(nil), cr.Spec.Address.BootstrapServers...)},
		InstanceOwnership: model.InstanceOwnership{
			CRNamespace: cr.Namespace,
			CRName:      cr.Name,
		},
	}
	if ref := cr.Spec.Address.CaCertSecretRef; ref != nil {
		cert, err := secretValue(loaded, ref.Name, secretKeyCA)
		if err != nil {
			return nil, err
		}
		instance.CACert = cert
	}
	admin, err := mapKafkaCredential(cr.Spec.Address, cr.Spec.Credentials.Admin, loaded)
	if err != nil {
		return nil, err
	}
	clientCred, err := mapKafkaCredential(cr.Spec.Address, cr.Spec.Credentials.Client, loaded)
	if err != nil {
		return nil, err
	}
	if admin != nil || clientCred != nil {
		instance.Credentials = map[model.KafkaRole][]model.KafkaCredentials{}
		if admin != nil {
			instance.Credentials[model.Admin] = []model.KafkaCredentials{*admin}
		}
		if clientCred != nil {
			instance.Credentials[model.Client] = []model.KafkaCredentials{*clientCred}
		}
	}
	return instance, nil
}

func mapKafkaCredential(address maasv1.KafkaAddress, cred maasv1.KafkaCredential, loaded map[string]secretData) (*model.KafkaCredentials, error) {
	auth, needed := kafkaAuthType(address.Protocol, address.SaslMechanism, cred.ClientCert)
	if !needed {
		return nil, nil
	}
	if cred.CredentialsSecretRef == nil {
		return nil, &secretError{message: "credentials Secret is required"}
	}
	name := cred.CredentialsSecretRef.Name
	mapped := &model.KafkaCredentials{AuthType: auth}
	if address.SaslMechanism != "" {
		username, err := secretValue(loaded, name, secretKeyUsername)
		if err != nil {
			return nil, err
		}
		password, err := secretValue(loaded, name, secretKeyPassword)
		if err != nil {
			return nil, err
		}
		mapped.Username = username
		mapped.Password = "plain:" + password
	}
	if cred.ClientCert {
		key, err := secretValue(loaded, name, secretKeyClientKey)
		if err != nil {
			return nil, err
		}
		cert, err := secretValue(loaded, name, secretKeyClientCert)
		if err != nil {
			return nil, err
		}
		mapped.ClientKey = key
		mapped.ClientCert = cert
	}
	return mapped, nil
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

// mapRabbitInstance builds the REST/PostgreSQL model from a claimed CR. Default stays false;
// the caller copies an existing row's default flag before Update so the DAO accepts it.
func mapRabbitInstance(cr *maasv1.RabbitInstance, loaded map[string]secretData, id string) (*model.RabbitInstance, error) {
	name := cr.Spec.CredentialsSecretRef.Name
	username, err := secretValue(loaded, name, secretKeyUsername)
	if err != nil {
		return nil, err
	}
	password, err := secretValue(loaded, name, secretKeyPassword)
	if err != nil {
		return nil, err
	}
	return &model.RabbitInstance{
		Id:       id,
		ApiUrl:   cr.Spec.ApiURL,
		AmqpUrl:  cr.Spec.AmqpURL,
		User:     username,
		Password: "plain:" + password,
		Default:  false,
		InstanceOwnership: model.InstanceOwnership{
			CRNamespace: cr.Namespace,
			CRName:      cr.Name,
		},
	}, nil
}

func kafkaSecretNames(spec maasv1.KafkaInstanceSpec) []string {
	var names []string
	if spec.Address.CaCertSecretRef != nil {
		names = append(names, spec.Address.CaCertSecretRef.Name)
	}
	if spec.Credentials.Admin.CredentialsSecretRef != nil {
		names = append(names, spec.Credentials.Admin.CredentialsSecretRef.Name)
	}
	if spec.Credentials.Client.CredentialsSecretRef != nil {
		names = append(names, spec.Credentials.Client.CredentialsSecretRef.Name)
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
	sort.Strings(hosts)
	return strings.Join(hosts, "\n")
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
