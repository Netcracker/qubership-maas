package v1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// RabbitInstance registers one RabbitMQ broker with MaaS.
// A new instance gets a PostgreSQL id equal to metadata.namespace.
// An existing unmanaged row is adopted by its URL set, and the kept id is status.alias.
// metadata.name is the Kubernetes object name only and is not a join key.
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=rabbitinstances,scope=Namespaced,categories=maas,shortName=mrabi
// +kubebuilder:selectablefield:JSONPath=.spec.operatorNamespace
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="DEFAULT",type=string,JSONPath=".status.conditions[?(@.type=='Default')].reason"
// +kubebuilder:printcolumn:name="ALIAS",type=string,JSONPath=".status.alias"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"
type RabbitInstance struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   RabbitInstanceSpec `json:"spec"`
	Status OperatorStatus     `json:"status,omitempty"`
}

// RabbitInstanceSpec is the desired RabbitMQ broker.
// +kubebuilder:validation:XValidation:rule="self.apiURL.startsWith('http://') || self.apiURL.startsWith('https://')",message="apiURL must use http:// or https://"
// +kubebuilder:validation:XValidation:rule="self.amqpURL.startsWith('amqp://') || self.amqpURL.startsWith('amqps://')",message="amqpURL must use amqp:// or amqps://"
type RabbitInstanceSpec struct {
	// OperatorNamespace is the MaaS CLOUD_NAMESPACE that claims this instance. Immutable.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="operatorNamespace is immutable"
	OperatorNamespace string `json:"operatorNamespace"`
	// ApiURL is the Rabbit management HTTP API. MaaS appends /api when it is missing.
	// +kubebuilder:validation:MinLength=1
	ApiURL string `json:"apiURL"`
	// AmqpURL is the AMQP URL returned to applications.
	// +kubebuilder:validation:MinLength=1
	AmqpURL string `json:"amqpURL"`
	// CredentialsSecretRef names the Secret in this namespace. Data keys are username and password.
	CredentialsSecretRef SecretNameRef `json:"credentialsSecretRef"`
}

// RabbitInstanceList is a list of RabbitInstance.
// +kubebuilder:object:root=true
type RabbitInstanceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []RabbitInstance `json:"items"`
}

func init() {
	SchemeBuilder.Register(&RabbitInstance{}, &RabbitInstanceList{})
}
