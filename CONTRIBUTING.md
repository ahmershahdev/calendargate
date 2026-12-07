# Contributing

Create a branch from `main` and keep each pull request focused on one milestone item. The repository uses squash merges with resolved review conversations.

Install the Go version declared in [go.mod](go.mod) and the command-line tools listed in [README.md](README.md). Use fakes for external calendar data in tests. When changing API types or markers, regenerate and commit the manifests and deep-copy code.

```sh
make manifests generate
make test
make lint
helm lint charts/calendargate
make test-e2e IMG=calendargate:e2e
```

Include a regression test and summarize the observed behavior in the pull request. Send private security reports using the [security policy](SECURITY.md). Participation follows the [code of conduct](CODE_OF_CONDUCT.md).
