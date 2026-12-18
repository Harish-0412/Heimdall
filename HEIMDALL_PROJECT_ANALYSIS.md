# Heimdall project assessment and launch plan

**13 December 2026 · Working tree based on `669e3f8` · Engineering, product and go-to-market review**

> **Implementation update, 14 December 2026.** The [reset and QA implementation](docs/reset-and-qa.md) adds a protected template, managed service resets, approved scenario selection, run receipts and dashboard sharing. Section 11 includes the latest checks. See the [master plan](HEIMDALL_MASTER_PLAN.md) for delivery status.

## 1. Decision in brief

Heimdall gives a pull request its own temporary copy of a multi-service application on Kubernetes. The valuable part is the state behind the URL. A developer can deploy a web service, an API, a worker, a migrated PostgreSQL database, a cache and a message broker together. A tester can change the data, request a reset and repeat a failing scenario. The platform team retains control of the cluster, registry and deployment policy.

**Recommended decision — demonstrate now, run an assisted private pilot after the release gates below, and defer open self-service.** The strongest first customer is a team that already runs Kubernetes, uses GitHub Actions and AWS, and frequently loses review time because multiple branches share one staging database. Start with one non-production cluster and one representative repository. Measure whether reviewers can test the correct commit independently and whether operators can prove cleanup.

| Decision | Assessment | Practical implication |
|---|---|---|
| Can someone explore the product today? | Yes, via the web playground, documentation, sample application and CLI. | Label the sample explicitly. A demo does not provision customer infrastructure. |
| Is there a working implementation behind the interface? | Substantial code exists for the engine, agent, API, database, GitHub delivery and connected dashboard. | Use a controlled integration environment to establish the exact release that works together. |
| Can we promise a private URL? | Visibility is validated and recorded. I found no complete reviewer identity enforcement at the preview edge. | Keep routes inside an independently restricted network. Require access tests before any broader exposure. |
| Can we promise automatic shutdown at expiry? | Expiry is stored and extendable. PR closure, explicit deletion and orphan handling have implementations. A general expiry scheduler was not evident. | Staff an expiry check in a pilot. Implement and test automatic destruction before unattended use. |
| Can the current checkout be published as-is? | The reusable workflow now uses the root module. The production deployment package and hosted acceptance evidence are incomplete. | Build from a clean checkout and run the exact pinned workflow from a second repository before distributing its SHA. |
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
| POST `/v1/environments/{id}/actions` | Admin or member | Retry, reset, extend or delete with version and idempotency controls. |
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

### 8.2 Delivery sequence

These estimates are planning windows for a small team with access to a test cluster and GitHub/AWS accounts. Re-estimate after the first real deployment. Advance based on evidence.

| Window | Work | Exit condition |
|---|---|---|
| First 1–2 weeks | Resolve layout, reproduce builds, add missing CI jobs, verify ShopFlow and one real GitHub callback. Instrument stage timestamps. | Clean checkout produces one traceable release and the correct SHA reaches the test cluster. |
| Weeks 3–4 | Restrict reviewer access, implement expiry, verify cleanup and restore, document deployment and run failure drills. | Two isolated PRs pass the review scenario. An expired environment disappears without a person intervening. |
| Weeks 5–8 | Assisted pilots, setup preflight, SHA clarity, clearer failure paths, identity improvements and support runbooks. | A partner can repeat onboarding and a developer can resolve at least one common failure without the platform team. |
| Weeks 9–12 | Validate recurring usage, operating cost, upgrades, billing requirements and support workload. Add capacity protection and release rollback. | Decide whether to expand, revise the offer or pause based on the metrics in section 10. |
| Later, demand-led | Wake on request, branch-specific preview policies, additional databases, other Git providers, enterprise federation and regional deployment. | Prioritize capabilities repeatedly requested by qualified users with clear operational owners. |

**Design details for the next features**

1. Define reviewer access as a separate gateway decision from control API roles. Include service-to-service traffic, browser sessions, revocation and a clear access-denied page. A private preview should fail closed if identity verification is unavailable.
2. Check [the idle signal contract](docs/lifecycle.md#activity-signals) against real gateway and worker traffic. Measure manual wake through the first successful application request. Compare retained data costs against the original preview.
3. Give expired, refused and failed builds distinct outcomes. A failed Actions job may never post the success callback. Add a deadline and reconciliation path for pending builds. Test build cancellation, re-run, delayed callback and a PR closed while building.
4. Preserve developer trust during updates. Show requested SHA, currently serving SHA, last successful smoke test, age of the latest agent report and whether the link is stale. Hide or clearly mark a previous deployment until it is appropriate to review.
5. Add UI preflight checks for GitHub installation, workflow pin, registry permission, policy, cluster heartbeat, storage, gateway and DNS. Keep the existing checklist as guidance. Report the actual failing dependency and its owner.
6. Make cost estimates reproducible. Store sample time, rates, region, currency, measurement source and shared-cost allocation policy. Show what is excluded. Keep the playground example separate from invoice or savings calculations.

## 9. Going live

### 9.1 Choose the delivery model

For the pilot, I recommend that the **Heimdall team operate** a dedicated control environment for a design partner, and the partner retain the non-production cluster, application images, gateway and review network. This reduces the number of shared failure domains during validation. The existing tenant model can support future consolidation after isolation and recovery tests. The source also supports a customer-operated control plane for partners who need that arrangement. Budget for extra installation and support work in that case.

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
3. **PostgreSQL.** Create separate migration and restricted application roles. Apply the embedded migrations through `control migrate`. Verify runtime startup rejects an unsafe role. Enable backups and test restoration before the trial. Do not use this database as an application preview database.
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
- [ ] Valid PR produces one coherent check and comment for the correct SHA. Duplicate delivery leaves a coherent result.
- [ ] Rapid successive pushes and close-during-build never publish a stale success for a new head.
- [ ] Fork, unauthorized command, invalid policy, unapproved seed and wrong registry inputs are refused as designed.
- [ ] A permitted reviewer can reach all intended services, and an unrelated or revoked reviewer cannot.
- [ ] Two simultaneous previews remain independent through create, write, reset and delete.
- [ ] A failed migration, broken readiness check and failed smoke job produce actionable redacted evidence.
- [ ] A lost agent, interrupted build, unavailable log broker and worker restart produce visible states and recover without duplicate deployment.
- [ ] Explicit deletion, PR closure, expiry and orphan handling each have independent evidence of correct cleanup.
- [ ] Backup restore, release rollback, credential rotation and tenant removal have named owners and rehearsal records.

## 11. Verification and evidence limits

### Repository assessment and implementation checks through 14 December 2026

| Check | Observed result | Interpretation |
|---|---|---|
| Go toolchain | Used a temporary Go 1.26.12 Windows toolchain after checking the archive checksum. [The module](go.mod) declares Go 1.26.0. | No system-wide Go installation was required. |
| `go mod verify`, `go build ./...`, `go vet -tags=integration ./...` and lint | All passed. The integration-tagged linter reported zero findings. | Includes the connected test code. Running the kind test is a separate acceptance step. |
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

### Final recommendation

Fund one complete, instrumented PR review before broadening the feature list. The next milestone is a customer engineer opening a real PR, a second person reviewing the matching application through an authorized link, QA resetting its state, and the platform owner seeing all temporary resources removed. Preserve the run as evidence and ask the customer to repeat it. That result will answer both the engineering question of whether the pieces work together and the commercial question of whether the team wants to use Heimdall again.
