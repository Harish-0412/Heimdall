# Private preview access

Connected previews use a GitHub sign-in gateway. A reviewer needs explicit
collaborator access to the preview's repository, including access granted
through a GitHub team. The gateway uses the repository and installation IDs
from operator registration. Each preview hostname requires its own sign-in.
The private deployment profile protects every hostname it serves, including
API hostnames. It supports repository collaborators with read access.

## Network path

```mermaid
flowchart LR
    B[Reviewer] -->|HTTPS| E[Public Gateway]
    E -->|Wildcard HTTPRoute| P[Heimdall preview auth]
    P -->|GitHub sign-in and repository checks| G[GitHub]
    P -->|Authorized request with original host| I[Internal Gateway]
    I -->|Per-service HTTPRoute| A[Preview application]
    P -->|Read Ready API projections| C[Kubernetes API]
```

The agent continues to publish and withdraw ordinary Gateway API routes.
The public Gateway accepts routes only from its own operator namespace. Its
only preview route sends the wildcard to the authorization service. The
internal Gateway Service is ClusterIP. A NetworkPolicy allows ingress only
from the authorization Pods. The agent's preview NetworkPolicies allow
application traffic from the dedicated internal Gateway namespace. Use
network-policy enforcement for both directions and restrict who can deploy
into either Gateway namespace or bypass via port-forward or other cluster
administration privileges.

Use NGINX Gateway Fabric 2.7 with the standard Gateway API CRDs and its
NginxProxy CRD. The reference chart configures the backend Gateway's Service
as ClusterIP. Test the data plane and enforcement on the target cluster
before publishing its DNS.

## Install

1. Create dedicated edge and internal namespaces, and the agent namespace.
   Create a wildcard TLS Secret in the edge namespace. Point the wildcard
   DNS record at the public Gateway when the access checks pass.
2. In the GitHub App settings, register the callback
   `https://signin.preview.example.com/.well-known/heimdall-preview/callback`.
   Use the App's client ID, client secret, App ID and private key. A dedicated
   reviewer App with repository Metadata read access can isolate these
   credentials from the webhook and build App. Install it on each allowed
   repository. Record its installation ID and the repository ID.
3. Create the `heimdall-preview-gateway` Kubernetes Secret in the edge
   namespace. Use `client-secret`, `app-key.pem` and a `session-key` containing
   exactly 32 random **raw bytes**. Keep the same key across replicas. Rotate
   the key to end all gateway sessions. Store the key and App credentials
   through the operator's secret management system.
4. Build the control image and publish its digest. The chart starts the
   `/preview-gateway` binary from that image. Apply values like these and
   install `charts/heimdall-preview-gateway` into the edge namespace.

   ```yaml
   baseDomain: preview.example.com
   authHost: signin.preview.example.com
   tlsSecret: preview-wildcard-tls
   gatewayClass: nginx
   internalNamespace: heimdall-gateway
   agentNamespace: heimdall-system
   image: registry.example.com/heimdall/control@sha256:<published-digest>
   githubAppID: "12345"
   githubClientID: "Iv1.example"
   repositories:
     - {FullName: acme/shop, InstallationID: 123456, RepositoryID: 765432}
   ```

5. Install or upgrade the agent with the following values merged into its
   API enrollment settings. Label-based route attachment is enforced by
   the Gateways and the agent admission policy. The local development
   setting `allowLocalHTTP` permits a direct Gateway profile and should be
   disabled in pilot and production installations.

   ```yaml
   source:
     type: api
     controlPlane:
       privatePreviewGateway: true
   platform:
     baseDomain: preview.example.com
     urlScheme: https
     gateway: {namespace: heimdall-gateway, name: heimdall, sectionName: http}
   ```

6. For an existing deployment, remove public access to the previous
   direct listener before cutover. Choose a new dedicated internal
   namespace if an existing Gateway already uses the chart's name.
   Reconcile fresh deployment generations so agent-managed routes attach
   to the named internal listener.
   Confirm the old hostname and load balancer path cannot reach a preview
   without authorization. Keep the edge wildcard as the only public route.

## Behavior and checks

- A browser opening a Ready preview starts GitHub sign-in with encrypted
  state and PKCE. The shared callback returns a short-lived handoff to
  the original hostname. A secure host-only browser cookie binds the
  handoff to that browser. GitHub user access tokens stay out of preview
  requests, cookies and storage.
- The gateway checks the exact host against the agent's API-sourced
  PreviewEnvironment status, the current deployed generation, and expiry.
  Sleeping, deleted, expired, unreported and ambiguous destinations are
  denied. A credential for one hostname is invalid on another.
- Repository checks use a single-repository GitHub App installation token,
  explicit collaborator membership and the GitHub user ID. Successful
  checks and denials are cached for up to 15 seconds per gateway replica.
  Errors fail closed. Sessions last one hour. Permission changes apply
  after the cache window to new requests and connections. A gateway key
  rotation does not terminate a stream already forwarded to a workload.
- An HTML preview with a separate API hostname can open that hostname in
  a browser to sign in. Prefer same-origin app calls where the preview
  app can provide them. The gateway denies cross-origin mutations and
  WebSocket upgrades with a different Origin.
- Only the public Gateway should have a load balancer or NodePort.
  Verify that a Pod in a third namespace cannot reach the internal
  Gateway or auth Service directly. Keep access logs for OAuth paths
  free of query strings and cookies.
- Open each preview URL as an anonymous visitor, an authorized reviewer,
  an unrelated GitHub user and a reviewer whose repository access was
  removed. Check correct workspace and SHA, a route with a separate API
  hostname, sleep, PR closure, expiry, and denied ingress to the internal
  Gateway. Verify only the enrolled external Gateway can reach the proxy.

The unit suite simulates the identity provider and checks the browser
handshake, repository denial, expiry and forwarding behavior.
`make e2e-kind` installs the actual reference Gateway resources and
tests the anonymous HTTPS redirect, direct network denial and sleeping
status. Use real GitHub credentials only in the target staging environment
for the reviewer acceptance above.

See [GitHub App callback configuration](https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/about-the-user-authorization-callback-url)
and [GitHub collaborator permissions](https://docs.github.com/en/rest/collaborators/collaborators#check-if-a-user-is-a-repository-collaborator).
