# CalendarGate

CalendarGate is a Kubernetes operator for holiday-aware change freezes. A cluster-scoped `ChangeFreeze` defines when and where rollouts are blocked. A validating webhook evaluates pod template updates to Deployments, StatefulSets, and DaemonSets. A reconciler can also pause Deployment and StatefulSet replicas for the duration of a freeze.

The [web companion](web/) includes an interactive policy simulator and a copyable example. Start it locally with `node web/serve.mjs` and open [the simulator](http://127.0.0.1:4173/).

## Quick start

Use Kubernetes 1.35 or later, Helm, cert-manager, and a reachable CalendarGate image. Install one operator per cluster. Use a dedicated namespace because CalendarGate excludes the operator namespace and Kubernetes system namespaces from rollout enforcement and replica management.

```sh
helm upgrade --install gate ./charts/calendargate \
  --namespace calendargate-system --create-namespace --wait
kubectl -n calendargate-system wait certificate/gate-calendargate-webhook \
  --for=condition=Ready --timeout=90s
kubectl wait validatingwebhookconfiguration/gate-calendargate-calendargate-system \
  --for='jsonpath={.webhooks[0].clientConfig.caBundle}' --timeout=90s
kubectl apply -f config/samples/calendargate_v1alpha1_changefreeze.yaml
kubectl get changefreezes
```

The bundled chart defaults to the release image at `ghcr.io/ahmershahdev/calendargate:v0.1.0`. Before that image is published, build an image, make it available to your cluster, and set `image.repository` and `image.tag` in the Helm command. `make test-e2e IMG=calendargate:e2e` builds and loads a local image automatically for kind.

The sample covers workloads with `release-tier=protected` in the `production` namespace. It leaves rollouts open on weekdays from 09:00 inclusive to 17:00 exclusive, UTC, and freezes all day from December 24, 2026 through January 1, 2027.

## Policy behavior

| Field | Behavior |
| --- | --- |
| `businessHours` | Rollouts are open only on the configured weekdays and between the start and end times. An overnight window belongs to the weekday on which it starts. |
| `extraDates`, `calendars` | A date from any configured source freezes the whole local day. Policies without business hours use UTC. |
| `allowedDates` | Opens the full local day for that policy, including weekends and holidays. Other matching policies can still block a rollout. |
| `selector` | Limits enforcement by namespace and workload metadata labels. Omitting either constraint matches every value of that dimension. |
| `action` | `Block` rejects pod template changes. `ScaleDown` also sets the desired replica count of matching Deployments and StatefulSets to zero. DaemonSets support rollout blocking. |

On a scale-down, CalendarGate stores the original replica count in the workload annotation `calendargate.ahmershah.dev/original-replicas`. It restores that value once no matching policy still requires scale-down. If a matching schedule cannot be evaluated, replicas already paused stay paused until the schedule resolves. Avoid running autoscalers or other automation that writes desired replicas for the same workloads during a freeze. Before uninstalling the operator, delete the scale-down policies and wait for replicas to be restored.

Admission is fail-closed for matching rollouts when a required schedule cannot be evaluated. Workload creation, deletion, and updates that leave the pod template unchanged pass through. Use Kubernetes RBAC to restrict who can change policies or modify the workload labels used to select them.

Status shows the current freeze and the next known boundaries, forecast up to 366 days ahead. While a freeze is active, its upcoming end appears in `nextFreezeEnd`. The `Ready` and `Active` conditions show evaluation results. Actual denials emit Kubernetes events and increment the Prometheus counter `calendargate_blocked_rollouts_total`. CalendarGate also exposes `calendargate_active_freezes`. The per-policy `blockedChanges` status counter is best effort.

## Holiday calendars

A country calendar can specify a subdivision and categories.

```yaml
calendars:
  - country: PK
    subdivision: PB
    categories: [public]
```

Set `holidayOps.url` to the root of a [HolidayOps instance](https://github.com/ahmershahdev/holidayops) and optionally set `holidayOps.tokenSecret` to a Secret in the operator namespace. CalendarGate requests `/api/v1/holidays/` with the country, year and optional filters. The default cache refresh interval is six hours.

To use a market calendar such as `calendars: [{market: XNYS}]`, map the market code to a HolidayOps company calendar in `holidayOps.marketCalendars`, for example `{XNYS: "<company-calendar-id>"}`. The company calendar supplies the market closure dates and requires a HolidayOps token with access to it. Half days are excluded from all-day freezes.

For an independent market data source, set `holidayOps.marketURL`. It receives the `market`, `year` and optional `categories` query parameters for unmapped markets and returns JSON such as `{"holidays":[{"date":"2026-12-25"}]}`.

## Development

Use Go 1.27.4, Node.js 24, GNU Make and Bash. The kind suite also needs Docker, kind, kubectl and Helm.

```sh
make manifests generate
make test
make lint
make build
helm lint charts/calendargate
make test-e2e IMG=calendargate:e2e
```

`make test` runs the Go unit and envtest admission suites and the simulator tests. The kind suite installs cert-manager and the Helm chart, exercises a blocked rollout, and confirms replica restoration. A version tag on `main` triggers GitHub Actions to build the Linux AMD64 and ARM64 image, package the Helm chart and publish the installer.

For a local controller, run `make run ARGS="--webhook-cert-path=/path/to/certs --leader-elect=false"` with a Kubernetes context and serving certificate. `make build-installer IMG=your-registry/calendargate:tag` builds the Kustomize installer.

## License

Apache-2.0. Country calendars are provided by HolidayOps, which uses the [Python `holidays` library](https://github.com/vacanza/holidays).
