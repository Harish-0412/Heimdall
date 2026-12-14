# Heimdall reset and reproducible QA design

Prepared 13 December 2026. Companion to [the master plan](HEIMDALL_MASTER_PLAN.md). The original design and delivery proposals below are retained for context.

**Implementation update.** The [operating guide](docs/reset-and-qa.md) describes the shipped source changes, exact configuration, reset boundaries, sharing and recovery. The [engine](internal/engine/reset.go) now guards the target revision, drains workloads and withdraws routes, restores managed data, runs optional baseline and recipe Jobs, and verifies before publication. The [run history](internal/store/reset.go) retains the requested inputs and successful receipts. ShopFlow covers cache, invalid-order and approved-catalog checkout cases. External state, point-in-time snapshots, human sign-off and automatic browser recording are outside this iteration. Cluster acceptance remains an operator verification step.

## 1. The product promise

A reset restores the preview to a known starting state. A scenario prepares a particular business situation, describes how to exercise it and verifies the result. Together they let two people repeat a test on the same commit or compare the behavior before and after a fix.

The promise must state its boundaries. Resetting PostgreSQL does not restore browser storage or reverse an external email. A scenario that depends on an uncontrolled clock, third-party response or background job may produce different results on each run. Every reset and scenario needs explicit coverage and an honest list of exclusions.

## 2. Starting point before this implementation

[Engine.Reset](internal/engine/reset.go) acquires the environment operation lock and uses a monotonic reset nonce. A completed nonce can be replayed without performing another reset. A stale nonce is rejected, and an interrupted operation must be retried before a newer nonce.

The engine performs these operations in order.

1. Scale application and worker Deployments to zero and wait for their pods to terminate.
2. Run the PostgreSQL clone job when PostgreSQL is configured.
3. Delete and recreate the owned Redis and RabbitMQ Deployments backed by ephemeral storage.
4. Resume the application in its configured dependency order.
5. Run the reset smoke jobs and record completion.

[Quiesce](internal/engine/engine.go) explicitly waits for terminating application pods. This is an existing capability to preserve. Its selection covers service and worker Deployments, so new workload types or external writers need additional handling.

[Database rendering](internal/render/database.go) builds a fresh baseline for the deployment using that PR's migrations and optional approved seed. It freezes the baseline and clones the working database. [ResetJobs](internal/render/reset.go) repeats the clone without rerunning migrations. This gives the current deployment a repeatable starting database. Upgrade testing from the default branch would be an additional mode.

Redis and RabbitMQ currently return to empty runtime storage. Application startup re-declares broker topology. This does not restore a previous queue backlog or cache snapshot. Smoke success shows the configured checks passed. It does not prove every business record or background task is in the expected state.

## 3. Reset coverage to define

| State | Required default behavior | Verification and improvement |
|---|---|---|
| PostgreSQL rows | Replace the working database with the selected immutable baseline. | Check application-specific invariants such as expected users/products and no leftover orders. |
| Database schema and migration history | Restore the schema belonging to the selected baseline and image generation. | Record migration identity and verify compatibility. Avoid running a newer application against an arbitrary older snapshot. |
| Sequences and generated IDs | Restore baseline values along with database contents. | Assert expected relationships and sequence behavior. Prefer business identifiers in test steps. |
| Database connections and transactions | Stop writers before replacing the database. | Confirm application pods exited, and account for external clients and test jobs. |
| Redis cache entries | Start empty or apply explicitly declared scenario fixtures. | Check known stale keys are absent, then verify correct cache repopulation. |
| Redis sessions, rate counters and locks | Define whether each category belongs to disposable preview state. | Disclose that users may be logged out and counters cleared. Verify stale locks cannot block the new run. |
| Redis streams or work queues | Treat as business work when the application uses them that way. | Specify whether pending work is discarded or recreated. Cache-only assumptions are insufficient. |
| RabbitMQ ready, unacknowledged and retry messages | Stop publishers and consumers before clearing the owned broker. | Assert known old message IDs cannot affect the next run. Test a consumer interrupted during processing. |
| RabbitMQ exchanges, queues and bindings | Recreate the application topology and required preview configuration. | Verify the declared topology exists before worker readiness is reported. |
| Dead-letter queues and broker plugin state | Include them in declared reset scope if the app depends on them. | Verify the chosen re-creation procedure covers the actual deployment. Capture useful failure evidence before clearing it. |
| Application memory and local caches | Restart owned services and workers. | Verify the expected image digest is serving and no old process can write. |
| Scheduled jobs and ad hoc test jobs | Pause or terminate writers according to an explicit policy. | Extend workload inventory beyond Deployments before claiming support for these writers. |
| Uploaded files and object storage | Reset only the preview's owned directory, volume or bucket prefix when supported. | Record ownership, count removed artifacts and preserve unrelated prefixes. This integration is future work. |
| Search indexes | Rebuild from the selected scenario or restore a compatible index. | Check indexed results agree with database state. Future dependency support. |
| Browser state | Use a fresh browser context for automated runs and provide manual session-reset guidance. | Account for cookies, local storage, IndexedDB, service workers and cached assets. Server reset cannot clear arbitrary user browsers. |
| External email, payment or identity systems | Use dedicated sandbox fixtures or simulation with a defined reset procedure. | Report exclusions. Already delivered external side effects cannot be undone by a cluster reset. |
| Configuration and feature flags | Preserve the reviewed deployment configuration or apply an explicitly versioned scenario override. | Record the effective values or non-secret fingerprints. |
| Evidence and control records | Retain reset history, run results and relevant diagnostics. | Store evidence outside the disposable application state with bounded retention. |

Preserve the PR identity, intended code and image digests, policy, routing configuration, expiry and management audit history. Credential rotation should remain a separately defined operation. A data reset should not silently extend the preview lifetime.

## 4. The improved reset workflow

### Before accepting a reset

Show the target preview, serving commit, baseline, active users or test runs when known, and the data categories to be discarded. Require the current environment version to avoid resetting a different deployment from the one the requester inspected. Associate a reason, actor, operation ID and nonce with the request.

Default to a complete application reset. Selective cache-only or database-only maintenance can be added later with dependency checks. Clearing a database while preserving messages containing its old IDs is a poor default.

### During the operation

1. Acquire the operation lock and bind the request to the current generation. Reject or queue conflicting deploy, reset and scenario operations.
2. Mark the preview unavailable for testing. Stop admitting new requests or show a reset page through the chosen gateway. Drain or terminate owned writers using a bounded timeout.
3. Preserve bounded failure evidence if requested. Never block every reset on a full snapshot.
4. Recreate the working database from the known baseline. Clear owned cache and broker state. Reapply required broker configuration.
5. Apply scenario data, if the operation includes a scenario. Use a controlled phase before ordinary workers are allowed to consume it.
6. Run assertions on the starting state. Check the chosen database records, cache keys, queue state and referenced files.
7. Resume the required services and workers. Recheck application readiness and baseline smoke tests.
8. Report which state was reset, preserved, excluded or not verified. Reopen reviewer access only when the required checks pass.

There is no single transaction covering all these stores. Keep the preview unavailable if only part of the operation succeeded. A timeout while clearing the broker must not expose a newly reset database to old messages. Recovery should retry the same logical operation against the same immutable baseline. Examine current journal and job reuse behavior under failures before deciding which steps need stronger checkpoints.

### Evidence and failure handling

A reset record should contain the environment, generation, nonce, actor, requested and serving SHA, baseline digest, start/end time, per-step outcome, coverage and failure code. A reset invalidates previous verification results for the current state until relevant tests run again. Historical results remain accessible.

Provide a readable message such as “Database restored. Broker recreation failed. Preview remains unavailable. Retry reset operation 14 after correcting registry access.” Do not describe the whole operation as successful because one subsystem completed.

## 5. What makes a QA scenario reproducible

A scenario has six parts.

| Part | Content |
|---|---|
| Identity | Stable name, description, owning team and immutable version or content digest. |
| Compatibility | Application/schema requirements, supported dependency versions and required flags. |
| Initial state | Accounts, roles, records, caches, queue state, files and external sandbox behavior. |
| Instructions | Exact manual actions and, where available, an equivalent automated test. |
| Assertions | Expected initial conditions and expected business outcomes with bounded timeouts. |
| Evidence | Commit, images, baseline, scenario version, run ID, outcomes and relevant artifacts. |

For example, “checkout-with-coupon” needs a customer with known permissions, a product with known price and stock, an active coupon, an empty cart, expected cache state and a controlled payment outcome. If the coupon depends on time, inject an application-level test clock where supported or generate dates relative to a recorded reference time. A fixed random seed helps only when all relevant generators and inputs use it.

Document asynchronous behavior explicitly. Replace “wait five seconds” with “wait up to the declared timeout for order 123 to be marked notified.” Keep polling bounded and attach evidence when the condition fails. Separate a readiness failure, fixture failure, test assertion failure and infrastructure timeout.

## 6. Scenario types and the recommended order

| Type | Example | Priority |
|---|---|---|
| Normal business flow | Place an order and observe the notification worker. | First release. |
| Boundary case | Empty catalog, zero stock, expired coupon or maximum permitted quantity. | First release after the basic flow. |
| Permission case | A read-only user cannot perform an administrative action. | Early, driven by customer use cases. |
| Asynchronous case | Retry a controlled failed task without a duplicate business result. | After queue and consumer control is reliable. |
| Migration upgrade | Restore reviewed earlier state and apply the PR's migrations. | Separate mode after compatibility and baseline provenance are implemented. |
| Fault injection | Controlled broker unavailability or delayed sandbox response. | Later, scoped to the preview with guaranteed cleanup. |
| Performance | Fixed input size, concurrency and measurement conditions. | Later. Avoid comparing noisy shared-cluster runs as universal performance claims. |
| Bug reproduction snapshot | Restore a captured database to investigate a specific issue. | Later, with retention and compatibility controls. |

Prefer reviewed declarative fixture recipes for the first release. A snapshot captures a particular moment and can be harder to understand, maintain and move across schema versions. Offer snapshots as a complementary diagnostic feature once the reset contract is reliable.

## 7. Shared developer and tester workflow

1. A developer adds a scenario definition and assertions to the repository, reviewed with the application change.
2. The deployment exposes the supported scenario list and its compatibility status.
3. QA selects a scenario. Heimdall explains the reset scope and any active work that will be interrupted.
4. Heimdall resets the preview, prepares the fixtures, validates initial conditions and creates a run ID.
5. QA opens a protected link showing the commit, scenario and instructions. Automated tests use a fresh browser context against the same prepared run.
6. A failure report includes the run ID, relevant evidence and exact steps. Another developer re-creates the scenario on the same revision or an explicitly compatible fix.
7. The report links the before and after runs. New code or a new scenario preparation creates a new run rather than overwriting prior evidence.

A shared URL alone does not preserve mutable state. Display whether the linked run is current, changed, expired or historical. Provide a separate authorized action to re-create it. Do not reset a preview merely because someone opens a link. For parallel QA, allocate separate preview instances or serialize exclusive sessions. Two people resetting one database cannot expect independent tests.

## 8. Proposed engineering changes

| Area | Change |
|---|---|
| Configuration and schema | Add reviewed scenario definitions, fixture references, limits and compatibility requirements. Update strict parsing and version compatibility deliberately. |
| Engine | Extend reset with explicit coverage, preparation and starting-state assertions. Keep existing ownership checks, serialization and retry identity. |
| Controller and status | Represent scenario preparation and verification without confusing an available app with a passed scenario. Fence stale results by generation and run. |
| Store and API | Persist scenario runs, reset coverage, versioned evidence and links between failing and fixed runs. Add actions with role, version and idempotency checks. |
| Runner | Execute bounded setup and tests with the intended image, environment, permissions, timeouts and artifact limits. |
| Dashboard and PR | Add scenario selection, progress, clear interruption notices, coverage and evidence links. Show preparation failures separately. |
| Browser testing | Start isolated contexts, record viewport and locale when relevant and retain artifacts on failure. |
| Lifecycle | Coordinate expiry, reset, scenario execution and deletion. Active tests must not silently extend TTL. |

The implemented workflow uses `heimdall scenarios` to list recipes, `heimdall reset --scenario NAME --nonce N` to restore, prepare and verify, and `GET /v1/environments/{id}/runs?generation=N` to retrieve a connected run. An authorized reviewer can request a new run with `scenario` and `replayOf` through the dashboard or API. A CLI nonce identifies a reset within the deployment. A connected history link uses the control-plane generation. The [operating guide](docs/reset-and-qa.md) explains each identifier and gives complete commands.

The current [seed validation](internal/engine/data.go) requires approved sanitized data and explicitly rejects the synthetic-data model in its error text. Introducing generated QA fixtures needs an explicit product and data-policy decision followed by corresponding implementation changes. Do not bypass the existing import path or disguise a fixture generator as an approved seed. Distinguish generated test fixtures, approved sanitized imports and snapshots with separate provenance rules.

## 9. First acceptance scenario using ShopFlow

The current [API](examples/shopflow/api/src/server.js) caches products in Redis, inserts orders into PostgreSQL and publishes their IDs to RabbitMQ. The [worker](examples/shopflow/api/src/worker.js) marks orders as notified. This makes it a useful first cross-store test.

1. Start previews A and B from recorded inputs and verify their initial state.
2. In A, read products to populate the cache, create an order and wait for the worker's database update.
3. Keep a record of B's expected state. It must remain unchanged throughout the experiment.
4. Request reset A and confirm application traffic is unavailable during mutation.
5. Assert A has the expected baseline orders, no stale product cache and no old queued work that can modify the restored database.
6. Prepare the same scenario, place another order and verify one expected notification result.
7. Check both the business outcome and worker evidence. A row timestamp alone may not reveal duplicate processing.
8. Repeat after a new application revision and link the two results.

Add failure trials for an interrupted worker, broker re-creation timeout, duplicate reset request, controller restart, simultaneous reset and push, incompatible scenario, browser state carried over and expiry during a test. Each should end in a documented recoverable state. Repeat the normal scenario ten times before evaluating speed.

## 10. Delivery sequence and success measures

First, document and expose existing reset coverage and add business assertions to ShopFlow. Next, test partial failures and consistent unavailability during reset. Then implement one versioned scenario with a run record, protected sharing and a human-readable replay procedure. Add an automated browser test using the same preparation flow. Expand the catalog only after another person can reproduce the same result independently.

After those steps, prioritize the customer's actual gaps. Add file/object reset when uploads matter, queue replay when asynchronous bugs dominate, and upgrade baselines when migrations block reviews. Introduce snapshots after compatibility and cleanup are proven.

Measure reset success, partial failures, time to restore, time to reproduce a bug, fixture setup failures, repeated-run flakiness and how often another reviewer successfully re-creates a report. Count an excluded subsystem explicitly. The primary outcome is that QA and developers can explain and repeat the starting state and verify the fix with evidence.
