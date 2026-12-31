# AGENTS.md

Guidance for AI coding agents working in this repository. People start with [CONTRIBUTING.md](CONTRIBUTING.md).

kubectl deck is a kubectl plugin in Go (Cobra, Bubble Tea, client-go). It lists the web UIs a cluster runs and opens
them. It is a client only: it uses the access of the user's kubeconfig, installs nothing in the cluster and never writes
the kubeconfig.

The full rules, as ADL, are in [.claude/CLAUDE.md](.claude/CLAUDE.md). The ones an agent trips over most:

- **Tests ship with the change.** `go test -short ./...` (also with `-race`) for every change; a package with
  concurrency also runs `go test -race -count=20 ./internal/<pkg>`. Medium tests: `go test -tags medium -run Medium ./...`.
  The kind tier (`scripts/e2e-kind.sh`) uses a throwaway `KUBECONFIG`, never the user's own.
- **Architecture rules are code.** `make architecture` runs the rules in `architecture/adl/` against generated fitness
  functions. Never hand-edit `architecture/fitness/*.sh`; a red rule means the change is wrong, not the rule.
- **Generated files.** The README's sample screen and catalog come from tests
  (`UPDATE_README=1 go test ./internal/tui ./internal/discovery`); `architecture/surface/inventory.txt` from
  `go run ./hack/surface-inventory` when a flag or command changes; `docs/settings.schema.json` from `make docs-schema`.
- **Lint.** `golangci-lint run ./...` and `--build-tags medium`; `go vet` also with `GOOS=windows` and `GOOS=darwin`.
  Cognitive complexity 15, cyclomatic 10, no repeated string literals, no sleeps as flow control.
- **Security invariants.** No credential is logged, written to a file or put in the settings file; commands never run
  through a shell; text from the cluster passes the sanitizer before it is drawn; a credential annotation names only a
  Secret or ServiceAccount in its own namespace. [docs/security.md](docs/security.md) has the threat model.
- **Never remove** a user-facing command, flag, key, documented behavior or test without the maintainer's decision.
- **Commits** are conventional (`feat:`, `fix:`, `docs:`) and signed off (`git commit -s`). Versions live only in git
  tags; never write a version into a file.

Documentation for users is in [docs/](docs/), and the site build is `make site`. For an agent that answers questions
about deck rather than changing it, the docs are published as
[llms.txt](https://kubemoot.github.io/kubectl-deck/llms.txt) and
[llms-full.txt](https://kubemoot.github.io/kubectl-deck/llms-full.txt).
