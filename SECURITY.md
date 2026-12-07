# Security policy

Security fixes target the latest published minor release. Before the first release, fixes land on the default branch.

Report a suspected vulnerability privately to [support@ahmershah.dev](mailto:support@ahmershah.dev). Include the operator and Kubernetes versions, the affected component, and the smallest configuration needed to understand the issue. Remove credentials, webhook private keys, and identifying workload data.

CalendarGate uses Kubernetes RBAC and a validating admission webhook. Limit access to create, update, or delete the cluster-scoped `ChangeFreeze` resource to trusted operators. Serve the companion website over HTTPS and keep the operator image, cert-manager, and Kubernetes on supported releases.

Coordinate public disclosure with the maintainer. The project website is maintained by [Syed Ahmer Shah](https://ahmershah.dev/).
