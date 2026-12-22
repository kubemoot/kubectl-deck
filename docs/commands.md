---
title: "Commands"
linkTitle: "Commands"
weight: 40
description: "Every kubectl deck command and the global flags."
aliases: ["/commands.html"]
---

# Commands

Every command also prints this help with `--help`, with runnable examples.

## Global flags

These flags work on every command.

| Flag | Meaning |
|------|---------|
| `--kubeconfig` | the kubeconfig file (default `KUBECONFIG`, then `~/.kube/config`) |
| `--context` | the kubeconfig context; deck resolves it once at start and keeps it |
| `-n`, `--namespace` | a namespace to read when you cannot list all namespaces |
| `--settings` | the deck settings file (default `KUBECTL_DECK_SETTINGS`, then `settings.json` in the XDG config folder) |
| `--insecure-settings` | load a settings file that other users can write or that another user owns |
| `--no-browser` | start no browser: print the address to open |
| `--no-banner` | no banner at the top of the text UI |
| `--no-color` | no color in the text UI |
| `--no-motion` | no animation in the text UI: a starting forward shows a still dot |
| `--no-mouse` | no mouse in the text UI |

## `kubectl deck`

The text UI. See [usage](usage.md).

```sh
kubectl deck
kubectl deck --context staging -n monitoring
```

## `kubectl deck list`

Print the menu without the text UI, as an aligned table like `kubectl get`. Nothing is cut off: a long target widens its column.
The line with the context and the cluster, and the notes about a menu that may be short, go to standard error even when
standard output is a pipe, so a pipe gets only the table.

| Flag | Meaning |
|------|---------|
| `-o`, `--output` | `text` (default), `wide`, `name` or `json` |
| `--no-headers` | leave out the header line of the table |
| `--all` | include hidden entries |
| `--page` | list only the entries of this page |
| `--all-contexts` | include entries that show only in other contexts (see [Contexts](usage.md#contexts)) |

```text
$ kubectl deck list
NAME      GROUP        KIND      TARGET
Argo CD   -            url       https://argo.example
Grafana   Monitoring   forward   mon/svc/grafana :http
```

The default columns are NAME, GROUP, KIND and TARGET. `-o wide` adds PAGE (the pages the entry shows on), STATE (the
forward's state in words, with a dot before them on a terminal that takes color, none with `NO_COLOR` or when output is
piped), LOCAL (the local port of a forward that is up), SOURCE (`catalog`, `annotation`, `settings` or `override`, the same words as the detail pane; `-o json` gives the finer values `service`, `httproute`, `ingress`, `file` and `override`) and LOGIN (who
logs in, or where the credential is read, never the credential itself) and SHOW IN (the contexts that list the entry, `All` when none is named). `-o name` prints the names one to a line, for scripts.

```sh
kubectl deck list
kubectl deck list -o wide
kubectl deck list -o name | xargs -n1 kubectl deck open
kubectl deck list --no-headers
kubectl deck list --all
kubectl deck list --page lab
kubectl deck list -o json | jq -r '.[].name'
```

The JSON rows hold only cleaned text: `name`, `group`, `description`, `kind`, `where`, `credential`, `status`,
`reason`, `disabled`, `refused`, `source`, `context`, `showIn`, `hidden`, `key`, `target`, `remotePort`, `localPort`, `opens`, `login`, `openable`, `editable`. A credential is shown as where it is read, never its value.

## `kubectl deck open <name>`

Open one entry. The name matches exactly, then without regard to case; two case-insensitive matches are refused.

```sh
kubectl deck open grafana
kubectl deck open "Argo CD" --context staging
kubectl deck open grafana -n monitoring
kubectl deck open grafana --page lab
kubectl deck open "grafana (monitoring)"
kubectl deck open --favorite
kubectl deck open --favorite --page lab
```

`--favorite` opens the favorite entry of a page instead of one you name: the page given with `--page` (`All` is the All tab), else
the page open last in this context, else the first page. When the page has none, or the favorite is hidden or not on the
page right now, the command says so and opens nothing.

When deck starts the forward it keeps running until you press Ctrl-C, reports state changes on standard error, and
then stops the forward. When another terminal already holds the forward, `open` opens the browser and returns.

When two entries share a name in different namespaces, no entry keeps the plain name: the menu shows each as
`name (namespace)`. `open grafana` then refuses the ambiguous name and lists the qualified ones; pass `-n monitoring`
or the qualified form `"grafana (monitoring)"`.

## `kubectl deck settings`

With no subcommand, start the [settings page](usage.md#the-settings-page) and open it in your browser. It listens on `127.0.0.1` only, stops
when you close the page, when no page opens within a minute, or on Ctrl+C, and asks in this terminal before a command added in the
browser is saved.

| Command | What it does |
|---------|--------------|
| `settings path` | print the settings file's path, whether or not the file exists |
| `settings validate` | check the file against the schema and the rules a schema cannot state; a missing file is valid |
| `settings edit` | open a copy in `$VISUAL` or `$EDITOR` (`vi`, or `notepad` on Windows), validate it, and put it in place only if it is valid |

`settings edit` splits the editor command on spaces and runs it with no shell, so `EDITOR='code --wait'` works. When
the edit is invalid, the file stays as it was and the error names the copy that holds your edit.

## `kubectl deck version`

Print the version, commit, build date and the repository address. The version comes from the git tag at build time.

## `kubectl deck completion bash|zsh|fish|powershell`

Print a completion script. See [install](install.md#completion).

## `kubectl deck clipboard-clear` (hidden)

deck starts this itself, detached from your terminal, after it copies a credential. It waits, then clears the
clipboard only if the clipboard still holds the same content, compared by SHA-256. `--sha256 -` reads the
fingerprint from standard input so it never appears in a process list. You do not run it by hand.
