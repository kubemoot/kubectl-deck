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
| From source | `go install github.com/kubemoot/kubectl-deck@latest` |

### From source

```sh
go install github.com/kubemoot/kubectl-deck@latest
# the binary is named kubectl-deck; make sure $(go env GOPATH)/bin is on your PATH
kubectl deck version
```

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
