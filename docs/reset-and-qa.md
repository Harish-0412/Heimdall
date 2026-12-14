# Reset a preview and share a QA run

Use this workflow when a developer and a tester need to start with the same database, cache, broker and application revision. **Reset discards preview writes and interrupts everyone using that preview.** Choose a separate preview if someone else needs to keep working. Never point a QA command at production.

## Run a check with a teammate

1. Open the environment in the connected dashboard. Check the tenant, repository, pull request and commit. Under **QA runs**, check which stores are managed, whether a baseline check runs, and how many smoke tests the application declares. A service can run without any of these stores.
2. Use **Reset** to restore the baseline alone. To exercise a recipe, select it in **QA runs**, read its steps and expected result, and choose **Run scenario**. This includes the reset. Confirm the destructive action once. A stale version requires a refresh and a new decision.
3. Wait for the reported result. A successful request first enters `Resetting`. Use the stage list to distinguish data recovery, application startup, smoke tests, scenario verification and publication. A successful run records which checks passed at that time. Manual steps are instructions for a person, never counted as automated assertions.
4. Start with a fresh browser profile or isolated browser context. Open the preview after it returns to `Ready`. Follow the manual steps and record any observed differences, browser version and external sandbox state.
5. Use **Copy run link** for another authorized teammate or **Copy report** for a bug report. Run links contain only environment, tenant and run identifiers. Keep reports in approved channels. They include repository-derived instructions and revision metadata. The recipient connects with their own tenant access. Opening a link only reads the run.
6. Choose **Run again** to recreate the scenario, or **Repeat on current revision** for a compatible newer deployment. Confirm the current inputs. The new run links back to the previous one. Its comparison shows changes in shared stage outcomes, commit, deployment generation, image digests, approved data, configuration and checks. The copied report includes the comparison. If the recipe digest changed, review the new definition and start a fresh run. A historical link never silently changes to the newest run.

A link preserves evidence. It cannot freeze a mutable database. Another reviewer, a worker or a later deployment may have changed live state. The original commit is recorded. Repeating against the current deployment never checks out or builds the old commit. Use an isolated preview pinned to that commit if an exact revision is needed. The sample dashboard only simulates runs in the current browser session.

## Exactly what is reset

| Area | Effect in the selected preview | What to check |
| --- | --- | --- |
| PostgreSQL | Disconnect remaining clients, replace `app` from `app_baseline` and restore the migrated schema, rows, indexes and sequence state from that template. Keep the PostgreSQL instance, PVC, application role and credential Secret. | The frozen template must exist, be marked as a template, disallow connections and belong to the database administrator. The clone Job checks these before dropping `app`. Migrations and approved imports run during deployment. |
| Redis | Replace the managed Deployment and its ephemeral storage. All logical databases, keys, expirations, streams, locks and cached sessions in that instance are discarded. | A new process starts empty. The optional baseline check runs before application traffic. A prepared scenario or the resumed app can immediately repopulate keys. |
| RabbitMQ | Replace the managed broker Deployment and its ephemeral storage. Old queues, messages including pending retries, bindings and runtime topology are discarded. | Clients must declare required queues, exchanges, bindings and consumers on startup. Use an application assertion for worker completion. An empty queue alone cannot establish that an in-flight delivery finished. |
| APIs and workers | Withdraw declared HTTPRoutes, scale managed services and workers to zero and wait for terminating Pods. Resume desired workload waves, then run checks before republishing routes. | Expect downtime. Routing changes are asynchronous at the gateway. API acceptance of an HTTPRoute does not establish external DNS, TLS or gateway readiness. |
| Preview identity | Keep the namespace, pinned images, commit, expiry, reviewed template and protected credentials. Record the reset separately from deployment. | Check the run's deployment generation, image and config digests, approved seed digest if any, and scenario digest. |
| Outside this scope | Browser storage, unmanaged writers, external databases, object stores, webhooks, scheduled systems, payment requests and real email effects remain outside this operation. | Use isolated sandboxes or disable external effects. Coordinate clocks, randomness, test accounts and background schedules explicitly. |

The three stores do not participate in one transaction. A failed operation can leave a partially restored preview. A failure before traffic withdrawal can leave the old preview running. After withdrawal, checks deliberately precede route publication. A failure following resume can leave internal workloads running with routes withheld. Inspect the failed stage before acting. A route publication error can expose a subset of the routes after verification.

## Declare a scenario

The source of truth is the deployed `heimdall.yaml` and its immutable workload images. Add these top-level fields to a config that defines an `api` service. The example commands are shipped in the ShopFlow API image.

```yaml
resetCheck:
  service: api
  command: node src/qa.js baseline
  timeout: 1m

scenarios:
  - name: catalog-cache
    service: api
    prepare: node src/qa.js warm
    verify: node src/qa.js catalog
    steps:
      - Open the storefront in a fresh browser session.
      - Reload it and compare the products with GET /api/products on the API.
    expected: Both views match the migrated catalog. A schema-only preview lists no products. Redis refills on a cache miss.
    timeout: 2m
```

- `resetCheck` is optional. It runs on every reset, including a baseline-only reset. Assert the business baseline here. Prefer read-only checks, and plan for an empty installation. Failure stops the run before setup or resume.
- `prepare` is optional. It runs with application writers stopped. Use the injected working database, Redis or AMQP URLs directly. It cannot depend on the API or worker being up. Keep it repeatable from a clean baseline.
- `verify` is required. It runs after resume and any smoke tests. Use namespace service names such as `http://api:8080`, since public HTTPRoutes have not been restored. Return a nonzero exit code on an assertion failure. Bound polling for asynchronous effects and check a durable result. Document any writes deliberately left in place.
- Each command runs in its own non-root Job using `sh -c` and the service's resolved image and resource settings. Supply a shell and the necessary tools in that image. Jobs receive platform variables and managed connection URLs for the live data. They do not inherit declared service environment overrides, application secret references or database administrator credentials. Recipe commands are repository code with permission to change preview data. Review them with the image before enabling a run.
- A config supports up to 16 scenarios. Use a unique 1–40 character lowercase name starting with a letter, ending with a letter or digit, with internal hyphens allowed. Specify 1–12 manual steps, a nonblank expected result, and an existing service name. Each instruction and the expected result allow up to 384 bytes. Each command allows up to 2,048 bytes. Timeouts default to 2 minutes per Job and allow whole seconds from 1 second to 10 minutes. The agent step deadline and cancellation can stop a Job sooner.
- The recipe SHA-256 covers its normalized definition, including instructions and command strings. An unchanged recipe can run on new code. Always compare the image, commit, config and approved data separately. Keep secrets, personal data and raw query results out of instructions and logs. The run catalog omits shell commands. The repository configuration itself still contains them.

### ShopFlow examples

| Scenario | Prerequisite | Automated assertion |
| --- | --- | --- |
| `catalog-cache` | Default schema-only preview or approved product catalog | Prepare Redis from the database, compare the API response, evict the key, then verify a cold read restores the same catalog with an expiry. An empty catalog is valid. |
| `order-validation` | Default ShopFlow stack including the notifications worker | Wait for a consumer, POST an empty JSON object, require HTTP 400, compare the order counts and check there is no waiting work. |
| `order-notification` | The control-plane acceptance configuration with its existing reviewed product fixture | Compare the catalog, create an order using the first available product, wait for worker evidence, send the actual order ID again and require two delivery attempts with one unchanged notification result. One notified order remains for review. |

ShopFlow's example baseline requires migration versions 1–3, no orders or notification receipts, no Redis keys and no pre-existing `orders.created` queue. The worker records the delivery and notification in one database statement and sends no email. The positive checkout recipe fails if the product is missing. It is deliberately absent from the schema-only catalog. Adapt the baseline and handler assertions to the approved data and side effects of your own app. Never promote the acceptance fixture into a customer import automatically.

### Run the independent browser check

For a ShopFlow deployment with browser-accessible storefront and API origins, use the PR number, full commit and scenario from the run. This checks the state **after** the run. It never triggers a reset or submits another order. Run it before manual testers create additional orders.

```bash
cd web
npm ci
npx playwright install chromium
npm run qa:shopflow -- "$WEB_ORIGIN" "$API_ORIGIN" "$PR_NUMBER" "$FULL_COMMIT" catalog-cache
```

Provide origins only, without credentials, query strings or paths. Chromium uses a fresh session and permits GET requests for the expected storefront assets and API endpoints. It checks the storefront revision prefix and full API commit, PR, catalog names and prices on open and reload, and expected order state. `catalog-cache` and `order-validation` expect no orders. `order-notification` expects the one notified order left by the approved-catalog check. The verifier returns a nonzero exit status and a stage on failure. Attach its printed JSON summary separately to a report. No customer rows, screenshots or credentials are saved.

Use reachable origins in an isolated installation with working cross-origin policy. The browser does not reuse a developer login or bypass an identity gateway. Cluster-only acceptance manifests can run the internal checks without public API access. The independent browser check needs both URLs configured for the browser.

## CLI and direct cluster use

Run the first two commands anywhere in the repository. The remaining commands operate on an existing disposable preview created with [heimdall up](engine.md). Replace the context, state path and nonce with yours. Read the saved deployment's current nonce before choosing a new one.

```bash
heimdall validate examples/shopflow/heimdall.yaml
heimdall scenarios examples/shopflow/heimdall.yaml --format json
heimdall status --state .heimdall/pr184.json --context kind-heimdall --allow-context kind-heimdall
heimdall reset --state .heimdall/pr184.json --context kind-heimdall --allow-context kind-heimdall --nonce 1
heimdall reset --state .heimdall/pr184.json --context kind-heimdall --allow-context kind-heimdall --nonce 2 --scenario catalog-cache --format json
```

`scenarios` is a local catalog from the specified file. It does not contact the cluster. `reset` uses the saved deployment and refuses undeclared recipes. Keep the state file private. Share a reviewed result or run link instead. JSON results carry the deployment generation, reset report and per-step events. Local runs use the namespace operation journal and are separate from connected API history.

With direct CR management, repeat the original `heimdall manifest` invocation using the same commit, images and generation and a higher `--reset-nonce`. Add `--scenario catalog-cache` for the recipe. Apply the result to that preview. For baseline-only reset omit the scenario. Check `status.completedResetNonce`, `status.lastReset`, `status.operation` and `status.steps`. Connected previews should use the API so the controller and the persisted intent remain in sync.

For GitHub App installations, a maintainer with the required current repository permission can comment `/heimdall reset` or `/heimdall scenario catalog-cache` on the PR. Both commands require the current deployed PR head. The PR comment reports the selected scenario and nonce. Repository access and the dashboard token are separate controls.

## Connected API

Use an authenticated tenant token and the configured HTTPS API origin. Viewers, members and admins can read run evidence. A member or admin can request a reset. The response to a mutation is the accepted environment. Read the new generation's run until its outcome is known.

```bash
curl --fail-with-body -H "Authorization: Bearer $TOKEN" \
  "$API/v1/environments/$ENV_ID/runs"

# Set VERSION to the version you just reviewed. Use a new unique KEY for each new action.
curl --fail-with-body -X POST -H "Authorization: Bearer $TOKEN" \
  -H "Idempotency-Key: $KEY" -H "Content-Type: application/json" \
  -d "{\"action\":\"reset\",\"version\":$VERSION,\"scenario\":\"catalog-cache\"}" \
  "$API/v1/environments/$ENV_ID/actions"

curl --fail-with-body -H "Authorization: Bearer $TOKEN" \
  "$API/v1/environments/$ENV_ID/runs?generation=$RUN"
```

- The list returns `version`, `generation`, a currently available `plan` and at most 25 recent `items`. Each request records an actor, nonce, deployment inputs and optional public scenario description. Results include step states and failure codes. Accepted success receipts add a deployment digest, start and completion times. An exact query can retrieve older retained runs. Unknown generations return 404. A missing plan can indicate a build, unavailable configuration, incompatible policy or deletion.
- Omit `scenario` for a baseline reset. To repeat an earlier scenario, include both its name and `"replayOf": 42`, where 42 is the earlier run's control-plane generation in the **same** environment. The server compares name and digest. A different recipe requires a fresh request. A request cannot supply commands, arbitrary connection details, earlier images or replacement SQL.
- For a lost response, reuse the same idempotency key, version and body. A new action needs a new key. For a version conflict read the latest environment and confirm that the intended revision is still current. Never auto-reset an unreviewed revision.
- `version` protects a read/modify/write action. `generation` identifies each new control-plane intent. A reset advances that generation and `resetNonce` together but retains the underlying `deploymentGeneration`. This lets the agent reset the existing template in place. Extending expiry preserves the run. Retry or redeploy requests a new deployment and clears the scenario selector.
- A successful status requires the matching generation, nonce, deployment generation, recipe digest and ordered successful stages. The agent retains the receipt through a same-generation health repair so it can report success after reconnecting. The API retains the first successful proof in event history. Incomplete runs replaced by newer intent are shown as `Superseded`. No older successful result certifies a later deployment.
- A run describes the observed execution. It does not attest to the accuracy of arbitrary repository assertions, preserve a browser session or archive historical application data. Track secrets, sandbox state and any manual results separately.

See the [OpenAPI contract](../api/openapi.yaml) for field types. Run history uses the tenant-scoped event store and inherits its access and retention policies.

## Recovery by stage

| Observation | What to do |
| --- | --- |
| Unknown recipe, wrong commit, stale generation or different selector for a used nonce | Inspect the deployed catalog and state. Restore matching inputs or deploy a fresh, reviewed generation. |
| Missing credentials, script mismatch, missing baseline or active deployment Job | Verify ownership, the last successful deployment and managed prerequisites. Let deployment activity finish. Rebuild an incompatible or lost baseline with a new deployment. Never drop a working database by hand to make a check pass. |
| Failure during route withdrawal, drain, clone, Redis or RabbitMQ replacement | Treat state as unavailable. Inspect the failing Job or workload, storage and registry. Resolve the cause before retrying. A retry before verification starts the recovery sequence again and clears previous reset Jobs in scope. |
| Baseline, prepare, smoke or verification failed | Read the step code, Job exit and application evidence. A failed verification may have already written data. Fix the assertion or application in a new deployment if its definition must change. |
| Publication failed after verification | Retry the same operation. The journal resumes route publication without dropping the database again. Check the actual gateway externally after recovery. |
| Response missing or process interrupted | For the local CLI use the same nonce and recipe. Connected agents reconcile durable intent. Check the existing run before submitting another action. Successful local nonce replay returns recorded evidence without changing data. |
| Terminal failure, deleted or superseded preview | Keep the historical report. After fixing the cause, a new reset is a new destructive request. Use a new deployment if the old one cannot be reconciled. Never infer success from a missing stage. |

## Upgrade and verify

1. Apply the control-plane migrations using `heimdall-control migrate` and the operator's `HEIMDALL_MIGRATION_DATABASE_URL`. Migration 00003 indexes request and status events. Plan for the time to build indexes on a large history table. Update the PreviewEnvironment CRD from `charts/heimdall-agent/crds` before starting components that write the new fields. Coordinate the agent, control API, orchestrator and dashboard rollout. Regenerate client code from the checked-in contract if applicable.
2. Review and build the workload images, including the QA scripts and current migrations. Pin their digests and deploy a new generation. Older PostgreSQL previews need a new baseline with the administrator-owned freeze script. A mismatched database script is intentionally rejected during reset preflight.
3. Verify coverage in a disposable environment. Keep an independent second preview running. Exercise successful and failed verification, repeat a completed nonce, and confirm the second preview still has its original state. Reopen the shared report with viewer access and confirm a changed recipe cannot be replayed as the old one.
4. Run `go test ./...` and `go test -tags=integration ./internal/store ./internal/controlapi`. The latter normally starts PostgreSQL and Redis with Testcontainers. From `web` run `npm ci`, `npm run build` and `npm run test:e2e` with Playwright Chromium installed. For real cluster acceptance use `make e2e-engine` and `make e2e-control` on dedicated disposable kind clusters. Verify the public gateway separately in the target installation.

For deployment mechanics see [the local engine](engine.md), [the agent](agent.md), [the control plane](control-plane.md) and [the dashboard quickstart](dashboard-quickstart.md).
