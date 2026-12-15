# GitHub integration acceptance, 14–15 December 2026

The [P6 exit criteria](phases.md) passed on a second repository. Two concurrent
drafts produced independent previews. A new head replaced only its own preview,
an unauthorized delete failed, and closing one draft left the other serving
its original page. All times below are UTC. These are test results, not a
public preview service or an AWS deployment.

## What ran

| Component | Evidence and boundary |
| --- | --- |
| GitHub | Private App `Heimdall Preview Harish` (App `6212489`, installation `192828531`) selected only [Startup-Assisstant](https://github.com/Harish-0412/Startup-Assisstant), repository `1230542209`. Read access covered metadata, Actions, contents and issues. Writes covered checks and pull requests. |
| Source trust | The default branch stayed at `567c707404daede9313ee6dd0e82cbcf15b7ad74`. No baseline was added. A maintainer approved each new full commit SHA explicitly. The existing policy allows a maintainer who authored the PR to approve. This run establishes exact-head binding, not independent four-eyes review. |
| Build | The [acceptance workflow](https://github.com/Harish-0412/Heimdall/blob/4daae7c564affb3635e329f3cbee1cfcf8f39de0/.github/workflows/heimdall-acceptance.yml) and CLI were pinned to `4daae7c564affb3635e329f3cbee1cfcf8f39de0`. GitHub-hosted Linux runners built and scanned a digest-pinned synthetic web service and sent real OIDC-authenticated callbacks. |
| Artifact transfer | The runner pushed to its own temporary registry. A verified one-day Actions artifact carried OCI content to a loopback registry. The test operator checked run, repository, attempt, SHA and ZIP digest. The [importer](../scripts/import-preview-artifact.py) verified each accepted manifest, layer and bundle by digest. Customer ECR uses a separate direct push path. |
| Control plane | The temporary HTTPS ingress accepted only POSTs to the signed webhook and authenticated build endpoints. GitHub installation and ping redelivery returned 202 at 14:36 on 14 December. Invalid HMAC probes returned 401. The external administrative endpoint returned 404. A local PostgreSQL database, LocalStack FIFO, API and orchestrator handled the work. |
| Runtime | A local Linux kind cluster ran the outbound agent, admission webhook and private registry. The test compared HTTPRoute hostname, service, image digest, pod readiness, in-pod HTTP response, current PR head, comment body, check summary, Details link and external generation ID. No public or authenticated gateway request was made. |

## Preview identities

| Draft | Environment | Namespace and private hostname | Edited App comment |
| --- | --- | --- | --- |
| [A · #2](https://github.com/Harish-0412/Startup-Assisstant/pull/2) | `env-4b137285-e138-4ff2-b0b5-a6b953f6df1f` | `heimdall-pr2-startup-assisstant-4b137285` · `pr2-startup-assisstant-4b137285.preview.test` | [7702889396](https://github.com/Harish-0412/Startup-Assisstant/pull/2#issuecomment-7702889396) |
| [B · #3](https://github.com/Harish-0412/Startup-Assisstant/pull/3) | `env-53bfce9e-e13d-499b-abd1-239ede7ef7c9` | `heimdall-pr3-startup-assisstant-53bfce9e` · `pr3-startup-assisstant-53bfce9e.preview.test` | [7702913794](https://github.com/Harish-0412/Startup-Assisstant/pull/3#issuecomment-7702913794) |

Each comment was edited in place. The linked comments now reflect cleanup.
The Ready URLs were private test names and were removed when their previews
stopped. The first run revealed that the check summary had the preview URL
while Details fell back to the project. After the fix, both checks were
refreshed and their Details URLs were read back through GitHub's API.

## Accepted builds

| UTC | PR generation | GitHub run | Source commit | Ready check |
| --- | --- | --- | --- | --- |
| 14 Dec 14:47:44 | A1 | [49312903942, attempt 1](https://github.com/Harish-0412/Startup-Assisstant/actions/runs/49312903942/attempts/1) | `78078e7dffbe4928403bf7b172043fe3f386632b` | [151735126820](https://github.com/Harish-0412/Startup-Assisstant/runs/151735126820) |
| 14 Dec 14:48:25 | B1 | [49313072685](https://github.com/Harish-0412/Startup-Assisstant/actions/runs/49313072685) | `a1b199d5ca6f48ea09937d19afabd9021ad312be` | [151735736428](https://github.com/Harish-0412/Startup-Assisstant/runs/151735736428) |
| 14 Dec 14:56:02 | A4 | [49314708633](https://github.com/Harish-0412/Startup-Assisstant/actions/runs/49314708633) | `f91e1be4b28852275d2ca2e8d2faf0d1eaf144c8` | [151741558167](https://github.com/Harish-0412/Startup-Assisstant/runs/151741558167) |
| 15 Dec 13:20:24 | A7 | [49549271411](https://github.com/Harish-0412/Startup-Assisstant/actions/runs/49549271411) | `1d9589a81b780ff45c040d8131acdcc65e8991e3` | [152558905411](https://github.com/Harish-0412/Startup-Assisstant/runs/152558905411) |

| Reference | Accepted SHA-256 |
| --- | --- |
| A1 web | `18e5393780964fa6b867ca2480442206ab23ef85cfe2e98a82d802be99fdea49` |
| B1 web | `810e545c609c2372ad7416fb155443d7cd9173461e0d68747db40733fb9b0c47` |
| A4 web | `b8737e7e84c0d489629b6a559d88204db5b1d99a09d8dabd4c4351c1492d9cc9` |
| A7 web | `786002dccbdc42cb9dd0ca63c7fdfe0f7e0ccec70a3b677c514fcaef373479ee` |
| Shared configuration bundle | `551e0e042b3ebbb8747a456507ca5738095f7d06797c13f0a79c03887282cd09` |

## What could have gone wrong

1. **A command by an unauthorized bot.** GitHub reported repository permission
   `none` for `github-actions[bot]`. Its [delete request](https://github.com/Harish-0412/Startup-Assisstant/pull/2#issuecomment-7703139607)
   received a [denial](https://github.com/Harish-0412/Startup-Assisstant/pull/2#issuecomment-7703143457).
   The audit row recorded the bot identity and outcome `denied` for delivery
   `43fdda34-f7ce-11f1-876e-2e9757d416b9`. Neither preview was deleted.
2. **Stale work.** A push invalidated A's prior approval. Redelivery of the
   original open event `0af6fb22-f7cd-11f1-843c-b78265563979` after the FIFO
   deduplication window left one complete inbox row. At 14:57:52 on 14 December,
   [attempt 2 of A1](https://github.com/Harish-0412/Startup-Assisstant/actions/runs/49312903942/attempts/2)
   deliberately submitted an obsolete callback. Its expected failure was HTTP
   403. Only the first attempt had a build receipt. A4 still served the updated
   page and B1 served the original B page.
3. **Cross-preview effects.** The authorized reset on A produced generation 2,
   nonce 1. The `verify-preview` scenario produced generation 3, nonce 2.
   [Retry](https://github.com/Harish-0412/Startup-Assisstant/pull/2#issuecomment-7736160349)
   produced [generation 5](https://github.com/Harish-0412/Startup-Assisstant/runs/152556109442).
   Closing A on 15 December committed generation 6 at 13:15:02. The agent
   reported Destroyed at 13:15:39. A's namespace disappeared, its check
   became neutral and the original B pod still served the B1 page.
4. **Outage during expiry.** The P8 worker was introduced after the P6
   isolation test. B's original deadline had passed while it was offline.
   With zero agent replicas, the API committed one `ttl_expired` intent at
   13:17:45. A second API start preserved B2 without another deletion.
   The restored agent acknowledged Destroyed at 13:18:51. Check
   `152558320770` became neutral. This tests catch-up after downtime.
5. **Reopen and extend.** The temporary HTTPS origin changed after an
   interruption. The caller was updated only on the closed test branch.
   Reopening A required [fresh approval](https://github.com/Harish-0412/Startup-Assisstant/pull/2#issuecomment-7736281830).
   The new build reached Ready. At 13:21:01 the PR showed the four-hour
   warning. The [extension](https://github.com/Harish-0412/Startup-Assisstant/pull/2#issuecomment-7736379452)
   moved expiry from 17:20:24 to 19:20:24, cleared the warning and kept A7.
   [Maintainer deletion](https://github.com/Harish-0412/Startup-Assisstant/pull/2#issuecomment-7736399042)
   committed at 13:22:27. The agent confirmed A8 Destroyed at 13:23:05.
6. **Malformed configuration.** A deliberately invalid B head
   `7c63aec391776a7338156ae4e8ff98056b445b0e` had no build caller. The App
   issued [a failed configuration check](https://github.com/Harish-0412/Startup-Assisstant/runs/152561575416)
   against that SHA, edited B's original comment and created no workload.
   Regression tests cover earlier cleanup arriving after refusal and reopening
   without recreating a deleted resource during CI.

## Cleanup and boundaries

Both test PRs closed without merging. At 13:23 UTC, both records were
Destroyed and Kubernetes listed no preview namespaces or preview custom
resources. The database held 24 completed webhook deliveries and 77 completed
outbox entries. The three temporary branches, including the earlier OIDC
probe, were removed after matching each head. The default branch was checked
again. No application file or setting on the default branch changed.

The temporary ingress and test services were stopped. Do not reuse the
ephemeral URL from a historical commit. For another run follow
[GitHub App setup](github-app-setup.md), provision a controlled HTTPS origin
and pin both the caller and tenant registration to the same reviewed workflow.

Fork refusal was exercised by automated tests. There was no independent
forking account in this run. Customer AWS OIDC role assumption, ECR, hosted
SQS/Lambda, EKS, authenticated DNS/TLS routing and a production recovery drill
have separate acceptance requirements. This synthetic service tested reset
and scenario commands. The managed PostgreSQL, Redis and RabbitMQ data
invariants are covered in the [reset and QA guide](reset-and-qa.md).
