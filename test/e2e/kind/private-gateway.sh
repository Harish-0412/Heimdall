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
diagnose() {
  local result=$?
  if (( result != 0 )); then
    printf 'Private Gateway test failed while %s\n' "$stage" >&2
    k -n "$edge" get gateway,httproute,pods,services -o wide >&2 || true
    k -n "$internal" get gateway,pods,services -o wide >&2 || true
    k -n "$edge" describe httproute heimdall-private-previews >&2 || true
    k -n "$edge" logs -l app.kubernetes.io/name=heimdall-preview-auth --tail=20 >&2 || true
    k -n "$outsider" get pod private-gateway-probe >&2 || true
    k -n "$outsider" exec private-gateway-probe -- head -n1 /tmp/p7-response >&2 || true
  fi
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
stage="starting the client in an independent namespace"
k -n "$outsider" create configmap gateway-ca --from-file="ca.crt=$work/p7-tls.crt" >/dev/null
k -n "$outsider" apply -f - >/dev/null <<YAML
apiVersion: v1
kind: Pod
metadata:
  name: private-gateway-probe
spec:
  restartPolicy: Never
  automountServiceAccountToken: false
  containers:
    - name: probe
      image: $probe
      command: ["sleep", "1800"]
      volumeMounts:
        - {name: ca, mountPath: /p7-tls, readOnly: true}
  volumes:
    - name: ca
      configMap: {name: gateway-ca}
YAML
k -n "$outsider" wait --for=condition=Ready pod/private-gateway-probe --timeout=90s >/dev/null
probe_exec() { k -n "$outsider" exec private-gateway-probe -- "$@"; }

call() {
  local target=$1
  shift
  probe_exec curl --noproxy '*' --cacert /p7-tls/ca.crt --connect-to "$target:443:$outer.$edge.svc:443" --max-time 8 \
    --silent --show-error -D /tmp/p7-response -o /tmp/p7-body -w "%{http_code}" "$@" "https://$target/"
}
stage="checking anonymous sign-in redirect"
for _ in $(seq 25); do
  if [[ $(call "$host" 2>/dev/null || true) == 303 ]]; then break; fi
  sleep 2
done
[[ $(call "$host") == 303 ]]
stage="checking authentication headers"
probe_exec grep -qi '^location: https://github.com/login/oauth/authorize?' /tmp/p7-response
probe_exec grep -qi '^set-cookie: __Host-heimdall-preview-login=.*HttpOnly.*Secure' /tmp/p7-response
stage="checking denied anonymous mutations and forged forwarding headers"
[[ $(call "$host" --data '' -H "X-Forwarded-Host: $signin") == 401 ]]
[[ $(call "unknown.$domain" -H "X-Forwarded-Host: $host") == 404 ]]

# The verified TLS requests above establish the positive control. The same
# Pod must be denied at both internal DNS names, which must resolve before
# a connectivity failure can count as a denied request.
stage="checking network policy from a separate namespace"
for endpoint in "$inner.$internal.svc:80" "heimdall-preview-auth.$edge.svc:8080"; do
  probe_exec sh -ec '
    curl -s --max-time 4 "http://$1/" >/dev/null && exit 1
    result=$?
    # curl 28 is a network-policy drop. Other errors (including failed
    # DNS resolution and connection refusal) do not demonstrate isolation.
    test "$result" -eq 28
  ' sh "$endpoint"
done

stage="checking that sleeping previews cannot be reached"
k -n "$records" patch previewenvironment pr41 --subresource=status --type=merge -p '{"status":{"phase":"Sleeping"}}' >/dev/null
[[ $(call "$host") == 404 ]]
printf 'Private Gateway API passed anonymous login redirect, untrusted origin, internal bypass and sleeping-preview checks.\n'
