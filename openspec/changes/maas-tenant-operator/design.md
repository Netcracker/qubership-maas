# Design

## Context

`maas-service` already registers tenants and creates their topics in `TenantService.ApplyTenants`. The chart already has
the `OPERATOR_ENABLED` value, the leader-election `Role` and the operator `ClusterRole`.

## Decisions

- Reuse `ApplyTenants` unchanged, with one tenant per call and `metadata.namespace` as the request namespace, so the CR
  and the REST API behave the same.
- Run controller-runtime inside `maas-service`; the replica holding Lease `maas-operator-leader` reconciles.
- No finalizer: MaaS has no per-tenant deletion in this MVP.
- CRD admission is the only validation.

## Risks / Trade-offs

- Deleting a `MaaSTenant`, or changing its `externalId`, leaves the previous registration and topics in place.
- Metadata labels (BASS deployment labels copied/set by the tenant-manager operator) are not required or modified by
  the MaaS operator.
- A change of `tenantName` alone is not stored.
