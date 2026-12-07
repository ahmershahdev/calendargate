#!/usr/bin/env bash
set -euo pipefail

cluster="${KIND_CLUSTER_NAME:-calendargate-e2e-$$}"
image="${IMG:-calendargate:e2e}"
namespace=calendargate-system
context="kind-$cluster"
export KUBECONFIG
KUBECONFIG="$(mktemp)"
if kind get clusters | grep -Fxq "$cluster"; then
  echo "kind cluster $cluster already exists" >&2
  rm -f "$KUBECONFIG"
  exit 1
fi
cleanup() {
  status=$?
  if (( status != 0 )); then
    kubectl --context "$context" -n "$namespace" get pods,certificates || true
    kubectl --context "$context" -n "$namespace" logs -l app.kubernetes.io/name=calendargate --tail=50 || true
  fi
  kind delete cluster --name "$cluster" || true
  rm -f "$KUBECONFIG"
  return "$status"
}
trap cleanup EXIT

node_image="${KIND_NODE_IMAGE:-kindest/node:v1.35.8@sha256:07b2536e30b803ed61d1677a79df6115f798ce64c80f9e22f6ed45afd09323c0}"
kind create cluster --name "$cluster" --wait 180s --image "$node_image"
kube() { kubectl --context "$context" "$@"; }
kube apply -f https://github.com/cert-manager/cert-manager/releases/download/v1.21.1/cert-manager.yaml
kube -n cert-manager rollout status deployment/cert-manager-webhook --timeout=180s
kube -n cert-manager rollout status deployment/cert-manager-cainjector --timeout=180s
kube -n cert-manager rollout status deployment/cert-manager --timeout=180s

docker build -t "$image" .
kind load docker-image "$image" --name "$cluster"
helm upgrade --install gate charts/calendargate --kube-context "$context" --namespace "$namespace" --create-namespace \
  --set-string "image.repository=${image%:*},image.tag=${image##*:}" --set-string reconcileInterval=2s --wait --timeout 240s
kube -n "$namespace" wait certificate/gate-calendargate-webhook --for=condition=Ready --timeout=90s
kube wait "validatingwebhookconfiguration/gate-calendargate-$namespace" \
  --for='jsonpath={.webhooks[0].clientConfig.caBundle}' --timeout=90s
kube create namespace production
kube create namespace staging
kube -n production create deployment scheduled --image=registry.k8s.io/pause:3.10.2 --replicas=2
kube -n staging create deployment scheduled --image=registry.k8s.io/pause:3.10.2
for environment in production staging; do
  kube -n "$environment" create role deployer --verb=get,patch --resource=deployments
  kube -n "$environment" create rolebinding deployer --role=deployer --user="$environment-deployer"
done
kube -n production create rolebinding reviewer --clusterrole=view --user=reviewer
kube --as=reviewer -n production get deployment/scheduled
rollout_patch='{"spec":{"template":{"metadata":{"annotations":{"calendargate.ahmershah.dev/e2e":"dry-run"}}}}}'
if result="$(kube --as=reviewer -n production patch deployment/scheduled --type=merge --patch "$rollout_patch" --dry-run=server 2>&1)"; then
  echo "Expected Kubernetes RBAC to deny the reviewer, got: $result" >&2
  exit 1
fi
if ! grep -F 'User "reviewer" cannot patch resource "deployments"' <<< "$result"; then
  printf '%s\n' "$result" >&2
  exit 1
fi
kube --as=production-deployer -n production patch deployment/scheduled --type=merge --patch "$rollout_patch" --dry-run=server

today="$(date -u +%F)"
cat <<EOF | kube apply -f -
apiVersion: calendargate.ahmershah.dev/v1alpha1
kind: ChangeFreeze
metadata:
  name: e2e-freeze
spec:
  selector:
    namespaces: [production]
  extraDates: ["$today"]
  action: ScaleDown
EOF

kube wait freeze/e2e-freeze --for='jsonpath={.status.active}=true' --timeout=60s
kube -n production wait deployment/scheduled --for='jsonpath={.spec.replicas}=0' --timeout=60s
kube --as=staging-deployer -n staging rollout restart deployment/scheduled
if result="$(kube --as=production-deployer -n production rollout restart deployment/scheduled 2>&1)"; then
  echo "Expected rollout denial, got: $result" >&2
  exit 1
fi
grep -F 'rollout blocked by ChangeFreeze e2e-freeze' <<< "$result"
kube wait freeze/e2e-freeze --for='jsonpath={.status.blockedChanges}=1' --timeout=60s
metrics="$(MSYS2_ARG_CONV_EXCL=/api/v1 kube get --raw "/api/v1/namespaces/$namespace/services/http:gate-calendargate-metrics:metrics/proxy/metrics")"
grep -F 'calendargate_blocked_rollouts_total 1' <<< "$metrics"
grep -F 'calendargate_active_freezes 1' <<< "$metrics"

kube delete freeze/e2e-freeze
kube -n production wait deployment/scheduled --for='jsonpath={.spec.replicas}=2' --timeout=60s
kube --as=production-deployer -n production rollout restart deployment/scheduled
