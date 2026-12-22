# Contributing to kubectl deck

The process for issues, pull requests and commit conventions is on
[kubemoot.org](https://kubemoot.org/docs/community/contributing/). This page covers what is specific to this
repository.

## Commits and pull requests

- Conventional commits drive the version: `feat` is a minor bump; `fix`, `docs`, `chore` and `refactor` are patch;
  `feat!`, `fix!` or a `BREAKING CHANGE:` line is major.
- Sign off every commit (`git commit -s`); the DCO check refuses an unsigned one.
- Versions live only in git tags. Never write a version in a file: the binary reports `0.0.0` until a build stamps it.
- Release notes list only user-facing commits. Add the trailer `Release-Notes: keep` to a commit of another kind
  that users should read about.

## Build from source

You need the Go version named in `go.mod`.

```bash
make build        # build the ./kubectl-deck binary
make test         # the short tier, with coverage
make test-race    # the short tier with the race detector (needs CGO)
make lint         # golangci-lint
make architecture # the ADL rules and their fitness functions
make hooks        # install the pre-commit gate (gofmt + lint)
make verify       # what CI's short gate runs: tidy check, build, tests, lint
```

Run `make verify` before every push. See [TESTING.md](TESTING.md) for the tiers.

## Quality gates

- `golangci-lint` with `gocyclo` (cyclomatic complexity of 10 or less), `gocognit` (cognitive complexity of 15 or
  less, tests included), `goconst`, `dupl`, `revive`, `gofmt` and `goimports`. SonarQube judges the same rules later,
  so write code that passes them the first time: no repeated string literals, no backtracking regular
  expressions, no empty catch-alls, no commented-out code.
- `forbidigo` and `depguard` hold the architecture rules at edit time: no `os/exec` outside `internal/execx`, no
  listener outside `internal/loopback`, no direct printing, no file writes outside `internal/config`, `internal/lock`
  and `internal/clipboard`.
- No secret literal in code, settings, docs or tests. Build a fake credential at run time in a test.
- Every new feature, function or type ships with tests for expected and unexpected input, in the same pull request,
  and with its documentation.

## Architecture rules

The rules are in the files in [architecture/adl/](architecture/adl/), one line each, with a fitness function in
`architecture/fitness/` and a violation fixture in `architecture/fixtures/`. See
[architecture/README.md](architecture/README.md). Never delete a check or a fixture to make a build pass: change the
rule's ADL line, its function and its fixture together, and say why in the pull request.

A pull request that removes a test, or a command or flag listed in `architecture/surface/inventory.txt`, fails the
`no-silent-removal` check unless a commit says so on purpose: a `feat!:` subject, a `BREAKING CHANGE:` line or a
`Removes:` line naming it. Regenerate the inventory with
`go run ./hack/surface-inventory > architecture/surface/inventory.txt` in the same pull request.

## Settings schema

The JSON Schema is embedded from `internal/config/schema/settings.schema.json` and published as
`docs/settings.schema.json`. After you change it, run `make docs-schema`; a test fails when the two differ.

## Writing

Plain, direct sentences. No em or en dashes. File names use ASCII letters, digits, spaces, hyphens, underscores and
periods only. Write Kubemoot and kubectl deck in prose, `kubectl-deck` for the binary and repository.

## Brand files

The logo copies under `.github/assets` come from the Kubemoot brand repository and are checked by
`scripts/brand-sync.sh check` against `brand.lock`. Never edit one by hand.
