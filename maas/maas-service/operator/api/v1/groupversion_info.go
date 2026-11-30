// Package v1 is the operator schema for KafkaInstance and RabbitInstance.
// These types are the only source of the CRD YAML. Generate it with
// `make manifests` from maas/maas-service. Do not edit crds/ by hand.
//
// +groupName=maas.netcracker.com
// +kubebuilder:object:generate=true
package v1

import (
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/scheme"
)

var (
	// GroupVersion is group maas.netcracker.com and version v1.
	GroupVersion = schema.GroupVersion{Group: "maas.netcracker.com", Version: "v1"}

	// SchemeBuilder registers the instance kinds.
	SchemeBuilder = &scheme.Builder{GroupVersion: GroupVersion}

	// AddToScheme adds the instance kinds to a scheme.
	AddToScheme = SchemeBuilder.AddToScheme
)
