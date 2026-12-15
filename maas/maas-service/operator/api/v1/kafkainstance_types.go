package v1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// KafkaInstance registers one Kafka broker with MaaS.
// A new instance gets a PostgreSQL id equal to metadata.namespace.
// An existing unmanaged row is adopted by its bootstrap host set, and the kept id is status.alias.
// metadata.name is the Kubernetes object name only and is not a join key.
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=kafkainstances,scope=Namespaced,categories=maas,shortName=mkafi
// +kubebuilder:selectablefield:JSONPath=.spec.operatorNamespace
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="DEFAULT",type=string,JSONPath=".status.conditions[?(@.type=='Default')].reason"
// +kubebuilder:printcolumn:name="ALIAS",type=string,JSONPath=".status.alias"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"
type KafkaInstance struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   KafkaInstanceSpec `json:"spec"`
	Status OperatorStatus    `json:"status,omitempty"`
}

// KafkaInstanceSpec is the desired Kafka broker.
// Messages name a form that works. They contain no commas because kubebuilder markers split on commas.
// +kubebuilder:validation:XValidation:rule="(self.address.protocol == 'SASL_PLAINTEXT' || self.address.protocol == 'SASL_SSL') == has(self.address.saslMechanism)",message="saslMechanism is required for SASL_PLAINTEXT and SASL_SSL and forbidden for PLAINTEXT and SSL"
// +kubebuilder:validation:XValidation:rule="(self.address.protocol != 'SSL' && self.address.protocol != 'SASL_SSL') || has(self.address.caCertSecretRef)",message="SSL and SASL_SSL require address.caCertSecretRef (Secret data key ca.crt)"
// +kubebuilder:validation:XValidation:rule="(!has(self.credentials.admin.clientCertSecretRef) && !has(self.credentials.client.clientCertSecretRef)) || self.address.protocol == 'SSL' || self.address.protocol == 'SASL_SSL'",message="clientCertSecretRef is only valid when address.protocol is SSL or SASL_SSL"
// +kubebuilder:validation:XValidation:rule="has(self.address.saslMechanism) == has(self.credentials.admin.credentialsSecretRef)",message="credentials.admin.credentialsSecretRef is required when saslMechanism is set and forbidden otherwise"
// +kubebuilder:validation:XValidation:rule="has(self.address.saslMechanism) == has(self.credentials.client.credentialsSecretRef)",message="credentials.client.credentialsSecretRef is required when saslMechanism is set and forbidden otherwise"
// +kubebuilder:validation:XValidation:rule="has(self.address.saslMechanism) || (has(self.credentials.admin.clientCertSecretRef) == has(self.credentials.client.clientCertSecretRef))",message="without saslMechanism credentials.admin and credentials.client must both set clientCertSecretRef or both omit it"
// +kubebuilder:validation:XValidation:rule="!(self.address.protocol == 'SASL_SSL' && self.address.saslMechanism == 'PLAIN' && !has(self.credentials.client.clientCertSecretRef))",message="client libraries cannot use SASL_SSL with PLAIN unless credentials.client.clientCertSecretRef is set. Set clientCertSecretRef or set address.saslMechanism to SCRAM"
type KafkaInstanceSpec struct {
	// OperatorNamespace is the MaaS CLOUD_NAMESPACE that claims this instance. Immutable.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="operatorNamespace is immutable"
	OperatorNamespace string `json:"operatorNamespace"`
	// Address is the one listener shared by admin and client.
	Address KafkaAddress `json:"address"`
	// Credentials holds one admin credential and one client credential.
	Credentials KafkaCredentials `json:"credentials"`
}

// KafkaAddress is one Kafka listener.
type KafkaAddress struct {
	// Protocol replaces the REST maasProtocol. SSL and SASL_SSL enable TLS.
	// +kubebuilder:validation:Enum=PLAINTEXT;SASL_PLAINTEXT;SSL;SASL_SSL
	Protocol string `json:"protocol"`
	// SaslMechanism is PLAIN or SCRAM (SCRAM-SHA-512). Required for SASL protocols and forbidden otherwise.
	// +kubebuilder:validation:Enum=PLAIN;SCRAM
	// +optional
	SaslMechanism string `json:"saslMechanism,omitempty"`
	// BootstrapServers is the host:port list for this listener.
	// +kubebuilder:validation:MinItems=1
	BootstrapServers []string `json:"bootstrapServers"`
	// CaCertSecretRef is required for SSL and SASL_SSL. The Secret data key is ca.crt.
	// +optional
	CaCertSecretRef *SecretNameRef `json:"caCertSecretRef,omitempty"`
}

// KafkaCredentials is the admin credential MaaS uses and the client credential returned to applications.
type KafkaCredentials struct {
	Admin  KafkaCredential `json:"admin"`
	Client KafkaCredential `json:"client"`
}

// KafkaCredential is one Kafka credential. The MaaS auth type is derived, not stored.
type KafkaCredential struct {
	// CredentialsSecretRef is required when saslMechanism is set and forbidden otherwise.
	// Secret data keys are admin-username and admin-password for admin, client-username and client-password for client.
	// Admin and client may name the same Secret.
	// +optional
	CredentialsSecretRef *SecretNameRef `json:"credentialsSecretRef,omitempty"`
	// ClientCertSecretRef selects mTLS. Only valid with SSL or SASL_SSL.
	// Secret data keys are tls.crt and tls.key, as in a kubernetes.io/tls Secret.
	// +optional
	ClientCertSecretRef *SecretNameRef `json:"clientCertSecretRef,omitempty"`
}

// KafkaInstanceList is a list of KafkaInstance.
// +kubebuilder:object:root=true
type KafkaInstanceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []KafkaInstance `json:"items"`
}

func init() {
	SchemeBuilder.Register(&KafkaInstance{}, &KafkaInstanceList{})
}
