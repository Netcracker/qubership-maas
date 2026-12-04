package v1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// SecretNameRef names a Secret in the same namespace as the custom resource.
// Secret data keys are fixed by contract and are not stored here.
type SecretNameRef struct {
	// Name is the Secret metadata.name in this namespace.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:Required
	Name string `json:"name"`
}

// OperatorStatus is the status of a KafkaInstance or RabbitInstance.
// phase is for kubectl. Automate on conditions.
type OperatorStatus struct {
	// Phase is Processing, Succeeded, BackingOff, or InvalidConfiguration.
	// +kubebuilder:validation:Enum=Processing;Succeeded;BackingOff;InvalidConfiguration
	// +optional
	Phase string `json:"phase,omitempty"`
	// Alias is the PostgreSQL instance id. It equals metadata.namespace after a new
	// Register and keeps the REST id after adopt. Empty until the first bind.
	// +optional
	Alias string `json:"alias,omitempty"`
	// LastRequestId is the X-Request-Id ProcessCR generated for the last apply.
	// +optional
	LastRequestId string `json:"lastRequestId,omitempty"`
	// SecretRevisions maps Secret names to the resourceVersion read at the last apply.
	// +optional
	SecretRevisions map[string]string `json:"secretRevisions,omitempty"`
	// Conditions are Ready, Stalled, and Default.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
	// ObservedGeneration is set on success or when Stalled is True.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
}
