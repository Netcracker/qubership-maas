# MaaSTenant CR

A `maas.netcracker.com/v1` `MaaSTenant` registers a tenant in MaaS at deploy time, without calling the
synchronize-tenants REST API. Tenant topics are then created for it as for any registered tenant.

```yaml
apiVersion: maas.netcracker.com/v1
kind: MaaSTenant
metadata:
  name: default
  namespace: my-namespace
  labels:
    app.kubernetes.io/name: tenant-manager
    app.kubernetes.io/part-of: Cloud-Core
    app.kubernetes.io/managed-by: operator
    app.kubernetes.io/managed-by-operator: tenant-manager-operator
    app.kubernetes.io/processed-by-operator: maas-operator
    deployment.netcracker.com/sessionId: deployment-session-id
    deployer.cleanup/allow: "true"
spec:
  operatorNamespace: maas
  tenantName: default
  tenantId: 11111111-2222-4333-8444-555555555555
```

The metadata labels shown are the BASS labels set by `tenant-manager-operator`; the MaaS operator neither requires nor
modifies them.

| Field               | Mutable | Description                                                      |
|---------------------|:-------:|------------------------------------------------------------------|
| `operatorNamespace` | No      | Namespace of the MaaS instance that owns this resource.          |
| `tenantName`        | Yes     | Tenant display name, stored when the tenant is first registered. |
| `tenantId`          | Yes     | Tenant identifier, stored as `externalId` in MaaS and used as `classifier.tenantId` on its topics. |

All three fields are required, and the CRD schema rejects blank values. The tenant belongs to `metadata.namespace`.

## Behavior

- Only `MaaSTenant` resources whose `spec.operatorNamespace` equals the MaaS `CLOUD_NAMESPACE` are processed.
- The operator registers the tenant with the same logic as `synchronize-tenants`: a new `tenantId` is stored as the
  MaaS tenant `externalId` and gets a topic for every `tenant` topic definition of the namespace. A registered tenant
  is left unchanged.
- On success the resource reports `Ready=True` with reason `TenantRegistered` and `status.observedGeneration`.
- On failure it reports `Ready=False` with reason `TenantRegistrationFailed` and is retried with backoff.

## Limitations

- No finalizer: deleting the resource keeps the tenant registration and its topics.
- Changing `tenantId` registers a new tenant and keeps the previous one.
- Changing only `tenantName` does not update the stored tenant.
- No Kubernetes Events are recorded for `MaaSTenant` resources.

## Installation

Set `OPERATOR_ENABLED=true`. The operator runs inside `maas-service` when the execution mode is active, on the replica
holding the `maas-operator-leader` Lease. The chart installs the `maastenants.maas.netcracker.com` CRD and RBAC; with
`restrictedEnvironment=true` a cluster administrator applies the CRD, ClusterRole and ClusterRoleBinding. Kubernetes
1.32 or newer is required.
