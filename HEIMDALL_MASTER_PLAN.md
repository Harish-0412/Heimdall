# Heimdall master plan for product, engineering and launch

**Master decision record · Updated 15 December 2026 · 2027 planning edition**

## Implementation update for the first two priorities

### Immediate priorities for the first private pilot

| Order | Owner | Work and completion evidence |
| --- | --- | --- |
| 1. Qualify the release commit | Release engineer | The [GitHub test](docs/p6-live-acceptance.md) passed against a pinned workflow. Repeat it on the selected release SHA with permanent HTTPS and the customer ECR role before rollout. |
| 2. Prove the reset on Kubernetes | Platform and QA | Apply the migrations through 00008 and the updated CRD in disposable staging, then rebuild the ShopFlow images and baseline. Run the engine and connected kind suites. Reset preview A while B has an order. Verify B's order and notification timestamp, A's linked receipt, duplicate-request handling and traffic withdrawal and recovery at the actual gateway. |
| 3. Protect reviewer access | Platform and identity | Before external reviewers receive links, verify access on every web and API route with an authorized reviewer, an unrelated account, a revoked account and an anonymous browser. Verify repository membership and current PR head for privileged requests. Decide and enforce who may approve a first configuration. |
| 4. Verify lifecycle and costs | Backend | Run the [P8 checklist](docs/lifecycle.md#acceptance-checklist) on staging. Exercise expiry during an outage and a wake after idle sleep. Compare admitted requests with cluster resources. Review cost rates and alert thresholds before enforcement. |
| 5. Rehearse operations | Infrastructure | Have a second operator deploy staging, test backup restoration, rotate a credential and diagnose a failed run. Verify dependency versions and pinned images, tenant quotas, alerts, and removal of approved fixtures. |
| 6. Measure the pilot | Product and QA | Recruit one GitHub Actions and Kubernetes team with a shared staging database. Have a developer share a failing run and another tester reproduce it on a fixed revision. Record time to first preview, time to reproduce, reset failures, infrastructure cost and support time. Use those observations to choose the next scenarios and onboarding improvements. |

The original assessment below records the starting point. Use the [reset and QA operating guide](docs/reset-and-qa.md) for the current behavior and [design review](HEIMDALL_RESET_AND_QA_DESIGN.md) for additional proposals.

| Priority | Implemented in the working tree | Acceptance boundary |
| --- | --- | --- |
| Full-stack reset | [Engine](internal/engine/reset.go) checks ownership and inputs, withdraws routes, drains services and workers, reclones the protected PostgreSQL baseline, recreates ephemeral RabbitMQ and Redis, and verifies before republishing. Recovery is fenced by nonce and deployment digest. | Local real-service verification covers the clone guard, stale stores and repeated operation of the application. Real cluster scheduling, gateway propagation and tenant isolation in the target installation still require acceptance. |
| Reproducible QA | [Declared scenarios](internal/config/qa.go), [reviewed-image Jobs](internal/render/reset.go), CLI, PR commands, [tenant run history](internal/store/reset.go) and [dashboard sharing](web/src/dashboard/QA.tsx). A replay compares the recipe digest and records the current revision and the earlier run. | The default examples exercise cache recovery and invalid orders. The approved-catalog test exercises a successful order and duplicate delivery. A link preserves evidence. Browser state, external systems, uploads, snapshots and human sign-off remain separate. |

**Verified locally on 14 December 2026.** The race detector run passed 267 top-level Go tests with six skips. The store and API integration suites passed against real PostgreSQL and Redis. All 42 desktop and mobile browser tests passed. ShopFlow completed ten schema-only and ten seeded cycles using real PostgreSQL, Redis and RabbitMQ. [Section 11](#11-verification-and-evidence-limits) separates this evidence from cluster acceptance.

**Before enabling a pilot**, apply [all migrations through 00008](db/migrations), upgrade the [CRD](charts/heimdall-agent/crds/heimdall.dev_previewenvironments.yaml) and coordinated components, and deploy fresh images and a protected database baseline. Run the [engine](test/e2e/engine/lifecycle_test.go) and [connected](test/e2e/control/control_test.go) acceptance suites on disposable kind infrastructure. Use a second preview to confirm isolation. Check gateway traffic during reset in the target installation. Collect reset time, failure stage, replay success and time to reproduce the reported bug.

This file consolidates the repository assessment and the supplied `HEIMDALL_IMPROVEMENT_PLAN.md`. It replaces their separate planning schedules for this proposal. Existing behavior is grounded in the working tree based on `669e3f8`. The implementation review and test results are retained below. Competitive recommendations, target dates and performance thresholds are proposed decisions.

**The product bet.** Win the review of a change that touches a database, a background job and a user interface. Let QA reproduce the same failure on two successive revisions and give the reviewer a record of which revision, data and checks they actually saw. Start with teams already running Kubernetes and GitHub Actions.

| Decision | Direction |
|---|---|
| What to borrow | Compose-assisted setup, label triggers, protected review links, a clear wake experience, reusable templates and tests tied to the environment. |
| Where to aim higher | One review record tying the serving commit to the migration path, reset behavior across stores, verified outcomes and untested steps. |
| What to prove first | Run two independent ShopFlow PRs, introduce and fix a failure, verify the correct revision, reset and confirm cleanup. Compare the result with the partner’s current process. |
| What to ship next | A release that works from a fresh clone, independent approvals, reviewer access and reliable expiry. Use the PR as the primary interface. |
| What stays provisional | Competitor performance, actual cost savings, willingness to pay, segment size and the later roadmap. No direct vendor benchmark has been run. |

**Fast paths** · [Competitor decisions](#75-competitive-decisions) · [Benchmark](#77-how-to-establish-a-credible-competitive-win) · [Release gates](#82-what-the-improvement-plan-changes-after-checking-the-code) · [Delivery plan](#84-one-delivery-plan-and-decision-sequence) · [Pilot metrics](#105-adoption-and-investment-decisions)

## 1. Decision in brief

Heimdall gives a pull request its own temporary copy of a multi-service application on Kubernetes. The valuable part is the state behind the URL. A developer can deploy a web service, an API, a worker, a migrated PostgreSQL database, a cache and a message broker together. A tester can change the data, request a reset and repeat a failing scenario. The platform team retains control of the cluster, registry and deployment policy.

**Recommended decision — demonstrate now, run an assisted private pilot after the release gates below, and defer open self-service.** The strongest first customer is a team that already runs Kubernetes, uses GitHub Actions and AWS, and frequently loses review time because multiple branches share one staging database. Start with one non-production cluster and one representative repository. Measure whether reviewers can test the correct commit independently and whether operators can prove cleanup.

| Decision | Assessment | Practical implication |
|---|---|---|
| Can someone explore the product today? | Yes, via the web playground, documentation, sample application and CLI. | Label the sample explicitly. A demo does not provision customer infrastructure. |
| Is there a working implementation behind the interface? | Substantial code exists for the engine, agent, API, database, GitHub delivery and connected dashboard. | Use a controlled integration environment to establish the exact release that works together. |
| Can we promise a private URL? | Visibility is validated and recorded. I found no complete reviewer identity enforcement at the preview edge. | Keep routes inside an independently restricted network. Require access tests before any broader exposure. |
| Can we promise automatic shutdown at expiry? | Expiry is stored and extendable. PR closure, explicit deletion and orphan handling have implementations. A general expiry scheduler was not evident. | Staff an expiry check in a pilot. Implement and test automatic destruction before unattended use. |
| Can the current checkout be published as-is? | The two-PR GitHub path passed using an isolated registry. Customer access and the cloud deployment still need qualification. | Deploy a reviewed release into a dedicated AWS staging environment and repeat the end-to-end test through a private gateway. |
| What should we sell first? | A guided trial for teams reviewing stateful changes. | Sell the ability to repeat a review independently. Collect evidence before quoting time savings, cost savings or uptime. |

### Reading guide

- [2. Scope and evidence](#2-scope-and-evidence)
- [3. What is built](#3-what-is-built)
- [4. Architecture and the PR lifecycle](#4-architecture-and-the-pr-lifecycle)
- [5. Service and function reference](#5-service-and-function-reference)
- [6. User journeys](#6-user-journeys)
- [7. Target customers and tailoring](#7-target-customers-and-tailoring)
- [8. Release blockers and enhancements](#8-release-blockers-and-enhancements)
- [9. Going live](#9-going-live)
- [10. Operating and measuring the pilot](#10-operating-and-measuring-the-pilot)
- [11. Verification and evidence limits](#11-verification-and-evidence-limits)

## 2. Scope and evidence

The assessment covers the working files at the repository root. At review time Git showed the previous `heimdall/` tree as deleted, root source directories as untracked and the root CI workflow as modified. The commit identifier alone cannot reproduce this snapshot. I treated the root as the intended layout and left the move untouched. The report sits outside `docs/` because [the web synchronization script](web/scripts/sync-docs.mjs) copies that entire directory into the public site.

I inventoried source, infrastructure, examples, tests and generated contracts, then traced the main paths through the implementations. This is a subsystem review with selected execution checks. It does not certify every branch, deployed resource or customer account. Public documentation copies and generated code are references to the same features, not independent evidence. The [phase plan](docs/phases.md) provides historical intent. The assessment below follows what is wired together in the current tree.

| Evidence | What it establishes |
|---|---|
| [CLI dispatch](internal/cli/cli.go), [configuration](internal/config), [renderer](internal/render), [engine](internal/engine) | Commands, supported application model, generated objects, state changes and recovery logic. |
| [Agent](internal/agent), [sources](internal/source), [controller](internal/controller), [chart](charts/heimdall-agent) | Which process does the work, how it receives instructions and what must exist in the cluster. |
| [API contract](api/openapi.yaml), [handlers](internal/controlapi), [store](internal/store), [migrations](db/migrations) | Exposed operations, permissions, records, concurrency and audit behavior. |
| [Workflows](.github/workflows), [build helper](scripts/ci-preview.py), [GitHub App](internal/githubapp), [orchestrator](internal/orchestrator) | How a PR becomes an approved deployment and how results reach the author. |
| [React application](web/src), [browser tests](web/tests), [ShopFlow](examples/shopflow) | Actual user interactions, simulated paths and example workloads. |
| [Build images](build), [local deployment](deploy/local), [infrastructure](infra), [end-to-end suites](test/e2e) | Rehearsal assets and deployment gaps. A checked-in test is distinct from a passing run. |

**Evidence vocabulary.** Implemented means executable logic exists. Partial means a meaningful part works in code but a dependency or user-facing step remains. Proposed means a recommendation. Run results appear in section 11. Customer segments and business targets are hypotheses because the repository contains no validated sales or usage dataset.

## 3. What is built

| Area | Status | What a user or operator gets | Remaining boundary |
|---|---|---|---|
| P0 / P0.1 configuration and trust | Implemented | Versioned YAML, schema, defaults, policy checks, actionable validation and comparison with the default branch. | Keep CLI, API and agent policy consistent. Test real customer files. |
| P1 rendering | Implemented | Repeatable staged Kubernetes resource plan, guarded namespace, network rules, application routes and jobs. | Platform supplies gateway, DNS, TLS, storage and enforcement. |
| P2 local execution | Implemented | Apply, inspect, reset, logs, deletion and explicit recovery tools against an allowed cluster. | Requires a real cluster, deployment inputs and images. |
| P3 controller | Implemented | Custom resource, admission checks, reconciliation, status, cleanup and multiple input sources. | Exercise upgrades, conflicting operations and degraded connectivity on the target cluster. |
| P4 diagnoses | Implemented | Ranked failure explanations, stable codes, suggestions and bounded evidence. | Tune against pilot incidents and verify sensitive output handling. |
| P5 control plane | Implemented | Tenant records, credentials, policy, environment API, events, agent protocol, audit and transient logs. | Hosted identity, routine administration and operational recovery are incomplete. |
| P6 GitHub | Real-repository criteria passed on 15 December | [Two previews](docs/p6-live-acceptance.md) verified the App, signed callbacks, exact-head approvals, isolation, denial, retry, reopen and cleanup. | Test the production ECR role, permanent HTTPS origin and reviewer access before launch. |
| P7 access and isolation | Partial | Resource guardrails, policy, digest checks, secret references, network policies and restricted workloads. | Reviewer access, real network boundaries and end-to-end secret delivery need proof. |
| P8 lifecycle and spend | Implemented for connected previews | [Expiry and warnings, opt-in idle detection, manual sleep and wake, usage, tenant quotas and budget controls](docs/lifecycle.md). | Validate site telemetry, rates and thresholds against a real pilot. Cluster capacity queuing and provider-level cost controls remain infrastructure work. |
| P9 infrastructure | Partial | Agent Helm package, control images, Compose, webhook stack and registry role examples. | Reproducible production control plane and a validated customer cluster baseline. |
| P10 operations | Partial | Probes, metrics, event history, diagnostics, request identity and trace propagation. | Export, alerts, service objectives, load tests, recovery drills and operational ownership. |
| P11 web experience | Substantial implementation | Landing page, dashboard, inspector, connected actions, docs, onboarding checklist and six-scene demo. | Account login, verified onboarding, role-aware UX and a recorded live acceptance run. |
| Commercial service | Proposed | Assisted onboarding could use existing operator tooling. | Packaging, release distribution, support terms, billing and customer lifecycle require decisions. |

## 4. Architecture and the PR lifecycle

### Deployment boundaries

```mermaid
flowchart TD
  PR[GitHub pull request] --> WH[Signed webhook via API or Lambda]
  WH --> Q[SQS FIFO]
  Q --> O[Orchestrator]
  PR --> B[Reusable Actions workflow]
  B --> R[Customer registry with images and OCI bundle]
  B -->|OIDC callback| API[Control API]
  API <--> DB[(Control PostgreSQL)]
  O <--> DB
  O -->|Comment and commit check| PR
  UI[Dashboard] -->|Same-origin /v1| API
  API <--> L[(Ephemeral Redis for log requests)]
  A[Customer cluster agent] -->|Pull desired state and report status| API
  A -->|Fetch approved bundle| R
  A --> PE[PreviewEnvironment]
  PE --> C[Controller and engine]
  C --> NS[Preview namespace]
  G[Customer gateway] --> NS
  U[Reviewer on approved network] --> G
```

The control database records what should exist. The Kubernetes controller observes what actually exists. The agent initiates communication to the API, so the hosted service does not need a customer kubeconfig for this flow. The agent still has significant cluster responsibilities. Review its permissions with the customer. Application traffic goes to the customer gateway. Control API authentication and application access are separate boundaries.

There are three distinct ways to adopt Heimdall.

1. **CLI-led evaluation.** Run validation and rendering, then use the local engine against an explicitly allowed Kubernetes context. Useful for learning and isolating application issues.
2. **Cluster-led deployment.** Install the agent and submit custom resources or a managed desired-state document. Useful for teams that already have a deployment pipeline. A development file source also exists in Go.
3. **Connected PR workflow.** Add the API, database, worker, GitHub App, build workflow, registry and outbound agent. This is the intended product experience. It carries the largest operational burden.

### One PR, from open to teardown

1. **Receive the event.** [Webhook decoding](internal/githubapp/webhook.go) verifies a signed payload and filters PR and comment events. The API or [Lambda entry point](cmd/webhook/main.go) can enqueue work. Pick one primary ingress. The [queue adapter](internal/queue/sqs.go) handles FIFO delivery, receipt acknowledgement and visibility changes.
2. **Establish the current PR.** [Process, trusted and observe](internal/orchestrator/service.go) resolve the repository and installation, fetch GitHub state and check the head again before persisting. Fork PRs are refused. The worker compares the head configuration against tenant policy and the current default branch. A missing default-branch configuration triggers explicit approval for the full head SHA. A missing PR configuration needs onboarding.
3. **Record intent.** [ObservePullRequest](internal/store/pull_requests.go) checks capacity and records the PR, environment, pending build, events and notices. For a new head it can retain the previous approved runtime projection while waiting for a new build. A reachable old URL is therefore insufficient evidence that the latest change is deployed.
4. **Build independently.** The [reusable workflow](.github/workflows/heimdall-preview.yml) checks out the trusted root module separately from application code. [The Python helper](scripts/ci-preview.py) obtains a build plan, uses Buildx, handles digest-pinned inputs, scans artifacts and pushes the configuration bundle. The webhook and build can arrive in either order. Verify the pinned workflow in a second repository before onboarding a customer.
5. **Authorize the callback.** The API verifies the Actions identity, repository, PR, workflow and current commit. It rechecks policy and baseline, requires a permitted bundle digest and one matching image per workload, and checks attestation when a SQL seed is declared. [Build receipt handling](internal/store/pull_requests.go) links accepted input to the deployment.
6. **Pull and prepare.** [The API source](internal/source/api.go) validates snapshot identity, policy and revision, fetches an allowed OCI bundle, compares its configuration and prepares approved data. [The syncer](internal/source/sync.go) maps the desired record into a Kubernetes custom resource.
7. **Reconcile.** [The controller](internal/controller/reconciler.go) decides which operation is current. [The engine](internal/engine/engine.go) applies guardrails, dependencies, database jobs, application waves and smoke checks. It records progress and detects ownership conflicts.
8. **Report and review.** [The reporter](internal/agent/reporter.go) projects status back to the API. [The outbox](internal/orchestrator/outbox.go) updates a bot-owned comment and a check associated with the commit. Reviewers should verify the SHA, readiness and smoke results before testing.
9. **Change or close.** A push initiates a new build. A permitted command can reset, retry, extend or delete. Closure or refusal causes destruction intent for an existing preview. If no runtime spec was ever deployed the store can finish that case directly. Otherwise observe cleanup in the cluster and the terminal status.


## 5. Service and function reference

### 5.1 Programs that can run

| Entry point | Responsibility | How it works and who invokes it |
|---|---|---|
| [heimdall](cmd/heimdall/main.go) | Developer CLI | Routes arguments to [internal/cli](internal/cli). Reads local files, writes plans or interacts with an explicitly selected cluster. Used by developers and CI. |
| [agent](cmd/agent/main.go) | Kubernetes runtime | [Manager setup](internal/agent/run.go) wires the source, controller, admission, diagnostics, reporting and cleanup. Installed by a platform administrator. |
| [api](cmd/api/main.go) | HTTP control service | Opens the restricted store, requires an ephemeral Redis broker outside local mode, optionally wires GitHub handlers, serves on port 8080 by default behind HTTPS ingress and shuts down on signals. |
| [orchestrator](cmd/orchestrator/main.go) | Background GitHub worker | Runs queue consumption and an outbox dispatcher on a two-second tick. A healthy API alone cannot process queued PR updates. |
| [control](cmd/control/main.go) | Operator utility | Runs migrations, provisions tenants, issues credentials, registers repositories and records data attestations. Uses strict operator input and exclusive private output for sensitive results. |
| [webhook](cmd/webhook/main.go) | Alternative AWS entry | Lambda adapter for signed GitHub deliveries, backed by the [webhook stack](infra/webhook/cloudformation.yaml). Separate from the Kubernetes admission webhook. |
| [web](web/src/main.tsx) | Browser experience | React and TypeScript, built by Vite. Serves the landing page and [dashboard](web/src/dashboard/Dashboard.tsx). A static host still needs API routing for connected use. |

### 5.2 CLI capability map

| Command | Purpose | Important behavior |
|---|---|---|
| `init` | Prepare repository onboarding | Requires a reusable workflow pinned to a full commit SHA. Produces YAML, caller workflow and setup notes. Prints a file map by default and refuses overwrites when writing. |
| `validate` | Catch invalid input before a build | Checks structure and semantics. Strict validation is useful in CI. Compare against the actual tenant policy when testing customer files. |
| `schema` | Support editor hints and contract checks | Generates the schema represented by [the checked-in JSON schema](schema/heimdall.schema.json). Runtime checks also cover cross-field rules. |
| `build-plan` | Translate services and workers into build inputs | Identifies work to build and prebuilt references for the trusted CI helper. |
| `bundle pack`, `bundle push` | Package reviewed deploy inputs | Creates an OCI layout and publishes a digest-addressed artifact. The bundle carries configuration and optional seed content. Workload images are separate. |
| `render` | Inspect the Kubernetes plan | Combines application config with platform, deployment identity, image and routing context. Inspect the output before using an unfamiliar cluster. |
| `manifest` | Produce a custom resource | Emits a `heimdall.dev/v1alpha1` PreviewEnvironment with embedded config and digest. Supports generation, reset nonce and destroyed intent. |
| `up` | Apply to a selected cluster | Checks the allowed context and saves local target/configuration state. Use a separate state path per environment. |
| `status`, `logs` | Inspect the deployment | Read the current cluster state or a bounded workload/container log tail. Redaction reduces disclosure risk. |
| `diagnose` | Explain failures | Collects or interprets evidence and presents diagnoses as text, JSON or Markdown. |
| `reset` | Return to repeatable application state | Uses a positive monotonic nonce to distinguish a new reset from replay. Discards changes inside the preview. |
| `down` | Remove the selected preview | Invokes ownership-aware teardown. Verify namespace and storage outcomes. |
| `force-cleanup` | Recover stuck resources | Administrative path with explicit reason, evidence and permission checks. Investigate ownership and finalizers first. |
| `version`, `help` | Identify the tool and inspect usage | Record versions in a customer support case. |

Local cluster commands require `--allow-context`. The [engine CLI](internal/cli/engine.go) uses `.heimdall/environment.json` by default and records cluster identity. Protect local state, approval files and any rendered secrets. The application configuration alone is insufficient to run an environment without the necessary images and cluster context.

### 5.3 Configuration contract and application fit

[Strict YAML handling](internal/strictyaml), [loading](internal/config/load.go), [validation](internal/config/validate.go), [defaulting](internal/config/defaults.go) and [baseline comparison](internal/config/trust.go) have distinct jobs. Parse errors should point the developer to the file. Policy checks limit what the tenant may request. Baseline comparison restricts changes such as increasing visibility, lifetime, resource allocations, database size or the set of approved secret names.

| Input | Runtime effect | Product implication |
|---|---|---|
| `version: 1`, `services` | Defines listening applications, build or image inputs, ports, health checks and service dependencies. | Start with a container that already runs predictably in CI. |
| `public`, `primary` | Selects routed workloads and the principal application URL. | A route exposes a service through a gateway. Reviewer identity must be enforced separately. |
| `workers` | Runs background commands without requiring a public endpoint. | Useful for queue consumers and asynchronous workflows that frontend-only previews miss. |
| `dependsOn` | Drives ordered work and detects invalid dependency graphs. | Break circular startup assumptions in the application. |
| `env`, secret references, resources | Supplies configuration, named secret references and sizing. | Give applications preview-only credentials. Confirm the referenced secret exists where the pod expects it. |
| `dependencies` | Provisions supported PostgreSQL, Redis and RabbitMQ workloads. | Treat these as disposable preview services. Do not promise production durability or external managed-service parity. |
| `migrations`, optional approved SQL | Builds the database baseline for the preview. | A migration failure should be visible before reviewers trust the environment. |
| `smokeTests` | Runs bounded verification jobs after application rollout. | Test a business-critical path in addition to process health. |
| `preview` | TTL, visibility and optional `sleepAfter`. | Connected expiry continues during sleep. Enable idle sleep only with [verified activity signals](docs/lifecycle.md#activity-signals). |

**Default limits in source.** [DefaultLimits](internal/config/limits.go) allows up to eight services and eight workers, 2 CPU and 4 GiB per container, 6 CPU and 12 GiB in total, and 5 GiB PostgreSQL storage. The default permitted TTL interval is one hour to seven days. The configuration default is 48 hours, while the starter produced by `init` asks for four hours. The default service limit is 500m CPU and 512 MiB. A worker gets 250m and 256 MiB. Defaults for migration and smoke timeouts are five and two minutes respectively. The effective tenant policy can be narrower.

[The image catalog](internal/render/catalog.go) contains PostgreSQL 14–17, Redis 6/7 and RabbitMQ 3.12/3.13. Defaults are PostgreSQL 16 with 1 GiB, Redis 7 and RabbitMQ 3.13. These are repository-supported versions. Evaluate their suitability and maintain pinned digests as part of release engineering. A new datastore requires configuration rules, rendering, credentials, readiness, reset semantics, diagnostics and tests together.

### 5.4 How the cluster is built and restored

| Stage | Main implementation | Work and failure boundary |
|---|---|---|
| Guardrails | [guardrails.go](internal/render/guardrails.go), [security.go](internal/render/security.go) | Creates namespace metadata, service account, credentials, quota, limits and network policies. Policies include default deny, same-namespace traffic, DNS, gateway access and configured egress. Actual network behavior depends on the cluster. |
| Dependencies | [dependencies.go](internal/render/dependencies.go) | Creates the selected database, cache and broker resources. Unschedulable pods, unavailable images and unbound volumes can stop the deployment here. |
| Baseline database | [database.go](internal/render/database.go) | Prepares the baseline, runs configured migrations and approved imports, then clones a working database. Keep migration credentials and application credentials separate. |
| Application | [application.go](internal/render/application.go), [env.go](internal/render/env.go) | Builds workloads, service discovery, health probes and HTTPRoutes in dependency order. A ready pod and a reachable, authorized URL are different checks. |
| Smoke | [smoke.go](internal/render/smoke.go) | Runs configured jobs. Internal checks can pass even if customer DNS, gateway authentication or the external browser path is broken. |

[The operation journal](internal/engine/journal.go) and resource ownership checks help serialize work and recover interrupted operations. [Reset](internal/engine/reset.go) quiesces the application, reclones PostgreSQL when present, resets ephemeral cache/broker state, resumes application workloads and runs smoke checks. [Reset jobs](internal/render/reset.go) reuse the baseline without rerunning migrations. Repeating a completed nonce is a no-op. A failed reset should be investigated before submitting another one. Reset does not undo external email, payment calls or third-party mutations. Use sandbox endpoints or block those integrations.

**Data boundary.** [The bundle](internal/bundle/bundle.go) bounds the configuration at 256 KiB. [Rendering context](internal/render/context.go) caps the seed at 768 KiB. [Engine data checks](internal/engine/data.go) require a matching hash, approver, reason and sanitized declaration, with additional restrictions on SQL. [The control store](internal/store/pull_requests.go) tracks expiring attestations by repository, PR, configuration and seed. The engine cannot independently establish whether a person correctly sanitized the content. The current error text explicitly prohibits synthetic seed imports. For the first pilot use migrations without an imported seed, then obtain a documented data decision before enabling imports. Review registry, ConfigMap and backup exposure as well as database access.

### 5.5 Agent behavior and recovery

- **Source selection.** [Agent configuration](internal/agent/config.go) recognizes `cluster`, `configmap`, `file` and `api`. The [chart](charts/heimdall-agent/values.yaml) defaults to `cluster`. Configure `source.type=api` explicitly for a connected workspace. A default install alone will not consume the hosted API.
- **Reconciliation.** The custom resource carries desired state, generation, reset nonce, inputs, expiry and status. Admission validates it. The reconciler uses a finalizer, in-flight operation tracking, backoff and a guard before starting work. [The runner](internal/controller/runner.go) connects that decision to the engine.
- **Operating defaults.** The chart starts with one replica, 30-second source synchronization, four concurrent operations, ten-minute step timeout, five-minute resync and ten-minute maximum backoff. Measure queue and startup delay before changing concurrency. Four operations does not mean four total environments.
- **Orphans.** [The sweeper](internal/sweeper/sweeper.go) checks ownership and desired membership before cleanup. Chart defaults enable it every five minutes with a 30-minute grace period and dry run off. Start a new installation in dry run, verify the candidate list, then enable deletion deliberately. A still-desired environment can outlive its timestamp without becoming an orphan.
- **Credentials.** [The store](internal/store/credentials.go) hashes credentials, uses cluster-scoped enrollment with a ten-minute maximum and issues 15-minute access and 30-day refresh credentials for agents. [The client](internal/controlclient) handles API communication and Kubernetes secret storage. Rehearse refresh, revocation and recovery from a lost secret.
- **Evidence.** [The admission webhook](internal/webhook), [agent access checks](internal/agent/access.go), [chart RBAC](charts/heimdall-agent/templates/rbac.yaml) and [admission policy](charts/heimdall-agent/templates/admission-policy.yaml) should be reviewed as a unit. Test them on the chosen Kubernetes version with the actual identity and network settings.

### 5.6 Control API inventory

The [OpenAPI contract](api/openapi.yaml) defines 25 operations across 21 paths. The table uses shortened ID placeholders. Permissions come from [server handlers](internal/controlapi/server.go), [agent handlers](internal/controlapi/agent.go) and [log handlers](internal/controlapi/logs.go).

| Method and path | Caller | Result |
|---|---|---|
| GET `/healthz`, GET `/readyz` | Monitoring | Process health and dependency readiness. Check both. |
| GET `/v1/environments` | Admin, member, viewer | Paginated environment inventory. |
| POST `/v1/environments` | Admin | Create using an enabled repository, assigned cluster, bounded specification, policy and idempotency key. |
| GET `/v1/environments/{id}` | Workspace roles or scoped agent | Current environment projection. |
| POST `/v1/environments/{id}/actions` | Admin or member | Retry, reset, extend or delete with version and idempotency controls. Reset accepts a declared scenario and optional replay generation. |
| GET `/v1/environments/{id}/runs` | Viewer, member or admin | Read the current plan and 25 recent runs or one exact generation. |
| GET `/v1/environments/{id}/events` | Workspace roles | Paged event history. |
| GET `/v1/environments/{id}/timeline` | Workspace roles | Server-sent events with heartbeat and bounded stream lifetime. Clients should reconnect from their cursor. |
| GET / PUT `/v1/policy` | Workspace roles and agent read, admin writes | Inspect or replace validated tenant policy. |
| GET / POST `/v1/clusters` | Workspace roles read, admin creates | Cluster inventory and registration record. |
| POST / DELETE `/v1/clusters/{id}/enrollment` | Admin | Issue enrollment or revoke cluster credentials. |
| POST `/v1/agent/register`, POST `/v1/agent/refresh` | Enrollment or refresh credential | Obtain or rotate agent credentials. |
| POST `/v1/agent/heartbeat` | Agent | Report connectivity. |
| GET `/v1/agent/desired` | Agent | Pull scoped desired state and policy. |
| POST `/v1/agent/environments/{id}/status` | Agent | Report generation-bound runtime observations. |
| POST `/v1/environments/{id}/logs` | Admin or member | Request an on-demand tail for a workload. |
| GET `/v1/log-requests/{id}` | Admin or member | Poll for the short-lived result. |
| GET `/v1/agent/log-requests` | Agent | Retrieve pending work for the cluster. |
| POST `/v1/agent/log-requests/{id}` | Agent | Complete a request with bounded evidence. |
| POST `/v1/github/webhooks` | Signed GitHub delivery | Verify and enqueue when this ingress is configured. |
| POST `/v1/github/builds` | GitHub Actions OIDC | Validate the build and record the accepted deployment. |

**Concurrency model.** [The environment store](internal/store/environments.go) uses three distinct counters. Version protects a user's read-modify-write action. Generation distinguishes deployment intent and prevents a late observation from superseding newer work. The reset nonce identifies a specific data reset. In the control store, retry increments generation, reset increments both generation and nonce, delete increments generation and changes desired state, and extension changes expiry without a fresh deployment. The local reset path can operate within the same generation. On a version conflict, reread the latest state and ask the user to reconsider the action.

**Runtime phases.** [The transition guard](internal/domain/transition.go) recognizes Pending, Queued, Provisioning, Ready, Degraded, Failed, Resetting, Destroying and Destroyed. A build can still be pending while a previous projection exists. The stored build state is separate from the phase, and the public environment mapping does not expose every internal store field. Surface the requested SHA and deployed SHA together in the dashboard.

**Durability.** [SQL migrations](db/migrations/00001_control_plane.sql) define tenancy, clusters, repositories, PRs, environments, deployments, events, diagnoses, smoke records, quotas, usage samples, audit, credentials, idempotency keys, deliveries, outbox, build receipts and data attestations. Tenant isolation uses row-level policies and the application checks the database role. Use distinct migration and runtime identities. A usage table alone does not establish working cost allocation.

**Logs and diagnostics.** [Log broker](internal/controlapi/logbroker.go) separates transient tails from durable events. The API defaults to a two-minute request lifetime. Non-local startup checks that Redis persistence is disabled and verifiable. The dashboard requests at most 100 lines. A viewer cannot request these logs. Audit access, minimize raw application logging and test redaction with representative cases.

[Diagnosis codes](internal/diagnose/codes.go) cover configuration, policy, stale generation, quota, capacity, image pull, database reachability, migration, seed, memory exhaustion, container crash, health check, missing endpoints, smoke failure and an unclassified fallback. [Collection](internal/diagnose/collect.go) and [rule evaluation](internal/diagnose/rules.go) turn snapshots into ranked evidence and suggestions. This is deterministic diagnosis. A code suggests where to investigate and does not guarantee a unique cause.


## 6. User journeys

### 6.1 A prospect evaluating the product

Open the landing page and go to `/dashboard`. The dashboard initializes a sample workspace. Search for an environment, inspect a failed stage, read the diagnosis, open logs and simulate an action. The setup guide saves checkmarks in browser storage. The launch demo walks through six illustrative scenes. [Dashboard data](web/src/dashboard/data.ts) supplies sample objects, logs and simulated transitions. The sample hourly cost is illustrative. A completed checklist means someone checked the items, not that a cluster responded.

For a connected workspace, choose **Connect your workspace** and supply an operator-issued dashboard token. The API client keeps it in memory and calls same-origin `/v1` routes. It follows pages, loads clusters and environments, refreshes visible views every 15 seconds and requests event history and log tails on demand. Disconnect returns to sample mode. A production host must serve deep links and proxy the API. [Vite's proxy](web/vite.config.ts) is development configuration.

### 6.2 A platform engineer onboarding a repository

1. Identify the owner, cluster, GitHub installation, repository ID, approved registry prefix and review network. Establish which services can safely run without external production dependencies.
2. Agree the tenant policy and quota. Use the [operator provision example](config/operator-provision.example.json) as a structure only. Replace sample identities and registry values. The example expresses Go durations as numeric nanoseconds, an onboarding hazard worth removing.
3. Register the cluster, issue enrollment, install the agent in API mode and confirm a heartbeat and a successful desired-state pull. Test connectivity to the customer registry separately.
4. Register the repository using the [repository example](config/operator-repository.example.json). Replace the zero SHA and example account values. Match the exact workflow reference in the caller, operator record and cloud role trust.
5. Review `heimdall.yaml`, workflow files and Dockerfiles through the default branch. Begin with one service. Add dependencies and workers after the simple deployment passes.
6. Run an internal PR through ready, authorized review, reset, new push and closure. Hand over only when the customer can repeat it with their own identities.

### 6.3 A developer's normal day

Open a same-repository PR. Watch the Actions build and Heimdall check. If configuration is refused, run strict validation and compare against the reviewed baseline. If the first deployment lacks a baseline, an authorized reviewer can approve the exact current SHA. If a callback was rejected before approval, rerun the build after approval. A new push requires checking the new head.

When ready, share the link inside the access boundary. If deployment fails, use the inspector to identify the stage before reading logs. A failed migration needs a code or input correction. A transient pull outage may justify retrying an already accepted build. A retry action cannot manufacture a missing image or replace a failed CI workflow.

| GitHub comment | When to use it | Expected result |
|---|---|---|
| `/heimdall approve <full-current-head-sha>` | First configuration without a baseline | Records commit-specific approval after checking current permission and PR state. |
| `/heimdall retry` | A deployable build encountered a recoverable runtime problem | Requests another deployment generation. |
| `/heimdall reset` | QA wants the same baseline again | Discards preview changes and repeats the verification path. |
| `/heimdall scenario NAME` | QA needs a reviewed recipe on the current PR head | Resets the preview, runs declared preparation and verification and records a shareable result. |
| `/heimdall extend 2h` | The review needs more time | Adds time to the existing expiry subject to policy. |
| `/heimdall delete` | The preview is no longer required | Requests cleanup. Verify completion and residual storage. |

[The command handler](internal/orchestrator/service.go) fetches the current comment and GitHub permission. It requires write, maintain or admin access for these commands, checks the open PR and rejects forks. Dashboard membership and GitHub repository permission are separate. A reviewer should not need cluster administration to give feedback.

### 6.4 QA and product review using ShopFlow

[ShopFlow](examples/shopflow/heimdall.yaml) models a storefront on port 3000, an API on 8080, a notifications worker, PostgreSQL 16 with 2 GiB, Redis and RabbitMQ. The API and worker share the API build context. The example includes a migration, API and storefront smoke checks, 48-hour TTL, four-hour sleep intent and private visibility.

A meaningful demonstration would use two PRs at once.

1. Create previews A and B. Check the commit and distinct URLs for both.
2. In A, list products and place an order. [The API](examples/shopflow/api/src/server.js) implements health, product listing, order listing and order creation. Check the [worker](examples/shopflow/api/src/worker.js) for the asynchronous processing result.
3. Confirm B has no order from A. Record what B contained before the test so the assertion is meaningful.
4. Reset A. Check the expected database baseline, cache and broker behavior. Confirm both smoke jobs complete and B is unchanged.
5. Push another commit to A and verify the status belongs to the new SHA. Close both PRs and verify both routes, namespaces and associated storage are gone or retained only under an explicit policy.

The supplied smoke commands check health and storefront reachability. The order, separation and reset assertions above are proposed acceptance checks. They demonstrate why this product is useful beyond a static preview.

### 6.5 When something fails

| Symptom | First evidence | Appropriate response |
|---|---|---|
| No activity after PR creation | App installation and event selection, signed ingress, queue age, worker and repository registration | Determine whether delivery, mapping or policy stopped progress. Avoid repeated pushes as a diagnostic. |
| Build succeeded but preview remains pending | Callback response, workflow SHA, audience, registry prefix, approval and current head | Correct the trust or input mismatch and rerun the appropriate build. |
| Agent appears connected, no deployment | Source mode, snapshot revision, policy, bundle read, preparation failures and admission events | Confirm the same tenant and cluster are selected throughout. |
| Pods never become ready | Quota, scheduling events, image pull, storage and health probes | Fix the first failing prerequisite and retry only when corrected. |
| Internal smoke passes, browser fails | DNS, certificate, gateway attachment, access policy and external path | Verify from an authorized reviewer's network. Do not widen access merely to make a demo pass. |
| Action reports a conflict | Current version, pending action and generation | Refresh, compare what changed and submit a new decision only if still relevant. |
| Log request denied or expired | Role, agent heartbeat, ephemeral Redis and request time | Respect viewer permissions. Request a fresh short tail if authorized. |
| Delete remains in progress | Desired state, finalizer, agent connectivity, storage reclaim and controller journal | Restore the reconciliation path, then verify ownership before any administrative recovery. |

## 7. Target customers and tailoring

### 7.1 Who should be approached first

**Primary hypothesis.** Approach B2B SaaS engineering teams with approximately 10–80 engineers, a platform owner, an existing non-production Kubernetes cluster, GitHub Actions, an AWS registry and a web/API/database stack. The team size is a prospecting filter to test. Shared staging conflicts, repeated database resets and time lost waiting for QA are stronger buying signals.

| Segment | Pain and fit | Tailoring and proof |
|---|---|---|
| SaaS teams shipping schema and API changes | Strong first fit. A shared migration can invalidate another branch's test. | Provide a PostgreSQL starter, migration review, reset and two simultaneous PRs. Show that one branch's schema and orders never appear in the other. |
| E-commerce and workflow products | Strong technical fit with background jobs. Real customer and payment data raise operational requirements. | Use ShopFlow as the walkthrough. Provide sandbox integrations, blocked real notifications and order-to-worker assertions. |
| Internal developer platforms | Good fit when engineers already operate clusters and want a standard PR contract. | Lead with the CRD, Helm, API and ownership model. Supply a reference install, upgrade procedure, policy templates and capacity reporting. |
| QA-heavy teams and agencies | Useful when reviewers need stable links and repeatable state across clients. | Prioritize reviewer invitations, expiry controls, client isolation and a read-only summary. Defer external sharing until access enforcement exists. |
| Regulated or highly restricted teams | Potential later customer with a high proof burden. | Start with customer-controlled infrastructure, data mapping, identity integration, exportable audit and retention controls. Avoid compliance claims without independent evidence. |
| Small teams without Kubernetes, static sites, fork-heavy projects | Weak initial fit given infrastructure cost and the fork restriction. | Offer a demo or validation tools. Do not ask them to operate a cluster solely to evaluate a landing page. |

### 7.2 Tailor by person and job

| Person | Question to answer | Product change to prioritize | Success signal |
|---|---|---|---|
| VP Engineering or CTO | Will it reduce review wait without adding an operations burden? | Show baseline versus pilot review delay, operator effort and measured cost. | Faster first useful review with acceptable support demand. |
| Platform lead | Can I control where workloads run and remove them reliably? | Installation preflight, scoped roles, dry-run cleanup report, quota and upgrade guide. | Second repository onboarded without product-team intervention. |
| Developer | Is my latest commit ready, and what failed? | Show requested/deployed SHAs, actionable PR checks and a one-click path to the failed stage. | Fewer reruns without a diagnosis and fewer requests for platform help. |
| QA engineer | Can I reproduce the same scenario safely? | Named test instructions, reset history and a visible baseline identifier. | Repeat scenario twice with identical initial state. |
| Product manager or designer | Can I try the change without learning Kubernetes? | Authorized direct link, human-readable readiness and feedback link to GitHub. | Review completed without a CLI or dashboard administration. |
| Security reviewer | Where do code, logs, secrets and data go? | Provide a data-flow diagram, access matrix, retention settings and evidence of isolation. | Approval of a narrowly scoped pilot with documented residual risks. |
| Finance or infrastructure owner | How much do abandoned previews cost? | Environment-hours by repository, allocation method, budget alerts and cleanup exceptions. | Can reconcile usage to measured infrastructure spend. |

### 7.3 Package configuration around real use cases

- **Starter profile.** One HTTP service, no import, short review window, one health check and small concurrency. Deliver a verified caller workflow and a minimal Dockerfile checklist. Start here even for a larger customer.
- **Stateful profile.** Add PostgreSQL and migration jobs, a baseline reset test and an approved data procedure. Require the customer to state what must survive a reset. External systems require a separate plan.
- **Asynchronous profile.** Add Redis, RabbitMQ and a worker. Verify the outcome of one asynchronous business task. Stop outbound side effects using sandbox endpoints and appropriate network policy.
- **Platform profile.** Offer CRD-led or API-led installation, image mirrors, storage class, scheduling and resource settings, an upgrade matrix and a customer-owned operational runbook.

Implement these as versioned examples and policy presets using the same engine. Avoid separate customer-specific code branches. Where a request introduces a new dependency, require an owner for its image lifecycle, readiness, reset, troubleshooting and removal.

### 7.4 Find out if customers will pay

Recruit three design partners with an active shared-staging problem. Ask each to show the last two blocked reviews, name who fixed the problem, estimate elapsed time and identify the budget owner. Record the existing median time to a testable change and the number of manual resets before installing anything.

Offer a fixed-scope assisted trial for one repository. Start with a setup session, then let the customer run reviews independently. Ask for a buying decision after showing agreed metrics. Test a workspace fee with included concurrent previews and a separate support tier. The customer pays for its own cluster in this proposed model. Avoid charging per viewer during discovery because broad participation is the benefit being tested. The repository does not implement subscription enforcement, invoices or a validated price model.

Test the message “Give each pull request its own working application and resettable database on your Kubernetes cluster.” Follow with a two-PR demo. Do not advertise instant startup, automatic idle savings, unrestricted external review or an uptime guarantee until measured.


### 7.5 Competitive decisions

The decision we want to win is a platform team choosing how to review changes that touch the database, queue and user interface together. For each alternative below, the first column links to vendor or project documentation. The adoption and benchmark columns are proposals for Heimdall. No competitor was deployed for this assessment. A feature omitted from a vendor page is **unknown**.

| Alternative and documented capability | What to adopt | Where to compete and how to demonstrate it |
|---|---|---|
| **Signadot** supports [forked workloads](https://www.signadot.com/docs/reference/sandboxes/spec), [isolated database branches](https://www.signadot.com/docs/guides/set-up-data-isolation), [test jobs](https://www.signadot.com/docs/reference/jobs/environment-variables) and [MCP](https://www.signadot.com/docs/integrations/mcp). | Associate test executions with a specific deployment. Make results available to tools. | Run a schema change and asynchronous order side by side with an unchanged PR. Measure configuration changes needed for isolation, correctness and time to reproduce. Shared infrastructure may win on cost for many unchanged services. |
| **mirrord** runs [selected changes in shared staging and wakes idle previews on traffic](https://metalbear.com/mirrord/preview-environments/). | Make idle cost visible and show progress during wake-up. | Try a destructive migration in a disposable database and verify isolation through the background worker. Measure idle spend including retained volumes. Avoid blanket speed claims against a shared baseline. |
| **Okteto** documents [namespace previews, tests and manual sleep/wake controls](https://www.okteto.com/docs/previews). | Offer simple lifecycle actions alongside the PR, as well as in the environment list. | Measure how quickly a QA user can reset, repeat a scenario and identify the exact code and data used without platform help. |
| **Qovery** describes [cloning a reference environment in customer infrastructure and automating setup through an agent skill](https://www.qovery.com/learn/preview-environments). | Offer reusable profiles with verified prerequisites and cleanup. | Have the same operator onboard a second repository. Compare elapsed time, platform interventions, resources created and the completeness of removal. |
| **Bunnyshell** [derives components from Compose input](https://documentation.bunnyshell.com/docs/quickstart-dockercompose-define-the-environment). | Generate a reviewable draft from existing services. Report unsupported fields and configuration choices. | Give both tools one Compose app with a worker and volumes. Compare manual edits and any semantic changes hidden by conversion. |
| **Northflank** supports [preview blueprints, PR or branch triggers, scheduling and preview testing](https://northflank.com/docs/v1/application/release/set-up-preview-blueprints). | Provide a trial run before enabling triggers, team templates and schedules. | Compare resource-hours for identical review windows. Track whether an engineer can explain each active environment, its owner and its eventual cleanup from the PR. |
| **Shipyard** documents [Compose services and volumes](https://docs.shipyard.build/docker-compose) and [snapshot revert and loading from sibling environments](https://docs.shipyard.build/volume-management). | Make restore a first-class QA operation with explicit scope and provenance. | Test a reproducible order failure before and after a fix. Record database state restored, cache/queue changes, compatibility checks and which evidence survives. Snapshot availability alone cannot establish an advantage. |
| **Argo CD ApplicationSet** can [discover PRs, filter them and respond to webhooks](https://argo-cd.readthedocs.io/en/stable/operator-manual/applicationset/Generators-Pull-Request/). | Support label-based activation and respect existing GitOps workflows. | Treat the customer's actual automation as the baseline. Include setup, migration handling, data reset, incident recovery, maintenance hours and teardown. Existing GitOps teams may already have excellent tooling. |
| **Vercel** offers [in-context comments](https://vercel.com/docs/comments) and [shareable links](https://vercel.com/docs/deployment-protection/methods-to-bypass-deployment-protection/sharable-links). | Let a reviewer open a protected page and return feedback linked to the deployed SHA. | Test on desktop and mobile with non-engineers. Measure successful opens, login steps and whether a developer can reproduce the report after another push. |
| **Render** can [create preview datastores and run an initial setup command](https://render.com/docs/preview-environments). | Distinguish first-deploy setup, subsequent migrations and an explicit reset. | Demonstrate repeat testing in one environment, with proof of which migration set ran and what was cleared. Database presence is already available elsewhere. |
| **Railway** documents [PR environments and a focused mode for affected services](https://docs.railway.com/environments). | Reuse unchanged image artifacts and avoid unnecessary work when safe. | Measure a single frontend change and a cross-service migration separately. Keep the independent runtime for the stateful case. Do not force a large cluster setup on a small frontend team. |

### 7.6 Which features should lead the product?

| Customer decision | Basic expectation | Potential reason to choose Heimdall | Evidence needed before making the claim |
|---|---|---|---|
| Can I trust the link? | Protected access, correct head, clear failure state | A PR explicitly distinguishes requested, running and verified revisions, even during a failed update. | Push twice during provisioning. An old successful check never implies that the new SHA passed. |
| Can QA repeat the failure? | Database initialization and a reset control | A documented reset across PostgreSQL, Redis and RabbitMQ, followed by the same versioned test and its evidence. | Two PRs, an order, queued work, cached data, reset, replay and independent assertions on the second PR. |
| Will a migration work on existing state? | Migrations pass on an empty database | A reviewed default-branch baseline supports an upgrade test alongside a clean install. | A fixture where fresh install passes and upgrading fails. The report must distinguish both paths. |
| Can a developer fix this without waiting for operations? | Deployment logs and status | A stable diagnosis mapped to the exact stage, affected service, next action and verification result. | Blind troubleshooting exercise using identical failures and time to correct diagnosis. |
| Can an automated contributor help without approving itself? | Structured results and bounded automation | Humans and automation consume the same generation-bound report with distinct permissions. | An agent can read assigned results, cannot approve its own config and cannot alter a prior report. |
| Can we afford to run it? | Expiry and idle controls | Cost per successful independent review and a record of all residual resources. | Compare the same PR mix with the team's current approach, including unused previews and platform labor. |

**Important qualification.** [Heimdall's current reset](internal/engine/reset.go) re-creates Redis and RabbitMQ from empty ephemeral storage and reclones the working PostgreSQL database. That is a useful clean start. It cannot reproduce an arbitrary in-flight message, a cache entry or an external payment. Named scenarios should deliberately regenerate relevant state. A database-only snapshot must be labelled accordingly.

### 7.7 How to establish a credible competitive win

1. **Select realistic comparators.** Use the partner's shared staging or Argo automation as the mandatory baseline. Add one full-environment platform such as Shipyard or Render and one selective-runtime option such as Signadot or mirrord when the partner can evaluate them. Choose Vercel as a usability reference for the review experience.
2. **Freeze the workload.** Use the same ShopFlow commit, equivalent CPU/memory and storage tiers where configurable, one test dataset, the same smoke checks, region, reviewer tasks and concurrency. Document any vendor-managed differences. Record setup time separately. Let each product use its normal recommended workflow.
3. **Run three cases.** A web-only edit tests quick iteration. A migration plus queued order tests cross-service correctness. A broken migration followed by a fix tests failure diagnosis and repeatability. Include abandoned PRs in the cost sample. Use dedicated test resources only.
4. **Measure before interpreting.** Record cold and warm build time, time to first authorized page, time to correct diagnosis, time to repeat the failure, time to verdict, retries, operator minutes, reset success, residual data and cost. Alternate the tool order across reviewers. Retain failures and show sample size, median and p95. For small samples disclose the individual observations.
5. **Apply correctness gates first.** A run with the wrong SHA, unintended access, unexplained state leakage or an unaccounted resource fails acceptance. Mark unavailable comparisons as untested. For teams with independently verified correct workflows, aim for at least 30% shorter median time to a review verdict at a cost the team accepts. Report if the result is slower or more expensive.
6. **Limit sales claims.** Publish a reproducible case study with the exact versions, workload, observation window and limitations. Only assert superiority for an observed dimension and workload. Recheck prior results after significant product changes.

| Trial record to fill in | Current customer setup | Heimdall | Competing product |
|---|---|---|---|
| Product configuration, release, owner and sample size | Pending | Pending | Pending |
| Correct SHA, authorized access and isolation trials passed / attempted | Pending | Pending | Pending |
| Median and p95 authorized ready time, cold and warm | Pending | Pending | Pending |
| Median time to reproduce and to review verdict | Pending | Pending | Pending |
| Successful resets / attempts and cleanup exceptions | Pending | Pending | Pending |
| Cost per verified review and operator minutes per repository | Pending | Pending | Pending |
| Decision and evidence links | Pending | Pending | Pending |

Use a verified review to mean a recorded human verdict or an explicitly designated required test outcome tied to the serving generation. Report the two groups separately. An authenticated visit alone measures interest.



## 8. Release blockers and enhancements

### 8.1 Findings that change the launch decision

| Priority and owner | Evidence and consequence | Recommended change and acceptance test |
|---|---|---|
| Before a customer workflow — release engineer | [The reusable workflow](.github/workflows/heimdall-preview.yml) now reads `trusted/go.mod`, builds the CLI in `trusted` and invokes `trusted/scripts/ci-preview.py`. [Main CI](.github/workflows/ci.yml) checks these paths. | Verify the exact checked-out SHA, run the workflow from a second repository and verify the resulting image and bundle digests against a scenario run. An older pinned commit retains its own layout. |
| Before release — maintainer | The project move is incomplete in Git. An artifact made from HEAD and one made from this directory can differ. | Review the move, include all intended files and exclude credentials and generated outputs. Build from a new clone of the proposed release and publish its SHA, digests and checksums. |
| Before external access — platform and identity | [Namespace annotations](internal/render/guardrails.go) store visibility, and [configuration](internal/config/validate.go) constrains it. An HTTPRoute and a hard-to-guess suffix do not authenticate reviewers. | Keep the pilot behind existing access controls. Implement identity-aware routing tied to repository and organization membership. Test allowed, unrelated, revoked and unauthenticated reviewers on every routed service, including APIs and direct links. |
| Before unattended use — backend | The [lifecycle worker](internal/store/lifecycle.go) reconciles expiry in PostgreSQL. [Power changes](internal/engine/power.go) keep managed data online. | Rehearse an outage in the target cluster. Verify one cleanup, no residual resources, correct idle signals and accounting through the final acknowledgment. |
| Before accepting sensitive workloads — platform | Policy permits named secret references, approved SQL can pass through an OCI bundle and a ConfigMap, and tails can contain application data. | Inventory every storage location and identity. Start with no customer imports or production credentials. Prove approved secret provisioning, rotation, log redaction and disposal on the real stack. |
| Before a repeatable pilot — infrastructure | [Compose](deploy/local) is local. [Registry templates](infra/registry) and [webhook stack](infra/webhook) cover parts of AWS. The chart installs the agent. | Provide versioned deployment automation for database, ephemeral broker, queues, runtime, network, DNS, TLS, backups, dashboards and agent. A second operator must recreate staging unaided. |
| Before relying on CI — engineering | CI now includes OpenAPI drift checks, agent and control image builds, store and API integration tests, the dashboard build and Playwright suite, and `make e2e-control` alongside the existing engine checks. | Verify hosted results for the release candidate. Run the remaining LocalStack FIFO integration coverage with `make test-integration` and rehearse the trusted workflow separately from untrusted PR jobs. |
| Before scaling teams — product and backend | Dashboard access requires a bearer token and onboarding checks are local. The example operator records contain placeholders. | Deliver sign-in, workspace selection, invitations, revocation, verified setup status and role-specific controls. Show a successful heartbeat, registry pull and first PR before marking setup complete. |
| Before cost promises — product and platform | [Capacity](internal/store/environments.go) checks active desired environment count. Configuration limits and namespace quotas bound individual previews. Quota columns alone do not prove aggregate resource enforcement. Live cost is blank in the dashboard. | Reconcile measured requests, actual use and storage with tenant limits. Include terminating resources until released. Show estimate scope and freshness. Test simultaneous creation at the limit. |
| Before availability claims — operations | [Trace initialization](internal/tracecontext/context.go) creates identities without an exporter. Health checks do not show the entire PR path. | Export traces and service metrics, alert on stalled stages and run a periodic end-to-end canary. Restore a database backup into staging and reconcile the resulting cluster state. |

### 8.2 What the improvement plan changes after checking the code

The supplied plan raised seven launch conditions. The following checklist reconciles those suggestions with the working tree. These are proposed exit conditions for an unattended release. The team can rehearse inside a restricted test environment while work is in progress.

| ID | Current evidence | Change and release evidence required |
|---|---|---|
| G1 · Reproducibility | The build workflow uses the root module and verifies its trusted checkout. Hosted consumer acceptance is pending. | A separate consumer repository uses the pinned release and completes the callback and deployment from a fresh checkout. Archive the run ID and digests. |
| G2 · Reviewer access | Configured visibility reaches namespace metadata. An independent access check for all preview routes is missing from the traced flow. | Demonstrate authenticated access, denial after revocation and coverage of web, API and secondary hosts. Test the failure of the identity service. |
| G3 · Expiry | [Orphan cleanup](internal/sweeper/sweeper.go) skips still-desired namespaces. An expiry timestamp cannot retire a still-desired preview by itself. | Restart the scheduler, race extension with expiry and disconnect the agent. Reconcile late acknowledgments and account for every route and volume. |
| G4 · Workflow identity compatibility | [The verifier](internal/githubapp/oidc.go) compares two name-based subject strings. It also checks repository ID, workflow, run and PR. [The cloud role](infra/registry/preview-role.yaml) expects a name-based custom subject. | Support the exact scoped subject for the registered repository in both layers. Exercise legacy, immutable, renamed and transferred repositories and retain the negative tests for wrong identity, workflow and run. |
| G5 · Independent approval | [IssueComment](internal/githubapp/resources.go) exposes account type. [The command path](internal/orchestrator/service.go) checks permission and SHA, and [the store](internal/store/pull_requests.go) checks PR state. I found no explicit independent-human or author exclusion in that flow. | Require an authorized human independent of the author for first-config approval. Record stable actor identity, head, time and policy. Reject automated, self, revoked and stale approvals. Test delegated automation separately. |
| G6 · Test coverage | The default checks in section 11 and the [CI workflow](.github/workflows/ci.yml) cover different paths. | Retain job links and skipped-test reasons. Complete section 8.1 verification, including live acceptance with disposable test infrastructure. |
| G7 · Supported dependencies | [The config defaults](internal/config/defaults.go) select RabbitMQ 3.13 and allow PostgreSQL 14. [The image catalog](internal/render/catalog.go) pins the corresponding images. | Add and validate a community-supported broker line, refresh current image pins and flag end-of-support choices. Exercise migration, startup, worker behavior and reset before changing defaults. Require explicit ownership of legacy exceptions. |

**Why G4 matters.** [GitHub’s OIDC reference](https://docs.github.com/en/actions/reference/security/oidc) documents ID-bearing subjects for newly created repositories after 15 July 2026, certain renames and transfers, and opt-ins. The IDs can also be present when the subject template includes the repository segment. A separate numeric repository claim does not make the current string comparison compatible. The code indicates a compatibility risk. A real delivery failure was not observed in this review. Verify the configured GitHub product and repository format, and preserve the trusted workflow restriction.

**Why G7 matters.** [PostgreSQL’s version policy](https://www.postgresql.org/support/versioning/) lists the PostgreSQL 14 final release on 12 November 2026. [RabbitMQ’s support schedule](https://www.rabbitmq.com/contact?tab=support-timelines) lists the end of 3.13 community support on 30 September 2024. Commercial coverage is a separate customer-specific question. Version availability in YAML and upstream maintenance are distinct facts.

**Other corrections.** RuntimeClass selection already exists in [the renderer](internal/render/security.go) and [chart values](charts/heimdall-agent/values.yaml). Validate a supported runtime with the customer. JSON output already exists on several CLI paths. The dashboard already offers actions and the GitHub integration already updates a status comment. Improve those flows in place. Distinguish the existing Kubernetes agent from a proposed coding-agent interface. Neither a paid tier nor a particular protocol revision is assumed here.

### 8.3 Product changes in implementation order

#### A. Make the PR the everyday review surface

Extend [Presentation](internal/orchestrator/outbox.go), [status reporting](internal/agent/reporter.go), [the public projection](internal/controlapi/server.go) and [dashboard data](web/src/dashboard/data.ts) together. Track the requested head, last runtime-confirmed revision, serving generation, latest successful verification and timestamp. When the agent cannot establish what is serving, show **unknown**. If an older generation remains available, identify it as previous. Never describe it as the current review.

Proposed status while a new build is pending, with illustrative values only.

```text
Heimdall · PR 42 · Building revision b83d27a
Requested b83d27a    Last confirmed serving 91ade02
Current review unavailable until the new deployment passes
Previous checks 2/2 on 91ade02    Expires in 3h 20m
View progress · Previous deployment · Request more time
```

When the deployment becomes reviewable, show **Open preview**, the matching SHA, verified checks, expiry and review page. On failure, show the code, failed stage and next action. Link to authorized, on-demand logs. Avoid copying log tails into a durable PR thread. Preserve the existing status comment and per-commit checks. Send optional chat alerts only on meaningful transitions, with user opt-in and deduplication.

#### B. Authenticate the review and measure actual use

Prefer a supported customer gateway authorization mechanism for the first pilot. Introduce a dedicated in-cluster access service, tentatively called `heimdall-gate`, only if the selected gateway cannot meet the review, revocation or wake requirements. A dedicated service adds capacity, upgrade and availability responsibilities.

- Use central sign-in and a repository permission decision bound to tenant, preview and intended service. Keep management credentials away from the preview application. Verify expiry and revocation on the full reviewer journey.
- Prefer one preview origin with path-based API routing when the application supports it. For separate hosts, design and test authorization for each host, including browser cross-origin behavior. Avoid a wildcard login cookie shared across untrusted previews.
- Offer an authorized review page with the commit, relevant changes, test evidence, reset permission and feedback linked to the PR. A mobile QR code should encode the same protected URL. External sharing remains off by default pending scoped grants, expiry, revocation and audit.
- Record minimal visit events with an environment ID, generation, time and coarse reviewer category. Exclude health probes and automated checks from human adoption metrics. Agree on notice, retention and access with the partner. Avoid storing request bodies, raw URLs containing secrets or a named visitor list in public comments.

#### C. Create only useful environments

The current [webhook decoder](internal/githubapp/webhook.go) handles opened, synchronized, reopened and closed PRs plus selected comment events. [The generated caller](internal/cli/integration.go) has its own trigger list. A label feature therefore requires coordinated changes across GitHub events, trusted build eligibility, desired state and callback authorization.

| Proposed mode | When to create | Required edge case |
|---|---|---|
| Eager | Every eligible same-repo PR | Skip drafts or automation according to reviewed policy and re-evaluate when ready for review. |
| Label | When an authorized user adds the configured label | Adding a label after the last push must start the correct build. Define whether removing it cancels or deletes. |
| Command | On an authorized request such as proposed `/heimdall up` | Repeating the request does not allocate a duplicate. Preserve head and actor attribution. |
| First visit | After an authorized reviewer asks to open a prepared build | Do not allocate on link unfurl, bot crawl or unauthorized traffic. Measure the wait before committing to this mode. |

Start with eager and label. Enforce capacity and trust before admitting work. A trigger must never permit an otherwise ineligible PR. Keep close handling independent of the creation policy.

#### D. Separate expiry from sleep

1. **Expiry first.** A control worker locks and rereads the environment, checks current version and expiry, records ordinary destroy intent and audits the decision. Use idempotency and retry until the cluster reports cleanup. Alert on overdue work even when the agent is unavailable.
2. **Offline policy.** A disconnected cluster cannot observe an extension immediately. For the pilot, expire access and alert while preserving the authoritative control decision. If customers require autonomous removal, design a versioned lease with explicit offline grace, clock-skew tolerance and reconciliation before enabling destructive action. Rehearse a valid extension during disconnection.
3. **Verify idle sleep.** Confirm the operator's activity windows cover user requests, open connections, running work and queued items. Manual wake restores application workloads without running setup again. Review retained dependency and storage charges in [Usage & budget](docs/lifecycle.md#usage-accounting).
4. **P12 follow-up for wake on authorized activity.** Coalesce simultaneous requests into one wake, show progress, recheck readiness and avoid automatically replaying a mutating request. A wake never changes expiry. Evaluate automatic sleep after 60 idle minutes as an experiment. Defer fine-grained resource resizing until traces show savings justify the complexity.

#### E. Make onboarding verifiable

Build a read-only `heimdall doctor` preflight that reports each prerequisite as passed, failed or untested, with an owner and next step. Start with workflow pin, policy, cluster identity, heartbeat, gateway, DNS, TLS, storage and registry access. Use a separate explicit rehearsal for checks that require creating resources. Accept human-readable operator durations with backward-compatible parsing and tests.

A proposed `init --from-compose` should map obvious services, Dockerfiles, ports and dependencies into a draft. List unresolved volumes, external networks, privileged settings, unsupported dependencies and secret references. Never import live secret values. Preserve the original file, validate the draft and require review before committing. Add Helm or raw manifest conversion only after repeated requests.

#### F. Turn state into repeatable verification

| Capability | First implementation | Completion test |
|---|---|---|
| Upgrade rehearsal | Produce a reviewed default-branch baseline scoped to customer, repository, engine/version, migration history, extensions and approved data digest. Restore inside the customer boundary. | Verify a clean install and upgrade independently. If history diverges, fail clearly or fall back to a clean build with the upgrade check marked untested. |
| Faster preparation | Measure migration time before caching. Start with a protected, expiring customer-owned artifact. Recheck authorization, integrity and data approval on reuse. | Compare cold and warm runs. A changed seed, revoked approval or changed migration invalidates reuse. Never reuse across tenants. |
| Named scenarios | Version deterministic setup instructions for a business case such as an order with a coupon. Apply the same review and data rules as other executable inputs. | Two reviewers start from the same documented state, perform the same action and get the same expected result. |
| On-demand tests | Allow approved, digest-pinned jobs with resource, time and output limits. Start with one business-path suite. | Return run ID, generation, result, duration and bounded evidence. Superseded results remain historical. |
| Snapshots | Start with database-only snapshots under customer control. Specify compatibility, access, retention, deletion and data provenance. | Reproduce a known issue and confirm its fix in a compatible revision. An incompatible or expired restore is refused. |
| Verification report | Bind the result to immutable code, images, baseline, reset history, checks and omissions. | A reviewer can distinguish a fresh result, a stale result and a check that never ran. |

**Report contract, proposed.** One immutable record per verification attempt, with links from the GitHub check and review page. Retain a superseded record as history. Invalidate the current verdict on a new deployment, reset or scenario change until relevant tests run again.

```json
{
  "environment": "example-pr-42",
  "generation": 7,
  "requestedCommit": "<full SHA>",
  "servingCommit": "<full SHA>",
  "images": {"api": "<immutable digest>"},
  "baseline": "<approved identifier>",
  "resetNonce": 2,
  "scenario": "checkout-with-coupon@3",
  "checks": {"smoke": "passed", "upgrade": "failed", "browser": "not_run"},
  "verdict": "failed",
  "evidence": ["<authorized run reference>"]
}
```

This is a design example. No such endpoint or scenario syntax is promised in the current release.

#### G. Give coding agents a bounded role

Expose the same typed report and permissions through the API, CLI and, if pilots need it, an MCP adapter. Start with scoped read access to status, readiness, diagnosis and reports. Treat application output as untrusted data. Add limited test execution only after audit, quotas, cancellation and per-repository permissions work. A later reset permission must be explicitly delegated for the relevant environment. Keep approvals, policy changes, imports, share grants and administrative cleanup with authorized humans. An account type alone cannot prove human participation when credentials are delegated.

#### H. Keep the deployment model manageable

Publish one supported gateway, certificate, DNS, storage and cluster reference combination first. Keep SQS for the initial connected path. Consider a PostgreSQL queue only if the burden of AWS onboarding consistently blocks adoption. Require equivalent delivery ordering, deduplication, leases, retries, replay and operational visibility. Keep new configuration behind a reviewed schema change and compatibility tests. Older strict parsers can reject unknown keys. Avoid publishing proposed fields in working starter files.



### 8.4 One delivery plan and decision sequence

This schedule reconciles the original 12-week pilot outline and the improvement plan's 30-week feature horizon. The first 12 weeks focus on a repeatable private pilot. Later windows are conditional investment decisions. Assume two or three developers with access to a test cluster, a GitHub installation and a partner. Change dates after measuring delivery capacity. Passing the acceptance tests matters more than reaching a calendar date.

| Window | Accountable lead | Deliver | Advance only when |
|---|---|---|---|
| Weeks 1–2 · Establish a baseline | Release engineer | Run the root-layout release, hosted CI and callback. Check OIDC, approval fixtures, stage timing and the first PR status card. The product lead interviews three teams in parallel. | A pinned release runs in a second repository. Every open gate has an owner and a test with a recorded result. |
| Weeks 3–6 · Controlled use | Platform and backend leads | Finish G1–G7, including reviewer authorization, expiry, supported image defaults, access tests and recovery drills. | Two simultaneous PRs pass isolation, reset, correct-head review and cleanup. One unrelated reviewer is refused on all routes. An expired preview is removed unaided. |
| Weeks 7–12 · Assisted pilot | Product engineer | Verified onboarding, GitHub sign-in, diagnostic preflight, label activation, review page and a basic generation-bound report. Trial Compose import with a real partner file. | A new team reaches its first authorized preview in 90 minutes with prerequisites ready, then completes a second review independently. |
| Weeks 13–20 · Cost and speed | Runtime lead | Instrument actual use and cost, test manual and automatic sleep, and prototype the slowest measured stage. Evaluate baseline caching and read-only MCP with qualified users. | The same workload shows lower spend or faster review without a correctness regression. Record both benefits and trade-offs. |
| Weeks 21–30 · Repeatable QA | QA and product leads | Versioned scenarios, upgrade checks, on-demand jobs, expanded reports and controlled snapshot trials. Consider opt-in notices, limited tool actions and external sharing separately. | A partner reproduces a defect, verifies the fix and makes a review decision from the evidence. Validate the commercial case before expanding. |

**How to prioritize within a window.** The supplied formula multiplies frequency, impact and strategic value, then divides by effort. That ranks the PR status card at 40, trigger modes at 30, sign-in at 24 and agent tooling at 20 using its assumed inputs. Those are judgments. A low frequency can hide an adoption blocker like installation. Keep the seven release gates outside the score, bring preflight forward, and require measured demand before prioritizing agent mutations or notifications over repeatable tests.

**First ten working days**

| Days | Engineering task | Evidence to retain |
|---|---|---|
| 1–2 | Reconcile the root paths, inventory artifacts and run a clean build. | Commit, workflow reference, image digests and CI results. |
| 3–4 | Exercise two repository identity formats and the real callback with disposable resources. | Redacted result and expected identity comparison. Never retain raw tokens. |
| 5–6 | Write denial and independence tests for approval and reviewer access. Establish an internal gateway deployment. | Role-by-route outcomes including a revoked identity. |
| 7–8 | Test expiry, extension races, duplicate events and reconnection. Capture stage times and an initial cost sample. | Lifecycle timeline, route and volume inventory, outstanding discrepancies. |
| 9–10 | Show the requested and serving revisions in the PR. Rehearse ShopFlow with QA and review the partner interviews. | A recorded failure and recovery, benchmark baseline and prioritized partner requests. |

**Defer unless evidence changes the decision.** Request-level shared staging, broad Git-provider support, a generic deployment suite, speculative AI explanations, unrestricted production cloning, automatic bot approvals and a second queue implementation all add cost or change the trust model. If most first customers have very large stacks and reject full environments on cost, investigate selective workloads against the benchmark before committing to that architecture.



## 9. Going live

### 9.1 Choose the delivery model

For the pilot, I recommend that the Heimdall team operate a dedicated control environment for a design partner, and the partner retain the non-production cluster, application images, gateway and review network. This reduces the number of shared failure domains during validation. The existing tenant model can support future consolidation after isolation and recovery tests. The source also supports a customer-operated control plane for partners who need that arrangement. Budget for extra installation and support work in that case.

| Boundary | Heimdall operator | Customer platform team | Application team |
|---|---|---|---|
| Control services | Release, API, worker, database migrations, queue, backup, monitoring | Approve connectivity and identity model | Report incorrect state and supply reproduction steps |
| Cluster | Publish agent/chart and compatibility matrix | Install agent, choose node pool, storage, DNS, gateway, network rules and image pull identity | Verify required runtime dependencies |
| GitHub | Provide pinned tooling, callback and setup checks | Approve App permissions, registry scope and workflow trust | Review caller workflow, Dockerfile and YAML |
| Data | Enforce attestation and document retention | Approve data source, preview secrets and removal | Write migrations, smoke checks and safe test procedures |
| Incidents | Triage control and orchestration failures | Triage cluster, routing and storage failures | Triage application and migration failures |

### 9.2 Rehearse locally

Use the [Makefile](Makefile), [local preparation script](deploy/local/prepare.ps1) and [Compose services](deploy/local/compose.yaml) as the starting point. The local stack includes PostgreSQL, non-persistent Redis, migrations, API and local AWS emulation support. Review the [operator](deploy/local/compose.operator.yaml) and [GitHub](deploy/local/compose.github.yaml) overlays separately. Keep real identity material out of local examples.

From the module root, the following checks are suitable for a development shell with Go and Node available.

```sh
go mod verify
go test ./...
go run ./cmd/heimdall validate --strict examples/shopflow/heimdall.yaml
go run ./cmd/heimdall build-plan --config examples/shopflow/heimdall.yaml
go run ./cmd/heimdall render --list --placeholder-images examples/shopflow/heimdall.yaml
cd web
npm ci
npm run build
npm run test:e2e
```

Install the Playwright Chromium browser when absent. The render example uses inspection-only placeholders. For a real deployment supply pinned images. To explore the UI, use `npm run dev` from `web/`, then open the local URL and navigate to `/dashboard`. The dev proxy targets the local API on port 8080.

On a dedicated disposable integration runner, run `make test-integration`, `make envtest`, `make helm-lint`, `make kubeconform`, `make e2e-kind`, `make e2e-engine`, `make e2e-agent`, `make e2e-diagnose` and `make e2e-control`. The [control rehearsal](test/e2e/control/run.sh) creates a kind cluster and local registry, builds and pushes test images, and uses integration-tagged tests with PostgreSQL and an outbound agent. Its cleanup removes dedicated test infrastructure. Reserve unique names and avoid shared customer clusters.

### 9.3 Provision production-like infrastructure

1. **Release artifacts.** Build the [agent image](build/agent/Dockerfile) and [control image](build/control/Dockerfile), package the chart and CRD, compile the CLI for supported platforms and build the static web app. Record the Git SHA, image digests, dependency manifests, checksums and migration version together. Define how customers obtain and verify each release.
2. **Network.** Select a deployment region with the partner. Use private service networking for databases and queues. Provide an HTTPS control origin reachable by the agent and trusted build callback. Expose only the required webhook entry point. Keep customer previews on a separate domain with independently enforced access.
3. **PostgreSQL.** Create separate migration and restricted application roles. Apply the embedded migrations through `control migrate`. Verify runtime startup rejects an unsafe role. Enable database backups and test restoration before the trial. Do not use this database as an application preview database.
4. **Transient Redis.** Choose a deployment where persistence is off and the application can verify `appendonly=no` and an empty `save` setting through configuration reads. [The readiness code](internal/controlapi/logbroker.go) can reject a service that hides these settings. Test the exact selected service before committing to it.
5. **Queue and ingress.** Provision SQS FIFO and a dead-letter path. Configure retry handling, age alerts and replay ownership. Choose the API webhook handler or the packaged Lambda path. Check signature verification, queue delivery, duplicate handling and recovery after a worker restart.
6. **Runtime.** Deploy the control image as separate API and orchestrator workloads with explicit entry points. The image defaults to `/api`. Select `/orchestrator` for the worker and `/control` for one-off administrative jobs. Set probes and resource limits and confirm worker health independently.
7. **Frontend.** Serve `web/dist` on the control origin. Route `/v1/*` to the API, preserve stream semantics for timelines, serve static documentation and route dashboard deep links to the SPA. Restrict caching of authenticated responses. Audit the public docs inventory before publishing since the sync script copies the whole docs tree.
8. **Observability.** Export logs, metrics and traces with an agreed retention policy. Correlate tenant, repository, PR, environment ID and generation without recording secret values. Give the partner a named escalation route.

### 9.4 Runtime configuration checklist

[Shared runtime wiring](internal/controlruntime/runtime.go), [API startup](cmd/api/main.go) and [operator commands](cmd/control/main.go) are the implementation references. Values below name inputs only.

| Setting | Use |
|---|---|
| `HEIMDALL_MIGRATION_DATABASE_URL` | Privileged migration/provisioning job. Keep it out of normal API and worker workloads. |
| `HEIMDALL_DATABASE_URL` | Restricted control database connection for runtime work. |
| `HEIMDALL_CREDENTIAL_KEY_FILE` | Protected credential derivation key file. Maintain a controlled backup and rotation plan. |
| `HEIMDALL_REDIS_URL` | Ephemeral log broker connection outside local API mode. |
| `HEIMDALL_GITHUB_APP_ID`, `HEIMDALL_GITHUB_PRIVATE_KEY_FILE` | App identity for GitHub-enabled API and orchestration. |
| `HEIMDALL_GITHUB_WEBHOOK_SECRET_FILE` | API webhook signature verification when receiving GitHub events directly. Configure the Lambda secret separately if using that path. |
| `HEIMDALL_SQS_URL` | FIFO queue URL for the consumer and direct webhook producer. `HEIMDALL_SQS_ENDPOINT` supports an alternate endpoint for local emulation. |
| `HEIMDALL_OIDC_AUDIENCE` | Expected Actions audience. Confirm it matches the HTTPS API origin used in the build helper. |
| `HEIMDALL_ROLE_ARN`, `HEIMDALL_AWS_REGION`, `HEIMDALL_REGISTRY`, `HEIMDALL_API_URL` | GitHub repository variables used by the generated caller. These are different from the API process configuration. |

### 9.5 Connect the first tenant

1. Use `control provision` with reviewed operator JSON. Issue a scoped dashboard credential as needed with `control credential`. Use private output files and a managed secret delivery process. Never paste tokens into repository variables intended for non-secret configuration.
2. Create the cluster record via the API. Request enrollment close to installation time. Create the expected auth secret in the agent namespace. Use [chart configuration](charts/heimdall-agent/values.yaml) to set the agent image digest, API URL, cluster ID, source type, auth secret, base domain, gateway, ingress/DNS peers and storage class. Keep local plain-HTTP options disabled.
3. Prepare a suitable Gateway API controller, listener, DNS zone, certificate, network-policy enforcement and dynamic storage. Confirm the gateway accepts routes from preview namespaces and the default deny rules permit only intended flows. Validate workload image pulls separately from the agent's configuration-bundle read.
4. Install the [GitHub App](config/github-app-manifest.json) on the pilot repository. Configure customer registry repositories and the [preview build role](infra/registry/preview-role.yaml). Separate CI push access, bundle pull access and node image pull access.
5. Use `control repository` to bind installation, repository, cluster and reviewed workflow SHA. Generate onboarding files with `heimdall init --workflow OWNER/REPO/.github/workflows/heimdall-preview.yml@FULL_COMMIT_SHA --out-dir NEW_DIRECTORY`, replacing placeholders. Review and merge the files. Use `control attest` only for explicitly approved imports.
6. Run the section 6 scenario with customer identities. Preserve timestamps, check links, redacted event evidence and cleanup results for the release decision.

### 9.6 Launch and rollback

**Go live in rings.** First run a team-owned reference repository, then a partner sandbox, then one active internal repository at the partner. Expand only after repeated PRs covering success, failure, resets and shutdown. A public marketing site with sample data can ship separately from customer workload execution.

**Stop conditions.** Pause new deployments if any unauthorized access, cross-preview data, incorrect commit attribution, unexplained credential exposure or unbounded cleanup failure appears. Also pause if the team cannot tell which release is running.

**Rollback procedure.** Restrict new builds for the affected repository while preserving the ability to process close and cleanup events. Record queue depth, active generations, release digests and migration version. Restore the previous compatible API, worker, chart or site version in the affected layer. Check database and CRD compatibility before downgrading. Avoid a blind schema rollback. Reconcile pending events against current PR state, verify existing previews, clean remaining resources and repeat a controlled PR before resuming. If access is in question, close the affected route and revoke the relevant credentials first.


## 10. Operating and measuring the pilot

### 10.1 Go/no-go scorecard

These are proposed internal acceptance targets. They are not measured performance or service commitments. Agree on the reference repository, sample size, node capacity and test windows before measuring.

| Metric | Definition | Initial decision rule |
|---|---|---|
| Time to first preview | From a partner starting setup with prerequisites ready to their first authorized, usable page | Under one assisted session of 90 minutes. Record prerequisites separately. |
| Time to review | From GitHub PR event to a successful authorized browser request for the matching SHA | Report median and p95 for at least 30 reference runs. Aim for a warm median under 10 minutes and separate cold builds. |
| Delivery reliability | Eligible runs with a healthy application that reach the expected version without manual infrastructure intervention | At least 29 of 30 reference runs. Track customer build failures separately and report all exclusions. |
| Reset reliability | Confirm the baseline, application readiness and smoke result after state changes | Ten consecutive successful resets, including one worker-backed use case. |
| Cleanup | From closure, delete or expiry to removal of application routes, namespace and unintended retained volumes | All test cases accounted for. Investigate every case over 15 minutes. Include an offline-agent trial and report recovery time separately. |
| Access and separation | Unauthorized access tests plus independent writes across two previews and two tenant identities | Zero cross-boundary reads, writes or unintended credential disclosures. Any failure stops expansion. |
| Product usefulness | First useful review delay and shared-staging conflicts compared with the same team's baseline | Agree an improvement target with the partner and verify repeated weekly usage without reminders. |
| Support and cost | Operator minutes per repository, environment-hours, build minutes, retained storage and failed-run spend | Review weekly with the budget owner. Record enough detail to explain each unexpected charge. |

**Measurement design.** Capture the PR timestamp, build start/end, callback accepted, desired state observed, bundle ready, each engine stage, first authorized browser success, reset completion, deletion requested and cleanup verified. Correlate by tenant, repository, PR, SHA, environment and generation. Dashboard polling timestamps are a poor substitute for source timestamps. A successful internal smoke job is a different event from a successful reviewer visit.

### 10.2 Cost model

Estimate monthly cost as the sum of control infrastructure, incremental preview compute, storage, registry, CI, networking, monitoring and support. Keep partner-owned spend separate from Heimdall operating cost. For a first estimate, multiply measured environment-hours by average requested CPU and memory and the customer's effective rates. Add actual volume-hours, build minutes and transfer. Then compare with observed cluster invoices and node utilization. Requested resources can overstate incremental spend on an otherwise idle cluster and understate the cost of a newly provisioned node.

For example, ten previews per workday lasting four hours over twenty workdays produce **800 environment-hours**. Reducing average lifetime to two hours yields 400. The difference is a usage reduction. Cash savings depend on how cluster capacity is purchased and released. This is an illustration, not observed Heimdall usage.

### 10.3 Operating checklist

| Cadence | Checks and owner |
|---|---|
| Each release | Engineering verifies provenance, schema and API compatibility, chart/CRD upgrades, reference PR and rollback. |
| During active trials | On-call watches API readiness, oldest queued message, outbox backlog, stale agents, pending builds, operation duration and cleanup exceptions. |
| Daily | Platform owner compares open PRs, desired environments, namespaces, routes and storage. Resolve expiries manually until the scheduler is proven. |
| Weekly | Product and engineering review adoption, failure codes, support effort, spend, avoided staging conflicts and repeated feature requests. |
| Before adding a tenant | Security and platform owners confirm access restrictions, policy, quotas, identities, retention, backup recovery and named escalation contacts. |
| At offboarding | Stop new builds, drain/delete previews, verify remaining resources, revoke credentials and App access, remove obsolete registry artifacts and apply the agreed record-retention policy. |

### 10.4 Minimum acceptance matrix

- [ ] Clean release checkout builds CLI, agent, control image, web bundle and reusable workflow tooling.
- [ ] Both supported GitHub identity formats pass only for the registered repository and pinned workflow.
- [ ] Independent first-config approval excludes automated and self approval. Dependency support exceptions have an owner.
- [ ] Valid PR produces one coherent check and comment for the correct SHA. Duplicate delivery leaves a coherent result.
- [ ] Rapid successive pushes and close-during-build never publish a stale success for a new head.
- [ ] Fork, unauthorized command, invalid policy, unapproved seed and wrong registry inputs are refused as designed.
- [ ] A permitted reviewer can reach all intended services, and an unrelated or revoked reviewer cannot.
- [ ] Two simultaneous previews remain independent through create, write, reset and delete.
- [ ] A failed migration, broken readiness check and failed smoke job produce actionable redacted evidence.
- [ ] A lost agent, interrupted build, unavailable log broker and worker restart produce visible states and recover without duplicate deployment.
- [ ] Explicit deletion, PR closure, expiry and orphan handling each have independent evidence of correct cleanup.
- [ ] Backup restore, release rollback, credential rotation and tenant removal have named owners and rehearsal records.

### 10.5 Adoption and investment decisions

| Proposed target | Counting rule | If the target is missed |
|---|---|---|
| 60% of eligible PRs request a preview | Measure voluntary activation on opt-in repositories. Exclude forks and policy-ineligible PRs. Track eager creation separately. | Interview non-users about the trigger and the actual review problem. |
| 60% of ready previews opened by another person | Count unique preview generations with an authorized non-author human visit divided by ready generations, using the same observation window. | If utilization is low, prefer label or command creation and test clearer PR links. |
| 70% week-over-week reviewer return | Count prior-week reviewers with another opportunity to review. Show raw cohort size alongside the percentage. | Observe the review task and remove unnecessary login or navigation steps. |
| Warm median push-to-ready under 8 minutes | Measure acceptance of the correct serving generation after required runtime checks. Keep cold results separate from warm ones. | Identify whether build, pull, database, scheduling or tests dominate. Optimize that stage first. |
| Wake p95 under 90 seconds | Measure authorized wake through first successful browser response. Include timeouts and disclose failed wakes. | Shorten the wake path, retain specific dependencies or disable sleep for that profile. |
| 30% shorter median time to a review verdict | Compare matched PRs from ready-for-review through first recorded human decision. Separate automated verification. | Check reviewer availability and test reproducibility before investing in more compute. |
| 50% fewer active environment-hours per eligible PR | Compare equal observation windows and PR mix with always-on operation. Count retained storage and fixed costs separately. | Test opt-in triggers first. Consider sleep or resource tuning after observing demand. |

Section 10.1 measures the longer journey to an authorized browser response. The eight-minute target here measures runtime readiness. Retain both so a healthy application behind a broken gateway cannot be counted as a successful customer review.

**Commercial checkpoint.** Offer an assisted single-repository trial first. Test willingness to pay for managed operations, support, audit export and team governance. Compare a workspace fee with a concurrency allowance against usage billing using each partner's observed PR mix. Avoid charging every occasional reviewer during discovery. A free single-cluster edition is an option to evaluate once licensing, packaging, support demand and upgrade ownership are settled. No public prices are assumed.



## 11. Verification and evidence limits

### Repository assessment and implementation checks through 14 December 2026

| Check | Observed result | Interpretation |
|---|---|---|
| Go toolchain | Used a temporary Go 1.26.12 Windows toolchain after checking the archive checksum. [The module](go.mod) declares Go 1.26.0. | No system-wide Go installation was required. |
| `go mod verify`, `go build ./...`, `go vet -tags=integration ./...` and lint | All passed. The integration-tagged linter reported zero findings. | Includes the connected test code. Running the kind test is a separate acceptance step. |
| Workflow and test harness checks | The CI workflow passed actionlint. The preview workflow used the two existing exceptions for [GitHub job identity fields](https://docs.github.com/en/actions/reference/workflows-and-actions/contexts#job-context). The identity guard rejected a missing repository, missing SHA and mismatched checkout. Fourteen simulated cleanup cases passed across the two kind scripts. | The scripts remove only test resources they created. Use dedicated previews because a run still changes the selected cluster. These local checks did not start a hosted workflow. |
| `go test -race -count=1 ./...` | **267 top-level tests passed, 6 skipped, 0 failed** across 24 passing packages. Including subtests there were 706 passes. No data races reported. | Uses a temporary Windows C compiler and the Go race detector. The separately tagged integration suites are outside this count. |
| CLI build and strict ShopFlow validation | Passed. Two services, one worker and PostgreSQL, RabbitMQ and Redis detected. | The example satisfies local validation. |
| ShopFlow build plan | Listed API, notifications and web. API and notifications use the API context. | Confirms what the build helper would receive. No image was pushed. |
| Render without deployment inputs | Rejected three missing image digests. | Expected guardrail for the three workloads. |
| Render with `--list --placeholder-images` | Returned one namespace, two local route URLs and eight ordered steps. | Verified planning only. Placeholders cannot run. |
| Web dependency installation, TypeScript and production build | Passed, including documentation synchronization and Vite bundling. | A production frontend bundle can be produced on this machine. |
| [Playwright](web/playwright.config.ts) | **42 passed** across desktop and mobile Chromium profiles. | Includes scenario selection, confirmation, replay comparison, copied reports, older linked runs, tenant mismatch and read-only access. The [dashboard tests](web/tests/dashboard.spec.ts) intercept connected API responses. |
| [Store](internal/store/reset_integration_test.go) and [HTTP](internal/controlapi/integration_test.go) integration builds | 19 top-level tests passed with the race detector using real PostgreSQL and Redis. | Temporary Go overlays replaced Testcontainers startup with isolated loopback processes. Production migrations, application code, roles and test assertions ran unchanged. These packages also include unit tests, so their counts overlap the main suite. |
| [ShopFlow checks](examples/shopflow/api/src/qa.js) and [independent browser verifier](web/scripts/verify-shopflow.mjs) | Ten consecutive schema-only cycles and ten with the repository's existing acceptance fixture passed. The seeded check observed two delivery attempts with one notification effect. Wrong revision and unexpected order state were rejected. | A local harness ran the rendered freeze and clone SQL, restarted Redis and RabbitMQ with fresh storage, and exercised the API, worker and storefront. These trials verify application behavior. They do not measure orchestration or gateway downtime. |
| Rendered resources and agent contract | Helm lint, agent configuration checks and manifest schema checks passed. Eleven generated files reproduced byte for byte. The CRD schema and ten transition cases passed Kubernetes validation locally. | The validation covers structure, field rules and input transitions. It does not schedule Pods or test an installed gateway. |
| Recovery and isolation | Engine tests exercise failures at eleven boundaries. A controller regression test covers completion after a missing start update. Database tests cover concurrent actions, historical links and cross-tenant access. | [Connected acceptance](test/e2e/control/control_test.go) also checks a repeated request, a linked replay, the original receipt and a second preview's order. This test compiled locally and still needs the kind run. |

The eight-step ShopFlow plan set up guardrails and started dependencies first. It then prepared the baseline, ran migrations, cloned the database, scheduled two application waves and ended with smoke tests. The example does not request a seed import. The CLI generated local HTTP routes using `localtest.me`. They were planned addresses only.

### Skips and outstanding proof

| Skipped test | Reason in this environment |
|---|---|
| `TestRealBreakGlass` | Requires a dedicated kind context. |
| `TestRender_SeedIsReadInsideTheRepository` | Windows denied the test's symbolic-link creation privilege. Rerun on a runner with symlink support. |
| `TestRealAPIContracts` | Requires a dedicated kind Kubernetes API server. |
| `TestExitCriteria` | Requires the agent Docker/kind harness. |
| `TestScenarios` | Requires the diagnostics Docker/kind harness. |
| `TestLifecycle` | Requires the engine Docker/kind harness. |

**Original verification boundary, 13 December.** Docker and a usable Kubernetes context were unavailable. The Linux envtest suites were cross-compiled only. The kind lifecycle suites, dedicated fuzz runs, LocalStack queue integration, hosted CI jobs and actual customer gateway still need separate verification. The real GitHub App, AWS roles, ECR, SQS, EKS, customer DNS, certificates, access policy and production recovery remain unverified. No account was provisioned and no production deployment was attempted.

**Follow-up, 15 December.** The [hosted CI run](https://github.com/Harish-0412/Heimdall/actions/runs/49312468814) passed all twelve jobs, including the five kind suites. The [P6 report](docs/p6-live-acceptance.md) records the subsequent real installation, accepted builds and recovery exercise. The tests used a private local registry and LocalStack. Production AWS, the customer gateway and DNS still need verification.

### Evidence policy for the next revision

The table combines initial repository checks with the latest implementation runs. The improvement plan contributed competitive hypotheses and proposed features. Vendor documentation is linked at the relevant comparison and lifecycle decisions. Vendor documentation establishes advertised functionality, while the proposed trial establishes how it performs for a particular team.

I omitted volatile vendor prices, unsupported feature-absence claims, broad industry review-time statistics and protocol release assumptions from the decision model. Recheck commercial plans against a dated quote before procurement. For the next version, record the release SHA, test environment, job links, benchmark raw counts, observed partner outcomes and changes to the roadmap. Keep this document outside the public documentation sync until reviewed for publication.

### Final recommendation

Fund one complete, instrumented PR review before broadening the feature list. The next milestone is a customer engineer opening a real PR, a second person reviewing the matching application through an authorized link, QA resetting its state, and the platform owner seeing all temporary resources removed. Preserve the run as evidence and ask the customer to repeat it. That result will answer both the engineering question of whether the pieces work together and the commercial question of whether the team wants to use Heimdall again.
