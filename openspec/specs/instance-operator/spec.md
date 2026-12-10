# instance-operator

## Purpose

Operator runtime: Lease, Watch, claim, reconcile, Events, and Helm enablement. Custom resource field behavior is in broker-instances.

## Requirements

### Requirement: Operator enablement

The system SHALL run Watch and ProcessCR only when `OPERATOR_ENABLED` is true, the MaaS DR mode is active, and this
replica holds Lease `maas-operator-leader` in `CLOUD_NAMESPACE`. On shutdown the database SHALL be closed only after
the manager stops, or after a bounded wait. The process SHALL wait for shutdown to finish before exiting.

#### Scenario: Operator disabled

- GIVEN `OPERATOR_ENABLED` is false
- WHEN a client Register/Updates an instance through manager REST
- THEN the request SHALL succeed as today
- AND no Unregister SHALL run because the operator is off

#### Scenario: DR standby

- GIVEN `OPERATOR_ENABLED` is true and MaaS runs in DR standby mode
- WHEN `maas-service` starts
- THEN the operator SHALL NOT start and SHALL NOT Register or Update instances

#### Scenario: Operator enabled, non-leader replica

- GIVEN several `maas-service` replicas and `OPERATOR_ENABLED` is true
- WHEN HTTP traffic reaches a non-leader
- THEN that replica SHALL serve Fiber
- AND it SHALL NOT Watch instance CRs

### Requirement: Claim by operatorNamespace

ProcessCR SHALL apply a CR only when `spec.operatorNamespace` equals this MaaS `CLOUD_NAMESPACE`.

#### Scenario: Foreign claim

- GIVEN a `KafkaInstance` or `RabbitInstance` whose `spec.operatorNamespace` is another namespace
- WHEN this operator reconciles that key
- THEN it SHALL skip
- AND it SHALL NOT PATCH status
- AND it SHALL NOT Register or Update

### Requirement: Reconcile backoff

Transient apply failures SHALL retry with exponential workqueue backoff. Permanent stall SHALL wait for the next CR
change.

#### Scenario: Secret or health-check failure

- GIVEN a claimed CR whose Secret is missing, whose Register/Update health-check returns 400, or whose namespace is
  owned by another CR of the same kind (`DuplicateNamespace`)
- WHEN ProcessCR returns an error
- THEN the workqueue SHALL retry from a 1s base, doubling, cap 5m, with jitter
- AND a previous good PG row SHALL NOT be Unregistered because of `HealthCheckFailed`

#### Scenario: Invalid spec

- GIVEN `InvalidSpec` or `DuplicateInstanceName`
- WHEN ProcessCR finishes
- THEN `Stalled` SHALL be True
- AND the key SHALL NOT be requeued until a CR change (spec or refresh annotation)

### Requirement: Periodic resync

The leader SHALL reconcile each claimed instance CR on interval `MAAS_INSTANCE_RESYNC_INTERVAL` (default 10m) even when
spec and Secrets did not change. The resync SHALL re-read Secrets; it is how rotated credentials arrive without a
manual step. An unparsable or non-positive interval SHALL be logged and the default used. For an unchanged
`Ready=True` CR, the resync SHALL list the PostgreSQL rows and compare the row the CR owns with the fields the CR sets.
It SHALL apply again only when that row is missing, has a different id, or differs in those fields.

#### Scenario: Skip apply

- GIVEN spec, Secret `resourceVersion`s and the refresh annotation unchanged, `Ready=True`, and the owned row matches
- WHEN a CR Watch event fires or the resync runs
- THEN ProcessCR SHALL skip apply, keep status, and refresh only the `Default` condition

#### Scenario: Rabbit API URL normalized at registration

- GIVEN a Ready Rabbit CR omits `/api` from `spec.apiURL` and its otherwise identical PostgreSQL row includes the suffix
- WHEN the resync runs
- THEN ProcessCR SHALL treat the API URLs as matching and skip apply

#### Scenario: Row changed outside the operator

- GIVEN an unchanged `Ready=True` CR whose row was deleted, lost its ownership, or was edited in PostgreSQL
- WHEN the resync runs
- THEN ProcessCR SHALL log a warning naming the differing fields (never values) and SHALL Register or Update the row
  from the CR

### Requirement: Refresh annotation

Changing annotation `maas.netcracker.com/refresh` on a claimed CR SHALL trigger a reconcile that re-reads Secrets and
applies, without waiting for the resync. The operator SHALL NOT Watch Secrets.

#### Scenario: Forced refresh after rotation

- GIVEN a referenced Secret was rotated
- WHEN the user changes `maas.netcracker.com/refresh` on the CR
- THEN ProcessCR SHALL re-read the Secret and Update the PG row
- AND `generation` SHALL NOT change

### Requirement: Kubernetes Events

When `K8S_EVENTS_ENABLED` is true, ProcessCR SHALL emit a Kubernetes Event on the instance CR in the CR namespace, using
the `Ready` / `Stalled` reason strings. The `Default` condition SHALL be status-only.

#### Scenario: Events disabled

- GIVEN `K8S_EVENTS_ENABLED` is false
- WHEN ProcessCR writes status
- THEN it SHALL NOT create Events
- AND the ClusterRole SHALL omit `events` create/patch

#### Scenario: Emit once per reason change

- GIVEN status reason is already `SecretError`
- WHEN a retry still sees the same missing Secret
- THEN ProcessCR SHALL NOT emit another Event for that reason

#### Scenario: Default condition is status-only

- GIVEN the first Register of a kind became the PG default
- WHEN ProcessCR PATCHes the `Default` condition with reason `ForcedDefault`
- THEN it SHALL NOT emit an Event for it

### Requirement: Restricted environment

When `restrictedEnvironment` is true, the chart SHALL skip ClusterRole and ClusterRoleBinding. Those SHALL be applied
out of band. Instance CRDs SHALL NOT be in the chart (platform zero wave installs `crds/` before MaaS). Watch SHALL
remain cluster-wide, filtered on `spec.operatorNamespace` with a field selector. Secrets SHALL be read with `get`
only and SHALL NOT be cached.

#### Scenario: Restricted env without ClusterRole

- GIVEN `restrictedEnvironment` is true and ClusterRole is missing
- WHEN the leader starts informers
- THEN Watch SHALL fail
- AND this SHALL NOT be implemented as “watch only `CLOUD_NAMESPACE`”

### Requirement: Prerequisites

Instance CRDs SHALL require Kubernetes 1.32 or newer (CEL validations and selectable fields on
`spec.operatorNamespace`). Platform zero wave SHALL install the YAML in `crds/` before MaaS starts. Instance CRs SHALL
be applied after MaaS.

#### Scenario: CRDs before MaaS

- GIVEN zero wave has applied the CRDs from `crds/` and the MaaS Application has Synced `maas-service`
- WHEN a later Application applies `KafkaInstance` / `RabbitInstance`
- THEN kinds exist and ProcessCR SHALL run on create
