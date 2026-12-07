<img src="web/mark.png" width="72" height="72" alt="CalendarGate logo">

# CalendarGate

CalendarGate is a Kubernetes operator for holiday-aware change freezes. A cluster-scoped `ChangeFreeze` defines when and where rollouts are blocked. A validating webhook evaluates pod template updates to Deployments, StatefulSets, and DaemonSets. A reconciler can also pause Deployment and StatefulSet replicas for the duration of a freeze.

[Installation wiki](https://github.com/ahmershahdev/calendargate/wiki/Installation) · [Operations wiki](https://github.com/ahmershahdev/calendargate/wiki/Operations) · [Releases](https://github.com/ahmershahdev/calendargate/releases) · [LLM index](llms.txt) · [Full reference](llms-full.txt)

## Quick start

Use Kubernetes 1.35 or later, Helm, cert-manager, and a reachable CalendarGate image. Install one operator per cluster. Use a dedicated namespace because CalendarGate excludes the operator namespace and Kubernetes system namespaces from rollout enforcement and replica management.

Download the matching Helm archive from the [release assets](https://github.com/ahmershahdev/calendargate/releases). Run these commands from a CalendarGate checkout with the archive in the current directory.

```sh
helm upgrade --install gate ./calendargate-0.1.0.tgz \
  --namespace calendargate-system --create-namespace --wait
kubectl -n calendargate-system wait certificate/gate-calendargate-webhook \
  --for=condition=Ready --timeout=90s
kubectl wait validatingwebhookconfiguration/gate-calendargate-calendargate-system \
  --for='jsonpath={.webhooks[0].clientConfig.caBundle}' --timeout=90s
kubectl apply -f config/samples/calendargate_v1alpha1_changefreeze.yaml
kubectl get changefreezes
```

The sample covers workloads with `release-tier=protected` in the `production` namespace. It leaves rollouts open on weekdays from 09:00 inclusive to 17:00 exclusive, UTC, and freezes all day from December 24, 2026 through January 1, 2027.

To install from source, use `./charts/calendargate` in place of the archive and set `image.repository` and `image.tag` to an image available to your cluster. To try it with a local image and test cluster, run `make test-e2e IMG=calendargate:e2e`.

## Architecture

```mermaid
flowchart LR
    Client["Rollout client"] --> API["Kubernetes API server"]
    API --> Webhook["Validating admission webhook"]
    Webhook -->|"Allow or deny"| API
    Webhook -->|"Read policies"| Policy["ChangeFreeze API"]
    Reconciler["CalendarGate reconciler"] -->|"Read policy and update status"| Policy
    Reconciler -->|"Pause or restore replicas"| Workloads["Deployments and StatefulSets"]
    Webhook --> Schedule["Schedule evaluator and calendar cache"]
    Reconciler --> Schedule
    Schedule --> HolidayOps["HolidayOps calendar API"]
```

### Policy data model

Kubernetes stores the desired policy in `spec` and the observed freeze in `status`. The selector can match many workloads, and a workload can match multiple policies. The scale-down annotation stores the original replica count on the affected workload.

```mermaid
erDiagram
    CHANGE_FREEZE ||--|| POLICY_SPEC : defines
    CHANGE_FREEZE ||--o| FREEZE_STATUS : reports
    POLICY_SPEC }o..o{ WORKLOAD : selects
    POLICY_SPEC {
        string action
        object selector
        object businessHours
        list calendars
        list extraDates
        list allowedDates
    }
    FREEZE_STATUS {
        boolean active
        datetime nextFreezeStart
        datetime nextFreezeEnd
        integer blockedChanges
        list conditions
    }
    WORKLOAD {
        string namespace
        map labels
        map annotations
    }
```

## Tech stack

| Layer | Tools |
| --- | --- |
| Operator | Go, Kubebuilder, controller-runtime, validating admission |
| Deployment | Kubernetes, cert-manager, Helm, Kustomize, Docker |
| Observability | Prometheus metrics, Kubernetes events, resource conditions |
| Website | HTML, CSS, browser JavaScript, Node.js |
| Verification | Go tests, envtest, kind, Playwright, GitHub Actions |

## Website simulator

Start the [web companion](web/) with `node web/serve.mjs` and open [the local simulator](http://127.0.0.1:4173/). Choose a date and time to see how the sample production policy evaluates a rollout and copy its YAML.

| Desktop | Mobile |
| --- | --- |
| <img src="docs/images/desktop.png" width="640" alt="Desktop simulator showing a blocked rollout on December 24"> | <img src="docs/images/mobile.png" width="180" alt="Mobile simulator showing the freeze and example manifest"> |

The website container runs as an unprivileged user. Bind it to the loopback interface for local use.

```sh
docker build -f web/Dockerfile -t calendargate-web .
docker run --rm --read-only --cap-drop=ALL --security-opt=no-new-privileges \
  -p 127.0.0.1:4173:4173 calendargate-web
```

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
make coverage-web
make build
helm lint charts/calendargate
make test-e2e IMG=calendargate:e2e
```

`make test` runs the Go unit and envtest admission suites and the simulator tests. `make coverage-web` reports Node branch coverage. The kind suite defaults to Kubernetes 1.35, installs cert-manager and the Helm chart, checks access as a production deployer, staging deployer, and read-only reviewer, and verifies replica restoration. Set `KIND_NODE_IMAGE` to test a different node image.

Run the website container and three independent Chromium sessions with the Docker test.

```sh
(cd test/e2e && npm ci && npx playwright install chromium)
bash test/e2e/web-docker.sh
```

For a local controller, run `make run ARGS="--webhook-cert-path=/path/to/certs --leader-elect=false"` with a Kubernetes context and serving certificate. To generate the installer with a custom image, run `make build-installer IMG=your-registry/calendargate:tag`.

## Release artifacts

A version tag on `main` triggers release verification. GitHub Actions publishes the operator and website images for Linux AMD64 and ARM64 to `ghcr.io/ahmershahdev/calendargate` and `ghcr.io/ahmershahdev/calendargate-web`. The [GitHub release](https://github.com/ahmershahdev/calendargate/releases) includes the Helm archive and `install.yaml` generated from the Kustomize installer.

## License

[Apache-2.0](LICENSE). Country calendars are provided by HolidayOps, which uses the [Python `holidays` library](https://github.com/vacanza/holidays).

Copyright © 2026 [Syed Ahmer Shah](https://ahmershah.dev/). Contact [support@ahmershah.dev](mailto:support@ahmershah.dev).
