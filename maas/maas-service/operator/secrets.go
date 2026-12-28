package operator

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	// Secret data keys. The custom resource names the Secret; these keys are fixed.
	secretKeyCA             = "ca.crt"
	secretKeyUsername       = "username"
	secretKeyPassword       = "password"
	secretKeyAdminUsername  = "admin-username"
	secretKeyAdminPassword  = "admin-password"
	secretKeyClientUsername = "client-username"
	secretKeyClientPassword = "client-password"
	secretKeyTLSCert        = "tls.crt"
	secretKeyTLSKey         = "tls.key"
)

const refreshAnnotation = "maas.netcracker.com/refresh"

// revisionKeyRefresh stores the applied refresh annotation next to Secret resourceVersions.
// It is not a Secret name.
const revisionKeyRefresh = refreshAnnotation

// secretError is a missing Secret, a missing or empty key, or a forbidden get.
// The message names the Secret and the key and never the value.
type secretError struct {
	message string
}

func (e *secretError) Error() string { return e.message }

type secretData struct {
	resourceVersion string
	values          map[string]string
}

func readSecrets(ctx context.Context, reader client.Reader, namespace string, names []string) (map[string]secretData, map[string]string, error) {
	loadedSecretsMap := map[string]secretData{}
	secretResourceVersions := map[string]string{}
	for _, secretName := range names {
		if secretName == "" {
			continue
		}
		if _, seen := loadedSecretsMap[secretName]; seen {
			continue
		}
		secretContents, err := readSecret(ctx, reader, namespace, secretName)
		if err != nil {
			return nil, nil, err
		}
		loadedSecretsMap[secretName] = secretContents
		secretResourceVersions[secretName] = secretContents.resourceVersion
	}
	return loadedSecretsMap, secretResourceVersions, nil
}

func readSecret(ctx context.Context, reader client.Reader, namespace, name string) (secretData, error) {
	obj := &corev1.Secret{}
	err := reader.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, obj)
	if apierrors.IsNotFound(err) {
		return secretData{}, &secretError{message: fmt.Sprintf("Secret %q in namespace %q was not found", name, namespace)}
	}
	if apierrors.IsForbidden(err) {
		return secretData{}, &secretError{message: fmt.Sprintf("Secret %q in namespace %q is forbidden", name, namespace)}
	}
	if err != nil {
		return secretData{}, err
	}
	values := make(map[string]string, len(obj.Data))
	for key, raw := range obj.Data {
		values[key] = string(raw)
	}
	return secretData{resourceVersion: obj.ResourceVersion, values: values}, nil
}

// pemBody converts a PEM value to the REST form: base64 DER without BEGIN and END lines.
// Client libraries add those lines themselves. A value without PEM lines is already in the REST form.
// For tls.crt only the first certificate is kept; ca.crt must hold one certificate.
// The key bytes are passed as they are, in whatever format the Secret holds; only encrypted keys are rejected.
func pemBody(secretName, key, value string) (string, error) {
	block, rest := pem.Decode([]byte(value))
	if block == nil {
		if strings.Contains(value, "-----BEGIN") {
			return "", &secretError{message: fmt.Sprintf("Secret %q key %q is not valid PEM", secretName, key)}
		}
		return strings.TrimSpace(value), nil
	}
	if key == secretKeyTLSKey {
		isKey := block.Type == "PRIVATE KEY" || strings.HasSuffix(block.Type, " PRIVATE KEY")
		if !isKey || block.Type == "ENCRYPTED PRIVATE KEY" || len(block.Headers) > 0 {
			return "", &secretError{message: fmt.Sprintf("Secret %q key %q must be an unencrypted PEM private key", secretName, key)}
		}
	} else if block.Type != "CERTIFICATE" {
		return "", &secretError{message: fmt.Sprintf("Secret %q key %q must be a PEM CERTIFICATE", secretName, key)}
	}
	if key == secretKeyCA {
		if next, _ := pem.Decode(rest); next != nil {
			return "", &secretError{message: fmt.Sprintf("Secret %q key %q must hold one certificate", secretName, key)}
		}
	}
	return base64.StdEncoding.EncodeToString(block.Bytes), nil
}

// secretPEMValue is secretValue followed by pemBody.
func secretPEMValue(loadedSecretsMap map[string]secretData, secretName, key string) (string, error) {
	value, err := secretValue(loadedSecretsMap, secretName, key)
	if err != nil {
		return "", err
	}
	return pemBody(secretName, key, value)
}

func secretValue(loadedSecretsMap map[string]secretData, secretName, key string) (string, error) {
	secretContents, ok := loadedSecretsMap[secretName]
	if !ok {
		return "", &secretError{message: fmt.Sprintf("Secret %q was not found", secretName)}
	}
	value, ok := secretContents.values[key]
	if !ok || strings.TrimSpace(value) == "" {
		return "", &secretError{message: fmt.Sprintf("Secret %q has no %q key", secretName, key)}
	}
	return value, nil
}
