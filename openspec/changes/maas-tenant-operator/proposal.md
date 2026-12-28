# Proposal

## Why

Tenants declared at deploy time have no service that calls the `synchronize-tenants` REST API, so MaaS never learns
about them and creates no tenant topics for them.

## What Changes

- Add the `maas.netcracker.com/v1` `MaaSTenant` custom resource.
- Add an in-process operator, enabled by `OPERATOR_ENABLED`, that registers each claimed `MaaSTenant` through the
  existing tenant synchronization logic and reports `Ready=True`.
- MVP: no finalizer, no controller-side validation, no cleanup on deletion or `externalId` change.

## Capabilities

### New Capabilities

- `tenant-operator`: deploy-time tenant registration through the `MaaSTenant` custom resource.

### Modified Capabilities

- none.

## Impact

`maas-service` gains a controller-runtime manager and Kubernetes dependencies; the chart gains the `MaaSTenant` CRD
and read/status RBAC. The REST API and the tenant service are unchanged.
