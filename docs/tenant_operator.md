# Tenant CR

A `maas.netcracker.com/v1` `Tenant` registers a tenant in MaaS at deploy time, without calling the synchronize-tenants
REST API. Tenant topics are then created for it as for any registered tenant.

```yaml
apiVersion: maas.netcracker.com/v1
kind: Tenant
metadata:
  name: tenant-default
  namespace: my-namespace
spec:
  operatorNamespace: maas
  tenantName: default
  externalId: 11111111-2222-4333-8444-555555555555
```

| Field               | Mutable | Description                                                       |
|---------------------|:-------:|-------------------------------------------------------------------|
| `operatorNamespace` |   No    | Namespace of the MaaS instance that owns this resource.           |
| `tenantName`        |   Yes   | Tenant display name, stored when the tenant is first registered. |
| `externalId`        |   Yes   | Tenant identifier, used as `classifier.tenantId` on its topics.   |

All three fields are required, and the CRD schema rejects blank values. The tenant belongs to `metadata.namespace`.

## Behavior

- Only resources whose `spec.operatorNamespace` equals the MaaS `CLOUD_NAMESPACE` are processed.
- The operator registers the tenant with the same logic as `synchronize-tenants`: a new `externalId` is stored and gets
  a topic for every `tenant` topic definition of the namespace. A registered tenant is left unchanged.
- On success the resource reports `Ready=True` with reason `TenantRegistered` and `status.observedGeneration`.
- On failure it reports `Ready=False` with reason `TenantRegistrationFailed` and is retried with backoff.

## Limitations

- No finalizer: deleting the resource keeps the tenant registration and its topics.
- Changing `externalId` registers a new tenant and keeps the previous one.
- Changing only `tenantName` does not update the stored tenant.
- No Kubernetes Events are recorded for `Tenant` resources.

## Installation

Set `OPERATOR_ENABLED=true`. The operator runs inside `maas-service` when the execution mode is active, on the replica
holding the `maas-operator-leader` Lease. The chart installs the CRD and RBAC; with `restrictedEnvironment=true` a
cluster administrator applies the CRD, ClusterRole and ClusterRoleBinding. Kubernetes 1.32 or newer is required.
