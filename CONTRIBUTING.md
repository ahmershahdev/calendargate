# Contributing

Open an issue for each milestone item before starting work. Create a branch from `main`, keep the pull request focused on that issue, and link it with `Closes #<issue-number>` in the description. Squash merge after the `verify` and `kind` checks pass and review conversations are resolved.

Install the Go version declared in [go.mod](go.mod) and the command-line tools listed in [README.md](README.md). Use fakes for external calendar data in tests. When changing API types or markers, regenerate and commit the manifests and deep-copy code.

```sh
make manifests generate
make test
make lint
helm lint charts/calendargate
make test-e2e IMG=calendargate:e2e
```

Include a regression test and summarize the observed behavior in the pull request. Send private security reports using the [security policy](SECURITY.md). Participation follows the [code of conduct](CODE_OF_CONDUCT.md).
