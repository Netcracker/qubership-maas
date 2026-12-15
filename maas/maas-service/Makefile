# CRD YAML in ../../crds is generated. Do not edit it by hand.
# Change operator/api/v1 and run `make manifests`.

CONTROLLER_TOOLS_VERSION ?= v0.23.0
CONTROLLER_GEN ?= go run sigs.k8s.io/controller-tools/cmd/controller-gen@$(CONTROLLER_TOOLS_VERSION)

.PHONY: generate
generate:
	$(CONTROLLER_GEN) object paths="./operator/api/..."

.PHONY: manifests
manifests: generate
	$(CONTROLLER_GEN) crd paths="./operator/api/..." output:crd:artifacts:config=../../crds
