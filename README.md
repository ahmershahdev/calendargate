# CalendarGate

A Kubernetes operator for holiday-aware change freezes. Teams stop deploying on public holidays, market closures
and outside business hours, mostly by hand. CalendarGate makes the freeze a resource in the cluster and enforces it.

## What it will do

- A `ChangeFreeze` custom resource: country or market calendars, business hours with a time zone, extra dates,
  and which namespaces and workloads it covers
- A validating admission webhook that rejects Deployment, StatefulSet and DaemonSet updates during a freeze
- Optional scale-down of non-critical workloads during a freeze
- Prometheus metrics and Kubernetes events for every blocked change
- Calendars from the HolidayOps API (built on the Python `holidays` library)

## Status

Not started. Milestones:

| Milestone | Scope |
|---|---|
| M1 MVP | `ChangeFreeze` CRD and a webhook that rejects Deployment updates on a listed date |
| M2 | Country and market calendars from HolidayOps, business hours and time zones |
| M3 | Scale-down, Prometheus metrics, events, status conditions |
| M4 | envtest and kind e2e tests, Helm chart, release |

## Stack

Go, kubebuilder and controller-runtime, admission webhooks, the Prometheus client, envtest, kind, Helm.

## License

Apache-2.0.
