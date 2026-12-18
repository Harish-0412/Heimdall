# Preview lifecycle operations

For connected previews the API owns expiry, idle decisions, usage and budget
admission. The agent reconciles the accepted intent and reports the outcome.
Use this guide for [rollout](#rollout), [expiry](#automatic-expiry),
[sleep and manual wake](#sleep-and-manual-wake),
[activity signals](#activity-signals), [cost estimates](#usage-accounting),
[budget controls](#budget-controls) and [testing](#acceptance-checklist).

## Rollout

1. Back up the control database. Upgrade with `control migrate` using the
   migration connection in the [control-plane guide](control-plane.md).
   Migrations 00004–00008 add deadline warnings, power states, activity
   windows, reservations and a snapshot of resource requests per deployment.
   Continue running the servers with the restricted database role.
2. Update the CRD for each connected cluster before allowing new intents.
   Review the diff with the correct Kubernetes context selected. For an
   existing release, apply the versioned CRD explicitly during the upgrade.

   ```sh
   kubectl diff -f charts/heimdall-agent/crds/
   kubectl apply --server-side -f charts/heimdall-agent/crds/
   kubectl wait --for=condition=Established crd/previewenvironments.heimdall.dev
   ```

3. Roll out the matching agent, API, orchestrator and dashboard builds.
   Use the [agent chart](../charts/heimdall-agent/README.md) with the
   existing release values, registry and credentials. Keep the activity URL
   empty until the metrics are verified. Avoid mixed API versions during
   rollout. Older writers cannot enforce the new reservation rules.
4. Check `GET /v1/usage` and reconcile the current reservations with the
   cluster. Each lifecycle pass starts metering up to 32 existing previews
   per tenant. History begins at the first trusted sample. Treat the first
   month as partial. Resolve missing or unknown allocations before enabling
   enforcement. Enter rates and review one reporting period in `observe`.
5. Exercise one disposable preview with the [acceptance checklist](#acceptance-checklist).
   Enable idle reporting per cluster and enforce a cap per tenant only after
   checking the expected behavior. Keep the API database, agent and
   telemetry source clocks synchronized.

To pause automatic sleep, remove `source.controlPlane.activityPrometheusURL`
and roll out the agent. Existing sleeping previews still need a manual wake.
To relax dollar limits, save the current budget with `mode: observe`.
Resource quotas and expiry remain active. Keep the ledger and CRD intact
during recovery. Reverting to an older schema can lose accounting data
or strand a sleeping preview.

## Automatic expiry

Apply the control-plane migrations with `control migrate` before rolling out
the API. Migration 00004 indexes deadlines and adds a marker for the most
recent warning. Use the normal restricted PostgreSQL account for the API.
Every API replica performs an immediate scan at startup and then scans at
30-second intervals. A full batch schedules the next pass in one second.
Each tenant gets at most 32 transitions per pass. The database clock is
authoritative. An environment may therefore start cleanup after its deadline,
especially while the database, API, registry or cluster is unavailable.

The API owns deadlines for connected environments. A local CLI deployment
without an API environment has no central schedule. The cluster sweeper
handles orphans independently. Restarting a replica does not reset expiry.

| State | Result |
| --- | --- |
| Ready build within four hours of expiry | One `environment.expiring` event and audit record per deadline. The next GitHub update shows the warning. This informational event keeps the same version and generation. |
| Maintainer uses `/heimdall extend 2h` | A policy-bounded extension changes the version and deadline while preserving the deployed generation, data and reset nonce. A warning for a previous deadline no longer applies. |
| A writer already holds the row lock | A scan skips it and retries later. A committed extension is evaluated at its new deadline. An abandoned transaction leaves the original deadline eligible. |
| Expiry commits first | The ordinary delete transition atomically emits an event, audit record, agent revision, deployment intent and GitHub update. The old version cannot extend or revive it. |
| First build never arrived | Cleanup completes without creating a Kubernetes resource. A late callback cannot publish the expired environment. |
| A build for a newer commit is still pending | Cleanup targets the last approved deployment. No unapproved image, config or seed is published. |
| Agent or API disconnected | The API retains Destroying until the agent acknowledges cleanup. With the API unavailable the agent preserves previously known resources. Reconnection retries outstanding work. |

## Verification and recovery

1. Monitor `environment.expiring`, `environment.extend`, `environment.delete`
   and status events. The expiry actor is `system:lifecycle` and the reason
   is `ttl_expired`. A Destroying row is evidence of accepted intent.
   Require Destroyed and verify namespace removal before declaring cleanup.
2. After a database outage, check the API logs for a successful reconciliation.
   Check cluster credentials and connectivity for long-running deletions.
   Restore the missing dependency and allow the existing intent to converge.
   Preserve the event stream and ownership labels during investigation.
3. If a GitHub warning is delayed, inspect the outbox and installation scope.
   The worker can expire an environment without GitHub credentials, a queue
   consumer or a functioning notification provider.

Run `go test -race ./internal/lifecycle ./internal/orchestrator` for clock,
backoff and message behavior. With Docker available, run
`go test -tags=integration -race -count=1 ./internal/store ./internal/controlapi`.
The tests hold a real extension transaction open, race six fresh reconcilers,
reject stale reports and exercise unbuilt and replacement PRs. The
`make e2e-control` suite exercises the connected agent with two live namespaces.
See the [live recovery record](p6-live-acceptance.md) for the additional
outage and GitHub warning test.

## Sleep and manual wake

From **Environments**, inspect a ready deployment and choose **Sleep preview**.
Check that nobody is testing and that workers can stop safely. A manual
sleep is an explicit maintenance action. It does not wait for a full quiet
window. The engine refuses to change scale while a managed Kubernetes Job
is active. Use **Wake preview** to resume. Visiting an old URL cannot wake
a preview. Automatic wake on request belongs to P12.

A maintainer with repository write access can comment `/heimdall sleep` or
`/heimdall wake` on the current deployed PR head. The PR check and comment
hide links while asleep. For API actions, read the current environment, send
its version and use a unique key for each new intent. A network retry of
the same request reuses the same key and body.

```sh
# Set API to the control-plane origin and ENV_ID to the preview ID.
# Use a short-lived admin or member token from your credential manager.
environment=$(curl -fsS -H "Authorization: Bearer $TOKEN" "$API/v1/environments/$ENV_ID")
version=$(printf '%s' "$environment" | jq -r .version)
curl -fsS -X POST "$API/v1/environments/$ENV_ID/actions" \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -H "Idempotency-Key: sleep-$ENV_ID-$version" \
  -d "$(jq -nc --argjson v "$version" '{version:$v,action:"sleep"}')"
```

After the agent reports `Sleeping`, re-read the version and send `wake` with
a fresh key. On a 409 conflict, reload and review the current deployment
before acting. A local CLI preview has a separate journal and no connected
budget or idle scheduler. Use the [local engine](engine.md) commands only
for previews created from that state file.

```sh
heimdall sleep --state .heimdall/pr184.json --allow-context kind-heimdall
heimdall status --state .heimdall/pr184.json --allow-context kind-heimdall
heimdall wake --state .heimdall/pr184.json --allow-context kind-heimdall
```

| Transition | What to expect |
| --- | --- |
| Ready → Suspending → Sleeping | Withdraw HTTPRoutes, scale service and worker Deployments to zero and wait for application pods to leave. PostgreSQL, its PVC, Redis and RabbitMQ remain in place. In-memory data still depends on the health of those processes. |
| Sleeping → Waking → Ready | Verify owned resources and dependency readiness, restore application replicas in dependency order and publish routes last. No migration, baseline clone, seed or QA scenario runs. |
| Failed sleep or wake | Inspect the reported stage and agent logs. Resolve missing dependencies, ownership or image errors. Use Wake to recover a partial sleep or retry a failed wake. A full deployment retry is blocked during wake recovery. |
| Expiry or PR closure | Cleanup applies while asleep too. Sleep and wake preserve the existing deadline. Extend separately when permitted. |

Every sleep or wake uses a new logical generation. `deploymentGeneration`
continues to identify the deployed workload. `resume: true` requests a wake.
The reset nonce and previous evidence survive the cycle. A failed route
publication triggers a best-effort withdrawal of already opened routes.
Check the gateway if Kubernetes access failed during that rollback.

The agent rechecks sleeping previews on the configured resync interval.
Unexpected replicas or routes trigger a `SleepDrift` warning and a repair
at the original generation. While the API sees a repair in progress it
reserves full compute again until the next Sleeping acknowledgment.

## Activity signals

Idle sleep is opt-in at two levels. In the deployed `heimdall.yaml` specify
a duration of at least ten minutes and strictly shorter than the TTL.
Omitting `sleepAfter` leaves manual sleep available.

```yaml
preview:
  ttl: 48h
  sleepAfter: 4h
  visibility: private
```

On the operator side add the following to the connected agent's values.
Preserve your real cluster ID, secret reference and other chart settings.

```yaml
source:
  type: api
  controlPlane:
    url: https://control.example.com
    clusterID: "00000000-0000-4000-8000-000000000001"
    authSecret: heimdall-agent-auth
    activityPrometheusURL: https://metrics.example.com
```

Merge these settings into the [private Gateway enrollment](private-preview-access.md).

The agent leader polls every 20 seconds. It sends a GET to `/api/v1/query`
at the trusted HTTPS origin with this range-vector query.

```promql
heimdall_preview_activity{cluster_id="00000000-0000-4000-8000-000000000001"}[60s]
```

Supply normalized recording rules or an equivalent trusted metrics adapter.
The chart does not install the operator's traffic or queue instrumentation.
The agent does not follow redirects or send the API credential to this
origin. Use a private endpoint reachable by the agent. The response must be
a successful Prometheus matrix without warnings, within five seconds and
4 MiB. Use one recording group evaluated every 15–20 seconds and preserve
the original recording timestamps.

For each ready preview, emit exactly one series for each signal below with
labels `cluster_id`, `environment_id`, `generation` and `signal`. Match the
current API generation, including after reset or wake. The physical
deployment label alone can be older. Aggregate all replicas and all
relevant routes, workers and queues. Each value must cover the preceding
60 seconds at the same timestamp.

| Signal | Required observation |
| --- | --- |
| `requests` | Increase in user requests across the window. Exclude health probes and scheduled maintenance. Include failed user requests. |
| `in_flight` | Maximum concurrent user requests, including long-lived connections and streams. |
| `active_jobs` | Maximum number of executing background tasks, including work taken off a queue. |
| `queue_depth` | Maximum queued, delayed or unacknowledged work that still needs a worker. |

For example, this normalized window contains a queued item and must keep
the preview running. Prometheus supplies the common timestamp in its matrix.

```text
heimdall_preview_activity{cluster_id="00000000-0000-4000-8000-000000000001",environment_id="shop-42",generation="7",signal="requests"} 0
heimdall_preview_activity{cluster_id="00000000-0000-4000-8000-000000000001",environment_id="shop-42",generation="7",signal="in_flight"} 0
heimdall_preview_activity{cluster_id="00000000-0000-4000-8000-000000000001",environment_id="shop-42",generation="7",signal="active_jobs"} 0
heimdall_preview_activity{cluster_id="00000000-0000-4000-8000-000000000001",environment_id="shop-42",generation="7",signal="queue_depth"} 1
```

Only emit a zero for a verified absence of work. If a required target,
scrape or mapping is missing, suppress the affected observation. Do not
fill missing series with zeros. Keep these labels and rules under operator
control. A preview must not be able to declare a different preview idle.

The agent posts all four values to `POST /v1/agent/environments/{environmentID}/activity`
with `generation` and `observedAt`. Only an authenticated agent for the
owning cluster can report. A fresh, complete quiet window starts the timer.
Any positive signal resets it. Repeated timestamps never advance it.
Future, stale, out-of-order and wrong-generation reports cannot trigger
sleep. Gaps over one minute require a fresh interval. The API rechecks
readiness, expiry and generation under the environment lock before committing
`environment.idle` and `environment.sleep` with reason `idle_timeout`.
When telemetry is unavailable, inspect the dashboard, agent logs and
`heimdall_agent_activity_windows_total{result}`. The agent counts one outcome
per eligible preview each poll using the following bounded labels.

| Result | Where to look |
| --- | --- |
| `reported` | The API accepted the complete sample. Check `idleSince` or inspect the four source signals for work. |
| `unchanged` | The recording timestamp has already been observed. Check recording frequency if this persists. |
| `incomplete` | Verify fresh, aligned samples for exactly four signals and the current cluster, preview and generation. |
| `source_error` | Check DNS, TLS, endpoint reachability, Prometheus warnings and response size. |
| `delivery_error` | Check control-plane connectivity, agent credentials, clock skew and changes to the generation or phase. |

Expiry continues independently.

## Usage accounting

Open **Usage & budget** to inspect one tenant's allocation, filter the
per-repository and PR rows, and check current or previous UTC months.
Administrators, members and viewers can read `GET /v1/usage`,
`GET /v1/usage?month=YYYY-MM` and `GET /v1/budget`. The month defaults to
the current UTC month. Choose January 2000 or later, through the current
month. The report includes `through`, `items`, `totals`, `allocation`,
`projectedUSD`, `unmetered` and the budget version used for the calculation.

The ledger estimates declared steady-state allocation. Use provider billing
to reconcile actual spend. Apply the current price schedule to **every**
displayed month. Record a copy of a report and its rates before changing
them if you need an immutable historical estimate.

| Event | Reservation |
| --- | --- |
| First PR awaiting an approved build | Counts toward the environment limit. No application allocation is recorded yet. |
| Validated manual create, accepted build or deployment retry | Reserve service requests, worker requests times the replica count, managed dependencies and PostgreSQL storage. Save both active and sleeping allocations. |
| Replacement build pending | Retain the last reservation until the new build is accepted. |
| Sleep requested | Keep the running rate until the agent acknowledges Sleeping. |
| Sleeping | Retain managed dependency requests and the PVC. A preview with no reserved resources has zero hourly allocation cost. The environment slot remains occupied. |
| Wake accepted | Immediately reserve the full allocation of the existing deployment. A change in resource defaults applies on a new deployment. |
| Delete, expiry or PR close | Continue charging reserved resources until the agent acknowledges Destroyed. Investigate overdue cleanup. |

Each transition creates a tenant-scoped sample. Agent-provided utilization
measurements cannot alter this ledger. Integrate each interval within the
UTC month, including the last active sample carried over from the previous
month.

- CPU core-hours = requested millicores × hours / 1,000.
- Memory and storage GiB-hours = requested MiB × hours / 1,024.
- Multiply each quantity by its unit rate. Divide shared cluster and node
  costs equally across previews with resources on that cluster at that
  instant. An empty cluster receives no allocated charge.
- Add the components for the estimated total. The forecast adds existing
  reservations through their deadlines or month end. Overdue reservations
  without a cleanup acknowledgment project through month end.

For example, one preview using 500m CPU, 1 GiB memory and 2 GiB storage for
two hours at $0.06, $0.03 and $0.001 per respective unit-hour costs
$0.124 directly. If it shares a $0.10/hour pool equally with one other
preview for both hours, its estimated total is $0.224. Configure only
non-overlapping costs to avoid charging compute twice. This model excludes
short-lived Jobs, actual utilization, network transfer, provider discounts,
and fixed costs during periods with no occupied previews.

## Budget controls

The default is `observe`, zero prices and no dollar cap. The dashboard
reports `unpriced` until rates are configured. Only administrators may
change the tenant's settings. Open **Usage & budget** to review rates, the
monthly USD limit, warning percentage and quotas. For automation, fetch the
complete policy before updating it. The following example uses illustrative
rates and a $100 monthly limit, preserves existing quotas and stays in
observation mode.

```sh
curl -fsS -H "Authorization: Bearer $TOKEN" "$API/v1/budget" \
  | jq '.mode="observe" | .monthlyLimitCents=10000 | .alertPercent=80 |
        .rates={cpuMicrosPerCoreHour:60000,memoryMicrosPerGiBHour:30000,
                storageMicrosPerGiBHour:1000,clusterMicrosPerHour:100000,
                nodeMicrosPerHour:0}' > budget.json
# Review budget.json, including the version and all four quota values.
curl -fsS -X PUT "$API/v1/budget" -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' --data-binary @budget.json
curl -fsS -H "Authorization: Bearer $TOKEN" "$API/v1/usage" \
  | jq '{month,through,status,allocation,totals,projectedUSD,unmetered}'
```

Send every field, including zero prices and `version`. Rates are integer
millionths of USD per unit-hour. Limits are integer cents. `alertPercent`
is 1–100. A positive limit needs a nonzero rate. `enforce` requires a
positive limit. A successful PUT increments the version and audits
`budget.update`. If another admin changed the budget or quotas, reload and
resolve the conflict before trying again.

| Control | Behavior |
| --- | --- |
| `maxEnvironments` | Bounds concurrent running or sleeping intents, including pending builds. |
| `maxCpuMilli`, `maxMemoryMi`, `maxStorageMi` | Bound aggregate reserved requests across the tenant, including resources pending cleanup. These quotas apply in both modes. |
| `observe` | Show estimated spend, forecasts and threshold events. A dollar threshold alone cannot block work. |
| `enforce` | Serialize reservations on the quota row. Check manual creation, build acceptance, retry, wake and extension against actual spend and projected reservations in every affected UTC month. |
| Over budget | Reject growth with `409 policy.budget_exceeded` when actual spend has reached the cap, the forecast would exceed it or accounting is incomplete. A projection exactly at the limit is allowed until spend reaches it. Resource admission failures return `409 policy.quota_exceeded`. |
| Existing previews | No automatic eviction when limits are lowered. Sleep, reset, delete, PR-close cleanup and expiry remain available subject to normal lifecycle guards. |

A monthly cap controls admission. It cannot guarantee the provider bill.
If an agent is offline, retained resources can continue to accrue charges.
Monitor the dashboard and audit log. The lifecycle worker records
`budget.warning`, `budget.projected` and `budget.exceeded` once each per
tenant, UTC month and budget version when their thresholds are reached.
These are durable audit events. Connect your own alert delivery if needed.
An `incomplete` month includes an unverified allocation interval. Inspect
the committed spec and digest, restore trusted accounting and review the
month before relying on estimates.

## Acceptance checklist

1. Use a disposable connected preview. Record the current generation,
   deadline, reset nonce, URLs, dependency pod UIDs, data and usage totals.
2. Sleep it. Require zero application replicas, no application pods, no
   HTTPRoutes and unchanged dependency UIDs. Confirm lower requested compute
   after acknowledgment. Wake it and verify the original records, worker
   result, deadline and reset history. Confirm no setup Jobs were replayed.
3. Configure a ten-minute idle interval on a test preview. Send traffic,
   maintain an open request or leave a task queued. Confirm the timer clears.
   Stop reporting for over a minute and verify it starts over. With all
   four signals at zero, expect one audited sleep and a manual wake.
4. In a disposable tenant, record the current budget. Set a small enforced
   cap, attempt a wake that would exceed it and verify a 409 with unchanged
   generation, version and allocation. Restore the budget with the newest
   version, then wake and delete. Confirm reservations release after
   Destroyed. Verify the usage and audit history still exists.
5. Run `go test -race ./internal/usage ./internal/domain ./internal/engine ./internal/agent`,
   the integration tests above and `make e2e-control`. The connected test
   uses a real cluster and a synthetic activity provider. It advances the
   stored quiet interval to test the boundary quickly. Validate your own
   instrumentation separately with wall-clock traffic and queue observations.
