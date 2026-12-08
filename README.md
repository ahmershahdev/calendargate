<p align="center">
  <img src="web/mark.png" width="96" height="96" alt="CalendarGate logo">
</p>

<h1 align="center">CalendarGate</h1>

<p align="center">Holiday-aware rollout freezes for Kubernetes</p>

<p align="center">
  <a href="#quick-start"><strong>Quick start</strong></a> ·
  <a href="#policy-simulator">Simulator</a> ·
  <a href="#architecture">Architecture</a> ·
  <a href="https://github.com/ahmershahdev/calendargate/wiki">Wiki</a> ·
  <a href="https://github.com/ahmershahdev/calendargate/releases/latest">Release</a>
</p>

<p align="center">
  <a href="https://ahmershah.dev/projects/calendargate">Project page</a> ·
  <a href="https://ahmershah.dev/projects/calendargate/walkthrough-720.mp4">Walkthrough video</a> ·
  <a href="https://ahmershah.dev/blogs/calendargate-case-study-holiday-aware-rollout-freezes-for-kubernetes">Case study</a> ·
  <a href="https://ahmershah.dev/blogs/the-hour-that-happens-twice">Article: The hour that happens twice</a>
</p>

A cluster-scoped `ChangeFreeze` defines when and where rollouts are blocked. CalendarGate's validating webhook evaluates pod-template updates to Deployments, StatefulSets, and DaemonSets. Its reconciler can pause Deployment and StatefulSet replicas during a freeze and restore them when the freeze ends.

## Quick start

Use Kubernetes 1.35 or later, Helm, cert-manager, and a reachable CalendarGate image. Install one operator per cluster. Use a dedicated namespace because CalendarGate excludes the operator namespace and Kubernetes system namespaces from rollout enforcement and replica management.

### Install the Helm chart

The chart and sample below use the same release, `v0.1.0`.

```sh
curl -fLO https://github.com/ahmershahdev/calendargate/releases/download/v0.1.0/calendargate-0.1.0.tgz
helm upgrade --install gate ./calendargate-0.1.0.tgz \
  --namespace calendargate-system --create-namespace --wait
kubectl -n calendargate-system wait certificate/gate-calendargate-webhook \
  --for=condition=Ready --timeout=90s
kubectl wait validatingwebhookconfiguration/gate-calendargate-calendargate-system \
  --for='jsonpath={.webhooks[0].clientConfig.caBundle}' --timeout=90s
```

### Apply an example policy

```sh
kubectl apply -f https://raw.githubusercontent.com/ahmershahdev/calendargate/v0.1.0/config/samples/calendargate_v1alpha1_changefreeze.yaml
kubectl get changefreezes
```

The sample covers workloads with `release-tier=protected` in the `production` namespace. It leaves rollouts open on weekdays from 09:00 inclusive to 17:00 exclusive, UTC, and freezes all day from December 24, 2026 through January 1, 2027.

The [installation guide](https://github.com/ahmershahdev/calendargate/wiki/Installation) covers the standalone manifest, server-side admission checks, and uninstalling. For a source checkout, use `./charts/calendargate` and set `image.repository` and `image.tag` to an image available to your cluster.

## Policy simulator

The simulator evaluates the sample policy in the browser. Choose a date and time to see the rollout decision and copy the policy YAML.

<p align="center">
  <img src="docs/images/desktop.png" width="960" alt="Desktop simulator showing a blocked rollout on December 24">
</p>
<p align="center"><em>Desktop simulator during the year-end freeze.</em></p>

<details>
<summary>Mobile preview</summary>

<p align="center">
  <img src="docs/images/mobile.png" width="354" alt="Mobile simulator showing an allowed rollout on December 23">
</p>
<p align="center"><em>Mobile simulator during an open business-hours window.</em></p>

</details>

To try the published simulator, run the container and open [localhost:4173](http://127.0.0.1:4173/).

```sh
docker run --rm --read-only --cap-drop=ALL --security-opt=no-new-privileges \
  -p 127.0.0.1:4173:4173 ghcr.io/ahmershahdev/calendargate-web:v0.1.0
```

From a source checkout, run `node web/serve.mjs` to serve the simulator directly.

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

## Documentation

- [Installation](https://github.com/ahmershahdev/calendargate/wiki/Installation) covers Helm, the standalone manifest, admission testing, and uninstalling.
- [Policy and operations](https://github.com/ahmershahdev/calendargate/wiki/Operations) covers calendar configuration, monitoring, and troubleshooting.
- [Contributing](CONTRIBUTING.md) covers the issue and PR workflow and local checks.
- [LLM index](llms.txt) and [full reference](llms-full.txt) provide the machine-readable documentation.

## License

[Apache-2.0](LICENSE). Country calendars are provided by HolidayOps, which uses the [Python `holidays` library](https://github.com/vacanza/holidays).

Copyright © 2026 [Syed Ahmer Shah](https://ahmershah.dev/). Contact [support@ahmershah.dev](mailto:support@ahmershah.dev).
