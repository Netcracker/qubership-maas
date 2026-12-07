package operator

import (
	"fmt"

	"github.com/netcracker/qubership-maas/model"
)

type bindingAction int

const (
	registerInstance bindingAction = iota
	updateInstance
)

// instanceBinding is how this custom resource attaches to a PostgreSQL row:
// register a new id, or update an existing one. failure is set when that cannot be done.
type instanceBinding struct {
	// action is registerInstance or updateInstance. Ignored when failure is set.
	action bindingAction
	// instanceID is the PostgreSQL instance id to register or update.
	instanceID string
	// currentDefault is the existing row's default flag. True when that row is already the default.
	currentDefault bool
	// failure is set when the custom resource cannot be attached. Register and Update are skipped.
	failure *applyFailure
}

// listedInstances unwraps the instance-service pointer. A nil pointer means none are registered.
func listedInstances[T any](storedInstances *[]T) []T {
	if storedInstances == nil {
		return []T{}
	}
	return *storedInstances
}

// applyFailure is a resolve result that stalls the custom resource instead of writing a row.
type applyFailure struct {
	// reason is the status condition reason, such as DuplicateNamespace or InvalidSpec.
	reason string
	// message is the status condition message.
	message string
	// stalled stops retries until the spec or the refresh annotation changes. False backs off and retries,
	// for a conflict that can clear by itself.
	stalled bool
}

func resolveKafkaInstance(instances []model.KafkaInstance, namespace, name, bootstrapHostKey string) instanceBinding {
	for i := range instances {
		instance := &instances[i]
		if instance.CRNamespace != namespace {
			continue
		}
		if instance.CRName == name {
			return instanceBinding{action: updateInstance, instanceID: instance.Id, currentDefault: instance.Default}
		}
		return instanceBinding{failure: &applyFailure{
			reason:  reasonDuplicateNamespace,
			message: fmt.Sprintf("namespace %q is already claimed by CR %q", namespace, instance.CRName),
			// Clears when that CR is deleted, for example a rename that creates the new CR first.
			stalled: false,
		}}
	}
	for i := range instances {
		instance := &instances[i]
		if bootstrapHostKey == "" || kafkaInstanceHostKey(instance.Addresses) != bootstrapHostKey {
			continue
		}
		if instance.CRNamespace != "" {
			return instanceBinding{failure: &applyFailure{
				reason:  reasonInvalidSpec,
				message: fmt.Sprintf("bootstrap hosts are already used by instance %q", instance.Id),
				stalled: true,
			}}
		}
		return instanceBinding{action: updateInstance, instanceID: instance.Id, currentDefault: instance.Default}
	}
	for i := range instances {
		if instances[i].Id == namespace {
			return instanceBinding{failure: &applyFailure{
				reason:  reasonDuplicateInstanceName,
				message: fmt.Sprintf("instance id %q is already registered", namespace),
				stalled: true,
			}}
		}
	}
	return instanceBinding{action: registerInstance, instanceID: namespace}
}

func resolveRabbitInstance(instances []model.RabbitInstance, namespace, name, amqpURLKey string) instanceBinding {
	for i := range instances {
		instance := &instances[i]
		if instance.CRNamespace != namespace {
			continue
		}
		if instance.CRName == name {
			return instanceBinding{action: updateInstance, instanceID: instance.Id, currentDefault: instance.Default}
		}
		return instanceBinding{failure: &applyFailure{
			reason:  reasonDuplicateNamespace,
			message: fmt.Sprintf("namespace %q is already claimed by CR %q", namespace, instance.CRName),
			// Clears when that CR is deleted, for example a rename that creates the new CR first.
			stalled: false,
		}}
	}
	for i := range instances {
		instance := &instances[i]
		if amqpURLKey == "" || rabbitURLKey(instance.AmqpUrl) != amqpURLKey {
			continue
		}
		if instance.CRNamespace != "" {
			return instanceBinding{failure: &applyFailure{
				reason:  reasonInvalidSpec,
				message: fmt.Sprintf("amqp URL %q is already used by instance %q", instance.AmqpUrl, instance.Id),
				stalled: true,
			}}
		}
		return instanceBinding{action: updateInstance, instanceID: instance.Id, currentDefault: instance.Default}
	}
	for i := range instances {
		if instances[i].Id == namespace {
			return instanceBinding{failure: &applyFailure{
				reason:  reasonDuplicateInstanceName,
				message: fmt.Sprintf("instance id %q is already registered", namespace),
				stalled: true,
			}}
		}
	}
	return instanceBinding{action: registerInstance, instanceID: namespace}
}
