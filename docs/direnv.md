---
title: "The direnv pattern"
linkTitle: "direnv"
weight: 80
description: "Keep per-cluster settings in an .envrc without putting secrets in it."
aliases: ["/direnv.html"]
---

# The direnv pattern

direnv loads variables into your shell when you enter a folder. Many people keep per-cluster settings in an `.envrc`,
such as `KUBECONFIG`. deck works with that, and it keeps a firm line about secrets.

## What deck does

- deck reads the environment your shell gives it: `KUBECONFIG`, `XDG_CONFIG_HOME`, `KUBECTL_DECK_SETTINGS`, and the
  variable a settings entry names with `"source": "env"`.
- deck never reads, parses or runs an `.envrc` file itself, and never writes a secret to your environment or to a
  file.

## A per-project setup

```sh
# .envrc in a project folder
export KUBECONFIG="$PWD/.kube/config"
export KUBECTL_DECK_SETTINGS="$PWD/.deck.json"
```

After `direnv allow`, `kubectl deck` in that folder uses that kubeconfig and that menu.

## A password from a password manager

Keep the secret in the manager, not in the file. A settings entry can run a command you already trust and take its
standard output as the credential:

```json
{
  "name": "Router",
  "kind": "url",
  "url": "https://router.lan",
  "credential": { "source": "command", "command": ["pass", "show", "lab/router"] }
}
```

The command runs with no shell, its output is held in memory only long enough to copy it, and neither the output nor
its error text is logged.

Or take the secret from a variable direnv exports from a source such as your manager:

```json
{ "source": "env", "variable": "ROUTER_PASSWORD" }
```

Do not write the password itself in `.envrc` and commit it. The `.envrc` of a team project holds the names of things,
and each person's own direnv setup supplies the values.
