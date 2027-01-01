---
title: "Install"
linkTitle: "Install"
weight: 10
description: "Ways to install kubectl deck, shell completion and how to check the install."
aliases: ["/install.html"]
---

# Install

kubectl runs any executable named `kubectl-deck` on your PATH as `kubectl deck`. deck needs a kubeconfig with
access to a cluster, and nothing else installed on the cluster side.

## Ways to install

| Way | Command |
|-----|---------|
| krew | `kubectl krew install deck` |
| Release binaries | archives for Linux, macOS and Windows on amd64 and arm64, from the releases page, with a keyless Sigstore signature on `checksums.txt` and build provenance |
| From source | `go install github.com/kubemoot/kubectl-deck/cmd/kubectl-deck@latest` |

### From source

```sh
go install github.com/kubemoot/kubectl-deck/cmd/kubectl-deck@latest
# the binary is named kubectl-deck; make sure $(go env GOPATH)/bin is on your PATH
kubectl deck version
```

Releases up to 0.4.0 installed from the repository root.

### From a release archive

Download the archive for your system and `checksums.txt` with its `checksums.txt.sigstore.json`, then:

```sh
cosign verify-blob \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity 'https://github.com/kubemoot/kubectl-deck/.github/workflows/publish-release.yaml@refs/heads/main' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt
sha256sum --check --ignore-missing checksums.txt
tar -xzf kubectl-deck_*_linux_amd64.tar.gz
install -m 0755 kubectl-deck ~/.local/bin/
```

On Windows, unzip the archive and put `kubectl-deck.exe` in a folder on your PATH.

## GitHub Actions

The action in `setup/` installs deck on a runner (Linux, macOS or Windows on amd64 or arm64). It downloads the release
archive, verifies the signature of `checksums.txt` with cosign against the release workflow, checks the archive's
checksum, and puts `kubectl-deck` on the job's `PATH`. Pin it by the full commit sha of a release:

```yaml
jobs:
  smoke:
    runs-on: ubuntu-latest
    steps:
      # a step before this one writes the kubeconfig, with the context named below
      - uses: kubemoot/kubectl-deck/setup@<full commit sha> # <release tag>
        with:
          forwards: |
            grafana
            prometheus
          context: ci
      - run: curl -fsS "${DECK_GRAFANA_URL%/}/api/health"
```

The action runs `kubectl deck up`, which you can try in any terminal:

![A terminal runs kubectl deck up for Grafana with a curl command after two dashes: deck starts the forward, waits until Grafana answers, and curl prints 200. Then kubectl deck up with the env output prints the Grafana address as DECK_GRAFANA_URL and a ready line, and Ctrl+C stops the forward.](assets/deck-ci.gif)

| Input | Meaning |
|-------|---------|
| `version` | the release tag to install; empty takes the latest, which asks the GitHub API with no token (set it when the runner's address is rate limited) |
| `forwards` | entry names, one per line or separated by commas; empty only installs |
| `context` | the kubeconfig context of the forwards; needed with `forwards` |
| `wait-timeout` | passed to `kubectl deck up` as `--wait-timeout` (default `2m`) |

With `forwards`, the action runs `kubectl deck up <names> --context <context> -o env` in the background, waits until
every app answers (see [Waiting for the app](commands.md#waiting-for-the-app)) and adds each `DECK_<NAME>_URL` to the
job's environment for the later steps. The forwards stay up until the job ends. When one fails, the step fails with deck's
message. The action needs `kubectl` on the runner for `forwards`, and `unzip` on Windows.

## Upgrade and uninstall

| Installed with | Upgrade | Uninstall |
|----------------|---------|-----------|
| krew | `kubectl krew upgrade deck` | `kubectl krew uninstall deck` |
| Release archive | replace the binary with the newer one | delete `kubectl-deck` from your PATH |
| From source | run `go install` again | delete `kubectl-deck` from `$(go env GOPATH)/bin` |

Your settings file stays through both. `kubectl deck settings path` prints where it is.

## Completion

```sh
source <(kubectl-deck completion bash)                     # bash
kubectl-deck completion zsh > "${fpath[1]}/_kubectl-deck"  # zsh
kubectl-deck completion fish > ~/.config/fish/completions/kubectl-deck.fish
kubectl-deck completion powershell | Out-String | Invoke-Expression
```

To complete `kubectl deck <Tab>` through kubectl itself, put the `kubectl_complete-deck` script from the release
archive on your PATH and make it executable. krew installs it for you on Linux and macOS.

## Check

```sh
kubectl deck version
kubectl deck settings path
```

## What is supported

- **deck releases**: the latest release. Fixes, security fixes included, go into a new release rather than into older
  ones; `kubectl krew upgrade deck` takes it.
- **Kubernetes**: the minor versions the Kubernetes project itself supports. deck follows each client-go release, and
  client-go works with the API server one minor version either side.
- **Platforms**: Linux, macOS and Windows on amd64 and arm64, and WSL. The short test tier runs on all three operating
  systems on every change.
- **Help**: deck has one maintainer, and help is best effort. Questions go to
  [Discussions](https://github.com/kubemoot/kubectl-deck/discussions), bugs to
  [issues](https://github.com/kubemoot/kubectl-deck/issues), and vulnerabilities to private reporting as
  [SECURITY.md](https://github.com/kubemoot/kubectl-deck/blob/main/SECURITY.md) says.
