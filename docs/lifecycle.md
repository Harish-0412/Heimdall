# Preview lifecycle operations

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
