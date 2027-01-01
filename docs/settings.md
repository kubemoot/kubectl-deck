---
title: "Settings reference"
linkTitle: "Settings"
weight: 50
description: "The settings file: where it lives, pages, groups, entries and credentials."
aliases: ["/settings.html"]
---

# Settings reference

`kubectl deck settings` edits the file in your browser ([the settings page](usage.md#the-settings-page)).

![The settings page in a browser, on Entries. The categories are on the left, the list of your own entries with the buttons of the selected one is in the middle, and the form of a link entry named Runbooks is on the right, with its address, group, description and hotkey, and the Save changes and Discard changes buttons.](assets/deck-settings.png)

## Where the file is

deck looks, in order, at:

1. `--settings <path>`
2. the environment variable `KUBECTL_DECK_SETTINGS`
3. `kubectl-deck/settings.json` in your XDG config folder: `$XDG_CONFIG_HOME` when set, otherwise
   `~/.config` on Linux, `~/Library/Application Support` on macOS, `%AppData%` on Windows.

`kubectl deck settings path` prints the one in use. A missing file is an empty settings. deck creates the file
and its folder (mode `0700`) the first time you reorder, hide or delete something.

The file is written atomically with mode `0600`. deck runs the commands the file lists, so whoever can change it can
run a program as you: on Linux and macOS deck refuses to load a file that its group or everyone can write, or that
another user owns, or whose folder is in that state (another user could swap the file by renaming over it), and the error names the fix (`chmod 600 <file>`, `chmod 700 <folder>`, `chown $(id -u) <path>`). `--insecure-settings`
loads it anyway, with a warning, for the one case where you know why. Two decks that save at once do not lose each
other's changes: a lock file in the folder (`.settings.lock`, never removed) serializes the writes.
`kubectl deck settings edit` opens the file in your editor and validates your change before it replaces the file.

## The schema

The JSON Schema (draft 2020-12) is [settings.schema.json](settings.schema.json), with the address
`https://kubemoot.github.io/kubectl-deck/settings.schema.json`. Put it on the first line of your file and an editor with a
JSON language server completes and checks the file:

```json
{
  "$schema": "https://kubemoot.github.io/kubectl-deck/settings.schema.json",
  "entries": [],
  "overrides": []
}
```

The schema is the same one deck validates against; it is embedded in the binary. Unknown fields are errors, so a typo
shows up at once. Text fields refuse control characters.

## Top level

| Field | Meaning |
|-------|---------|
| `$schema` | the schema address |
| `settings.clipboardClear` | how long a credential stays on the clipboard before deck clears it if it is still there; a duration such as `45s` (default `45s`); `0s` keeps it |
| `settings.clipboard` | `false` copies no login to the clipboard (default `true`); the variable `KUBECTL_DECK_NO_CLIPBOARD` wins over it when set. It is an opt-out, not a lock: see [turning the clipboard off](usage.md#turning-the-clipboard-off) |
| `settings.checkLinks` | which links the menu probes to color their dot: `own` (default) probes your own entries, loopback addresses and the [public routes](discovery.md#public-routes-to-a-service) deck finds on the current cluster for a forwarded Service (one request to each route's host); `all` also probes links from annotations and the catalog; `off` probes none, and looks for no route. See [Security](security.md#the-link-check) |
| `settings.catalog` | `false` turns off the [built-in catalog](discovery.md#1-the-built-in-catalog) of well-known dashboards (default `true`) |
| `contexts.<name>.production` | `true` marks the kubeconfig context of that name as production: deck copies and sends no login there, opens only a vouched-for public route unless you ask for the port-forward, and shows a `PRODUCTION` banner (default `false`). See [Production clusters](production.md) |
| `banner` | `"default"`, `"off"`, or the path of an art file for the top of the text UI, plain or with ANSI color codes, at most 8 lines of 64 columns; one that is too big or unreadable falls back to the default. `false` and `true` still read as `"off"` and `"default"` |
| `bannerLink` | the address a click on the banner art opens in the text UI, an http or https address like every other address here; empty or absent opens deck's README. The version line under the banner always opens the releases page |
| `bannerColor` | the color of plain art: a name (`red`, `bright-cyan`) or a number from 0 to 255 |
| `skin` | the colors of the text UI: unset or `"k9s"` follows k9s, `"deck"` is deck's own theme, else a skin name or path ([Skin](#skin)) |
| `mouse` | `false` turns off the mouse in the text UI (default `true`); `"hover"` also highlights the row under the pointer |
| `motion` | `false` shows a still dot for a forward that is starting (default `true`) |
| `pages` | custom menus shown as tabs (each page may carry `showIn`, the contexts that list it; the All tab always shows); see [Pages, Groups and Entries](#pages-groups-and-entries) |
| `groups` | the order of the groups, empty groups, and the order of the entries in each group |
| `favorite` | the favorite entry of the All tab; each page keeps its own (see [Favorites](#favorites)) |
| `showAll` | `false` leaves out the All tab that is added last when pages exist (default `true`) |
| `entries` | entries you add to the menu |
| `overrides` | changes to discovered entries |
| `shared` | other people's files, by path or `https` address, that change how entries are listed; see [Shared files](#shared-files) |

## Skin

deck reads skins in the [k9s skin format](https://k9scli.io/topics/skins/). It uses no k9s code and copies no k9s skin
file: the skins it ships are written by deck from published palettes.

| `skin` | What deck draws with |
|--------|----------------------|
| unset, or `"k9s"` | the skin k9s is set to use (the default), and deck's own theme when k9s has none |
| `"deck"` | deck's own theme, always |
| a name, such as `"nord"` | `nord.yaml` in the k9s skins folder, else deck's built-in skin of that name, else deck's theme with a message |
| a path, such as `"team.yaml"` or `"~/skins/team.yaml"` | that file; a relative path starts at the settings file's folder |

The settings page names the first two choices "k9s's skin (the default)" and "deck's own colors", and says under the
choice which skin is in use.

`--skin` takes the same values for one run and wins over the file. A value with a path separator, or ending in `.yaml`
or `.yml`, is a path. `kubectl deck settings` and `kubectl deck settings validate` name the skin in use, who asked for
it, and where it was read: `built-in`, `k9s folder` or `file`.

### Built-in skins

| Name | Palette | License |
|------|---------|---------|
| `dracula` | [Dracula](https://draculatheme.com) | MIT, Copyright Dracula Theme |
| `solarized-dark` | [Solarized](https://ethanschoonover.com/solarized) | MIT, Copyright Ethan Schoonover |
| `solarized-light` | [Solarized](https://ethanschoonover.com/solarized) | MIT, Copyright Ethan Schoonover |
| `nord` | [Nord](https://www.nordtheme.com) | MIT, Copyright Sven Greb |
| `gruvbox-dark` | [Gruvbox](https://github.com/morhetz/gruvbox) | MIT/X11, Copyright Pavel Pertsev |

Every text element of each passes 4.5:1 contrast on its own background.

### Following k9s

deck takes the first skin named here, and looks the name up as above, so a built-in name needs no file:

1. the `K9S_SKIN` environment variable;
2. `k9s.skin` in k9s's file for the current context, `clusters/<cluster>/<context>/config.yaml` (k9s writes `:` and `/`
   in either name as `-`);
3. `k9s.ui.skin` in k9s's `config.yaml`.

When k9s is not there or names no skin, deck uses its own theme and says nothing in the menu. The same is true when the
skin k9s names cannot be used; `kubectl deck settings` and `kubectl deck settings validate` say why. A switch of
context asks again.

k9s's folders are `$K9S_CONFIG_DIR` when that is set, for everything. Otherwise:

| System | `config.yaml` and `skins/` | `clusters/` |
|--------|----------------------------|-------------|
| Linux | `$XDG_CONFIG_HOME/k9s`, else `~/.config/k9s` | `$XDG_DATA_HOME/k9s`, else `~/.local/share/k9s` |
| macOS | `$XDG_CONFIG_HOME/k9s`, else `~/Library/Application Support/k9s` | `$XDG_DATA_HOME/k9s`, else `~/Library/Application Support/k9s` |
| Windows | `$XDG_CONFIG_HOME/k9s`, else `%LOCALAPPDATA%\k9s` | `$XDG_DATA_HOME/k9s`, else `%LOCALAPPDATA%\k9s` |

A skin name is looked up in the first folder's `skins/`, then in the second's, then among the built-in skins.

### What a skin colors

| deck | Skin key, under `k9s` |
|------|-----------------------|
| plain text, and the background of the whole screen | `body.fgColor`, `body.bgColor` |
| banner | `body.logoColor` (your own colored art, and `bannerColor`, stay as they are) |
| header labels | `info.fgColor` |
| key hints | `frame.menu.fgColor`, `frame.menu.keyColor` |
| rule under the header | `frame.border.fgColor` |
| page tabs, open tab | `frame.crumbs.fgColor`, `bgColor`, `activeColor` |
| selected row | `views.table.cursorColor`, with whichever of the skin's text and background colors reads best on it |
| rows | `views.table.fgColor` |
| group headings | `views.table.header.fgColor` |
| up, and failed | `frame.status.addColor`, `frame.status.errorColor` |

deck paints `body.bgColor` under the whole screen, as k9s does; with none, or `default`, your terminal's background
stays. A color is a name, `#rrggbb` or `default` (your terminal's own). A key the skin lacks keeps deck's color for that
element; where that color is under 4.5:1 on the skin's background, the skin's text color takes its place. Keys not
listed here are ignored. A named color has its web value, not your terminal palette's.
`--no-color`, `NO_COLOR` and `TERM=dumb` turn every color off, a skin included.

A skin file is read as untrusted input: a regular file of at most 256 KiB, and only colors are taken from it. A skin
that is missing, unreadable or invalid leaves deck's own theme; one you named yourself also says why on the status line.

deck measures the [WCAG contrast](https://www.w3.org/WAI/WCAG22/Understanding/contrast-minimum.html) of each text the
skin colors. Under 4.5:1 the skin still applies, and deck says once, on the status line and in `kubectl deck settings`,
which elements fall short and by how much. An element drawn on your terminal's own background is not measured, because
deck does not know that color.

## Pages, Groups and Entries

The menu has three levels. **Pages** hold **groups**, and groups hold **entries**: a page can only add groups, and a group
can only add entries. Every entry belongs to exactly one group: the group it sets, else (for a discovered entry with no
override) the group of its catalog category, else `Other`.

`pages` is an ordered list of custom menus, each a tab of the text UI, each an ordered list of groups:

| Field | Meaning |
|-------|---------|
| `name` | the tab's name; required, unique without regard to case, and not `All` |
| `groups` | the groups the page shows, in this order; each group is listed once (without regard to case) |
| `favorite` | the favorite entry of the page: one entry name, as the menu shows it (see [Favorites](#favorites)) |

A page shows each of its groups in its order, with the group's entries in the group's order. A page that lists no group
shows nothing (its tab reads "Name (empty)" in the text UI). A group a page lists that no entry has and the file does not
list is a note in the menu header, not an error.

`groups` at the top of the file sets the order of the groups, keeps a group that has no entries, and gives the order of the
entries inside each group:

| Field | Meaning |
|-------|---------|
| `name` | the group's name; unique without regard to case |
| `entries` | the entries of the group in this order, by the name the menu shows; an entry not listed sorts after the listed ones, by name |

The All tab shows every group in group order (groups the file does not list follow, by name, with `Other` last). `J` and `K`
in the text UI move an entry inside its group and write that group's `entries`; `M` moves an entry to another group (type a new
name to make one). With no pages there is one page, All; with pages, an All tab is added last unless `"showAll": false`.
The page open last is remembered per kube context in `state.json` in `$XDG_STATE_HOME/kubectl-deck` (default
`~/.local/state/kubectl-deck`), apart from the settings file; it holds no entries and no secrets, and a damaged one is
forgotten. An empty name in any of these lists is refused.

Renaming a group in the settings page updates the pages that list it and the `group` of every entry and override that sets it,
in one save. Deleting a group moves its entries to `Other` and removes it from every page; deleting a page never deletes a group.

```json
{
  "pages": [
    { "name": "Homelab", "groups": ["Observability", "Storage"] },
    { "name": "Work",    "groups": ["Tickets", "Observability"], "favorite": "Jira" }
  ],
  "groups": [
    { "name": "Observability", "entries": ["Grafana", "Prometheus"] },
    { "name": "Storage" },
    { "name": "Tickets", "entries": ["Jira", "Wiki"] }
  ]
}
```

### Favorites

Each page can have one favorite entry, the one Ctrl+Enter, Shift+Enter or `o` opens in the text UI whatever is selected,
and `kubectl deck open --favorite --page <name>` opens from the command line. A page stores it as `"favorite": "Grafana"`;
the All tab, which is not in the file, stores its own as a top-level `"favorite"`. Marking another entry replaces the
favorite, and marking the favorite again clears it: press `*` on an entry in the text UI, press the star on an entry's row in the
settings page (its label reads "Make Grafana the favorite of Kubernetes"), or pick it in the page's Favorite list.

The favorite is a name. When that entry is not on the page right now (hidden, deleted, renamed outside the settings page,
not discovered on this cluster) the menu says "The favorite, Grafana, isn't on this page right now" and the setting stays
as it is. Renaming the entry in the settings page carries the favorite along, and deleting the entry clears it.

Tab, Shift+Tab and `1` to `9` switch between pages, and a last tab, All, shows everything.

## Entries

An entry has a `name` and a `kind`. Names are unique in the file. `kubectl deck up -- <command>` passes each forward's
address to the command as `DECK_<NAME>_URL` and `DECK_<NAME>_PORT` (see [Commands](commands.md#run-a-command-with-the-forwards)), so
two forwards you start together need names that differ in more than punctuation and case.

| Field | Used by | Meaning |
|-------|---------|---------|
| `name` | all | the menu name |
| `kind` | all | `forward`, `url` or `command` |
| `group` | all | the group the entry is in; the settings page offers the groups that exist and "New group..."; empty means `Other` |
| `description` | all | free text |
| `context` | all | the kubeconfig context this entry forwards into (the Cluster select of the settings page; empty is the cluster deck runs in); when deck runs in another context the entry shows disabled with a reason |
| `showIn` | all | the contexts that list this entry: a list of names. Omit it to list the entry in every context. A name that is not in your kubeconfig is kept |
| `hide` | all | hidden from the menu unless you press `a` |
| `tags` | all | up to 32 short words (`[a-z0-9-]`, at most 32 characters each) that select entries: `list --tag`, `tag:<t>` in the menu's filter |
| `namespace`, `target`, `remotePort` | forward | what to forward: `target` is `svc/<name>`, `deploy/<name>`, `rs/<name>`, `sts/<name>`, `ds/<name>`, `pod/<name>` or a label selector such as `app=grafana` (the kind is case-insensitive and may be `svc`, `service`, `services`, `deploy`, `deployment`, `deployments`, `po`, `pod` or `pods`; the name must be a valid Kubernetes name, so `svc/a=b` is read as a label selector and `svc/a b` is refused; `deploy/<name>` forwards to a ready pod of the Deployment, found through its selector); `remotePort` is a number or a port name |
| `localPort` | forward | the local port; omit it to let deck choose a free one |
| `path` | forward | a path to open, starting with `/` |
| `host` | forward | `localhost` opens the forward on plain `localhost`, for an application that pins its origin to `http://localhost:<port>`; omit it (or `entry`) to open on `<name>.localhost`, a host of its own, so dashboards keep their own cookies. The settings page offers it as "Opens on" |
| `via` | forward | `proxy` serves the page through the Kubernetes API server's proxy (`get` on `services/proxy` or `pods/proxy`), for clusters that refuse a port-forward; `forward` always uses a port-forward and never falls back; omit it to port-forward and use the proxy only when the cluster refuses the forward. HTTP and HTTPS ports only. The settings page offers it as "Reaches the page through" |
| `start` | forward | when the port-forward starts: `now` (the default) at once, `on-first-use` on the first connection to the local port. It applies to `up` and to a run with `--no-browser`, where deck holds a forward nobody has opened yet; opening with a browser is a first use. The settings page offers it as "The port-forward starts" |
| `login` | forward | how the credential reaches the application: `clipboard` (the default) copies it for you to paste; `header` has deck add it to each request as an `Authorization` header through a local proxy, and copy nothing. The settings page offers it as "The login reaches it by". See [Logging in without the clipboard](usage.md#logging-in-without-the-clipboard) |
| `url` | url | an `http` or `https` address |
| `command` | command | the program and its arguments as an array, run with no shell and no variable expansion |
| `user` | all | the user name to show with the credential hint |
| `key` | all | one letter or digit that opens the entry from the text UI; unique, and not a key the menu reserves: `j k J K g G h a d m M x c D y p r o s v q f R A` and `1` to `9` (the keys of the text UI's [key table](usage.md); the validation message names the key and what it does). `f` opens the list of live forwards and `R` chooses the pod of a forward. `p` opens the port-forward of an entry that has public routes. `R` is reserved: a settings file whose entry or override has the hotkey `f`, `p` or `R` is refused with a message naming the key, so pick another key for that entry; `e` is free |
| `credential` | forward, url | where the credential is read, below |

```json
{
  "entries": [
    { "name": "Grafana", "kind": "forward", "namespace": "monitoring", "target": "svc/grafana",
      "remotePort": "http", "path": "/", "user": "admin",
      "credential": { "source": "secret", "name": "grafana", "key": "admin-password" } },
    { "name": "Router", "kind": "url", "url": "https://router.lan" },
    { "name": "Hosts", "kind": "command", "command": ["pve-console", "--node", "pve1"] }
  ]
}
```

## Credentials

The file never holds a credential. It names where one is read.

| `source` | Fields | Reads |
|----------|--------|-------|
| `secret` | `name`, `key`, optional `namespace` | one key of a Secret; the namespace defaults to the entry's |
| `token` | `serviceAccount`, optional `namespace`, optional `ttl` | a short-lived ServiceAccount token from the TokenRequest API (10 minutes to 24 hours, default 1 hour; a minted token cannot be revoked before it expires) |
| `command` | `command` array | the standard output of a program you trust, such as a password manager |
| `env` | `variable` | an environment variable of the deck process |
| `none` | | nothing: no login is shown or copied, which is how to open an entry without touching the clipboard |

You wrote the settings file, so a `secret` there may name another namespace. The annotations the cluster
holds cannot: see [annotations](annotations.md).

## Overrides

An override changes a discovered entry, matched by the name it was discovered under.

| Field | Meaning |
|-------|---------|
| `name` | the discovered name to change |
| `rename` | a new menu name |
| `kind` | `forward`, `url` or `command`; a change drops the fields of the old kind |
| `group`, `description`, `user`, `context` | replacement text |
| `hide`, `key` | visibility and hotkey |
| `tags` | replaces the discovered entry's tags (from the `deck.kubemoot.org/tags` annotation) |
| `showIn` | the contexts the override applies in. An override with `showIn` applies only there and beats one without; the same name may be overridden once for all contexts and once for each set of contexts that do not overlap |
| `namespace`, `target`, `remotePort`, `localPort`, `path` | the forward's fields, as for an entry |
| `host` | `localhost` or `entry`: as for an entry, and `entry` turns off a `localhost` the catalog or an annotation chose. Omit it to keep what they chose |
| `via` | `forward` or `proxy`: as for an entry, and `forward` turns off a `proxy` the catalog or an annotation chose. Omit it to keep what they chose |
| `login` | `clipboard` or `header`: as for an entry. Omit it to keep what the entry has |
| `url`, `command` | the link's address, or the program of a command entry |
| `credential` | the credential to use instead of the annotation's; the file is trusted, so this can name any source (see [Security](security.md#the-settings-file-is-trusted)). An annotation's own credential stays in its object's namespace when the override changes the namespace or target |

A discovered entry comes from the [catalog, an annotation or both](discovery.md), and the file wins over both. The
values are checked by the rules entries follow: a target is `svc/<name>`, `deploy/<name>`, `rs/<name>`, `sts/<name>`, `ds/<name>`, `pod/<name>` or a selector, a `url` is an `http`
or `https` address and a `path` starts with one slash.

Reordering and hiding a discovered entry write an override. Deleting the override from the file puts the entry back.

## Shared files

A team can keep one file that names, groups and tags its dashboards, and each person lists it under `shared`:

```json
{ "shared": ["../team/deck.json", "https://example.org/team/deck.json"] }
```

A path is read from disk; a relative one starts at the folder of the settings file; `~` is not expanded. A file in
a git repository is a path inside your clone, or the raw `https` address of the file: deck runs no git. A shared file
looks like this:

```json
{
  "overrides": [{ "name": "Grafana", "rename": "Team Grafana", "group": "Observability", "tags": ["team"] }],
  "groups": [{ "name": "Observability", "entries": ["Team Grafana"] }]
}
```

It may set only what runs and reveals nothing: in an override, `name` (the discovered name to change), `rename`,
`group`, `description`, `hide` and `tags`; in a group, `name` and `entries`, which give the order. Every other field
(a command, a credential, an address, a port, `via`, a hotkey, another `shared` list) is ignored. The rest of the file
still applies, and each ignored field is reported once, by `list` and `up` on standard error, in the menu and by
`settings validate`, which exits with an error.

An override that matches no discovered entry, in your file or in a shared one, is reported the same way, but leaves the
file valid. `list` and `up` wrap these notes on the shared files and overrides, print at most three lines of them and
count the rest (`2 more: run kubectl deck settings validate`); a note longer than that prints whole. The menu shows one
line with their count, and its help (`?`) lists them.

The files apply in the order listed, a later one over an earlier one, and your own settings file over all of them: its
`overrides` win field by field, and the order in its `groups` comes first. To show an entry a shared file hides, press
Unhide on the settings page, or set `"hide": false` in your override. A shared file changes discovered entries only,
not the entries in your file. A new name is ignored when another entry has it, as its name or as the plain name before
its namespace was added, when your own settings give it to another entry, or when it holds characters or spaces that do
not show. A field that holds `null` is the same as one left out. One file gives at most 1000 overrides, 100 groups and
1000 names in a group. The settings page shows what the shared
files set on an entry, with the file it comes from, and never edits them. Moving an entry up or down in a group writes
that group's whole order to your file, which then wins over the shared order.

The detail pane of an entry (`i`) says which shared file set its name, group, description, tags or hiding.

A file fetched by address is read once in each run of deck. See [Security](security.md#shared-files) for what the fetch
sends and keeps.

## Upgrade notes

The text UI binds `p` to open the selected entry through its port-forward, so `p` is reserved and an entry or override whose `key` is `p` is refused. deck names the key and what it does and never rewrites the file for you: `kubectl deck settings validate` shows the message. Change that `key` to a free letter or digit, or remove it, and the file loads again.

While the help is open, `w` and `v` open deck's GitHub page and releases; a hotkey `w` still opens its entry from the menu.
