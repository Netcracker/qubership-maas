# MaaS troubleshooting guide

- [MaaS troubleshooting guide](#maas-troubleshooting-guide)
  - [Why MaaS responds with Forbidden (403) error code with
    correct credentials](#why-maas-responds-with-forbidden-403-error-code-with-correct-credentials)
  - [Why Cloud-Core deployment fails with validation of
    MaaS](#why-cloud-core-deployment-fails-with-validation-of-maas)
    - [How to check instance is registered](#how-to-check-instance-is-registered)
    - [How to register instance](#how-to-register-instance)
  - [Why Kafka instance could be unhealthy](#why-kafka-instance-could-be-unhealthy)
    - [Amazon case](#amazon-case)
  - [Why maas-agent responds with Bad Gateway (502)
    status](#why-maas-agent-responds-with-bad-gateway-502-status)
  - [Where to find MaaS libs examples](#where-to-find-maas-libs-examples)
  - [Change instance after crash](#change-instance-after-crash)
  - [Kafka broker operations timeout](#kafka-broker-operations-timeout)
  - [Recover Kafka topics and Rabbit vhosts](#recover-kafka-topics-and-rabbit-vhosts)
    - [Single topic recovery](#single-topic-recovery)
    - [Multiple topics recovery (namespace
      level)](#multiple-topics-recovery-namespace-level)
    - [Rabbit vhost recovery (namespace
      level)](#rabbit-vhost-recovery-namespace-level)
  - [Entity exists in MaaS registry but missing in Kafka or
    RabbitMQ](#entity-exists-in-maas-registry-but-missing-in-kafka-or-rabbitmq)
  - [maas-service fails to start after upgrade: Rabbit URLs shared by several
    instances](#maas-service-fails-to-start-after-upgrade-rabbit-urls-shared-by-several-instances)
  - [Apply a KafkaInstance or RabbitInstance
    immediately](#apply-a-kafkainstance-or-rabbitinstance-immediately)
  - [KafkaInstance or RabbitInstance
    phase](#kafkainstance-or-rabbitinstance-phase)

## Why MaaS responds with Forbidden (403) error code with correct credentials

Case 1: install or upgrade did not create (or later reset) the account
the caller is using.

Current installs use Helm pre-install/pre-upgrade hook Jobs
(`hook-delete-policy: before-hook-creation, hook-succeeded` — deleted on
success, left around on failure):

- `validation-hook-maas-service` — checks PostgreSQL only.
- `maas-service-pre-hook` — creates the DB, credentials, and cipher-key
  secrets (`maas-db-cipher-key-secret` is mounted at
  `/var/run/secrets/maas/cipher`).

Postdeploy then creates two accounts from secret `maas-accounts`
(defaults `manager` with role `manager`, and `client` with roles
`manager` + `agent`). There is no install `admin` user.

Missing or empty account files are skipped silently (log:
`File \`…\` is not exists, skip postdeploy action` or
`has empty body, skip processing`) — the account is never created.
On every active-mode restart, existing accounts get their password
reset from the secret. After a secret change, old credentials 403 until
callers use the new password.

If the hook Jobs are still present, inspect their logs; do not rerun a
Jenkins job or look in an `openshift/` folder.

Case 2: inappropriate role usage. Different requests require creds with
different roles (`agent`, `manager`, or `bgoperator`), they are mentioned
in [rest_api.md][docs-rest-api] file. See security model of MaaS for more
info: [README.md#security-model][docs-security]

## Why Cloud-Core deployment fails with validation of MaaS

Cloud-Core `validation.sh` (`check_maas_aggregator`) calls
`GET {MAAS_INTERNAL_ADDRESS}/health`.

If `/health` is unreachable or any nested status is not `UP`, the Job
**fails** (exit 122) with:

```text
ERROR! CHECK FAILED!
MAAS_ROUTE_HEALTH=<body or FAIL>
There is wrong MAAS URL or MAAS is broken
```

Instance registration is optional. Missing `kafka` / `rabbit` keys in an
otherwise `UP` health JSON is a **warning**, not a failed Cloud-Core
check:

```text
WARNING! MaaS contains no registered RabbitMQ/Kafka brokers yet. It may cause deployment failures for applications that uses declarative configurations for MaaS (maas-coonfiguration.yaml).
MAAS_ROUTE_HEALTH={"postgres":{"status":"UP"},"status":"UP"}
```

Applications that declare topics/vhosts will fail later until at least
one Kafka or Rabbit instance is registered.

### How to check instance is registered

The easiest way is to send GET request to `/health` endpoint of MaaS
(port 8080). In case if only Kafka is registered the response should look
like:

```json
{"kafka":{"status":"UP"},"postgres":{"status":"UP"},"status":"UP"}
```

Missing `kafka` / `rabbit` keys means no instance is registered;
PostgreSQL can still be `UP`.

Another way is to use REST api to get instances:

- [Get Rabbit instances][docs-get-rabbit]
- [Get Kafka instances][docs-get-kafka]

### How to register instance

Preferred: set envgen parameter `MAAS_KAFKA_INSTANCE_BODY` and/or
`MAAS_RABBIT_INSTANCE_BODY` (optional `_2` variants) in the MaaS /
Cloud-Core descriptor and let ArgoCD sync. Bodies are stored in secret
`maas-instance-registrations`. If PostgreSQL already has a default
instance, that default flag overrides the flag in the secret.

REST register still works:

- [Register Rabbit instance][docs-reg-rabbit]
- [Register Kafka instance][docs-reg-kafka]

Parameters of request depend on the broker configuration, see the
description below.

## Why Kafka instance could be unhealthy

Reason: Kafka instance was not registered correctly. The error could look
like `Failed to create kafka admin client for [localhost:9092]: kafka:
client has run out of available brokers to talk to (Is your cluster
reachable?)`. Kafka has many different ways to both authenticate users and
use encryption. MaaS supports the most of such configurations, they are
described here:

[Kafka auth DTO][docs-kafka-auth]

### Amazon case

Amazon's Kafka (Amazon MSK) is fully supported by MaaS, but it could have
its special namings and certificates. In case if Kafka is used without
authentication, then typical configuration for instance is:

```json
{
  "id": "kafka-maas-test",
  "addresses": {
    "SSL": [
      "***.amazonaws.com:9094"
    ]
  },
  "maasProtocol": "SSL",
  "caCert": "<put your CA cert here>"
}
```

where CA cert is an Amazon root certificate

## Why maas-agent responds with Bad Gateway (502) status

Reason: maas-agent (Cloud-Core) was installed without MaaS checkbox in
CMDB, only then checkbox was turned on.

Applications that talk to MaaS must enable the MaaS integration checkbox in
CMDB for the tenant/namespace. When it is on:

1. Deployer looks for `maas-configuration.yaml` in application
   microservices, aggregates them, and sends them to MaaS.
2. External Route and Internal Address properties are set so maas-agent
   can create secrets and reach MaaS.

If Cloud-Core was already installed and the checkbox is turned on later,
maas-agent stays broken until Cloud-Core is rolling-updated with the
checkbox enabled so secrets are created.

Applications must not call MaaS directly — they go through maas-agent with
an M2M token. See [Architecture][docs-architecture].

More about maas-agent:
[qubership-core-maas-agent](https://github.com/Netcracker/qubership-core-maas-agent)

## Where to find MaaS libs examples

Java clients live in the
[qubership-core-java-libs](https://github.com/Netcracker/qubership-core-java-libs)
monorepo:

- [maas-client](https://github.com/Netcracker/qubership-core-java-libs/tree/main/maas-client)
- [maas-client-spring](https://github.com/Netcracker/qubership-core-java-libs/tree/main/maas-client-spring)
- [maas-client-quarkus](https://github.com/Netcracker/qubership-core-java-libs/tree/main/maas-client-quarkus)

Go clients:

- [qubership-core-lib-go-maas-client](https://github.com/Netcracker/qubership-core-lib-go-maas-client)
- [qubership-core-lib-go-maas-core](https://github.com/Netcracker/qubership-core-lib-go-maas-core)
- [qubership-core-lib-go-maas-segmentio](https://github.com/Netcracker/qubership-core-lib-go-maas-segmentio)
- [qubership-core-lib-go-maas-bg-segmentio](https://github.com/Netcracker/qubership-core-lib-go-maas-bg-segmentio)

## Change instance after crash

Assume, your instance become broken and you want to change it to new
instance. You want to make a reconciliation of all maas entities
(topics/vhosts/...) - move them to new instance.
Then you need to look at instance update guide - it allows you to either
update instance registration and trigger recovery endpoint or to redeploy
your application with new maas configuration:
[Instance update][docs-instance-update]

## Kafka broker operations timeout

If your Kafka responds too long for some reason for Kafka broker operations
like list/update/create/delete, you may want to increase timeout for Kafka
broker client. You can do it by changing client timeout property via env
variable `KAFKA_CLIENT_TIMEOUT`. Default value is 10s.

Topic deletion is accepted by Kafka immediately and finishes later. MaaS waits
until the topic is gone from metadata before it removes the registry row. That
wait is `KAFKA_TOPIC_DELETION_TIMEOUT` (default `3m`), separate from
`KAFKA_CLIENT_TIMEOUT`. Raise it when topic deletion is slow because of broker
load or under-replicated partitions.

## Recover Kafka topics and Rabbit vhosts

If you created topics or vhosts via MaaS then information about these
entities is stored in MaaS registry. In case if for some reason topics were
deleted in Kafka or vhosts were deleted in RabbitMQ, then you can use
special APIs to recover them:

### Single topic recovery

[Kafka Single Topic Recovery][docs-1topic]

### Multiple topics recovery (namespace level)

[Kafka Topics Reconciliation][docs-ntopic]

### Rabbit vhost recovery (namespace level)

[Rabbit namespace recovery][docs-vhost]

## Entity exists in MaaS registry but missing in Kafka or RabbitMQ

Scenario: topic or vhost is present in MaaS registry, but this entity is
absent in the real broker (Kafka/RabbitMQ).

You have 2 options:

1. Recover entities from MaaS registry to broker:
   - for one topic use [Single topic recovery](#single-topic-recovery);
   - for all namespace topics use
     [Multiple topics recovery (namespace level)](#multiple-topics-recovery-namespace-level);
   - for Rabbit namespace vhosts use
     [Rabbit vhost recovery (namespace level)](#rabbit-vhost-recovery-namespace-level).

2. If these entities are no longer needed or were created by mistake,
   delete the **namespace** declarations and stop:
   - Kafka (delete topics in that namespace):
     [Delete Kafka topic][docs-del-kafka-topic]
   - RabbitMQ (delete vhosts in that namespace):
     [Delete virtual host][docs-del-vhost]

   Never unregister a Kafka or Rabbit **instance** to clean one
   namespace. Unregister is cluster-wide and breaks every namespace that
   still uses that broker. Only remove instance registration when the
   broker itself is being decommissioned and no remaining namespace uses
   it:

   - [Remove Kafka instance registration][docs-rmk]
   - [Remove Rabbit instance registration][docs-rmr]

To list lost Kafka topic names (Kafka only; there is no Rabbit
equivalent):
`GET /api/v2/kafka/discrepancy-report/{namespace}?status=absent`.
See [Discrepancy Report][docs-discrepancy]. Counts are also on metric
`maas_discrepancy_lost_entities` and the Grafana discrepancy dashboard
in [monitoring_guide.md][docs-monitoring].

## maas-service fails to start after upgrade: Rabbit URLs shared by several instances

Each RabbitMQ `apiUrl` and `amqpUrl` can belong to one registered Rabbit
instance only. If the MaaS database already holds several Rabbit instances
with the same URL, the database upgrade stops before it adds the uniqueness
check, and the new `maas-service` fails at startup with an error like this:

```text
rabbit_instances: URLs shared by several instances, upgrade stopped:
  api_url  http://rabbit:15672/api used by instances [rabbit-infra, rabbit-old]
  amqp_url amqp://rabbit:5672 used by instances [rabbit-infra, rabbit-old]
Leave one instance per URL, then restart maas-service.
```

The upgrade changes nothing in this case, so the previous `maas-service`
version keeps working with the same database. To fix it:

1. Run the previous `maas-service` version (roll back if it is not running).
2. For each URL in the error, choose the instance to keep. List the instances
   with [Get Rabbit instances][docs-get-rabbit].
3. Remove every other instance from the list with
   [Remove Rabbit instance registration][docs-rmr]. Removal fails while
   virtual hosts still use the instance: first move them to the kept instance
   by setting its id as `instanceId` (or in the instance designator) in the
   application MaaS configuration and redeploying the application, see the first
   method of [Instance update][docs-instance-update]. For a CR-managed instance
   that id is `status.alias` on the `KafkaInstance` / `RabbitInstance`, not the
   CR namespace (they differ after adopt).
4. Upgrade `maas-service` again.

## Apply a KafkaInstance or RabbitInstance immediately

The operator does not watch Secrets. After a Secret rotation, or when the
custom resource spec did not change, the next read waits for the 10-minute
resync unless you change annotation `maas.netcracker.com/refresh` on that
`KafkaInstance` or `RabbitInstance`. The annotation is stored on the
object. The operator does not parse the text. It must differ from the
value already stored (also copied into `status.secretRevisions`). Setting
the same text again does not force an apply. Use a new timestamp:

```bash
kubectl annotate kafkainstance <name> -n <namespace> \
  maas.netcracker.com/refresh="$(date +%s)" --overwrite
kubectl annotate rabbitinstance <name> -n <namespace> \
  maas.netcracker.com/refresh="$(date +%s)" --overwrite
```

`status.alias` is the PostgreSQL instance id. `READY`, `DEFAULT`, `ALIAS`,
and `PHASE` are described in
[KafkaInstance and RabbitInstance CRs][docs-broker-crs].

While the operator is enabled, manager REST cannot update a row whose
`cr_namespace` is set. Change the custom resource, or use this annotation
to re-read Secrets now.

If the row was changed outside the operator (deleted, ownership cleared,
or edited after a downgrade or database restore), the next resync applies
the custom resource again and logs
`row differs from custom resource (<fields>), applying again`. The
annotation repairs it without waiting for the resync.

## KafkaInstance or RabbitInstance phase

`kubectl get kafkainstances` / `kubectl get rabbitinstances`. `status.alias` is the PostgreSQL id
applications must use. `spec.operatorNamespace` must equal this MaaS namespace; otherwise status
stays empty.

| Phase | Reason | What to do |
| --- | --- | --- |
| `Succeeded` | `InstanceRegistered` | Use `status.alias`. |
| `BackingOff` | `SecretError` | Fix the Secret or the broker-namespace Role (`get` on `secrets` for the `maas-service` ServiceAccount). Retries up to 5 minutes. |
| `BackingOff` | `HealthCheckFailed` | Broker check failed. The registration is kept. Retries up to 5 minutes. |
| `BackingOff` | `DuplicateNamespace` | A second CR of this kind is in the same namespace. Delete one; it retries on its own. |
| `InvalidConfiguration` | `DuplicateInstanceName` | That namespace id is already registered. |
| `InvalidConfiguration` | `InvalidSpec` | These hosts or this AMQP URL belong to another CR. |

`InvalidConfiguration` does not retry until the spec or
`maas.netcracker.com/refresh` changes. `BackingOff` retries on its own. `kubectl describe` shows a Warning for
these reasons. Details:
[KafkaInstance and RabbitInstance CRs][docs-broker-crs].

Operator log lines show `class=operator`. To see what happened on the last apply, grep the
MaaS log for the CR's `status.lastRequestId` (`request_id=operator-...`).

[docs-broker-crs]: broker_instance_crs.md
[docs-rest-api]: https://github.com/Netcracker/qubership-maas/blob/main/docs/rest_api.md
[docs-security]: https://github.com/Netcracker/qubership-maas/blob/main/README.md#security-model
[docs-architecture]: https://github.com/Netcracker/qubership-maas/blob/main/README.md#architecture
[docs-get-rabbit]: https://github.com/Netcracker/qubership-maas/blob/main/docs/rest_api.md#get-rabbit-instances
[docs-get-kafka]: https://github.com/Netcracker/qubership-maas/blob/main/docs/rest_api.md#get-kafka-instances
[docs-reg-rabbit]: https://github.com/Netcracker/qubership-maas/blob/main/docs/rest_api.md#register-rabbit-instance
[docs-reg-kafka]: https://github.com/Netcracker/qubership-maas/blob/main/docs/rest_api.md#register-kafka-instance
[docs-kafka-auth]: https://github.com/Netcracker/qubership-maas/blob/main/docs/rest_api.md#kafka-auth-dto
[docs-instance-update]: https://github.com/Netcracker/qubership-maas/blob/main/docs/maintenance.md#instance-update
[docs-1topic]: https://github.com/Netcracker/qubership-maas/blob/main/docs/rest_api.md#Kafka-Single-Topic-Recovery
[docs-ntopic]: https://github.com/Netcracker/qubership-maas/blob/main/docs/rest_api.md#Kafka-Topics-Reconciliation
[docs-vhost]: https://github.com/Netcracker/qubership-maas/blob/main/docs/rest_api.md#Rabbit-namespace-recovery
[docs-del-kafka-topic]: https://github.com/Netcracker/qubership-maas/blob/main/docs/rest_api.md#delete-kafka-topic
[docs-del-vhost]: https://github.com/Netcracker/qubership-maas/blob/main/docs/rest_api.md#delete-virtual-host
[docs-rmk]: https://github.com/Netcracker/qubership-maas/blob/main/docs/rest_api.md#remove-kafka-instance-registration
[docs-rmr]: https://github.com/Netcracker/qubership-maas/blob/main/docs/rest_api.md#remove-rabbit-instance-registration
[docs-discrepancy]: https://github.com/Netcracker/qubership-maas/blob/main/docs/rest_api.md#discrepancy-report
[docs-monitoring]: https://github.com/Netcracker/qubership-maas/blob/main/docs/monitoring_guide.md
