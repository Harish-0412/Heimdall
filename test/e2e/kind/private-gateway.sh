#!/usr/bin/env bash
# Called by run.sh after the ordinary Gateway API and network policy tests.
set -euo pipefail
context=$1
root=$2
work=$3
image=$4
probe=$5
k() { kubectl --context "$context" "$@"; }
edge=heimdall-p7-edge
internal=heimdall-p7-inner
records=heimdall-p7-records
outsider=heimdall-p7-outsider
domain=p7.preview.test
host=pr-41.$domain
signin=signin.$domain
stage="creating test namespaces and credentials"
pid=""
diagnose() {
  local result=$?
  if (( result != 0 )); then
    printf 'Private Gateway test failed while %s\n' "$stage" >&2
    k -n "$edge" get gateway,httproute,pods,services -o wide >&2 || true
    k -n "$internal" get gateway,pods,services -o wide >&2 || true
    k -n "$edge" describe httproute heimdall-private-previews >&2 || true
    k -n "$edge" logs -l app.kubernetes.io/name=heimdall-preview-auth --tail=20 >&2 || true
    if [[ -f "$work/p7-response" ]]; then head -n1 "$work/p7-response" >&2; fi
    if [[ -f "$work/p7-port-forward.log" ]]; then tail -n12 "$work/p7-port-forward.log" >&2; fi
  fi
  if [[ -n $pid ]]; then kill "$pid" 2>/dev/null || true; fi
}
trap diagnose EXIT
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj "/CN=*.$domain" \
  -addext "subjectAltName=DNS:*.$domain" -keyout "$work/p7-tls.key" -out "$work/p7-tls.crt" 2>/dev/null
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "$work/p7-app.key" 2>/dev/null
openssl rand -out "$work/p7-session.key" 32
for ns in "$edge" "$internal" "$records" "$outsider"; do k create namespace "$ns" >/dev/null; done
k -n "$edge" create secret tls preview-tls --key="$work/p7-tls.key" --cert="$work/p7-tls.crt" >/dev/null
k -n "$edge" create secret generic heimdall-preview-gateway --from-literal=client-secret=fixture \
  --from-file="app-key.pem=$work/p7-app.key" --from-file="session-key=$work/p7-session.key" >/dev/null
k apply --server-side -f "$root/charts/heimdall-agent/crds/" >/dev/null
stage="installing the authorization chart"
helm upgrade --install preview-auth "$root/charts/heimdall-preview-gateway" --kube-context "$context" -n "$edge" \
  --set-string "baseDomain=$domain,authHost=$signin,tlsSecret=preview-tls,internalNamespace=$internal,agentNamespace=$records" \
  --set-string "image=$image,githubAppID=1,githubClientID=Iv1.test" \
  --set-json 'repositories=[{"InstallationID":77,"RepositoryID":42,"FullName":"test/shop"}]' \
  --wait --timeout 4m >/dev/null

# Synthetic projection for a pilot repository. The real connected agent's
# projection and lifecycle are exercised separately by the control suite.
stage="creating the synthetic ready preview"
k apply -f - >/dev/null <<YAML
apiVersion: heimdall.dev/v1alpha1
kind: PreviewEnvironment
metadata:
  name: pr41
  namespace: $records
  labels: {heimdall.dev/source: api}
spec:
  tenant: team
  repository: test/shop
  environmentID: pr41
  pullRequest: 41
  commit: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
  generation: 1
  owner: reviewer
  urlSuffix: abcd
  expiresAt: "$(date -u -d '+1 hour' +%Y-%m-%dT%H:%M:%SZ)"
  desiredState: Running
  config:
    inline: "version: 1"
    sha256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
YAML
k -n "$records" patch previewenvironment pr41 --subresource=status --type=merge \
  -p "{\"status\":{\"phase\":\"Ready\",\"observedGeneration\":1,\"deployedGeneration\":1,\"urls\":[{\"service\":\"app\",\"url\":\"https://$host\"}]}}" >/dev/null
stage="checking Gateway readiness and Service exposure"
k -n "$edge" wait --for=condition=Programmed gateway/heimdall-edge --timeout=180s >/dev/null
k -n "$internal" wait --for=condition=Programmed gateway/heimdall --timeout=180s >/dev/null
inner=$(k -n "$internal" get svc -l gateway.networking.k8s.io/gateway-name=heimdall -o jsonpath='{.items[0].metadata.name}')
outer=$(k -n "$edge" get svc -l gateway.networking.k8s.io/gateway-name=heimdall-edge -o jsonpath='{.items[0].metadata.name}')
[[ "$inner" == heimdall-nginx && -n "$outer" ]]
[[ $(k -n "$internal" get svc "$inner" -o jsonpath='{.spec.type}') == ClusterIP ]]
[[ $(k -n "$internal" get svc "$inner" -o jsonpath='{.spec.ports[*].nodePort}') == '' ]]
k -n "$edge" port-forward "svc/$outer" 18443:443 >"$work/p7-port-forward.log" 2>&1 &
pid=$!

call() {
  local target=$1
  shift
  curl --noproxy '*' --cacert "$work/p7-tls.crt" --connect-to "$target:443:127.0.0.1:18443" --max-time 8 \
    --silent --show-error -D "$work/p7-response" -o "$work/p7-body" -w "%{http_code}" "$@" "https://$target/"
}
stage="checking anonymous sign-in redirect"
for _ in $(seq 25); do
  if [[ $(call "$host" 2>/dev/null || true) == 303 ]]; then break; fi
  sleep 2
done
[[ $(call "$host") == 303 ]]
stage="checking authentication headers"
grep -qi '^location: https://github.com/login/oauth/authorize?' "$work/p7-response"
grep -qi '^set-cookie: __Host-heimdall-preview-login=.*HttpOnly.*Secure' "$work/p7-response"
stage="checking denied anonymous mutations and forged forwarding headers"
[[ $(call "$host" --data '' -H "X-Forwarded-Host: $signin") == 401 ]]
[[ $(call "unknown.$domain" -H "X-Forwarded-Host: $host") == 404 ]]

# Kind's ordinary e2e uses policy-enforcing kindnet. The same Pod proves
# DNS and connectivity to the public Gateway before checking the inner
# Gateway and auth Service. A failed Pod setup cannot satisfy the denial.
stage="checking network policy from a separate namespace"
k -n "$outsider" run private-gateway-probe --rm -i --restart=Never --image="$probe" --command -- sh -ec \
  "curl -ksS --max-time 8 --connect-to '$host:443:$outer.$edge.svc:443' 'https://$host/' >/dev/null
   if curl -sS --max-time 4 'http://$inner.$internal.svc/' >/dev/null; then exit 1; fi
   if curl -sS --max-time 4 'http://heimdall-preview-auth.$edge.svc:8080/' >/dev/null; then exit 1; fi"

stage="checking that sleeping previews cannot be reached"
k -n "$records" patch previewenvironment pr41 --subresource=status --type=merge -p '{"status":{"phase":"Sleeping"}}' >/dev/null
[[ $(call "$host") == 404 ]]
printf 'Private Gateway API passed anonymous login redirect, untrusted origin, internal bypass and sleeping-preview checks.\n'
