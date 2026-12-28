package crdvalidation

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	"github.com/netcracker/qubership-maas/operator"
	maasv1 "github.com/netcracker/qubership-maas/operator/api/v1"
)

var (
	k8sClient client.Client
	testEnv   *envtest.Environment
)

func TestMain(m *testing.M) {
	assets, err := envtestAssets()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.Setenv("KUBEBUILDER_ASSETS", assets); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_, source, _, _ := runtime.Caller(0)
	crdDir := filepath.Join(filepath.Dir(source), "..", "..", "..", "..", "crds")
	testEnv = &envtest.Environment{
		CRDDirectoryPaths:     []string{crdDir},
		ErrorIfCRDPathMissing: true,
	}
	cfg, err := testEnv.Start()
	if err != nil {
		fmt.Fprintf(os.Stderr, "envtest start: %v\n", err)
		os.Exit(1)
	}
	k8sClient, err = client.New(cfg, client.Options{Scheme: operator.Scheme()})
	if err != nil {
		fmt.Fprintf(os.Stderr, "client: %v\n", err)
		_ = testEnv.Stop()
		os.Exit(1)
	}
	code := m.Run()
	if err := testEnv.Stop(); err != nil {
		fmt.Fprintf(os.Stderr, "envtest stop: %v\n", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func TestCRDValidation(t *testing.T) {
	ctx := context.Background()
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "crd-validation"}}
	require.NoError(t, k8sClient.Create(ctx, ns))

	t.Run("valid plaintext kafka", func(t *testing.T) {
		err := k8sClient.Create(ctx, kafkaNamed("plain", ns.Name, maasv1.KafkaInstanceSpec{
			OperatorNamespace: "maas-core",
			Address: maasv1.KafkaAddress{
				Protocol:         "PLAINTEXT",
				BootstrapServers: []string{"kafka:9092"},
			},
		}))
		require.NoError(t, err)
	})

	t.Run("sasl plaintext is allowed for a later library fix", func(t *testing.T) {
		err := k8sClient.Create(ctx, kafkaNamed("sasl-plain", ns.Name, maasv1.KafkaInstanceSpec{
			OperatorNamespace: "maas-core",
			Address: maasv1.KafkaAddress{
				Protocol:         "SASL_PLAINTEXT",
				SaslMechanism:    "PLAIN",
				BootstrapServers: []string{"kafka:9092"},
			},
			Credentials: bothSecrets(),
		}))
		require.NoError(t, err)
	})

	t.Run("reject sasl ssl plain without client cert", func(t *testing.T) {
		err := k8sClient.Create(ctx, kafkaNamed("sasl-ssl-plain", ns.Name, maasv1.KafkaInstanceSpec{
			OperatorNamespace: "maas-core",
			Address: maasv1.KafkaAddress{
				Protocol:         "SASL_SSL",
				SaslMechanism:    "PLAIN",
				BootstrapServers: []string{"kafka:9093"},
				CaCertSecretRef:  &maasv1.SecretNameRef{Name: "ca"},
			},
			Credentials: bothSecrets(),
		}))
		requireInvalid(t, err, "clientCertSecretRef")
	})

	t.Run("sasl ssl with admin client certificate only", func(t *testing.T) {
		credentials := bothSecrets()
		credentials.Admin.ClientCertSecretRef = &maasv1.SecretNameRef{Name: "kafka-tls"}
		err := k8sClient.Create(ctx, kafkaNamed("sasl-ssl-admin-cert", ns.Name, maasv1.KafkaInstanceSpec{
			OperatorNamespace: "maas-core",
			Address: maasv1.KafkaAddress{
				Protocol:         "SASL_SSL",
				SaslMechanism:    "SCRAM",
				BootstrapServers: []string{"kafka:9093"},
				CaCertSecretRef:  &maasv1.SecretNameRef{Name: "kafka-tls"},
			},
			Credentials: credentials,
		}))
		require.NoError(t, err)
	})

	t.Run("ssl with client certificates", func(t *testing.T) {
		cert := &maasv1.SecretNameRef{Name: "kafka-tls"}
		err := k8sClient.Create(ctx, kafkaNamed("ssl-certs", ns.Name, maasv1.KafkaInstanceSpec{
			OperatorNamespace: "maas-core",
			Address: maasv1.KafkaAddress{
				Protocol:         "SSL",
				BootstrapServers: []string{"kafka:9093"},
				CaCertSecretRef:  cert,
			},
			Credentials: maasv1.KafkaCredentials{
				Admin:  maasv1.KafkaCredential{ClientCertSecretRef: cert},
				Client: maasv1.KafkaCredential{ClientCertSecretRef: cert},
			},
		}))
		require.NoError(t, err)
	})

	t.Run("reject ssl with admin client certificate only", func(t *testing.T) {
		err := k8sClient.Create(ctx, kafkaNamed("ssl-admin-cert", ns.Name, maasv1.KafkaInstanceSpec{
			OperatorNamespace: "maas-core",
			Address: maasv1.KafkaAddress{
				Protocol:         "SSL",
				BootstrapServers: []string{"kafka:9093"},
				CaCertSecretRef:  &maasv1.SecretNameRef{Name: "kafka-tls"},
			},
			Credentials: maasv1.KafkaCredentials{
				Admin: maasv1.KafkaCredential{ClientCertSecretRef: &maasv1.SecretNameRef{Name: "kafka-tls"}},
			},
		}))
		requireInvalid(t, err, "both set clientCertSecretRef")
	})

	t.Run("reject client certificate without tls", func(t *testing.T) {
		cert := &maasv1.SecretNameRef{Name: "kafka-tls"}
		err := k8sClient.Create(ctx, kafkaNamed("plain-cert", ns.Name, maasv1.KafkaInstanceSpec{
			OperatorNamespace: "maas-core",
			Address:           maasv1.KafkaAddress{Protocol: "PLAINTEXT", BootstrapServers: []string{"kafka:9092"}},
			Credentials: maasv1.KafkaCredentials{
				Admin:  maasv1.KafkaCredential{ClientCertSecretRef: cert},
				Client: maasv1.KafkaCredential{ClientCertSecretRef: cert},
			},
		}))
		requireInvalid(t, err, "only valid when address.protocol is SSL or SASL_SSL")
	})

	t.Run("reject sasl mechanism on plaintext", func(t *testing.T) {
		err := k8sClient.Create(ctx, kafkaNamed("plain-sasl", ns.Name, maasv1.KafkaInstanceSpec{
			OperatorNamespace: "maas-core",
			Address: maasv1.KafkaAddress{
				Protocol:         "PLAINTEXT",
				SaslMechanism:    "SCRAM",
				BootstrapServers: []string{"kafka:9092"},
			},
			Credentials: bothSecrets(),
		}))
		requireInvalid(t, err, "saslMechanism")
	})

	t.Run("reject tls without ca cert", func(t *testing.T) {
		err := k8sClient.Create(ctx, kafkaNamed("ssl-no-ca", ns.Name, maasv1.KafkaInstanceSpec{
			OperatorNamespace: "maas-core",
			Address:           maasv1.KafkaAddress{Protocol: "SSL", BootstrapServers: []string{"kafka:9093"}},
		}))
		requireInvalid(t, err, "caCertSecretRef")
	})

	t.Run("reject secret on only one role", func(t *testing.T) {
		err := k8sClient.Create(ctx, kafkaNamed("one-secret", ns.Name, maasv1.KafkaInstanceSpec{
			OperatorNamespace: "maas-core",
			Address: maasv1.KafkaAddress{
				Protocol:         "SASL_PLAINTEXT",
				SaslMechanism:    "SCRAM",
				BootstrapServers: []string{"kafka:9092"},
			},
			Credentials: maasv1.KafkaCredentials{
				Admin: maasv1.KafkaCredential{CredentialsSecretRef: &maasv1.SecretNameRef{Name: "admin"}},
			},
		}))
		requireInvalid(t, err, "credentials.client.credentialsSecretRef is required")
	})

	t.Run("operatorNamespace is immutable", func(t *testing.T) {
		created := &maasv1.KafkaInstance{}
		require.NoError(t, k8sClient.Get(ctx, client.ObjectKey{Name: "plain", Namespace: ns.Name}, created))
		original := created.DeepCopy()
		created.Spec.OperatorNamespace = "other-maas"
		err := k8sClient.Patch(ctx, created, client.MergeFrom(original))
		requireInvalid(t, err, "immutable")
	})

	t.Run("valid rabbit", func(t *testing.T) {
		err := k8sClient.Create(ctx, &maasv1.RabbitInstance{
			ObjectMeta: metav1.ObjectMeta{Name: "main", Namespace: ns.Name},
			Spec: maasv1.RabbitInstanceSpec{
				OperatorNamespace:    "maas-core",
				ApiURL:               "http://rabbit:15672/api",
				AmqpURL:              "amqp://rabbit:5672",
				CredentialsSecretRef: maasv1.SecretNameRef{Name: "rabbit"},
			},
		})
		require.NoError(t, err)
	})

	t.Run("reject rabbit url scheme", func(t *testing.T) {
		err := k8sClient.Create(ctx, &maasv1.RabbitInstance{
			ObjectMeta: metav1.ObjectMeta{Name: "bad-url", Namespace: ns.Name},
			Spec: maasv1.RabbitInstanceSpec{
				OperatorNamespace:    "maas-core",
				ApiURL:               "ftp://rabbit:15672",
				AmqpURL:              "amqp://rabbit:5672",
				CredentialsSecretRef: maasv1.SecretNameRef{Name: "rabbit"},
			},
		})
		requireInvalid(t, err, "http://")
	})
}

func bothSecrets() maasv1.KafkaCredentials {
	return maasv1.KafkaCredentials{
		Admin:  maasv1.KafkaCredential{CredentialsSecretRef: &maasv1.SecretNameRef{Name: "admin"}},
		Client: maasv1.KafkaCredential{CredentialsSecretRef: &maasv1.SecretNameRef{Name: "client"}},
	}
}

func kafkaNamed(name, namespace string, spec maasv1.KafkaInstanceSpec) *maasv1.KafkaInstance {
	return &maasv1.KafkaInstance{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec:       spec,
	}
}

func requireInvalid(t *testing.T, err error, fragment string) {
	t.Helper()
	require.Error(t, err)
	assert.True(t, apierrors.IsInvalid(err), "got %v", err)
	assert.Contains(t, err.Error(), fragment)
}

func envtestAssets() (string, error) {
	if path := os.Getenv("KUBEBUILDER_ASSETS"); path != "" {
		return path, nil
	}
	const version = "1.32.0"
	dir := filepath.Join(os.TempDir(), "maas-envtest-"+version+"-"+runtime.GOOS+"-"+runtime.GOARCH)
	if _, err := os.Stat(filepath.Join(dir, "kube-apiserver")); err == nil {
		return dir, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	url := fmt.Sprintf("https://github.com/kubernetes-sigs/controller-tools/releases/download/envtest-v%s/envtest-v%s-%s-%s.tar.gz",
		version, version, runtime.GOOS, runtime.GOARCH)
	resp, err := http.Get(url) //nolint:gosec // the URL is built from runtime.GOOS and a fixed version
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download %s: %s", url, resp.Status)
	}
	if err := extractTarGz(resp.Body, dir); err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(dir, "kube-apiserver")); err != nil {
		return "", fmt.Errorf("kube-apiserver missing after extracting %s", url)
	}
	return dir, nil
}

func extractTarGz(r io.Reader, dir string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		target, ok := extractTarget(dir, header.Name)
		if !ok {
			continue
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, tr); err != nil {
			_ = out.Close()
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
	}
}

// envtestBinaries are the only archive entries written. The output path uses these constants,
// never the archive entry name.
var envtestBinaries = []string{"etcd", "kube-apiserver", "kubectl"}

func extractTarget(dir, entryName string) (string, bool) {
	base := filepath.Base(entryName)
	for _, binary := range envtestBinaries {
		if base == binary {
			return filepath.Join(dir, binary), true
		}
	}
	return "", false
}
