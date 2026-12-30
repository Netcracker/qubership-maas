/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Phase is a human-readable summary of the resource state for kubectl output.
// Automation must read status.conditions instead.
type Phase string

const (
	PhaseSucceeded  Phase = "Succeeded"
	PhaseBackingOff Phase = "BackingOff"
)

// Condition types emitted on MaaSTenant resources.
const (
	ConditionReady   = "Ready"
	ConditionStalled = "Stalled"
)

// MaaSTenantSpec defines the desired state of MaaSTenant.
//
// A MaaSTenant registers an active tenant in MaaS for metadata.namespace, the
// same way the synchronize-tenants REST API does.
type MaaSTenantSpec struct {
	// operatorNamespace is the namespace where the MaaS instance responsible
	// for this resource is deployed. It must match that instance's
	// CLOUD_NAMESPACE and is immutable after creation.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.operatorNamespace is immutable after creation"
	OperatorNamespace string `json:"operatorNamespace"`

	// tenantName is the tenant's display name, stored in tenantPresentation when
	// the tenant is first registered.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:Pattern=`\S`
	TenantName string `json:"tenantName"`

	// tenantId is the tenant identifier written as classifier.tenantId on
	// tenant topics. It is stored as the MaaS API tenant's externalId. It is an
	// opaque non-empty string.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:Pattern=`\S`
	TenantID string `json:"tenantId"`
}

// MaaSTenantStatus defines the observed state of MaaSTenant.
type MaaSTenantStatus struct {
	// phase is a human-readable summary of the conditions below. Do not
	// automate against it; read conditions instead.
	// +optional
	Phase Phase `json:"phase,omitempty"`

	// observedGeneration is the .metadata.generation last registered successfully.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// conditions represent the current state of the resource. Ready=True means
	// the tenant is registered in MaaS.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// lastRequestId is the request ID of the most recent reconcile that wrote
	// this status.
	// +optional
	LastRequestID string `json:"lastRequestId,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:selectablefield:JSONPath=".spec.operatorNamespace"
// +kubebuilder:resource:scope=Namespaced,path=maastenants,singular=maastenant,shortName=mten,categories=maas
// +kubebuilder:printcolumn:name="Phase",type="string",JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Ready",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="TenantName",type="string",JSONPath=".spec.tenantName"
// +kubebuilder:printcolumn:name="TenantId",type="string",JSONPath=".spec.tenantId"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// MaaSTenant registers an active tenant in MaaS so tenant topics are created for it.
type MaaSTenant struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is standard object metadata.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec defines the desired state of MaaSTenant.
	Spec MaaSTenantSpec `json:"spec"`

	// status defines the observed state of MaaSTenant.
	// +optional
	Status MaaSTenantStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MaaSTenantList contains a list of MaaSTenant.
type MaaSTenantList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MaaSTenant `json:"items"`
}
