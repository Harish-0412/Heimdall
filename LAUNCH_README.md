# Heimdall launch readiness

**First launch milestone:** run an invitation-only pilot with one team, one
repository and a non-production Kubernetes cluster. A developer should be able
to open a PR, a reviewer should be able to sign in and see the correct revision,
and the platform team should be able to verify cleanup after closure or expiry.

## Current status

| Area | Evidence | What still needs proof |
| --- | --- | --- |
| **P0–P6 · Core runtime and GitHub integration** | The control plane, outbound agent, diagnostics, GitHub workflows and isolated previews are on `main`. A test App ran against two real PRs using local infrastructure and temporary HTTPS. [GitHub acceptance record](docs/p6-live-acceptance.md) | Repeat the flow on the selected staging release using the permanent HTTPS endpoint, real Actions OIDC, ECR and the AWS webhook queue. |
| **P7 · Private preview access and isolation** | GitHub sign-in and repository authorization over Gateway API are implemented in draft PR #3. All 12 checks passed on `083ece0`, including a kind test for blocked direct access to internal services. [PR #3](https://github.com/Harish-0412/Heimdall/pull/3) · [CI run](https://github.com/Harish-0412/Heimdall/actions/runs/50318251588) | Review and integrate the change, verify real reviewer sign-in and revocation in staging, and prove cluster isolation and secret delivery on EKS. |
| **P8 · Lifecycle and cost controls** | Automatic expiry, opt-in idle sleep, manual wake, usage estimates, quotas and budget admission are on `main`. All 12 checks passed on `6a251a4`. [Lifecycle runbook](docs/lifecycle.md) · [Main CI](https://github.com/Harish-0412/Heimdall/actions/runs/50225229548) | Validate the pilot's activity signals, rates, retained charges and cleanup under outage conditions. |
| **P9 · AWS infrastructure and EKS** | The repository has local Compose, an agent chart, and AWS webhook and registry templates. Terraform, control-plane packaging and EKS test work are in progress. | Review and publish the cloud changes, integrate them with the private gateway, and record one AWS deployment and teardown with no orphaned billable resources. |
| **P10 · Reliability and operations** | Probes, agent metrics, events, diagnosis and trace propagation are available. | Export telemetry, connect alerts to runbooks, prove backup restoration and recovery, and measure reliability under representative load. |
| **P11 · Dashboard, onboarding and demo** | The dashboard, QA evidence, cost views, setup docs and sample workspace are available. [Dashboard quickstart](docs/dashboard-quickstart.md) | Host the connected dashboard, verify onboarding with a new user, record a live demo, and complete the account and self-service experience before broader launch. |
| **P12 · After launch** | Product roadmap. | Prioritize automatic wake on request, fork previews, billing, enterprise SSO and other integrations after pilot feedback. [Phase roadmap](docs/phases.md#p12---after-launch) |

## High priority before inviting reviewers

Mark an item complete when its evidence comes from the candidate release on the
same staging installation the pilot will use.

| Order | Work | Evidence to capture |
| --- | --- | --- |
| 1 | **Integrate P7 with the cloud deployment.** Choose a Gateway API implementation and wire the private profile into the rollout. The current P7 chart uses NGINX Gateway Fabric. The AWS work in progress uses Envoy Gateway. If Envoy is selected, implement and verify the equivalent separation before using it for private previews. | Only the authorized edge serves preview hostnames. The internal Gateway has no public listener or external service. Record the manifests and the network checks from the chosen cluster. [P7 operator guide](https://github.com/Harish-0412/Heimdall/blob/codex/p7-private-preview/docs/private-preview-access.md) |
| 2 | **Publish and deploy a staging release.** Record the Git SHA, trusted workflow pin, agent and control image digests, web build, Helm chart, CRD and migrations through `00008`. Configure domain and TLS, the App, ECR, FIFO queue and DLQ, PostgreSQL, ephemeral Redis and the agent. | A clean install reaches readiness. GitHub builds the current PR, the callback accepts that SHA, the agent pulls immutable images, and the check points to the correct preview. The hosted dashboard serves `/v1` and deep links on its configured origin. [Control-plane setup](docs/control-plane.md) |
| 3 | **Prove access and lifecycle end to end.** Test the web and API hostnames with an authorized reviewer, an anonymous browser, an unrelated account and a reviewer whose access was removed. Open two simultaneous PRs. Reset one with a repeatable scenario, exercise sleep and wake, close one PR and expire the other during an agent outage. | Unauthorized requests are denied. Each authorized URL serves its expected SHA. Reset stays within one preview, wake restores its data, and cleanup removes routes, namespaces and associated volumes after recovery. Record rejected budget admission and successful cleanup. [Reset and QA](docs/reset-and-qa.md) · [Lifecycle acceptance](docs/lifecycle.md#acceptance-checklist) |
| 4 | **Prove secret handling and operational recovery.** Deliver only approved per-repository secrets, check that they stay out of logs and PR output, and verify preview workloads cannot reach other previews, the control plane or node credentials. Restore the control database from backup and rehearse recovery from stuck or failed deliveries. | Positive and negative access checks pass. The restore recovers lifecycle state, pending work converges, and named operators receive actionable alerts for stale agents, stuck cleanup and failed deliveries. |
| 5 | **Run an assisted pilot.** Start with a team that already uses GitHub Actions and Kubernetes and loses time to shared staging or database resets. Enroll one web/API/PostgreSQL repo with approved test data and name an operator. | A developer opens a test PR, a reviewer signs in, and QA shares a repeatable result. Record setup time, time to first useful review, support effort, allocation costs and cleanup time. |

## Before broader availability

- **P7 and P9.** Complete the remaining visibility and sharing policies, secret
  rotation, supply-chain evidence and EKS validation. Rehearse cloud teardown
  and verify residual resources and costs.
- **P8 and P10.** Keep automatic sleep opt-in until real activity signals are
  validated. Reconcile usage estimates against cloud spending. Set measurable
  targets for time to Ready, webhook to first comment and cleanup. Run load,
  failover and upgrade rehearsals with alert owners and runbooks.
- **P11.** Run the documentation-only first-preview exercise with a new user.
  The phase target is a usable preview in under 30 minutes with prerequisites
  recorded. Capture a live demo of two PRs, an actionable failure, reset and
  teardown. [Demo plan](docs/launch-demo.md)
- **P12.** Use pilot data to prioritize automatic wake, fork support, billing and
  enterprise features. Keep the initial pilot focused on private, repeatable PR
  reviews.

Keep a release record with the candidate SHA, image digests, infrastructure
settings, CI links, staging PRs, access-check results, restore evidence and
cleanup inventory. Pause new previews if access fails open, a URL serves the
wrong revision, or cleanup leaves resources without an owner.
