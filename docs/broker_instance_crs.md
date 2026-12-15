# KafkaInstance and RabbitInstance CRs

Register Kafka and RabbitMQ brokers with MaaS using `KafkaInstance` and `RabbitInstance`
(`maas.netcracker.com/v1`). maas-service reconciles them in-process (Watch + ProcessCR). This is separate from
[custom_resources(CR).md](custom_resources(CR).md) (`kind: MaaS` topic and vhost declarations processed by
core-operator).

Architecture and reconcile behavior: [operator_design.md](operator_design.md).

## Prerequisites

- Kubernetes **1.32+** (CEL on CRDs, selectable fields on `spec.operatorNamespace`).
- Install CRDs from `crds/` in the platform **zero wave** before the MaaS Application Syncs.
- Per broker namespace: Role + RoleBinding so the MaaS ServiceAccount can `get` Secrets referenced by the CR.
  The chart does not create it. See [Secret access](#secret-access).
- `spec.operatorNamespace` must equal that MaaS `CLOUD_NAMESPACE`. Any other value is skipped and status stays empty.
  The operator's cache filters on this field, so another install's custom resources never reach this MaaS.
- On a DR standby site (`execution.mode` not active) the operator does not start, even with `OPERATOR_ENABLED: true`.

## Install order

1. Zero wave: apply CRDs from `crds/`.
2. MaaS Application: Sync `maas-service` with operator values (below).
3. Broker namespace Application: apply `KafkaInstance` / `RabbitInstance` (and Secrets).

Brokers may already be running. MaaS does not proxy traffic; it stores connection metadata in PostgreSQL.

## MaaS Application values

| Value | Default | Purpose |
| --- | --- | --- |
| `OPERATOR_ENABLED` | `false` | Start Watch + ProcessCR (Lease in `CLOUD_NAMESPACE`). ClusterRole when `true` (unless restricted). |
| `DEFAULT_KAFKA_INSTANCE` | `""` | Broker namespace of the default `KafkaInstance` CR. Empty: first Register is default. |
| `DEFAULT_RABBIT_INSTANCE` | `""` | Same for `RabbitInstance`. |
| `K8S_EVENTS_ENABLED` | `true` | Kubernetes Events on instance CRs (`events` in the core and `events.k8s.io` groups). `false` omits `events` from ClusterRole. |
| `restrictedEnvironment` | `false` | Skip in-chart ClusterRole; apply out of band. CRDs still from `crds/`. |

Example (enable operator and name a default broker namespace):

```yaml
OPERATOR_ENABLED: true
DEFAULT_KAFKA_INSTANCE: kafka-infra
DEFAULT_RABBIT_INSTANCE: rabbit-infra
K8S_EVENTS_ENABLED: true
restrictedEnvironment: false
```

With `OPERATOR_ENABLED: false`, manager REST still works; instance CRs are not reconciled and the chart does not
render operator ClusterRole. Turning it off does not unregister rows. Rows keep `cr_namespace`, and turning it back
on locks them again.

A registered custom resource is reconciled again every 10 minutes (`MAAS_INSTANCE_RESYNC_INTERVAL`). That re-reads
Secrets, refreshes `DEFAULT`, and compares the PostgreSQL row linked to the custom resource with it. On every cycle,
if that row drifted (deleted, ownership cleared, or edited outside the operator), the operator writes it again from the
custom resource. The custom resource is the source of truth for a linked row. The interval is not a chart value. To
apply sooner, use [Apply immediately](#apply-immediately).

## Secret access

The MaaS ClusterRole does not grant Secrets. In each broker namespace, `get` on the Secrets named by the custom
resource:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: maas-operator-secrets
  namespace: kafka-infra
rules:
  - apiGroups: [""]
    resources: [secrets]
    verbs: [get]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: maas-operator-secrets
  namespace: kafka-infra
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: maas-operator-secrets
subjects:
  - kind: ServiceAccount
    name: maas-service
    namespace: maas
```

`namespace` on the Role is the broker namespace. `subjects.namespace` is the MaaS namespace. A missing Role shows
`SecretError` on the custom resource.

## Name and id

`metadata.name` is only the object name. A new PostgreSQL id is `metadata.namespace`. `status.alias` is that id, and
it is the value applications put in `instanceId` or an instance designator. After
[adopt](#existing-registration), alias stays the old id and differs from the namespace. The operator does not rename
an existing id. Set `metadata.name` equal to the namespace unless you have a reason not to. One namespace holds at
most one `KafkaInstance` and one `RabbitInstance`. An external broker needs its own namespace.

## Sample CRs

Minimal shapes; field tables and CEL rules are in [operator_design.md](operator_design.md#crd-sketch).
`controller-gen` writes the CRD YAML into `crds/` from the Go types in `maas/maas-service/operator/api/v1`.

```yaml
apiVersion: maas.netcracker.com/v1
kind: KafkaInstance
metadata:
  name: kafka-infra
  namespace: kafka-infra
spec:
  operatorNamespace: maas
  address:
    protocol: SASL_SSL
    saslMechanism: SCRAM
    bootstrapServers:
      - kafka.kafka-infra.svc.cluster.local:9093
    caCertSecretRef:
      name: kafka-ca
  credentials:
    admin:
      credentialsSecretRef:
        name: kafka-admin
    client:
      credentialsSecretRef:
        name: kafka-client
```

```yaml
apiVersion: maas.netcracker.com/v1
kind: RabbitInstance
metadata:
  name: rabbit-infra
  namespace: rabbit-infra
spec:
  operatorNamespace: maas
  apiURL: http://rabbit.rabbit-infra.svc.cluster.local:15672/api
  amqpURL: amqp://rabbit.rabbit-infra.svc.cluster.local:5672
  credentialsSecretRef:
    name: rabbit-admin
```

## Authentication

The custom resource does not set the MaaS auth type. The operator derives it from `spec.address.protocol`,
`spec.address.saslMechanism`, and whether the credential sets `clientCertSecretRef`. Admin and client share one
address. MaaS stores the password as `plain:` plus the Secret value.

Secret data keys are fixed. The CR names the Secret:

| Secret | Keys |
| --- | --- |
| `spec.address.caCertSecretRef` | `ca.crt` |
| Kafka `credentials.admin.credentialsSecretRef` | `admin-username`, `admin-password` |
| Kafka `credentials.client.credentialsSecretRef` | `client-username`, `client-password` |
| Kafka `credentials.<role>.clientCertSecretRef` | `tls.crt`, `tls.key` (a `kubernetes.io/tls` Secret) |
| Rabbit `spec.credentialsSecretRef` | `username`, `password` (`username` is the REST user) |

Admin and client may name the same Secret. `clientCertSecretRef` may name the broker TLS Secret or a Secret written by
cert-manager. A rotated certificate is picked up like any other Secret ([Apply immediately](#apply-immediately)).

`ca.crt`, `tls.crt`, and `tls.key` may be PEM. The operator stores them as MaaS REST does: base64 without the
`BEGIN` and `END` lines, which client libraries add themselves. A value without those lines is stored as is.
`ca.crt` must hold one certificate. From `tls.crt` only the first certificate is used. `tls.key` must be unencrypted;
its bytes are passed in the format the Secret holds, without conversion. Any other value is `SecretError`.

`saslMechanism` is `PLAIN` or `SCRAM` (SCRAM-SHA-512). It is required for `SASL_PLAINTEXT` and `SASL_SSL`, and forbidden
for `PLAINTEXT` and `SSL`. `caCertSecretRef` is required for `SSL` and `SASL_SSL`. `credentialsSecretRef` is required
when `saslMechanism` is set, and forbidden otherwise. `clientCertSecretRef` is optional and only valid with `SSL` or
`SASL_SSL`. With `SASL_SSL` each role sets it independently. With `SSL` the certificate is the only credential, and MaaS
needs both roles or neither, so admin and client must both set it or both omit it.

| `address.protocol` | `saslMechanism` | `clientCertSecretRef` | MaaS auth type |
| --- | --- | --- | --- |
| `PLAINTEXT` | — | — | no credential |
| `SASL_PLAINTEXT` | `PLAIN` / `SCRAM` | — | `plain` / `SCRAM` |
| `SSL` | — | omitted on both / set on both | no credential / `sslCert` |
| `SASL_SSL` | `PLAIN` | omitted / set | `plain` / `sslCert+plain` |
| `SASL_SSL` | `SCRAM` | omitted / set | `SCRAM` / `sslCert+SCRAM` |

CEL rejects `SASL_SSL` + `PLAIN` without `credentials.client.clientCertSecretRef`. Set it (`sslCert+plain`) or use
`saslMechanism: SCRAM`.

Admin with a client certificate and client without one, over `SASL_SSL`:

```yaml
  credentials:
    admin:
      credentialsSecretRef:
        name: kafka-maas-secret
      clientCertSecretRef:
        name: kafka-tls-secret
    client:
      credentialsSecretRef:
        name: kafka-maas-secret
```

A broker that does not require client certificates ignores the admin certificate.

`SASL_PLAINTEXT` + `PLAIN` is accepted; existing client libraries cannot connect to it until they are updated. The
nine-row matrix and the library priority list are in
[operator_design.md](operator_design.md#client-library-compatibility).

## One custom resource per namespace

A second `KafkaInstance` or `RabbitInstance` in the same namespace is `BackingOff` with reason `DuplicateNamespace`
and retries on its own, up to every 5 minutes. It does not write the row. When the first custom resource is deleted,
the next retry takes the namespace, so a rename that creates the new custom resource before deleting the old one
completes without a manual step.

`InvalidConfiguration` is used when the namespace id is already registered (`DuplicateInstanceName`) or when these
bootstrap hosts or this AMQP URL already belong to another custom resource (`InvalidSpec`). Kafka matches the whole
bootstrap host set, ignoring ports, order, and duplicates. Rabbit matches `spec.amqpURL`, ignoring a trailing slash.
Nothing is retried until the spec or the [refresh annotation](#apply-immediately) changes.

## Existing registration

An unmanaged PostgreSQL row with the same bootstrap hosts or the same AMQP URL is adopted. The custom resource keeps
that row's id in `status.alias`. Topics and vhosts stay on that id. A row already owned by another custom resource is
`InvalidSpec` and is not taken over. Install-time `MAAS_KAFKA_INSTANCE_BODY` / `MAAS_RABBIT_INSTANCE_BODY` register
first; the custom resource then adopts that row by URL.

Delete removes the finalizer and clears `cr_namespace` only. The registration, topics, and vhosts stay.
REST can change that id again. While the operator is enabled, REST Update and Unregister of an owned row return
`409`. While the operator is enabled and `DEFAULT_*_INSTANCE` is set for that kind, SetDefault and Register/Update
with `default: true` also return `409`.

## Default

There is no default field on the custom resource. `DEFAULT_KAFKA_INSTANCE` and `DEFAULT_RABBIT_INSTANCE` name the
broker namespace. Kafka and Rabbit are independent.

- Empty: the first registered row of that kind is the default. Its `DEFAULT` column is `ForcedDefault`.
- Set: the named namespace becomes the default on its next reconcile (`Configured`). Other custom resources show
  `NotDefault`. The previous one keeps its old column until its own reconcile (10 minutes, a spec change, or the
  refresh annotation).
- Clearing the parameter does not clear the default in PostgreSQL.

## Apply immediately

The operator does not watch Secrets. A rotated Secret is read on the next reconcile: a spec
change, the 10-minute resync, or annotation `maas.netcracker.com/refresh` on that custom resource.
Set it to apply the `KafkaInstance` or `RabbitInstance` now. The annotation is stored on the object.
The operator does not parse the text. It must differ from the value already stored there (also copied
into `status.secretRevisions`). Setting the same text again does not force an apply. A new unix
timestamp is a convenient value:

```bash
kubectl annotate kafkainstance <name> -n <namespace> maas.netcracker.com/refresh="$(date +%s)" --overwrite
kubectl annotate rabbitinstance <name> -n <namespace> maas.netcracker.com/refresh="$(date +%s)" --overwrite
```

The resync does not write an unchanged, registered custom resource to MaaS again while its PostgreSQL row still
matches. If the row was deleted, lost its ownership, or was edited outside the operator (for example through REST after
a downgrade, or by a database restore), the next resync logs a warning with the differing field names and applies the
custom resource again. Use the annotation to repair it without waiting.

## Status and troubleshooting

- After a Secret rotation, apply the custom resource immediately with `maas.netcracker.com/refresh`
  ([Apply immediately](#apply-immediately)). The same step is in
  [troubleshooting.md](troubleshooting.md#apply-a-kafkainstance-or-rabbitinstance-immediately).
- `kubectl get kafkainstances` / `kubectl get rabbitinstances` (`mkafi` / `mrabi`). Columns: `READY`, `DEFAULT`,
  `ALIAS`, `PHASE`. `ALIAS` is `status.alias`.
- `kubectl describe` shows Events in the custom resource namespace. `InstanceRegistered` is Normal. `SecretError`,
  `HealthCheckFailed`, `DuplicateNamespace`, `DuplicateInstanceName`, and `InvalidSpec` are Warning. The `Default`
  condition does not emit an Event. `K8S_EVENTS_ENABLED: false` records nothing.
- The operator adds finalizer `maas.netcracker.com/instance` before the first registration or adoption write.
- Operator log lines show `class=operator` and `request_id=operator-<uuid>`. Each apply gets a new id and writes it to
  `status.lastRequestId`. To find the apply that last wrote status, grep the MaaS log for that value. A skipped resync
  writes no status and logs nothing. A resync that finds the row changed logs
  `row differs from custom resource (<fields>), applying again`.

| `PHASE` | `READY` reason | What to do |
| --- | --- | --- |
| `Succeeded` | `InstanceRegistered` | In use. `status.alias` is the id. |
| `BackingOff` | `SecretError` | Secret missing, key missing or empty, or `get` forbidden. Fix the Secret or the [Role](#secret-access). Retries on its own, up to 5 minutes. |
| `BackingOff` | `HealthCheckFailed` | Broker health check failed. The row is not removed. Retries on its own, up to 5 minutes. |
| `BackingOff` | `DuplicateNamespace` | Another custom resource of this kind owns the namespace. Delete one of them. Retries on its own, up to 5 minutes. |
| `InvalidConfiguration` | `DuplicateInstanceName`, `InvalidSpec` | Change the spec or the refresh annotation. It does not retry by itself. |

`DEFAULT` stays empty until the first successful register. Reasons are in [Default](#default). See
[rest_api.md](rest_api.md) and
[troubleshooting.md](troubleshooting.md#kafkainstance-or-rabbitinstance-phase).
