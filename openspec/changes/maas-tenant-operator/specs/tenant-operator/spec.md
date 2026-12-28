## ADDED Requirements

### Requirement: Tenant registration through a custom resource

When the operator is enabled, MaaS SHALL register each `maas.netcracker.com/v1` `MaaSTenant` whose
`spec.operatorNamespace` equals its `CLOUD_NAMESPACE` in `metadata.namespace`, using the tenant synchronization logic,
and SHALL report `Ready=True` with reason `TenantRegistered` for the registered generation.

#### Scenario: Tenant registered

- **WHEN** a claimed `MaaSTenant` is created
- **THEN** the tenant and its tenant topics are registered and the resource reports `Ready=True`

#### Scenario: Registration fails

- **WHEN** the registration returns an error
- **THEN** the resource reports `Ready=False` with reason `TenantRegistrationFailed` and is retried

#### Scenario: Another operator's resource

- **WHEN** `spec.operatorNamespace` differs from `CLOUD_NAMESPACE`
- **THEN** the resource is left unchanged

### Requirement: No cleanup in the MVP

The operator SHALL add no finalizer to a `MaaSTenant` and SHALL remove nothing from MaaS when it is deleted.

#### Scenario: Tenant deleted

- **WHEN** a registered `MaaSTenant` is deleted
- **THEN** it is removed immediately and the tenant registration and topics remain
