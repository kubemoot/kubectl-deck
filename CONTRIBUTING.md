# Contributing to kubectl deck

deck is an independent kubectl plugin. It is hosted in the Kubemoot GitHub organization, but it needs nothing from
Kubemoot and you need to know nothing about Kubemoot to use it or work on it. Everything you need to contribute is on
this page and in [TESTING.md](TESTING.md).

deck is new, so every issue, question and pull request helps.

## How to contribute

- **Questions and ideas:** [Discussions](https://github.com/kubemoot/kubectl-deck/discussions).
- **Bugs:** press `!` in deck, or open an [issue](https://github.com/kubemoot/kubectl-deck/issues/new/choose).
- **Security problems:** report them privately, as [SECURITY.md](SECURITY.md) describes.
- **Changes:** open a pull request. For anything larger than a fix, open an issue or a discussion first, so the design
  is agreed before you write the code.

## Roles and decisions

| Role | Held by | Responsibilities |
|------|---------|------------------|
| Maintainer | Jonathan Johnson (`@javajon`) | decides what goes in, reviews and merges pull requests, publishes releases, handles security reports and code of conduct concerns |
| Contributor | anyone | issues, discussions and pull requests |

The maintainer decides, in the pull request or issue where the question is raised. Everyone who takes part follows the
[code of conduct](https://kubemoot.org/docs/community/code-of-conduct/) of the organization that hosts deck.

## How deck is built

deck is one Go binary that runs on your machine. `main.go` starts the commands in `internal/cmd`.

| Part | Packages | What it does |
|------|----------|--------------|
| Finding entries | `cluster`, `discovery`, `annotate`, `shared`, `config`, `entry` | read the cluster, the catalog, annotations and the settings files into one list of entries |
| Showing them | `menu`, `pages`, `tui`, `sanitize` | arrange the entries and draw them; only cleaned rows reach the terminal |
| Opening one | `session`, `forward`, `proxy`, `browser`, `credential`, `clipboard` | hold the port-forward or proxy, copy the login, open the browser |
| Settings page | `settings` | a local web server that edits the settings file |
| Doors to the system | `execx`, `loopback`, `lock` | the only places that start programs and open listeners, and the lock records |

`internal/repocheck` holds only tests: of the krew manifest, the release workflows and signing, the reproducible build
settings and the roadmap. `auth_plugins_medium_test.go` stays beside `main.go`, because it builds and runs that package.

The command line and the text UI drive the same packages. The rules that hold the structure are in
[architecture/adl/](architecture/adl/), and the security design is in [docs/security.md](docs/security.md).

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

A release build strips debug symbols. `make build LDFLAGS=` keeps them.

Builds are reproducible: `-trimpath` keeps build paths out of the binary, and the date stamped into it is the commit's.
To verify, build one tag twice with the Go version `go.mod` names and compare the checksums:

```sh
git checkout vX.Y.Z
make build VERSION=X.Y.Z && sha256sum kubectl-deck
make build VERSION=X.Y.Z && sha256sum kubectl-deck
```

For every platform of a release, run `GITHUB_REPOSITORY=kubemoot/kubectl-deck goreleaser build --clean` twice at the
tag and compare `sha256sum dist/*/kubectl-deck*` from the two runs.

Run `make verify` before every push. See [TESTING.md](TESTING.md) for the tiers.

## Coding standards

- Go follows [Effective Go](https://go.dev/doc/effective_go) and
  [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments). `gofmt` and `goimports` set the format, and
  `golangci-lint` with [.golangci.yml](.golangci.yml) enforces the rest; a finding fails CI. CI does not lint files
  behind the `medium` build tag.
- Shell scripts follow what [ShellCheck](https://www.shellcheck.net/) reports. CI runs it on the scripts under
  `architecture/` only.
- The settings page's JavaScript, HTML and CSS have no linter. The browser tests check the page's behavior and
  accessibility.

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
`scripts/brand-sync.sh check` against `scripts/brand.lock`. Never edit one by hand.
