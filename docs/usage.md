---
title: "Usage"
linkTitle: "Usage"
weight: 20
description: "The text UI, how opening works, contexts, scripts and accessibility."
aliases: ["/usage.html"]
---

# Usage

Where the entries come from is on its own page: [How deck finds dashboards](discovery.md).

## The text UI

`kubectl deck` with no command opens the text UI. The header shows the context and cluster deck pinned when it
started. Under it is the menu, one line per entry: name, group, kind, where it goes, and its state.

Before the menu, deck asks the context's API server once, and shows `connecting to <context>` while it does. When the
server cannot be reached, the menu starts at once with the entries of your settings file and two notes such as
`docker-desktop: cannot reach https://127.0.0.1:6443` and `reason: connection refused`. Links and commands work; a forward fails with
the same reason. Nothing of the cluster is listed until you start deck again.

![The text UI on a small test cluster. The header shows the context, cluster, user, Kubernetes version and page, the key hints and the deck banner. The menu lists Headlamp, Hello and Grafana in groups with Grafana selected, and the details pane shows its Service, the address it opens, where the login is read from and the state of its pods.](assets/deck-menu.png)

| Key | Action |
|-----|--------|
| up, down, `j`, `k` | move |
| Enter | open the entry; a public route to its Service that was checked and answers as a web page ([discovery](discovery.md#public-routes-to-a-service)) opens in place of the port-forward |
| Space | open a panel with the selected entry's details, at any width (see [Layout](#layout)) |
| `p` | open the selected entry through its port-forward even when a public route answers; on a link an annotation made with a login, forward to the annotated Service and use it; any other link has no forward, and deck says so |
| Ctrl+Enter, Shift+Enter, `o` | open the page's favorite entry, whatever is selected. Ctrl+Enter and Shift+Enter work where the terminal tells them from Enter (a terminal with the kitty keyboard protocol); `o` works in every terminal. A terminal without that protocol that sends Ctrl+Enter as Ctrl+J still works |
| `M` | move the selected entry to another group: a picker of the groups, type to filter, Enter chooses, Esc cancels; a name no group has makes a new group |
| `x` | switch the context: a picker of the kubeconfig's contexts with cluster, user and namespace, the current one marked; type to filter, Enter switches, Esc cancels. Clicking the Context line in the header opens it too. Only deck's session changes: the kubeconfig and its current-context are never written |
| `*` | make the selected entry the favorite of this page, or clear it when it already is; the row shows a star and the detail pane says "favorite on this page" |
| `J`, `K`, Shift+Up, Shift+Down | move the entry down or up inside its group; the order is saved to the settings file |
| `g`, `G`, Home, End, PgUp, PgDn | the first row, the last row, a screenful up or down. The pickers and the forwards panel take the same keys (in a picker's filter `g`, `G`, `j` and `k` are text, and PgUp, PgDn, Home and End still move) |
| `h` | hide the entry, or unhide it when hidden rows are shown; saved to the settings file |
| `a` | show or hide the hidden entries |
| `.` | show the HTTP Services of the namespace in place of the menu, or go back to it (see [When nothing is found](#when-nothing-is-found)) |
| `:` | press `:` in the menu to type a deck command without leaving it: what you would type after `kubectl deck` (`open`, `routes`, `status`, `annotate`, `stop` or `doctor`), such as `status grafana` or `routes headlamp`. It starts filled with `open` and the selected entry; Enter runs it and its output shows in a panel that scrolls. Up and down recall earlier commands of this run, Ctrl+U clears the line, Ctrl+W deletes a word, Home and End move the cursor, and typing `routes`, `status`, `annotate`, `stop`, `doctor` or `open` and a space replaces the filled line; Esc closes it (see [CLI and menu](#cli-and-menu)) |
| `=` | why the selected entry's page does not load, and how to fix it, as `doctor` prints it |
| `@` | the annotations of the selected entry's Service, as `annotate` prints them |
| `/` | filter the page by name, group or description (fuzzy), and by tag with `tag:<t>` words; Enter keeps the filter, Esc clears it |
| a hotkey | the letter or digit an entry's `key` names opens that entry |
| `f` | open a panel over the menu listing every forward that is up, in any terminal (see [Live forwards](#live-forwards)) |
| `R` | choose the pod the selected forward goes to (see [Choosing the pod of a forward](#choosing-the-pod-of-a-forward)) |
| `r` | check the links again |
| `c` | set the login of the selected entry, in the settings page |
| `s` | open the [settings page](#the-settings-page) in your browser; the menu keeps running |
| Tab, Shift+Tab, `1` to `9` | next page, previous page, or that page (see [Pages](#pages)) |
| `d` | delete a settings entry; press `y` to confirm |
| `D` | duplicate the selected entry into a new one in the settings page |
| `y` | copy the selected entry's address (never its credential) |
| `m` | turn mouse capture off or on, so the terminal can select text |
| Shift+Left, Shift+Right | move the current page left or right in the tab bar; the order is saved |
| `?` | list every key, the hotkeys and the repository, every line wrapped to the width, the keys grouped as Move around, Open, Look, Change, Arrange, and Help and quit. The help scrolls when it does not fit: up, down, `j`, `k`, PgUp, PgDn, `g`, `G`, Home, End and the wheel; a dim line shows where you are ("lines 1-30 of 62, ↓ for more"). `?`, Esc or `q` closes it, and other keys do nothing (Ctrl+C still quits). `w` opens deck on GitHub and `v` its releases |
| `!` | report a bug or request a feature, from the menu or the help (not while typing a filter, and not inside a picker or the forwards panel): a small panel asks which (`b` or `f`, Esc cancels), then deck shows what it would fill in (see [Report a bug or request a feature](#report-a-bug-or-request-a-feature)) |
| Esc | cancel a picker, a panel or a question; in the filter, clear it |
| `q` | quit, and stop every forward this deck started |

`d` deletes only entries that live in your settings file. A discovered entry cannot be deleted from here,
because the cluster would bring it back; hide it instead.

### When nothing is found

When discovery finds no entry, the menu says so and offers the Services of the namespace (the context's, or `-n`):
`.` shows every Service with a port that looks like HTTP, and `.` again goes back. A port looks like HTTP when its name
or `appProtocol` is `http`, `https`, `web`, `ui`, `http2`, `h2c` or `kubernetes.io/h2c`, or its number is 80, 443, 8080,
8443, 3000 or 9090. `.` works on any menu. Enter opens a row as `kubectl deck open svc/<name>` does, with its checks,
and shows what it said; `p` opens the port-forward even when a public route answers. The rows are not saved anywhere, so
the keys that change the settings file do nothing on them. The same list on the command line is
`kubectl deck list --all-services`.

### Layout

On a terminal 100 columns wide or more, the list is on the left and a detail pane is on the right, with one thin
vertical divider and no borders. The pane shows the selected entry's kind and target, its local and remote port, the
address it opens, the login (the user, and where the credential is read from, for example "admin, password from
sonarqube/sonarqube-admin"; the secret itself is never shown), where it came from (`catalog`, `annotation` with the object it sits on, such as "annotation on HTTPRoute grafana", `settings` or `override`; when a shared file renamed, regrouped, described, hid or tagged the entry, a `shared` line for each of those names the file, by path or address),
its state and its last result. The public routes to the entry's Service are lines of the pane too. For a forward to a Service or a workload the pane ends with why its pods are or are not ready, under the routes
(see [Why a pod is not ready](#why-a-pod-is-not-ready)). Under 100 columns the pane is gone: under the list, a forward has one status line, its readiness ("ready" when any pod is, else why not) and how many public routes it has (left out until they are looked for, and with `checkLinks` `"off"`), cut to the width, above the two dim lines of its description and address.

At any width, Space opens a panel over the menu with everything the pane shows for the selected entry: the target and ports, the login, the routes, and the readiness, pods, probes, restarts and endpoints. It scrolls like the forwards panel (up, down, `j`, `k`, PgUp, PgDn, `g`, `G`, Home, End and the wheel), and Space, Esc or `q` closes it.

Each row starts with a dot for its state:

| Dot | Meaning |
|-----|---------|
| `●` | answering: a forward is up, or a link answered |
| `◉` | up elsewhere: a deck in another terminal holds the forward; `enter` opens its address |
| `○` | not checked, or idle, or disabled |
| `◌` | a forward is starting (the dot turns while it starts) |
| `◍` | no answer: a forward is lost, or a link did not answer |
| `◐` | the link answers, but its certificate is not trusted on this machine (a self-signed or private certificate) |
| `▲` | the link answered with a 4xx or 5xx status |

Every dot is one cell wide. The detail pane's state line shows the same dot and its words, and `?` lists them all. When a link fails only on its certificate, deck sends one more HEAD with verification off, purely to tell this state from no answer; it opens the address in your browser as usual, and the browser does its own verification.

When deck loads, and when you press `r`, it checks the links of your own entries and loopback addresses once, and the public routes of your forwarded Services (links from annotations and the catalog get no dot unless `"settings": {"checkLinks": "all"}`; `"off"` checks none): one HEAD request (a 405 or 501 answer counts as
reachable), with a 3 second limit, no credentials and no redirects followed. A failed check only changes a dot;
it never blocks the menu. There is no polling.

### Hotkeys

Give an entry or an override a `key` (one letter or digit) and pressing it opens that entry from anywhere in the menu.
A key must be unique and may not be one the menu reserves, `f` (the live forwards) and `R` (the pod chooser) among them (the list is in [the settings reference](settings.md#entries)); the
settings file is refused otherwise, with a message that names the key and what the menu does with it. `?` lists the hotkeys.

### The screen

Everything that is not the list lives in one fixed header at the top, and the list and its detail pane fill the rest.
At 132 columns and wider it reads like this (from 121 columns the banner is the narrow one):

```text
Context prod                                   enter Open            d Delete              w Wiki                  ╥──┐┐┐ ╥──┐┐┐ ╓──┐┐┐ ╥╥┌┌┌
Cluster api.prod.example:6443                 / Filter              m Mouse on                                  ║║║│││ ╟───   ║║║    ╟─┴┐┐┐
User    admin                                 tab Page              s Settings                                  ╨──┘┘┘ ╨──┘┘┘ ╙──┘┘┘ ╨╨╨┴┴┴
                                              h Hide                ? Help                                      vX.Y.Z
K8s     v1.35.1                               a Hidden              q Quit
Page    Kubernetes                            J/K Move              n SonarQube
─ Kubernetes [3]  Lab  ───────────────────────────────────────────────────────────────────────────────────────────────────────────
Quality                                                      │ SonarQube
> ● SonarQube                    forward  up (n)             │ code quality
Network                                                      │ kind    forward sonarqube/svc/sonarqube
  ▲ Router                       url                         │ ports   local 3000, remote 9000
  ◍ Wiki                         url       (w)               │ opens   sonarqube.localhost:3000/
                                                             │ state   ● answering

opened http://sonarqube.localhost:3000/
```

The left column has the context (with "(from --context)" when the flag chose it, "(switched in deck)" after an `x` switch,
and in amber "kubeconfig moved" when the kubeconfig's current context has moved to another one; deck never follows it), the API server, the kubeconfig user, the deck version, the Kubernetes
version (asked once at start, and left empty when the server does not answer) and the open page. The middle holds the
key hints, with the hotkeys of your entries after them; the right is the banner. Under the header, one rule line holds
the page tabs: the open page with the number of rows it shows, the others dimmed. The status line is at the bottom.

The header changes with the terminal. Under 121 columns the banner leaves it, and under 90 the key hints shrink to
`? help`. Under 24 rows the header is one line (context, page, `? help`). `?` always shows every key, and scrolls when the terminal is too short for all of it.

### Mouse

The mouse is on by default. `--no-mouse` or `"mouse": false` turns it off for good, and `m` toggles it for the session
(with it off, clicks do nothing and the terminal selects text as usual). Click a tab in the rule line to open its page.
Click the banner to open its link in the browser (deck's README unless `bannerLink` names another address), or the
version under it to open the releases page, which `bannerLink` never changes (the help shows the same links: `w` opens
deck on GitHub, `v` its releases). Click a row to select it, and click the selected row again to open it. The wheel
moves the selection, and clicking a key hint in the header presses its key. The header's `m` hint says the state now,
`Mouse on` or `Mouse off`. Where the header shows only `? help`, `mouse off` stands beside it while the mouse is off.
`m` leaves the status line as it is, so you can turn the mouse off to select a message there. The keyboard works as
before.

By default deck asks the terminal for clicks and the wheel only. With `"mouse": "hover"` it also highlights the row
under the pointer, which makes the terminal report every movement of the pointer.

## Local ports

A forward with no `localPort` listens on a port derived from a hash of the cluster, namespace, target and remote port, in 20000 to 29999, so the same dashboard has the same address every day. When that port is busy deck takes a free one and says so in the status line, together with what holds the busy port (see [A busy port](#a-busy-port)). Set `localPort` on an entry to choose one yourself.

### A busy port

When the usual port of an entry, or of a Service, workload or Pod opened by name, is taken, deck uses another and tells you what holds the usual one, so you know why a bookmark to it does not work this session. The same sentence is in the status line of the menu, in the detail pane (the `busy` line) and on standard error for `kubectl deck open`:

```text
the usual local port 24213 was busy, so port 24871 is used. Port 24213 is held by another kubectl deck (pid 4312, entry Grafana, context home, terminal tmux pane %3)
```

deck names a holder only when it can see it, and never guesses:

- **Another kubectl deck**, from its lock record: its pid, the entry, the context and the terminal, when it recorded one. A forward of the same deck that holds the port for another entry reads `this deck`.
- **A program** the operating system shows to you, such as `a kubectl port-forward (pid 4312)` or `the program python3 (pid 55)`. What deck can see differs by system, see [Platform notes](platforms.md#what-deck-can-see-of-a-busy-port).
- Otherwise **a process deck cannot see**.

Under WSL the sentence adds that a Windows program may hold the port and that deck cannot see Windows processes.

### Live forwards

Press `f` to open a panel over the menu listing every forward that is up, in any terminal (the menu stays visible around it, dimmed when the terminal has color; under 100 columns the panel takes the full width with a one-column margin, and with `NO_COLOR` or `TERM=dumb` its border is ASCII): the entry, where it goes, the local port, who holds it (this terminal, or another deck with its pid and terminal) and since when. The list follows forwards that come up or end while it is open. Records of decks that ended are counted at the bottom and never listed as up.

![The forwards panel over the dimmed menu. It lists the forwards to Grafana and Hello, each with its Service, local port, the terminal that holds it, the time it started and the context, and the keys to select, scroll, stop and close.](assets/deck-forwards.png)

| Key | Action |
|-----|--------|
| up, down, `j`, `k`, PgUp, PgDn, the wheel | select a forward; the list scrolls and a dim line shows the position when it does not fit |
| `g`, `G`, Home, End | the first or the last forward |
| `s` | stop the selected forward, when this deck started it |
| Esc, `f`, `q` | close the panel |

`s` stops the selected forward at once when this deck holds it. For a forward another terminal holds, the panel asks "Stop the forward to <target> held by another terminal (pid N)? y/n It stops only this forward.": `y` stops it and any other key cancels. The deck that holds it keeps running with its other forwards, and says `<entry> stopped by another terminal` (a menu in its status line). If it does not answer (an older or a hung deck), the panel asks a second time whether to stop the whole deck, and says how many other forwards stop with it. From a script or a shell, `kubectl deck stop` does the same (see [Commands](commands.md#kubectl-deck-stop-entry--kindname)). The same list, without the panel, is `kubectl deck list --forwards` (see [Commands](commands.md#live-forwards)).

### Sleep and network changes

A forward that was up and whose connection ended, on a laptop that slept or changed networks, reconnects on its own. deck
tries once more right away. When the cluster does not answer, the forward is `lost` with the reason, and deck does not
retry on a timer. It looks again when something changes:

- the pod watch opens again or delivers a change;
- the machine wakes from sleep (noticed when the wall clock has run ahead of the monotonic clock);
- the network addresses of the machine change;
- something connects to the forward's local port. deck holds the port while the forward is `lost` this way, closes that
  connection, and checks the cluster once. This works when your account may not watch pods; reload the page afterwards.

The forward shows `reconnecting`, then `up` or `lost`, and it keeps the same local port, so open browser tabs keep
working. When another program took the port meanwhile, the forward stays `lost` and names it. A forward that ended
because its pod went away, because access was denied or because you stopped it behaves as it always has. On some
systems the monotonic clock counts the time asleep, so a wake is noticed through the network change or the pod watch.

### Forwards that start on first use

`kubectl deck up --on-first-use`, or `"start": "on-first-use"` on an entry, binds the local port at once and starts the
port-forward when the first connection arrives (see [Commands](commands.md#kubectl-deck-up-name)). The state reads
`waiting for first use` until then. A later connection to a forward that is `lost` makes it check again. When the
cluster refuses the port-forward and your account may use the service proxy, the forward turns to the
[service proxy](#when-the-cluster-refuses-a-port-forward) as any other does; the address of an `https` port is then
`http`.

### Why a pod is not ready

"The page will not load" is often "no pod is ready". When a forward to a Service or a workload stays selected for a moment, the detail pane reads the cluster's record of its pods and shows it under the usual lines. Moving through the list reads nothing; a read is cancelled when the selection moves on. What was read is kept for its row, and the pane refreshes itself: while the entry stays selected, it reads again once what it shows is 15 seconds old, and `r` reads at once. Nothing is read for a link or a command entry. Under 100 columns the same read feeds the status line under the list and the Space panel.

```text
endpoints: 1 of 2 ready (1 serving, 0 terminating)
pod web-2: started no, not ready (ContainersNotReady: containers with unready status: [app]), restarts 3 (last OOMKilled 2h ago)
pod web-1: started yes, ready, restarts 0
probes of container app
startup: none
readiness: GET /healthz :8080 every 10s
liveness: tcp :8080 every 10s
latest probe failure: web-2, 2m ago: Readiness probe failed: HTTP probe failed with statuscode: 503
```

- **endpoints** counts the endpoints of the Service's EndpointSlices for the port the forward goes to: those ready, those serving (able to take traffic, which a terminating pod may still be) and those terminating. A forward to a workload has no endpoints, so the line reads `pods: 2 of 3 ready` and counts the Ready condition of its pods.
- **pod** lines list the pods that are not ready first, and at most four; `and N more` counts the rest. `started` is the serving container's `started` flag (`unknown` when the status has none). When the pod is not ready, the reason and message of its Ready condition follow. `restarts` is the total over the containers, with how the latest container end was told and how long ago.
- **probes** are the definitions in the pod spec of the serving container, the one that exposes the forward's port, else the first: `GET /healthz :8080 every 10s`, `tcp :5432 every 10s`, `grpc :9090 every 10s`, `exec every 10s` (the command is not shown), or `none`.
- **latest probe failure** is the newest `Unhealthy` event of those pods, with the kubelet's message cut to one line. Without the right to list events the line reads `probe events need list events`; the rest of the pane is unaffected.

deck never calls a probe endpoint. It only reads what the kubelet and the API server already recorded. When the pods cannot be read at all, the pane says `pods: could not be read` and why, on one line.

`kubectl deck open` prints the same cause in one line when it cannot start a forward and no pod is ready, for example `0 of 3 pods ready: Readiness probe failed: HTTP probe failed with statuscode: 503 (event 2m ago)` (see [Commands](commands.md#open-a-service-deployment-replicaset-statefulset-daemonset-or-pod)). With no event, the line gives the first pod's own reason.

Opening a Service looks at its pods first. When the Service's selector matches no pod (scaled to zero, for example), the open fails at once with `0 of 0 pods ready: the Service has no endpoints and no pod matches its selector`. When pods exist and none is ready, deck waits for one, because that can change, and says what it waits for: `waiting for a ready pod: 0 of 2 ready (readiness GET /healthz failing)`. `kubectl deck open` prints that once, when the wait starts; in the menu the status line keeps it up to date. A wait that runs out of time ends with `no pod became ready` and the readiness line. A Service with several ports waits the same way, before it looks at the ports.

### Choosing the pod of a forward

A forward to a Service or a workload goes to one Ready pod. To send it to a particular replica, for example the one that misbehaves, select the forward, which must be up in this terminal, and press `R`. A panel over the menu lists the pods behind that Service or workload, ready or not, with each pod's node, restarts, age and IP, and marks the pod the forward uses now. Up and down move, type `/` to filter, Enter restarts this terminal's forward to the chosen pod on the same local port, and Esc cancels.

- The detail pane shows the pod a running forward uses, on the `pod` line.
- A pod that is not Ready is listed and marked, and can be chosen: deck forwards to it and the detail pane says it is not Ready. A pod that is not Running cannot be forwarded to, and deck says so.
- The choice lasts for this run. The local port and the forward's lock stay as they are, and nothing is saved to the settings file. When the chosen pod is deleted, the forward reports that it is gone and does not move to another pod; choose again with `R`.
- A forward another terminal holds is not changed: `R` says that another terminal holds it. Choose the pod in that terminal, or stop the forward there first.
- A forward to a `pod/<name>` target has no replicas, so `R` says so.

The same choice from the command line is `kubectl deck open deploy/<name> --pod <pod>` or `--pick` (see [Commands](commands.md#choosing-the-pod)).

### When the cluster refuses a port-forward

A port-forward needs `create` on `pods/portforward`, and locked-down clusters often grant only `get` on `services/proxy`. When starting a forward is refused as Forbidden, deck asks the cluster whether you may `get` the Service's `services/proxy` (a Pod target, or a workload's chosen pod, `pods/proxy`). When you may, deck serves the page through the Kubernetes API server's proxy instead and prints one note that says so and why. Any other failure, and a review that says no, keeps the message you had before.

You can ask for the proxy yourself, for one run with `kubectl deck open svc/grafana -n monitoring --via proxy`, or for an entry with its `via` field (see [Settings](settings.md)). `--via forward` and `via: forward` never fall back: a refused forward is an error. A forward refused as Forbidden fails at once, with or without the fallback. The page opens at the same stable local port and the same lock as a port-forward, on `http://<name>.localhost:<port>`, and another terminal reuses it as it reuses a forward. The detail pane of the text UI shows `via  service proxy`.

How the proxy differs from a port-forward:

- Only HTTP and HTTPS ports. `--via proxy` to any other port is refused with a plain message, and the automatic fallback does not apply.
- The page is plain `http` on loopback whatever the remote scheme. The API server speaks to the pod.
- Requests run as you: the proxy sends them with your kubeconfig credentials. The verbs follow the HTTP method, so a page that logs in with a `POST` needs `create` on `services/proxy` too. A `GET` page needs only `get`.
- The API server removes the `Authorization` header before it reaches the pod, and deck drops `Authorization`, `Impersonate-*` and `X-Remote-*` headers from the browser's requests. A dashboard that logs in with a bearer header does not work through the proxy; the login you copy to the clipboard is used as it is for a port-forward.
- The API server rewrites root-absolute links in HTML to carry its `/api/v1/namespaces/...` prefix, so that prefix can show in the address bar. deck accepts prefixed paths and rewrites `Location` and cookie `Path` values that carry it, and passes WebSocket upgrades through. It does not rewrite page bodies.
- A workload goes through one Ready pod's pod proxy, chosen as for a forward; a Service goes through the service proxy.
- The protocol and response-time check goes through the proxy too, and its line ends with `through the service proxy`.

## Open any Service, workload or Pod

`kubectl deck open svc/<name>`, `deploy/<name>`, `rs/<name>`, `sts/<name>`, `ds/<name>` or `pod/<name>` opens the web page of a workload that is not an entry, with
`-n` for the namespace (a plain name that matches no entry is tried as a Service of that name), `--port` for the port and `--path` for the page. For a Service, deck first looks for a [public route](discovery.md#public-routes-to-a-service) that answers as a web page and opens it in place of the forward; `--forward` opens the forward. When there are several ports and none is named like a web page, deck looks at them all and opens the only one that serves a page, else lists them and asks for `--port`. Once the forward is up, deck looks at the forwarded
port once, prints what it is and how fast it answered (for example `HTTP 200 text/html in 42 ms`), and opens the browser
only when it is a web page; for a database or a gRPC port it keeps the forward running and prints the local address
instead. When the browser itself cannot start, deck keeps the forward it started (for an entry too), prints the error and the address, and waits for Ctrl-C. The rules, the port choice and the table of outcomes are in [commands](commands.md#open-a-service-deployment-replicaset-statefulset-daemonset-or-pod).

## No terminal

`kubectl deck` with no terminal on standard input or output prints "kubectl deck needs a terminal for its menu; use kubectl deck list or kubectl deck open <name>" and exits with status 2.

## Accessibility

The text UI is a full-screen program, which a screen reader reads poorly. These ways of working are supported and tested.

- **Linear mode.** `kubectl deck list` prints a table with one line per entry and `kubectl deck open <name>` opens one, with no screen drawing at all. `kubectl deck list -o json` prints the same data for a script or a reader that parses it. Use these when the menu is in your way.
- **Keyboard only.** Every action has a key; the mouse is optional. `--no-mouse`, or `"mouse": false` in the settings file, turns it off. By default deck asks the terminal for clicks and the wheel only. The row under the pointer is highlighted only with `"mouse": "hover"`, because that makes the terminal report every movement of the pointer, which floods a screen reader.
- **Plain output.** `NO_COLOR` set to anything, `TERM=dumb` or `--no-color` turns color off. With `NO_COLOR` or `TERM=dumb` deck also draws no banner and no box-drawing characters: the rule under the header is hyphens and the divider is a bar. Every state has a word as well as a dot: the detail pane says "answering", "no answer" or "certificate not trusted", and the legend in the help lists the dots.
- **Reduced motion.** `--no-motion`, `REDUCE_MOTION=1` or `"motion": false` shows a still dot for a forward that is starting instead of the turning one. `NO_COLOR` and `TERM=dumb` turn motion off by themselves.
- **Where you are.** The terminal cursor sits on the selected row, so a reader that follows the cursor follows the selection. A list longer than the screen scrolls around the selection, and the tab rule shows "5 of 40". `g` and `G`, `Home` and `End`, `PgUp` and `PgDn` move through it.
- **What changed.** The status line says in words when a forward comes up or is lost ("Grafana is up", "Grafana forward lost") and after a link check ("link check: 3 answering, 1 no answer"). Each message starts with "note:", "warning:" or "error:", so its kind does not depend on color.
- **Selecting and copying text.** While the mouse is captured the terminal cannot select text. Press `m` to turn mouse capture off (the header shows `m Mouse on` or `m Mouse off`, or `mouse off` beside `? help` on a narrow screen; `m` leaves the status line as it is) and the terminal selects as usual, and `m` again turns it on. Or use the terminal's own bypass: Shift+drag in Windows Terminal, GNOME Terminal and most Linux terminals, Option+drag in iTerm2 and Terminal.app. `y` copies the selected entry's address (never its credential) and says so in the status line. Every address in the detail pane and the status line is a link: ctrl+click opens it.
- **Narrow terminals.** Under 60 columns the header becomes one line and every row is cut to the width of the terminal.

The settings page (`kubectl deck settings`) has a "Skip to content" link, landmarks, a title that follows the page, fields tied to their error messages, and focus that moves to the new heading after each change. It reflows down to 320 pixels wide.

## Choosing the browser

deck opens a link with the program in `$BROWSER` first. The variable is read the way xdg-utils reads it: a list separated by colons, each item a program and its arguments, with `%s` replaced by the address (the address is added at the end when there is no `%s`). A program deck cannot find is skipped, and when none works deck uses the platform's own opener: `xdg-open`, `open`, `rundll32`, or on WSL the Windows browser. The same list opens the settings page.

With `--no-browser`, the menu, `kubectl deck open` and `kubectl deck settings` start no browser. They print the address as a link you can ctrl+click (an OSC 8 hyperlink; plain text when the terminal is not a terminal, or with `NO_COLOR` or `TERM=dumb`), and the menu shows it in its status line. deck never copies the address. The option means "do not open a browser", not "do not copy": when the entry has a credential, the login is still copied to the clipboard and cleared after `clipboardClear` (45 seconds by default). To copy nothing for an entry, give it, in an override in your [settings file](settings.md#overrides), `"credential": {"source": "none"}`; to copy nothing at all, see [turning the clipboard off](#turning-the-clipboard-off). A clipboard that keeps a history may keep the credential too: switch the history off for the apps you copy credentials into (see [security](security.md)).

### Skins

**If you use k9s, deck uses your k9s skin, including k9s's skin for the current cluster. Nothing to set up.** A switch
of context takes that context's skin.

To choose otherwise:

- **The settings page** (`s` in the menu, or `kubectl deck settings`), under Appearance: **k9s's skin (the default)**,
  **deck's own colors**, one of the built-in skins, a skin of your k9s skins folder, or a skin file. A line under the
  choice names the skin in use, and says "from k9s" when deck follows k9s. A swatch table shows each skin's colors.
- **The `skin` setting** in the [settings file](settings.md#skin), such as `"skin": "nord"`.
- **`--skin`**, for one run: `kubectl deck --skin solarized-light`.

deck ships five skins, written by deck from each palette's published colors. It copies no k9s skin file.

| Name | Palette and license |
|------|---------------------|
| `dracula` | [Dracula](https://draculatheme.com), MIT |
| `solarized-dark` | [Solarized](https://ethanschoonover.com/solarized), MIT |
| `solarized-light` | [Solarized](https://ethanschoonover.com/solarized), MIT |
| `nord` | [Nord](https://www.nordtheme.com), MIT |
| `gruvbox-dark` | [Gruvbox](https://github.com/morhetz/gruvbox), MIT/X11 |

A name is looked up in your k9s skins folder first, so your own copy of a skin wins over deck's. A skin file of your
own, in the [k9s skin format](https://k9scli.io/topics/skins/), is named by its path: `"skin": "~/skins/team.yaml"`.
`"skin": "deck"`, or `--skin deck`, keeps deck's own theme.

**Which skin wins:** `--skin`, then the `skin` setting, then k9s's own skin, then deck's theme.

**Without k9s**, deck uses its own theme until you name a skin; the built-in names and skin files work the same.

**Low contrast.** When a skin's text is under 4.5:1 against its background, deck applies it and says once, on the
status line and in `kubectl deck settings`, which elements fall short. To act on it, pick another skin, raise the
contrast of those colors in your skin file, or set `"skin": "deck"`. The built-in skins all pass.

`NO_COLOR`, `TERM=dumb` and `--no-color` win over every skin: there is no color at all.

### Banner and colors

The right of the header shows a banner with the version dimmed under it. It is left out under 121 columns, on a
terminal under 24 rows, with `--no-banner`, and with `"banner": "off"` in the settings file.

`"banner"` is `"default"` (the built-in art: the three-line Neon banner when the terminal is at least 132 columns wide and tall enough to leave the list ten rows, the narrow three-line one from 121 columns, none under that), `"off"`, or the path of your own art file, as TAAG's copy gives
it, plain or with ANSI color codes. Only color codes are kept: every other escape sequence and control character is
dropped. The art may be at most 8 lines and 64 columns after that; a file that is too big or cannot be read falls back
to the default, with a note in the status line. `"bannerColor"` colors plain art: a name (`red`, `bright-cyan`) or a
256-color number. Art that has its own colors keeps them.

The text UI uses color: a theme of teal, cyan and yellow that adapts to light and dark terminals, with colors for the
header, group titles, the selected row, the kind (forward, url, command) and state badges, status messages
(information, warning, error) and the key hints. Color is off with `--no-color`, with `NO_COLOR` set to a non-empty
value, with `TERM=dumb`, and when standard output is not a terminal. Off, the screen is plain text and the banner is
the art's plain text. `kubectl deck list` is always plain.

The deck banner was made with the Text to ASCII Art Generator (TAAG) at https://patorjk.com/software/taag/, using TheDraw's Neon font. The narrow banner uses TheDraw's Serpent Cyan font.

### Pages

Pages are your own menus, shown as tabs in the rule line under the header. Define them in the settings file (see
[Pages, Groups and Entries in the settings reference](settings.md#pages-groups-and-entries)); a page is an ordered list of groups, and a group an ordered list of entries. With none, there is one page, All. Tab and Shift+Tab
step through the pages, `1` to `9` jump to one, and deck opens the page you left in this context. Hiding, deleting, moving to another group (`M`) and
reordering (`J`, `K`, inside the entry's group) act on the entry whatever page it is shown on. `kubectl deck list --page <name>` and
`kubectl deck open <name> --page <name>` use the same pages.

```text
Context homelab                                enter Open            d Delete
Cluster 10.0.0.5:6443                         / Filter              m Mouse on
User    admin                                 tab Page              s Settings
deck    vX.Y.Z                                h Hide                ? Help
K8s     v1.35.1                               a Hidden              q Quit
Page    Homelab                               J/K Move
─ Homelab [2]  Kubernetes  All  ─────────────────────────────────────────────────────
Observability
> Grafana                      forward  up
  Prometheus                   forward  up
```

### Hiding and unhiding

A hidden entry leaves the menu, so the screen tells you how to bring it back. After `h`, the status line says
"alpha hidden: press a to show hidden rows, then h to unhide". The rule line counts them: "3 hidden, a to show". Press
`a` and the hidden rows come back, dimmed and marked "(hidden)"; the hint reads "h Unhide" on a hidden row and
"h Hide" on a visible one. Press `h` on a hidden row to unhide it.

### Report a bug or request a feature

Press `!` in the menu (the list or the detail pane) or in the help. It does nothing while you type a filter (the menu's or a picker's, where `!` is text), inside a picker or the forwards panel, while a command runs, or while a delete or settings question waits. A small panel asks "Report a bug (b) or request a feature (f)?", and Esc cancels it. deck then shows a question with exactly what it will fill in,
and opens the form in your browser only when you answer `y`:

```text
deck-version: vX.Y.Z (commit abc1234, built <date>)
os-arch: linux/amd64
install-method: krew
kubernetes: v1.35.1
terminal: TERM=xterm-256color, WSL no
where: Text UI menu
```

The fields are the deck version, commit and build date, the operating system and architecture, the install method when
deck can tell, the terminal (`TERM` and whether it is WSL), and the Kubernetes server version. They are never your
context, cluster address, user, namespaces, entry names or settings. deck sends nothing itself: the form is on
GitHub and you read it and submit it. The same text goes to the clipboard and is cleared on the usual timer, so it
survives if the form drops a parameter. Everything is URL-encoded, and the address is kept under 6000 characters. The
address is built from the repository the release was stamped with. `b` and `f` work only inside the panel, so
they take no key of the menu; `!` is a symbol, so no entry's `key` can be it.

### Editing the settings

Use the [settings page](#the-settings-page) (`s`). To edit the file in your own editor, run `kubectl deck settings edit` in
another terminal: it opens a private copy in `$VISUAL`, then `$EDITOR`, then `vi` (`notepad` on Windows), validates the
copy against the [schema](settings.schema.json) when the editor exits, and puts it in place only if it is valid. The text
UI has no key for it.

### The settings page

`kubectl deck settings`, or `s` in the text UI, starts a settings page and opens it in your browser. It edits the same
file as `settings edit`, with forms. The page has a list of categories on the left and the chosen category on the right:

- **Pages**: the name, the favorite, and the page's groups with Add group, Remove, and Move up and down.
- **Groups**: each group with its entry count and an ordered list of its entries, with Add entries from a filterable checklist, Remove to Other, and Rename.
- **Entries**: your own entries, including the hotkey `key`. The Group is a list of the groups that exist and "New group...". `+ New` opens the form for your own entry, with a link above it, "or add a discovered dashboard to a group". The form has a Cluster select, the context the entry forwards into, and Show in, the contexts that list it.
- **Discovered**: what the cluster and the catalog gave, each with an override form.
- **Appearance**: the banner (default, off, or art you paste, with a live preview that keeps only color codes), `bannerColor`, `bannerLink` (the address a click on the banner art opens), the [skin](settings.md#skin) (k9s's skin, deck's own colors, or a name or path) and `mouse`.
- **Discovery**: the catalog switch.
- **Edit as JSON**: the whole file as text, last in the list.

In Pages, Groups, Entries and Discovered the right side is a list, and choosing an item shows its form; `+ New` shows a
blank one. Each category has its own address (`/entries`, `/entries?item=Grafana`), so a reload and the back button work.

**How changes are saved.** Each section's (i) says which way it works.

- Stand-alone toggles and selects (Mouse, check links, the catalog switch) and every button on a list row (move,
  favorite, hide, duplicate, delete) apply at once, with a "Saved" note in the live status and no Save button. There is
  no undo, and delete still asks first.
- A form (an entry, an override, a page, a group, the banner, the JSON editor) applies when you press **Save changes**. A
  problem is shown in an error summary and beside its field only after you submit, and keeps what you typed. **Discard
  changes** puts the saved values back in place and says so. Every form ends in a bar that stays in view while the form
  scrolls, with the two buttons together (and Remove override where there is something to remove).
- Leaving a form that has edits, by a link or a row button, asks in the page: Save changes, Discard changes, or Stay.
- In Pages and Groups, the list of groups or entries sits in its own card, headed "Changes here apply at once", above
  the form's Save bar.
- A save that needs your answer in the terminal (a command, or a credential read from a command or the environment) is
  two steps: the page says "Waiting for your answer in the terminal where deck runs", keeps what you typed, lists the
  entry as waiting, and updates by itself once you answer. The top message becomes "Allowed in the terminal and saved" or
  "Refused in the terminal; nothing was saved", and the waiting notice leaves every page. A refused change never says Saved.

The status is one live region: an outcome such as "Settings saved" shows as a short toast, and arriving on a page is
announced to a screen reader without one. The page is server-rendered with a vendored htmx, a plain stylesheet with the
system font, the deck cyan as the accent, and a light and a dark theme that follow the browser. It never shows a secret;
it shows where each credential is read from.

**The entry form** puts the kind first and shows only the fields that kind uses (a link: the address; a forward: namespace, target, remote port, local port, path and the host it opens on; a command: the command). A `*` marks the fields the chosen kind requires. Switching kind keeps what you typed, and the save leaves out the fields of the other kinds. An address typed without a scheme gets `https://` (and `http://` for localhost and IP addresses), and the page says "Saved as ..." with the stored value. The settings file itself stays strict: deck never rewrites addresses when it reads the file. Errors are written in plain words beside their field. `kubectl deck settings validate` keeps the schema detail and also says in words when an entry mixes the fields of two kinds ("A url entry cannot also have a Service target; remove one.").

Each entry in the list has a star button for every page that shows it (pressed when it is that page's favorite, with the label "Make Grafana the favorite of Kubernetes") and four icon buttons: Duplicate, Move up, Move down (within the entry's group, as the menu shows it, saved at once) and Delete (it asks first). The form has none of them. A discovered entry has Edit (a pencil: the override form, with name, group, local port, path, host, credential and hotkey; the row says "edited" once an override exists), Duplicate (a separate copy for a variant such as another path; use Edit to change the original itself), and Hide (Unhide when hidden), in place of Delete. `D` in the text UI does the same: the copy is named "<name> copy" (made unique), sits after the original, has no hotkey, and its credential is only a reference. Saving it goes through the same checks, and a command or credential still needs your answer in the terminal.

- The page listens on `127.0.0.1` on a random port, and only while it is in use. It stops 10 seconds after the last
  tab closes (a reload reconnects in time), a minute after launch when no page opens, and when deck
  exits; a two-hour idle limit is the safety net. Each page holds one event stream open to `/events` through a small
  static script, so deck knows whether a page is there. The status line says "opening settings..." from launch to the first
  connection, "settings open" while a page is connected, and "settings page was not opened; press s to try again" when none
  connected. One page runs per deck process.
- The address deck opens ends in a random one-time code. The first request trades it for a session cookie and sends you
  to the page; the code does not work a second time. Without the cookie every address answers 403.
- Each save is checked the way `settings validate` checks, a problem is shown beside its field, and an invalid change
  leaves the file as it was. A valid one is written atomically with the file's private mode, and the text UI reloads
  it.
- The browser is given a launcher file, not the address: the file (mode 0600, in the private runtime folder) holds a
  link to the one-time address and is deleted once the address is redeemed or the server stops, so the code is never on a
  command line another user can read.
- **A command is never saved from the browser alone.** Adding or changing a command entry, a command in an override, or
  a credential read from a command or an environment variable puts the change in a waiting list on the page. So does
  anything that would send an existing credential somewhere new: a new `url`, `target`, `namespace`, `path`, `context`, `remotePort` or `localPort` on an
  entry or override that has a credential, turning its `login` to `header`, a changed credential source, namespace, name or key, and a credential added
  to an entry. The terminal that runs deck asks, with each argument of a command in quotes and the old and the new value
  of a change, for example `Allow command for Run: "echo" "hi"? [y/N]`. In the text UI the question is a full-screen
  modal that wraps all of its text: `y` allows, `n` or Esc refuses, and every other key, a held key, a key pressed
  in the 300 ms after the modal was first drawn, and the mouse do nothing. With `kubectl deck settings` alone it is a prompt on that
  terminal, and Ctrl+C or the idle stop leaves the change unwritten. Only `y` writes it.
  The fields that take a command ("Command, one argument per line" and "Credential command, one argument per line") say so below them: "When you save, deck asks you in its terminal to allow this command, so a web page can never add one on its own."

**Edit as JSON** shows the whole settings file as text, with colors for names, text, numbers and `true`, `false` and
`null`, and line numbers. It is checked as you type and again on Save: first the JSON syntax ("line 12, column 5:
missing comma"), then the schema and deck's own rules in the words the forms use, each with its line ("line 30: A url
entry cannot also have a Service target; remove one."). The problems are a list in which each one moves the cursor to
its line and are read out by a screen reader; Save is off while there are problems. Format indents the text with two
spaces and keeps the order of the keys. The file holds only references to secrets, never their values, so nothing is
hidden. Save goes the way the forms do: a command or a credential read by a command or the environment waits for your
answer in the terminal, and a save is refused ("the file changed on disk since this page was drawn; reload it") when the
file is not the one the page showed. A file that cannot be read shows here with its problems, so it can be repaired.
In the editor Tab inserts two spaces; to leave it with the keyboard press Escape, then Tab (Shift+Tab always leaves).

The [security page](security.md#the-settings-page) holds the threat model and what each protection stops.

## What opening does

- **forward** entry: when a public route to its Service answers as a web page (an HTTPRoute, an Ingress, a LoadBalancer
  address or a VirtualService, found by [discovery](discovery.md#public-routes-to-a-service)), deck opens that address in
  place of the forward and says so; `p` opens the forward instead. A route never carries the entry's login: you sign in on
  the page. A route found on the current cluster is checked by
  default; with `checkLinks` `"off"` none is looked for. Otherwise deck resolves the Service to a ready pod through EndpointSlices, forwards a local port on
  loopback (`127.0.0.1` and, when the machine has it, `::1`, as `kubectl port-forward` does), keeps the same local
  port when the pod is replaced, copies the credential if there is one, and opens
  `http://<name>.localhost:<port><path>`, where `<name>` is the entry's name made safe for a host name
  (`Kubernetes Dashboard` is `kubernetes-dashboard`). A browser keeps cookies by host and not by port, so every
  forward on `localhost` shares one cookie jar and dashboards sign each other out. Each forward gets its own host
  instead, and browsers resolve every `*.localhost` name to the loopback addresses ([browser support](platforms.md#browsers-and-the-localhost-names)).
  The forward still listens on loopback only, and deck's own checks of the page connect to loopback and send the host
  `localhost`.
  Two entries whose names make the same host name add their namespace (`grafana-monitoring`), and then a short hash of
  what tells them apart. A hidden entry counts, so hiding one never renames another. When a new entry takes the name of
  an existing one, both gain the namespace, and the existing one's address changes, which gives it a new cookie jar:
  its sign-in is asked for again once.
  The scheme is `https` for remote ports 443 and 8443 or a port name that contains `https`.
  An application that pins its origin to `http://localhost:<port>` (the Kubemoot dashboard does) refuses a
  sign-in from any other host as a cross-origin request, so such an entry opens on plain `localhost`: set
  `"host": "localhost"` on the entry or override, the annotation `deck.kubemoot.org/host: localhost`, or choose
  "Plain localhost" in the settings page. The catalog row of the Kubemoot dashboard says so already. The address is
  never `127.0.0.1`, which an application that pins `localhost` refuses too. `kubectl deck list -o wide` and
  `-o json` show the address deck would open, and the copy key (`y`) copies it.
- After a forwarded page opens, deck sends it one request (HEAD, or GET when the server refuses HEAD) through the
  forward, once, with no retry. If the page answers 404, the status line says "opened, but the page answered 404:
  check the path", because a wrong `path` is the usual cause. Pages on `https` ports are not requested, because their
  certificate names another host.
- **link** entry (a `url`): deck opens the address, after copying the credential if there is one.
- **command** entry: deck runs the program you wrote, with no shell, in your terminal.

If another terminal already runs the same forward, deck uses it and says so, and does not start a second one. The
forwards are tracked by lock files in `$XDG_RUNTIME_DIR/kubectl-deck/` (on systems without it, a private folder under
the temporary directory).

If the credential cannot be read or the clipboard is not available, deck says so and still opens the browser.

### Turning the clipboard off

On a shared machine, over X11 where nothing marks a copy as private, or where you never want a password on the
clipboard, turn the copying of logins off:

- set `"settings": {"clipboard": false}` in your [settings file](settings.md#top-level), or clear "Copy logins to the
  clipboard" under Discovery on the settings page, or
- set the variable `KUBECTL_DECK_NO_CLIPBOARD=1`. Any value except `0` and `false` turns the copy off. While it is set
  it wins over the file, so `0` or `false` turns copying on whatever the file says.

deck then copies no login, from the menu, `open` or anywhere else, and does not read the credential. The status line, the
output of `open` and the details pane say where the login is read from ("not copied (clipboard off)"), so you can fetch
it yourself. A [header login](#logging-in-without-the-clipboard) works as before, and copies nothing either way. The
address copy key (`y`) and the text of a report are not logins and are still copied.

This is an opt-out for yourself, not a lock: it restricts nobody, and your access is what RBAC gives you.

### Logging in without the clipboard

A forward can have its login sent by deck instead of copied. Set `"login": "header"` on the entry or an override (the
settings page calls it "The login reaches it by"), or use `kubectl deck open grafana --login header` for one open;
`--login clipboard` copies it, whatever the entry says. The default is the clipboard.

deck then opens your browser through a local proxy in front of the port-forward, on `http://<name>.localhost:<port>`
with a port of its own, and the proxy adds the credential to every request as an `Authorization` header: a token as
`Bearer`, a password with the entry's `user` as `Basic`. Nothing is put on the clipboard. It is the credential the
clipboard would have held, read the same way.

The browser is opened at a one-time address that gives it a session cookie, so only that browser is served; any other
request is answered with "open this entry through kubectl deck". The address is handed over in a launcher file, never
on a command line. With `--no-browser`, or when no browser starts, deck prints the one-time address for you to open. The
session ends when the forward stops, so open the entry again after a restart. A token is read when you open the entry
and is not renewed: open it again when it expires.

The application must accept the header on every request. deck copies the credential instead, and says why, when a
header cannot be used:

- a password with no `user` (deck cannot tell it from a token), a `user` with a colon, or a token with a space or a
  character outside plain ASCII;
- a link entry, or a forward that another terminal runs;
- the service proxy: the Kubernetes API server removes the `Authorization` header;
- an entry that opens on plain `localhost`, whose cookies every forward on `localhost` shares;
- a forward that starts on its first use and still waits for it, under `up` or `--no-browser`;
- a local proxy that cannot start.

A header login always uses deck's own forward, never a public route. The details pane shows how the login is sent. Its
`opens` address is the forward itself, which asks for a login; the logged-in address is made at each open.

### Logins and the first open

An entry asks for a login when its forwarded page answers 401 or 403 or redirects to a login, or when the catalog says how the application signs in. When such an entry has no login set, deck copies nothing and says so in a warning that stays until your next key: the clipboard may still hold a credential for something else. For a catalog app it names the command that makes the login, with `--context` filled in (for Headlamp, `kubectl create token headlamp -n headlamp --context <context>`). The first time you open a catalog app that has no login and whose service account deck can name (Headlamp, for example), the text UI asks in the terminal: use that service account for it from now on? `y` saves a token login for this entry in the current context only, in your settings, and opens with a token minted for you; `n` opens with nothing copied and is remembered in deck's state for that entry and context, so it asks once. `kubectl deck open` never asks: it prints the hint with the command. Press `c` to set the login: for an app that signs in with a service account token, the form starts with the chart's account and shows the entry only in the context you are in. When you switch context, deck clears a credential it copied if the clipboard still holds it, so a token of the old cluster cannot be pasted into the new one.

## Contexts

deck starts in the `--context` you pass, else the kubeconfig's current context, and identifies the cluster by its API
address plus the UID of the `kube-system` namespace. It does not remember a later switch: the next start is the
same as the first.

Press `x`, or click the Context line in the header, to switch. The picker lists every context with its cluster, user
and namespace, marks the current one, filters as you type, and switches on Enter. deck connects to the other cluster
first, and the status line says `connecting to <context>` with a spinner; `Esc` cancels and keeps the context you are
in. A server that refuses or drops the connection ends the attempt at once, with the reason:
`docker-desktop: cannot reach https://127.0.0.1:6443: connection refused; still on prod`. A server that sends nothing at
all is given up on after 15 seconds. After a switch that did not happen nothing has changed, and `x` opens the picker
again. When it does answer, discovery runs again, the pages and the list are rebuilt, and the status says
"Switched to homelab (lab-k8s-1)". A switch changes deck's session only: it never writes the kubeconfig or its
current-context, so `kubectl` in other terminals is unaffected, and `kubectl config use-context` in another terminal
does not move this deck (a notice under the header says so).

Forwards you started stay running when you switch, and keep running until you quit. The header shows "Forwards N on
other contexts" while there are any. Switching back finds them still up. Quit stops all of them.

Which entries and pages a context lists is the `showIn` field of the entry or page: a list of context names, and an
entry that names none shows in every context. The settings page has a "Show in" control for it on each entry, page
and override, and a "Viewing" picker at the top that sets which context the lists and previews are drawn for (it
starts as the context deck is in and changes only what you see). `kubectl deck list` lists what shows in the current
context; `--all-contexts` lists every entry, and `-o wide` adds a SHOW IN column. `showIn` says where an entry is
listed; the entry's `context` field says which cluster it forwards into.

## When you cannot list everything

deck lists Services, HTTPRoutes and Ingresses across all namespaces, and asks the API server first whether you
may (a SelfSubjectAccessReview). When you may not, it reads only the namespaces it can name: the ones you pass with
`-n`, the namespace of your kubeconfig context, and the namespaces of your settings entries. It then tells you why the
menu is short, in the header area of the text UI and on standard error of `kubectl deck list`.

```sh
kubectl deck -n monitoring -n delivery
```

## CLI and menu

Every task has a way from the command line and a way in the menu. The menu's `:` prompt takes the same command line as
`kubectl deck`, read by the same commands.

| Task | Command line | Menu |
|------|--------------|------|
| List the entries | `list` | the menu itself; `/` filters, also by `tag:<t>` |
| Open an entry, a Service or a Pod | `open <target>` | Enter, `p`, or `:open <target> [--port N] [--via proxy] [--login header] [-n ns]` |
| Hold several forwards for a script | `up` | none: the menu holds the forwards you open |
| Readiness of the pods | `status <target>` | space, or `:status <target>` |
| Why a page does not load | `doctor <target>` | `=`, or `:doctor <target>` |
| Public routes of a Service | `routes <svc/name>` | space, or `:routes <svc/name>` |
| Annotations for a Service | `annotate <svc/name>` | `@`, or `:annotate <svc/name>` |
| Forwards that are up | `list --forwards` | `f` |
| Stop a forward | `stop <target>` | `s` in the `f` panel, or `:stop <target> --yes` |
| Switch the context | `--context` | `x` |
| Settings | `settings` | `s` |
| Version and completion | `version`, `completion` | none |

The prompt runs only `open`, `routes`, `status`, `annotate`, `stop` and `doctor`. It keeps the menu's context, kubeconfig and
settings, so global flags other than `-n` are refused (`stop` also takes `--context` to choose among forwards). A
forward that `:open` starts stays in the menu. `:open` opens the browser as Enter does and prints what the command line prints,
`through the service proxy` included; when the menu itself runs with `--no-browser`, it prints the page's address. A command entry runs with Enter, not from the prompt. There is no terminal
to answer a question, so `:stop` needs `--yes`, and `--pick` prints the pods and asks for `--pod`. Esc closes the panel
and ends a command still running.

## Scripts

```sh
kubectl deck list                  # name, group, kind, target; one line each
kubectl deck list -o json          # the same as JSON, for jq
kubectl deck list --all-contexts -o wide   # entries of every context, with where each shows
kubectl deck open grafana          # open one entry; exits when you press Ctrl-C if deck owns the forward
kubectl deck up --tag lab --context homelab   # hold several forwards, print their addresses, then "ready"
kubectl deck status svc/grafana -n monitoring --wait   # exit 0 once a pod is ready
kubectl deck up grafana --context homelab -- ./smoke-test.sh   # run a command with DECK_GRAFANA_URL set, then stop
```

`list` and `open` print the context and the notes about a short menu on standard error, and the data on standard
output.

## Global flags

Every flag that applies to all commands is in the [commands reference](commands.md#global-flags).
