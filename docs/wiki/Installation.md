# Installation

Install the operator once per cluster. You need Kubernetes, Helm, cert-manager, and access to the configured operator image.

```sh
helm upgrade --install gate ./charts/calendargate \
  --namespace calendargate-system --create-namespace --wait
kubectl -n calendargate-system wait certificate/gate-calendargate-webhook \
  --for=condition=Ready --timeout=90s
kubectl apply -f config/samples/calendargate_v1alpha1_changefreeze.yaml
kubectl get changefreezes
```

See the [repository quick start](https://github.com/ahmershahdev/calendargate#quick-start) for CA injection checks and verification commands.
