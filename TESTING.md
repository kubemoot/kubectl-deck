# Testing kubectl deck

Tests carry a tier. The short tier runs on every pull request and push; the medium and long tiers run when a release is
staged.

| Tier | What it uses | Command | Runs |
|------|--------------|---------|------|
| short | fakes: client-go fake clientsets, fake backends, a fake clock and timer; no network, no Docker | `make test`, `go test -short ./...` | every pull request and push, on Linux, macOS and Windows |
| medium | real local sockets and real processes: loopback listeners, a second process holding an OS file lock | `make test-medium` (`go test -tags medium -run Medium ./...`) | Staging, on six platforms |
| long | a real Kubernetes API in a throwaway kind cluster | `make test-long` (`scripts/e2e-kind.sh`) | Staging, on amd64 and arm64 Linux |

## Browsers

The settings page is tested in two engines, both in Staging and both with the same tests: every category and the
new-item forms under axe-core in the light and dark themes, the forms, and the page used by keyboard alone.

| Engine | Runs on | Command |
|--------|---------|---------|
| Chrome, stable | Linux | `make test-browser` (`DECK_CHROME` names another Chrome binary) |
| WebKit, the engine of Safari, through Playwright | macOS | `make test-browser-webkit` (needs Node) |

WebKit is driven by `internal/settings/testdata/webkit/bridge.mjs`; its `package-lock.json` pins Playwright, and with it
the WebKit build. On macOS the keyboard walks press Option+Tab, which in Safari reaches links as well as fields.
Playwright's WebKit is Safari's engine and not Safari itself.

Without `DECK_BROWSER_TEST=1`, a browser that does not start skips the tests; with it, they fail.

## Rules

- A new feature, function, method or type ships with unit tests for expected and unexpected input.
- Tests do not sleep to wait for something. A test waits on a state (a channel, a status update) and ends the moment it
  holds. Timeouts are safety nets and are never raised to fix a flake: find the missing state transition.
- Packages with concurrency also run with the race detector many times: `make test-race-concurrent` runs
  `forward`, `lock`, `clipboard`, `session` and `loginproxy` with `-race -count=20`.
- Fake credentials are built at run time, never written as literals, so no secret scanner can mistake a fixture for a leak.
- Terminal text is tested with the escape sequences a hostile cluster could send, and the test checks none reaches the output.
- A fuzz target (`FuzzXxx`) runs its seed corpus in the short tier and fuzzes briefly in Staging.

## The long tier

`scripts/e2e-kind.sh` makes a kind cluster with its own `KUBECONFIG` in a temporary directory, and its own
`XDG_CONFIG_HOME` and `XDG_RUNTIME_DIR`. It never reads or writes your `~/.kube`, and it never touches any other
cluster. It then deploys an annotated web server and checks, with a stand-in for the browser that records the address
it is given:

1. `kubectl deck list -o json` shows the entry;
2. `kubectl deck open` opens a loopback address that reaches the pod;
3. after the pod is deleted, the same address reaches the replacement;
4. an interrupt stops deck, closes the port and leaves no lock record;
5. the settings page works, driven the way a browser drives it;
6. `kubectl deck routes` judges the public routes of a Service, with the Gateway API and Traefik installed
   (`scripts/e2e-routes.sh`): an accepted HTTPRoute and an Ingress answer, a route of another namespace counts only with a
   ReferenceGrant, a route no Gateway accepted does not count, and a redirect to a sign-in is a login wall. deck runs in a
   container on kind's network, because it never asks a route on loopback.

It needs `docker`, `kind`, `kubectl`, `go`, `curl`, `jq`, `openssl` and `sha256sum`. Exit codes: 0 passed, 1 a check failed, 2 a tool is missing, 3
skipped (docker cannot be reached). Staging fails the job on a skip.

## Scripts and workflows

Every script has a test beside it, and `actionlint` and `shellcheck` run on the workflows and scripts. The scripts
the workflows depend on (`.github/scripts/test-*.sh`, `scripts/*.test.sh`) run in the short gate.

## Architecture checks

`make architecture` lints the ADL, checks that every rule has a function and a violation fixture, runs the
functions, and proves each fires on its fixtures. See [architecture/README.md](architecture/README.md).

## Static analysis and fuzzing

| Check | Runs |
|-------|------|
| `golangci-lint`, `govulncheck`, the race detector, the architecture rules | every pull request and push |
| CodeQL on the workflows (`actions`) | every pull request |
| CodeQL on Go and the workflows | Staging |
| SonarQube | every push to `main` |
| Fuzzing each `FuzzXxx` target briefly | Staging |
