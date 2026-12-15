package operator

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"math/big"
	"testing"

	"github.com/netcracker/qubership-maas/model"
	maasv1 "github.com/netcracker/qubership-maas/operator/api/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestReadSecretsSkipsEmptyAndRepeatedNames(t *testing.T) {
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "creds", Namespace: "kafka-infra", ResourceVersion: "7"},
		Data:       map[string][]byte{secretKeyUsername: []byte("app")},
	}
	cl := fake.NewClientBuilder().WithScheme(Scheme()).WithObjects(secret).Build()

	loadedSecretsMap, secretResourceVersions, err := readSecrets(context.Background(), cl, "kafka-infra", []string{"", "creds", "creds"})
	require.NoError(t, err)
	assert.Len(t, loadedSecretsMap, 1)
	assert.Equal(t, "app", loadedSecretsMap["creds"].values[secretKeyUsername])
	assert.Equal(t, map[string]string{"creds": secret.ResourceVersion}, secretResourceVersions)
}

func TestReadSecretErrors(t *testing.T) {
	tests := []struct {
		name          string
		getErr        error
		wantSecretErr bool
		wantMessage   string
	}{
		{name: "not found", getErr: apierrors.NewNotFound(schema.GroupResource{Resource: "secrets"}, "creds"), wantSecretErr: true, wantMessage: "was not found"},
		{name: "forbidden", getErr: apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "creds", errors.New("rbac")), wantSecretErr: true, wantMessage: "is forbidden"},
		{name: "apiserver", getErr: errors.New("connection refused"), wantMessage: "connection refused"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cl := fake.NewClientBuilder().WithScheme(Scheme()).WithInterceptorFuncs(interceptor.Funcs{
				Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
					return tt.getErr
				},
			}).Build()
			_, _, err := readSecrets(context.Background(), cl, "kafka-infra", []string{"creds"})
			require.Error(t, err)
			var secretErr *secretError
			assert.Equal(t, tt.wantSecretErr, errors.As(err, &secretErr))
			assert.Contains(t, err.Error(), tt.wantMessage)
		})
	}
}

func TestSecretValueMissingSecret(t *testing.T) {
	_, err := secretValue(map[string]secretData{}, "creds", secretKeyPassword)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"creds"`)
}

func TestKafkaAuthType(t *testing.T) {
	tests := []struct {
		protocol   string
		mechanism  string
		clientCert bool
		want       model.AuthType
		needed     bool
	}{
		{protocol: "PLAINTEXT"},
		{protocol: "SASL_PLAINTEXT", mechanism: "PLAIN", want: model.PlainAuth, needed: true},
		{protocol: "SASL_PLAINTEXT", mechanism: "SCRAM", want: model.SCRAMAuth, needed: true},
		{protocol: "SSL"},
		{protocol: "SSL", clientCert: true, want: model.SslCertAuth, needed: true},
		{protocol: "SASL_SSL", mechanism: "PLAIN", want: model.PlainAuth, needed: true},
		{protocol: "SASL_SSL", mechanism: "PLAIN", clientCert: true, want: model.SslCertPlusPlain, needed: true},
		{protocol: "SASL_SSL", mechanism: "SCRAM", want: model.SCRAMAuth, needed: true},
		{protocol: "SASL_SSL", mechanism: "SCRAM", clientCert: true, want: model.SslCertPlusSCRAM, needed: true},
		{protocol: "UNKNOWN"},
	}
	for _, tt := range tests {
		got, needed := kafkaAuthType(tt.protocol, tt.mechanism, tt.clientCert)
		assert.Equal(t, tt.want, got, "%s %s clientCert=%v", tt.protocol, tt.mechanism, tt.clientCert)
		assert.Equal(t, tt.needed, needed, "%s %s clientCert=%v", tt.protocol, tt.mechanism, tt.clientCert)
	}
}

func TestMapKafkaClientCertificate(t *testing.T) {
	cr := sslKafka(true)
	loadedSecretsMap := map[string]secretData{
		"ca":    {values: map[string]string{secretKeyCA: "CA"}},
		"certs": {values: map[string]string{secretKeyTLSKey: "KEY", secretKeyTLSCert: "CERT"}},
	}
	mapped, err := mapKafkaCrToInstanceRegistration(cr, loadedSecretsMap, "kafka-infra")
	require.NoError(t, err)
	assert.Equal(t, "CA", mapped.CACert)
	clientCredential := mapped.Credentials[model.Client][0]
	assert.Equal(t, model.SslCertAuth, clientCredential.AuthType)
	assert.Equal(t, "KEY", clientCredential.ClientKey)
	assert.Equal(t, "CERT", clientCredential.ClientCert)
	assert.Empty(t, clientCredential.Username)
}

func TestMapKafkaAdminCertificateWithSCRAM(t *testing.T) {
	cr := saslKafka("kafka-main", "kafka-infra")
	cr.Spec.Address.Protocol = "SASL_SSL"
	cr.Spec.Address.SaslMechanism = "SCRAM"
	cr.Spec.Address.CaCertSecretRef = &maasv1.SecretNameRef{Name: "kafka-tls"}
	cr.Spec.Credentials.Admin.ClientCertSecretRef = &maasv1.SecretNameRef{Name: "kafka-tls"}
	loadedSecretsMap := map[string]secretData{
		"kafka-tls": {values: map[string]string{secretKeyCA: "CA", secretKeyTLSKey: "KEY", secretKeyTLSCert: "CERT"}},
		"creds": {values: map[string]string{
			secretKeyAdminUsername: "admin", secretKeyAdminPassword: "admin-pass",
			secretKeyClientUsername: "client", secretKeyClientPassword: "client-pass",
		}},
	}
	mapped, err := mapKafkaCrToInstanceRegistration(cr, loadedSecretsMap, "kafka-infra")
	require.NoError(t, err)
	assert.Equal(t, []model.KafkaCredentials{{
		AuthType: model.SslCertPlusSCRAM, Username: "admin", Password: "plain:admin-pass", ClientKey: "KEY", ClientCert: "CERT",
	}}, mapped.Credentials[model.Admin])
	assert.Equal(t, []model.KafkaCredentials{{
		AuthType: model.SCRAMAuth, Username: "client", Password: "plain:client-pass",
	}}, mapped.Credentials[model.Client])
	assert.Equal(t, []string{"kafka-tls", "creds", "kafka-tls", "creds"}, kafkaSecretNames(cr.Spec))
}

func TestMapKafkaSecretErrors(t *testing.T) {
	tests := []struct {
		name             string
		cr               *maasv1.KafkaInstance
		loadedSecretsMap map[string]secretData
		wantMessage      string
	}{
		{name: "missing CA", cr: sslKafka(true), loadedSecretsMap: map[string]secretData{}, wantMessage: `"ca"`},
		{
			name: "missing client key", cr: sslKafka(true),
			loadedSecretsMap: map[string]secretData{"ca": {values: map[string]string{secretKeyCA: "CA"}}, "certs": {values: map[string]string{secretKeyTLSCert: "CERT"}}},
			wantMessage:      secretKeyTLSKey,
		},
		{
			name: "missing client certificate", cr: sslKafka(true),
			loadedSecretsMap: map[string]secretData{"ca": {values: map[string]string{secretKeyCA: "CA"}}, "certs": {values: map[string]string{secretKeyTLSKey: "KEY"}}},
			wantMessage:      secretKeyTLSCert,
		},
		{name: "no credentials Secret", cr: saslWithoutSecret(), loadedSecretsMap: map[string]secretData{}, wantMessage: "credentials Secret is required"},
		{
			name: "missing username", cr: saslKafka("kafka-main", "kafka-infra"),
			loadedSecretsMap: map[string]secretData{"creds": {values: map[string]string{secretKeyAdminPassword: "p"}}},
			wantMessage:      secretKeyAdminUsername,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := mapKafkaCrToInstanceRegistration(tt.cr, tt.loadedSecretsMap, "kafka-infra")
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantMessage)
		})
	}
}

func TestPemBody(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "kafka-client"}}
	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	pkcs1DER := x509.MarshalPKCS1PrivateKey(key)
	pkcs8DER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}))
	pkcs1PEM := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: pkcs1DER}))
	pkcs8PEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8DER}))
	certBody := base64.StdEncoding.EncodeToString(certDER)

	tests := []struct {
		name, key, value, want, wantErr string
	}{
		{name: "certificate", key: secretKeyTLSCert, value: certPEM, want: certBody},
		{name: "chain keeps the first certificate", key: secretKeyTLSCert, value: certPEM + certPEM, want: certBody},
		{name: "CA", key: secretKeyCA, value: certPEM, want: certBody},
		{name: "CA bundle", key: secretKeyCA, value: certPEM + certPEM, wantErr: "must hold one certificate"},
		{name: "PKCS1 key as is", key: secretKeyTLSKey, value: pkcs1PEM, want: base64.StdEncoding.EncodeToString(pkcs1DER)},
		{name: "PKCS8 key as is", key: secretKeyTLSKey, value: pkcs8PEM, want: base64.StdEncoding.EncodeToString(pkcs8DER)},
		{name: "encrypted key", key: secretKeyTLSKey, value: string(pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: pkcs8DER})), wantErr: "unencrypted"},
		{name: "certificate in key field", key: secretKeyTLSKey, value: certPEM, wantErr: "private key"},
		{name: "key in certificate field", key: secretKeyTLSCert, value: pkcs1PEM, wantErr: "CERTIFICATE"},
		{name: "REST form", key: secretKeyCA, value: " " + certBody + "\n", want: certBody},
		{name: "broken PEM", key: secretKeyCA, value: "-----BEGIN CERTIFICATE-----\nnot base64", wantErr: "not valid PEM"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := pemBody("tls", tt.key, tt.value)
			if tt.wantErr != "" {
				var secretErr *secretError
				require.ErrorAs(t, err, &secretErr)
				assert.Contains(t, err.Error(), tt.wantErr)
				assert.NotContains(t, err.Error(), certBody[:20])
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestMapRabbitMissingPassword(t *testing.T) {
	_, err := mapRabbitCrToInstanceRegistration(rabbitCR(), map[string]secretData{
		"rabbit": {values: map[string]string{secretKeyUsername: "guest"}},
	}, "rabbit-infra")
	require.Error(t, err)
	assert.Contains(t, err.Error(), secretKeyPassword)
}

func sslKafka(clientCert bool) *maasv1.KafkaInstance {
	var ref *maasv1.SecretNameRef
	if clientCert {
		ref = &maasv1.SecretNameRef{Name: "certs"}
	}
	return &maasv1.KafkaInstance{
		ObjectMeta: metav1.ObjectMeta{Name: "main", Namespace: "kafka-infra"},
		Spec: maasv1.KafkaInstanceSpec{
			Address: maasv1.KafkaAddress{
				Protocol:         "SSL",
				BootstrapServers: []string{"kafka:9093"},
				CaCertSecretRef:  &maasv1.SecretNameRef{Name: "ca"},
			},
			Credentials: maasv1.KafkaCredentials{
				Admin:  maasv1.KafkaCredential{ClientCertSecretRef: ref},
				Client: maasv1.KafkaCredential{ClientCertSecretRef: ref},
			},
		},
	}
}

func saslWithoutSecret() *maasv1.KafkaInstance {
	cr := saslKafka("kafka-main", "kafka-infra")
	cr.Spec.Credentials.Admin.CredentialsSecretRef = nil
	return cr
}
