# Policy and operations

A cluster administrator creates a `ChangeFreeze` with a workload selector and schedules. CalendarGate evaluates local dates and business hours in the configured IANA time zone. An active policy blocks pod-template updates. With the `ScaleDown` action, the reconciler also pauses and restores Deployment and StatefulSet replicas.

Use `kubectl describe changefreeze` for status and conditions. Monitor controller logs, Kubernetes events and webhook availability when troubleshooting admission.

Limit writes to `ChangeFreeze` to trusted operators. Report suspected vulnerabilities through the [security policy](https://github.com/ahmershahdev/calendargate/blob/main/SECURITY.md).
