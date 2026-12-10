package operator

import (
	"context"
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
	secretKeyClientKey      = "clientKey"
	secretKeyClientCert     = "clientCert"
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
