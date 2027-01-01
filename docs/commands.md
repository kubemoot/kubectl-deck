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
| `--no-browser` | do not open a browser: print the address to open. A login is still copied to the clipboard (see [Choosing the browser](usage.md#choosing-the-browser)) |
| `--no-banner` | no banner at the top of the text UI |
| `--no-color` | no color in the text UI |
| `--no-motion` | no animation in the text UI: a starting forward shows a still dot |
| `--skin <name\|path>` | the colors of the text UI for this run: `deck`, `k9s`, or a skin name or path ([Skin](settings.md#skin)) |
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
| `--tag` | list only the entries that have every given tag; repeat it or separate tags with commas |
| `--all-contexts` | include entries that show only in other contexts (see [Contexts](usage.md#contexts)) |
| `--forwards` | list only the forwards that are up, in every terminal (see [Live forwards](#live-forwards)) |
| `--all-services` | list the Services of the namespace (`-n`, else the context's) whose ports look like HTTP, instead of the menu; nothing is saved (see [When nothing is found](usage.md#when-nothing-is-found)) |

```text
$ kubectl deck list
NAME      GROUP        KIND      TARGET
Argo CD   -            url       https://argo.example
Grafana   Monitoring   forward   mon/svc/grafana :http
```

The default columns are NAME, GROUP, KIND and TARGET. `-o wide` adds PAGE (the pages the entry shows on), STATE (the
forward's state in words, with a dot before them on a terminal that takes color, none with `NO_COLOR` or when output is
piped), LOCAL (the local port of a forward that is up), SOURCE (`catalog`, `annotation`, `settings` or `override`, the same words as the detail pane; `-o json` gives the finer values `service`, `httproute`, `ingress`, `file` and `override`) and LOGIN (who
logs in, or where the credential is read, never the credential itself) and SHOW IN (the contexts that list the entry, `All` when none is named), then TAGS when a listed entry has tags (`-o json` gives `tags`). `-o name` prints the names one to a line, for scripts. A forward that a deck in another terminal holds reads `up elsewhere`, in STATE and as `status` in `-o json`.

`-o wide` and `-o json` also look for the [public routes](discovery.md#public-routes-to-a-service) of each forwarded Service and check that they answer, which takes a few
seconds on a cluster with many (20 seconds at most). When some Service has a route, `-o wide` ends with a ROUTES column: the address of the first route that answers, `(+N)` for the others, and `none answered (N)` when the Service has routes and none answers as a web page, and `found, not checked: https://nats.example.com (+N)` when the settings did not allow a request to them; a long address is cut in the table and whole in `-o json`. `-o json` gives each row a `routes` field, left out when there are none: a list of `kind`, `object` (namespace/name), `url`, `hosts`, `state` (`working`, `behind SSO (Dex)`, `behind a login`, `no answer`, `answers, not as a web page`, `not checked (checkLinks)`, `no address yet`, `not used (not accepted)`, `not used (no ReferenceGrant)`, `not used (another namespace)`), `working`, `login` (the sign-in product) and `notes` (why the page may not load, the certificate, pods not ready). The existing columns and fields do not change. With `settings.checkLinks` set to `"off"` no route is looked for.

```sh
kubectl deck list
kubectl deck list -o wide
kubectl deck list -o name | xargs -n1 kubectl deck open
kubectl deck list --no-headers
kubectl deck list --all
kubectl deck list --page lab
kubectl deck list --tag ai,lab
kubectl deck list -o json | jq -r '.[].name'
kubectl deck list --forwards
kubectl deck list --forwards -o json | jq -r '.[] | select(.holder == "another deck") | .localPort'
```

### Live forwards

`kubectl deck list --forwards` lists the forwards that are up in every terminal, not the menu. It reads deck's own lock records (see [Lock files](platforms.md#lock-files)) and does not contact the cluster, so it works with no kubeconfig and shows the forwards of every context. It honors `-o` and `--no-headers`; it cannot be combined with `--all`, `--all-contexts` or `--page`.

```text
$ kubectl deck list --forwards
ENTRY            TARGET                      POD                   LOCAL   HOLDER                   STARTED
Grafana          mon/svc/grafana             grafana-7d9c-x2k4p    24213   this terminal            2026-12-22 09:30
deploy/coredns   kube-system/deploy/coredns  coredns-5f6b9-qm7tz   24871   another deck (pid 4312)  2026-12-22 09:41
```

The columns are ENTRY, TARGET (`namespace/target`, the target as you wrote it, such as `deploy/coredns`), POD (the pod the forward is connected to), LOCAL (the local port), HOLDER (`this terminal`, or `another deck` with its pid) and STARTED (local time). `-o wide` adds CONTEXT, REMOTE (the remote port), PID, TERMINAL (what the deck recorded about its terminal, such as a tmux pane; empty when nothing names it) and STATE (`up` or `waiting for first use`). `-o name` prints the entry names one to a line, and the namespace and target for a forward whose record has no name.

`-o json` prints an array with one object per forward. Every key is always present, an unknown value is an empty string or `0`, and a new key may be added but none is renamed or dropped:

| Key | Meaning |
|-----|---------|
| `entry` | the entry's name |
| `context` | the kube context the forward goes into |
| `namespace`, `target`, `remotePort` | where the forward goes; `target` is as you wrote it |
| `pod` | the pod the forward is connected to |
| `localPort` | the local port |
| `holder` | `this terminal` or `another deck` |
| `pid` | the pid of the deck that holds it |
| `terminal` | what the deck recorded about its terminal |
| `started` | when it came up, as UTC in RFC 3339 |
| `state` | `up`, or `waiting for first use` |
| `address` | the address the forward answers on now, when it changed since the forward started; else empty |

The terminal is a display hint taken from environment variables (a tmux pane, a screen or Windows Terminal session) or the terminal device, not a security boundary, and the records are files any process running as you can write: deck validates them and ignores one that is not a small regular file with a usable port. To stop one, `s` in the text UI or [`kubectl deck stop`](#kubectl-deck-stop-entry--kindname), for this terminal or another.

A record whose deck is gone, and a forward that is held but does not answer, are never listed as up. A held forward that is `lost` or `reconnecting` is named on standard error with its reason (`grafana is lost: ... (pid 4312)`). In the menu and in `list`, such a forward of another terminal reads `lost`, `reconnecting` or `waiting for first use` in STATE. The count of stale records goes to standard error, as does `no forward is up` when the list is empty (the JSON is then `[]`).

The JSON rows of the menu hold only cleaned text: `name`, `group`, `description`, `kind`, `where`, `credential`, `status`,
`reason`, `disabled`, `refused`, `source`, `context`, `showIn`, `hidden`, `key`, `target`, `remotePort`, `localPort`, `opens`, `login`, `loginMode` (`clipboard` or `header`, only for a forward with a credential), `openable`, `editable`, and with `-o wide` or `-o json` `routes`. A credential is shown as where it is read, never its value. `opens` is the address deck opens for a forward, `<name>.localhost:<port><path>` (`localhost:<port><path>` for an entry set to open on plain `localhost`; see [what opening does](usage.md#what-opening-does)).

## `kubectl deck open <name>`

Open one entry. The name matches exactly, then without regard to case; two case-insensitive matches are refused.
`kubectl deck open <kind>/<name>` opens a Service, Deployment, ReplicaSet, StatefulSet, DaemonSet or Pod that is
not an entry (see [open a resource](#open-a-service-deployment-replicaset-statefulset-daemonset-or-pod)).

A plain name is looked up in this order, and the first step that finds something wins:

1. An entry with that name: exact, then without regard to case. A name that fits several entries (in different
   namespaces) is an error that lists the qualified names; `-n` chooses. This never falls through to step 2.
   When a settings file or a shared file renamed an entry, the name it had before still finds it, here and for `status`,
   `routes` and `up`, and deck says the new one (`note: "Prometheus" is now "Metrics"`).
2. Only when no entry matches at all, the Service of that name in the namespace `-n` names, else the namespace of your
   kubeconfig context, else `default`. It opens exactly as `svc/<name>` does, including `--port`, `--path`, the check of the
   forwarded port and a Service deck already lists. A plain name never tries a workload or a Pod.

With `--page`, the name is matched only against that page's entries and no Service is tried. When nothing is found deck says
`no entry named "foo", and no Service "foo" in namespace "bar"`. When other namespaces you may list have a Service of that name, the message, here and for `svc/<name>`, adds `; found in: nats (use -n nats)`, naming at most three. `--port` and `--path` are accepted when the name resolves
to a Service, and are errors when it resolves to an entry.

```sh
kubectl deck open grafana
kubectl deck open "Argo CD" --context staging
kubectl deck open grafana -n monitoring
kubectl deck open grafana --page lab
kubectl deck open "grafana (monitoring)"
kubectl deck open --favorite
kubectl deck open --favorite --page lab
kubectl deck open svc/myservice -n foo
kubectl deck open -n bar foo
kubectl deck open grafana --login header
```

`--login header` sends the entry's credential as an `Authorization` header through a local proxy instead of copying it,
and `--login clipboard` copies it; either overrides the entry's `login` for this open. Anything else is an error. See
[Logging in without the clipboard](usage.md#logging-in-without-the-clipboard), which also lists when deck copies
instead.

For a Service, an entry or `svc/<name>`, `open` first looks for its [public routes](discovery.md#public-routes-to-a-service) (an HTTPRoute, an Ingress, a LoadBalancer address, an Istio VirtualService) and checks that each answers as a web page, under the default `settings.checkLinks` as with `"all"`: the routes come from the cluster you are talking to. The first route that answered opens in place of the port-forward, and deck says which one on standard error; no forward is started, so the command returns once the browser has the address. `--forward` opens the port-forward instead. On a link an annotation made with a login, it forwards to the annotated Service and uses the login, which the link itself never carries; on any other link entry it is an error, because a link has no Service to forward to, and nothing opens. An entry with `via: proxy`, or `--via proxy`, keeps the service proxy and looks at no route. When routes exist and none answers, deck prints each with why (a Service with no ready pods, a route its Gateway did not accept, a route of another namespace with no ReferenceGrant, a certificate problem) and opens the forward. A route never carries the entry's login: nothing is copied or sent, and the line says to sign in on the page. `--port` and `--path` name a port and a path of the forward, so with either deck looks at no route. With `settings.checkLinks` set to `"off"` it looks at none.

In a context your settings mark as [production](production.md), no login is copied or sent, and `open` uses only a
public route: with none that works it says why and stops, and `--forward` opens the port-forward. Links and command
entries open as usual.

`--favorite` opens the favorite entry of a page instead of one you name: the page given with `--page` (`All` is the All tab), else
the page open last in this context, else the first page. When the page has none, or the favorite is hidden or not on the
page right now, the command says so and opens nothing.

When deck starts the forward it keeps running until you press Ctrl-C, reports state changes on standard error, and
then stops the forward. When another terminal already holds the forward, `open` opens the browser and returns.

### Open a Service, Deployment, ReplicaSet, StatefulSet, DaemonSet or Pod

`open` also takes `kind/name`, as `kubectl port-forward` does, so you can open the web page of any Service, workload or Pod
without adding an entry.

```sh
kubectl deck open svc/myservice -n foo
kubectl deck open deploy/myapp -n foo --port 8080
kubectl deck open sts/mydb -n foo
kubectl deck open ds/agent -n foo --port 9100
kubectl deck open pod/mypod --port http --path /admin
kubectl deck open deploy/myapp -n foo --pod myapp-6d9f7c-x2k4p
kubectl deck open deploy/myapp -n foo --pick
```

- **Kinds.** `svc`, `service`, `services`; `deploy`, `deployment`, `deployments`; `rs`, `replicaset`, `replicasets`; `sts`, `statefulset`, `statefulsets`; `ds`, `daemonset`, `daemonsets`; `po`, `pod`, `pods`. The kind is read without
  regard to case; the name is everything after the first `/`. Any other kind that is not the exact name of an entry is
  refused with the list of kinds. A plain name keeps its meaning: it is an entry. The same kinds and aliases are accepted in a
  forward entry's `target` (see [settings](settings.md#entries)).
- **Precedence.** An entry whose whole name equals the argument wins (entry names may hold a `/`, for example `CI/CD`).
  Otherwise a recognized `kind/name` opens the resource.
- **Namespace.** `-n`, else the namespace of the context in your kubeconfig, else `default`, as kubectl does.
- **A Service deck already lists.** When the Service is an entry deck lists in that namespace (found by annotation or by the
  built-in catalog), deck says so and opens that entry, with its own port, path and credential. `--port` and `--path`
  are then ignored, and deck says so.
- **Port.** `--port` (a number or a port name) wins. Without it deck takes the only port, else the first port named `http`,
  `https`, `web`, `ui` or `http-web`, in that order of preference. A Service has its Service ports (deck forwards to the
  target port, as it does for an entry), a workload the container ports of its pod template, a Pod its container ports. Only
  TCP ports count. A Pod or workload that declares no ports needs a port number in `--port`, since a container need not
  declare the ports it listens on. When there are several ports and none has one of those names, deck looks at all of them
  (see [several ports](#several-ports)).
- **Path.** `--path`, default `/`. It starts with `/` and holds no control character. The scheme is the same rule entries use:
  `https` for ports 443 and 8443 and for a port whose name contains `https`, `http` otherwise.
- **No ready pod.** When the object has no ready pod, or the forward cannot start and none is ready, deck prints one more line from the cluster's own record before the error: `0 of 3 pods ready: Readiness probe failed: HTTP probe failed with statuscode: 503 (event 2m ago)`. With no `Unhealthy` event it gives the first pod's own reason, and with no pod at all `0 of 0 pods ready: the Service has no endpoints` (a Service lists only the pods its EndpointSlices name, so a pod that is still Pending is not counted) or `no pod belongs to it` for a workload. It needs no right beyond the open's own, except `list` events for the event; without it the line gives the pod's reason. See [Why a pod is not ready](usage.md#why-a-pod-is-not-ready).
- **Pod and workloads.** A Pod must be Running and Ready. A Deployment, ReplicaSet, StatefulSet or DaemonSet needs a Ready pod,
  found through its selector (one reader and one resolver for all four), and the forward follows the workload to a new pod when one
  is replaced. A DaemonSet has a pod on each node: deck picks one (the first Ready pod by name), says which, and notes that
  `pod/<name>` opens one specific pod, for example the pod on another node. A Pod is never replaced: when it goes, deck says so and
  stops. The local port is the stable one deck derives for entries, so the same resource and port get the same local
  port each day; when another terminal already holds that forward, deck reuses it.
- **Choosing the pod.** `--pod` and `--pick` send the forward to a particular pod (see [Choosing the pod](#choosing-the-pod)).
- **No login.** An ad hoc forward has no credential. When the page asks for a login (401, 403 or a redirect to one), deck prints "no login is configured, so nothing was copied"; otherwise it says nothing about logins.
- **Flags.** `--no-browser`, `--context` and `--kubeconfig` work as for entries. `--favorite` and `--page` are errors with a
  `kind/name` argument, and `--port` and `--path` are errors when the name resolves to an entry. With `--page`, an unknown name
  keeps the usual `no entry called` message and adds that no Service is tried.

The access it needs is read-only: `get` on the Service, workload or Pod, `list` on pods for a workload, `list` on
EndpointSlices for a Service, `list` on replicasets for a Deployment with `--pod` or `--pick` (to tell its pods from others with the same labels), and `create` on `pods/portforward`. A refusal names the verb and the resource. Through the proxy it needs `get` on `services/proxy` or `pods/proxy` instead of `create` on `pods/portforward`, and `create` on `selfsubjectaccessreviews` for the automatic fallback.

#### Through the service proxy

`--via proxy` serves the page through the Kubernetes API server's proxy (`get` on `services/proxy`, or on `pods/proxy` for a Pod or a workload) instead of a port-forward, for a cluster that refuses `create` on `pods/portforward`. `--via forward` is the default and never falls back; without `--via`, deck falls back to the proxy only when the forward is refused as Forbidden and the cluster allows `get` on the proxy (checked with a `create` on `selfsubjectaccessreviews`). `--via` overrides an entry's `via`, applies to an entry or a `kind/name` argument, and is an error for a link or a command entry. A port that does not speak HTTP or HTTPS is refused. The probe line, or for an entry deck already lists the `opened` line, says `through the service proxy`. See [Usage](usage.md#when-the-cluster-refuses-a-port-forward).

#### Choosing the pod

`--pod <name>` forwards to that pod of a Service, Deployment, ReplicaSet, StatefulSet or DaemonSet, the one named by the argument or by an entry's name. The pod must belong to it (a workload's selector or a Service's EndpointSlices find its pods) and be Running. deck refuses a pod that is not one of the object's and lists the pods that are:

```text
pod web-0 is not a pod of deploy/web in namespace foo (its pods are web-6d9f7c-x2k4p, web-6d9f7c-zq8vn)
```

A pod that is not Ready is allowed, with `warning: pod <name> is not Ready; forwarding to it as asked`, since it is often the one being debugged. A pod that is Pending, Succeeded, Failed or being deleted is refused and the message says why. A `pod/<name>` argument already names one pod, so `--pod` with it is an error.

`--pick` prints the pods as a numbered table (name, ready, node, restarts, age, IP, and a note on a pod that is not Ready or cannot be forwarded to) and asks for a number when standard input is a terminal. When it is not a terminal, `--pick` prints the table and exits with an error asking for `--pod`, so a script never waits. `--pod` and `--pick` together are an error.

The pod is chosen for this run only. The local port and the forward's lock are the ones the Service or workload has without `--pod`, the choice is saved nowhere, and the forward stays on that pod: when the pod goes, the forward reports `lost` with the reason, does not move to another pod, and goes on if the pod comes back. A forward another terminal already holds is not changed: with `--pod` or `--pick`, `open` refuses and says so instead of reusing it, since that forward may go to another pod. The text UI does the same with the `R` key (see [Choosing the pod of a forward](usage.md#choosing-the-pod-of-a-forward)).

#### Several ports

When a Service, workload or Pod has several ports, you gave no `--port`, and none is named `http`, `https`, `web`, `ui` or
`http-web`, deck forwards to all the TCP ports and looks at each of them in parallel, at most 8 at a time, and reads the same bounded
bytes from each as for one port. One deadline of 3 seconds covers the whole look, forward start-up included, so many silent
ports do not add up; a port that has not finished by then is listed as `no answer within the time limit`. It looks at 32 ports
at most; when there are more, it says how many it left out and that `--port` chooses one. Ctrl-C during the look stops every
forward and ends the command. When the local port deck prefers for one forward is taken at the moment it binds, that forward
takes a free port instead.

- When exactly one port serves a web page (`text/html` with a 2xx status, a 401 or 403 from a login, or a redirect), deck opens it and prints which port it
  chose and why, for example `chose port 3000 (http-ui): the only port that serves a web page`. The forwards to the other ports
  stop at once.
- Otherwise deck opens nothing, prints one line per port with its number, its name and what it answered, worded as for one
  port (`port 9090 (metrics): HTTP 200 text/plain in 12 ms`), stops every forward and asks you to pass `--port`.

#### What deck checks before it opens the page

Once the forward is up, deck looks at the forwarded port once before it starts the browser, since the port may not be a web page.
It makes one connection, waits a fraction of a second for a greeting from a server that speaks first, sends one HEAD request (one GET when
the server refuses HEAD), follows no redirect, sends no credential, and gives up after about 2 seconds. It always prints the
response time, from sending the request (or from the connection, for a greeting) to the first byte.

| What answers | What deck does | What it prints |
|--------------|----------------|----------------|
| HTTP, `text/html` | opens the page | `HTTP 200 text/html in 42 ms` (a 401 or 403 with `text/html` counts as a page behind a login) |
| HTTP, other `text/*`, `application/json`, `*/xml`, `+json`, `+xml` | opens the address | the status line and `: not a web page`, for example `HTTP 200 application/json in 42 ms: not a web page`; a 404 reads `HTTP 404 at /x in 42 ms: the page may be at another path (--path); opening it anyway` |
| HTTP, any other content type | does not open; keeps the forward | the type and the address |
| HTTP 3xx | opens the original address | the status and the redirect's host and path |
| TLS (the handshake succeeds; the certificate is not verified, it names another host) | opens an `https` address | the page's line as above |
| HTTP/2 only or gRPC | does not open; keeps the forward | `speaks gRPC or HTTP/2, not a browser page` |
| a gRPC or HTTP/2 server that speaks first (it sends a SETTINGS frame) | does not open; keeps the forward | `speaks gRPC or HTTP/2, not a browser page` |
| a server that speaks first (SSH, MySQL, SMTP, FTP, POP3, IMAP, VNC, or anything else) | does not open; keeps the forward | the protocol when the bytes prove it, else the first line when it is text, cleaned and cut short, else `sent N bytes of binary data first`; binary data is never shown |
| a Redis error reply | does not open; keeps the forward | `speaks Redis, not a web page` |
| no answer in time | does not open; keeps the forward | `did not answer HTTP; it may be a protocol that waits for the client, such as PostgreSQL or Redis` |
| the connection closes or resets | does not open; keeps the forward | `closed the connection on an HTTP request; it likely speaks another protocol`, or, when the port declares a name, `it is declared postgresql, so it likely speaks PostgreSQL`; a name that is no protocol gives `the port is named tempo-zipkin, and it likely speaks another protocol` |
| nothing listens | does not open; keeps the forward | `could not connect to the forwarded port` |

A protocol the port declares wins as the reported name and is marked `declared`. deck takes the most specific name the port gives:
its `appProtocol` unless that only names a transport (`tcp`, `udp`, `tls`, `http`, `https`; `kubernetes.io/h2c` is reported as `h2c`),
else the protocol its name starts with when that is a known protocol word (`tcp-postgresql` is `postgresql`, `grpc-web` is
`grpc`, `nats` is `nats`; the words are http2, h2, h2c, grpc, mongo, mongodb, mysql, redis, postgres, postgresql, pgsql, amqp,
amqps, kafka, nats, mqtt, mqtts, ws, wss, ssh, smtp, imap, pop3, ftp, ldap, ldaps, memcached, zookeeper, rtsp, sip, dns and
syslog). Any other name (`tempo-zipkin`, `peer-service`) claims no protocol: deck says `the port is named tempo-zipkin`. A name deck infers from the bytes is plain when the bytes prove it and `likely` when it is a
guess. When the browser is not opened, deck keeps the forward running and prints where it answers, like `kubectl port-forward`:
`localhost:<port>` for a port that does not speak HTTP, so `psql` or `grpcurl` can use it, and the full address for an HTTP
answer it did not open (a binary content type). Ctrl-C stops it. The "no login is configured" line is left out when nothing is opened.
When the browser itself fails to start, deck treats it the same way: it keeps the forward it started, prints the error and the
address, and waits for Ctrl-C, for an entry as for `kind/name`. client-go writes no log lines of its own to your terminal: deck reports
a forward that fails in its own words. With `--no-browser` deck still looks and reports, and never starts a browser.
An entry from the menu is not looked at: this check belongs to `kind/name`.

When two entries share a name in different namespaces, no entry keeps the plain name: the menu shows each as
`name (namespace)`. `open grafana` then refuses the ambiguous name and lists the qualified ones; pass `-n monitoring`
or the qualified form `"grafana (monitoring)"`.

## `kubectl deck stop <entry | kind/name>`

Stops live forwards, whether this terminal or another holds them.

```bash
kubectl deck stop Grafana               # the forward of an entry
kubectl deck stop svc/grafana -n mon    # by target: svc/, deploy/, rs/, sts/, ds/ or pod/
kubectl deck stop -n mon Grafana --yes  # no question, for scripts
kubectl deck stop --all                 # every forward that is up
```

The name is matched against the forwards that are up: an entry's name (exactly, then without regard to case), else the
target. An entry that was renamed, or whose name got its namespace added, is also found by the name it had before. `-n`
keeps one namespace, and a name that matches forwards in several namespaces is refused until you give it. `--context`
keeps one context. `--all` takes no name. Nothing is read from or written to the cluster.

| Flag | Meaning |
|------|---------|
| `--all` | stop every forward that is up |
| `--yes` | do not ask (it does not answer the question about ending a whole deck) |
| `--force` | when a deck does not answer, end that whole deck without asking |

On a terminal the command lists what it is about to stop and asks `y/N`. With no terminal it refuses without `--yes`.

**Only the named forward stops.** deck writes a stop request next to the forward's record in the runtime lock folder.
The deck that holds the forward watches that folder, stops that one forward, removes the record and the request, and
says so (`Grafana stopped by another terminal`): a menu stays open and its other forwards keep running, `up` carries on
with the others (and ends when none is left), and `open` ends. `stop` returns when the record is gone.

A deck that does not answer within 5 seconds (an older version, a hung process) can only be stopped as a whole. `stop`
says so and asks again, naming the other forwards that stop with it. `--yes` does not answer that question; with no
terminal, or with `--yes`, the forward is left up unless you pass `--force`. Ending a whole deck sends it SIGTERM (on
Windows the process is ended, as there is no polite signal for another console, and the command removes the record).

Before it signals, deck checks that the recorded process is alive, is kubectl-deck (its executable or command line, or
its image name on Windows) and listens on the port of one of its records. A record whose lock no deck holds is stale:
deck removes it, says so and signals nothing. A record whose lock is held is never removed by signalling: when its
process cannot be opened or checked, runs under another name (a renamed or wrapped program) or listens on none of its
ports, deck leaves it and says why. It also leaves a forward whose record changed after you were asked. It exits non-zero
when a forward is not stopped.

## `kubectl deck up [name...]`

Starts the port-forwards of entries for a script and holds them until Ctrl-C or SIGTERM. It opens no menu and no
browser, and copies nothing to the clipboard.

```bash
kubectl deck up grafana --context homelab
kubectl deck up --tag lab --context homelab -o json
```

| Flag | Meaning |
|------|---------|
| `--context` | required: up refuses without it, so a script never acts on whatever context is current |
| `--tag` | also start every entry that has all the given tags (hidden entries are left out; name them to include them) |
| `-o`, `--output` | `text` (default), `json` or [`env`](#variables-for-ci) |
| `--on-first-use` | bind each local port at once and start each forward on the first connection to it |
| `--forward` | forward in a context your settings mark as [production](production.md), where `up` refuses without it (exit status 2); no login is copied there either way |
| `--health-path` | wait for this path of each app, such as `/healthz`, in place of the path of its entry |
| `--wait-timeout` | a safety net (default `2m`): an app that has not answered by then is failed; `0` does not wait |

It starts the entries named and the entries the tags match; a name is an entry's name, as `open` matches it. Then it
waits until the app behind each forward that is up [answers](#waiting-for-the-app). When every forward is up and its app
has answered, or has failed, it prints one line per entry on standard output (name, address and state, separated by tabs;
with `-o json` one object with `name`, `address`, `state` and `error`), then a line `ready` (`{"state":"ready"}`).
States are `up`, `waiting for first use`, `up (held by another deck)`, `link` (printed only), `skipped` (a command entry
is never run) and `failed`. Its own forwards write lock records, so `list --forwards` and `stop` see them. Notes and later state changes go
to standard error.
When a Service of one of the entries has public routes and none works, standard error says so before the lines, with each
route and why.

When the address of a forward changes while `up` runs (a fallback to the service proxy turns `https` into `http`, or the
forward is taken over on another port), `up` writes the entry's line again on standard output, with `, address changed`
after the state (in JSON, `"changed":true`). `status`, `list --forwards` and the menu give the new address too.

With `--on-first-use`, or for an entry whose [`start`](settings.md#entries) is `on-first-use`, `up` binds the local port
at once and reports `waiting for first use`. The first connection to the port starts the port-forward and is carried once
it is up; later connections use the running forward. When the forward cannot come up (the target is gone, access is
denied), the connection is closed and the state on standard error says why; the next connection tries again. A
port-forward the cluster refuses as Forbidden turns to the [service proxy](#through-the-service-proxy) on the same port,
under the same rules as an open: your account must be allowed to use it, and `via: forward` never falls back. The address
of an `https` port is then `http`. A connection that waits for a pod for two
minutes is closed. `kubectl deck stop` and Ctrl-C work in every state. An entry that goes through the service proxy
(`via: proxy`) has no port-forward to delay, so it starts as usual.

A forward another deck holds is used as it is, and `up` watches it: the lock folder, which a deck that ends normally
changes, and, for one that is killed, the holder's record and lock, looked at four times a second.
`up` then takes the forward over: it starts its own on the same local port when that
is free, and says so in one line on standard error (`Grafana: the deck that held it is gone; took over the forward at
http://grafana.localhost:24213`). When another deck got there first, `up` says so and watches that one. When it cannot
take the forward over, it says why and exits 1. A holder that stops the forward because of `kubectl deck stop` counts the
same way, so `up` takes it over; to end it for good, stop `up` first, or run `stop` again.

When a forward fails to start, the others stay up until you stop `up`, which then exits 1; when none started it ends
at once. See [exit codes](#exit-codes).

```sh
mkfifo lines
kubectl deck up grafana --context homelab > lines &
pid=$!
while IFS=$'\t' read -r name address state; do
  [ "$name" = ready ] && break
  echo "$name is at $address ($state)"
done < lines
kill "$pid"
```

### Variables for CI

`-o env` prints one line `DECK_<NAME>_URL=<url>` on standard output for each forward that is up, or waits for its first
use, with the [names and addresses the command after `--` gets](#run-a-command-with-the-forwards), then `# ready`, and
keeps holding the forwards as `up` does. Two names that give the same variable are a usage error. When an entry fails,
`up` says which on standard error, writes no `# ready` and exits 1. `-o env` cannot be combined with `--`. deck writes no
file; a job runs it in the background, waits for `# ready` and takes the lines:

```sh
kubectl deck up grafana --context homelab -o env > urls.env &
pid=$!
until grep -qx '# ready' urls.env; do kill -0 "$pid" || exit 1; sleep 1; done
grep '^DECK_' urls.env >> "$GITHUB_ENV"
```

A GitHub Actions job can use the [setup action](install.md#github-actions) instead.

### Waiting for the app

A forward can be up while the app behind it is still starting. For a forward that is known to lead to a web app, `up`
waits before it prints the forward as up, or runs the command after `--`. A forward is waited for when one of these is
true:

- the entry has a `path`, so it opens a page
- the entry comes from the catalog
- the port's name or `appProtocol` says `http`, `https`, `web`, `ui`, `http2`, `h2c` or `kubernetes.io/h2c`
- `--health-path` is given

Any other forward, such as a database, a raw TCP port or a port that is only a number, is ready when the forward is up.

To wait, `up` asks the app at its address (one `HEAD`, or a `GET` when the server refuses `HEAD`, on loopback only, with
no credential and following no redirect) until it answers with a status below 500. A redirect or a `401` counts, since a
login wall is an app that answers. `--health-path` asks another path. `up` asks again after a short, growing pause and says
the first thing it saw on standard error. `--wait-timeout` is a safety net: when it ends, the entry is `failed` with what
was last seen, such as `HTTP 503 after 2m` or `connection refused after 2m`, its forward is stopped, and `up` exits 1.
With `--` the command then does not run.

`--wait-timeout 0` waits for no forward. A forward
that [starts on first use](#kubectl-deck-up-name) is not waited for.

### Run a command with the forwards

```bash
kubectl deck up grafana prometheus --context homelab -- ./check-dashboards.sh
kubectl deck up grafana --context homelab -- sh -c 'curl -sf "${DECK_GRAFANA_URL%/}/api/health"'
```

The quotes in the second line matter: your shell expands `"${DECK_GRAFANA_URL%/}"` before deck runs, when the variable is
not set yet, so give it to a shell that deck starts (`sh -c '...'` in single quotes) or to a script.

With `--` and a command, `up` starts the forwards, waits until every one is up and its app has answered, and then runs the command with its
standard input, output and error attached. The lines `up` prints, and later state changes, go to standard error, so
standard output is the command's alone; there is no `ready` line. The variables below are final: every forward has
started before the command runs, so none of their addresses waits to be decided. When a forward cannot come up, `up` exits 1 and does
not run the command. The command needs its forwards up, so every one starts now, also one with `--on-first-use` or
[`start`](settings.md#entries) `on-first-use`; deck says so on standard error when that overrides one.

For each forward the command's environment has two variables, where `<NAME>` is the entry name uppercased with every
character other than an ASCII letter or digit turned into `_`:

| Variable | Value |
|----------|-------|
| `DECK_<NAME>_URL` | the address deck would open, such as `http://grafana.localhost:24213`; a path that is only `/` is left off, and any other path is kept, such as `http://grafana.localhost:24213/ui/` |
| `DECK_<NAME>_PORT` | the local port |

Two names that give the same variables, such as `argo-cd` and `argo cd`, are a usage error before anything starts. A
link or command entry gets no variables.

To add a path to the address, write `"${DECK_<NAME>_URL%/}/path"`: the `%/` takes off the slash an entry's own path may
end with.

A SIGINT or SIGTERM that deck receives is passed on to the command, and to no other process; deck then waits for the
command to end. When deck and the command are in the terminal's foreground process group, Ctrl-C reaches the command
from the terminal itself, however their streams are redirected, so deck does not send a SIGINT a second time; that
includes a SIGINT sent to deck alone then. Otherwise a second SIGINT ends deck at once with status 130 and leaves a
command that is still running as it is. A signal that arrives before the command starts keeps it from starting.
On Windows there is nothing for deck to pass
on: the console delivers Ctrl-C, Ctrl-Break and its closing to the command itself. When the command exits, deck stops the forwards it started, leaves forwards held by another deck alone, and exits with the
command's exit status (128 plus the signal number when a signal ended it). When deck is told to end before the command
starts, it exits 130. A forward that another deck held and `up` cannot take over is reported on standard error, and the
others are still watched. A forward that is lost while the command runs is reported on standard error, and the command keeps
running.

## `kubectl deck status <entry | kind/name>`

Says whether the pods behind an entry, or a Service, workload or Pod, are ready, and why not. It only reads.

```bash
kubectl deck status grafana
kubectl deck status svc/vllm -n models -o json
kubectl deck status svc/api --wait --timeout 5m
```

The name is read as `open` reads it: an entry with exactly that name wins over `kind/name`, and `svc/<name>` of a Service
the menu lists is read as that entry.

When another deck holds a forward of the entry that is `waiting for first use`, `reconnecting` or `lost`, the output ends
with a `forward:` line that gives the state, the local port, the pid and the reason (in JSON, a `forward` object with
`state`, `reason`, `localPort` and `pid`).

It prints the readiness line, the endpoints of a Service, each pod with its phase, ready state and restarts (the first
four, the ones not ready first), the probes and the latest probe failure. A plain name that is no entry is read as the
Service of that name.

| Flag | Meaning |
|------|---------|
| `-o`, `--output` | `text` (default) or `json` |
| `--wait` | wait until a pod is ready, watching the pods as `open` does |
| `--timeout` | with `--wait`, give up after this long (default 2m, a safety net); the message says what was last seen |

An entry that comes from an HTTPRoute or an Ingress is read as the first Service that object sends traffic to in its
own namespace; when it names none, `status` says so. See [exit codes](#exit-codes).

## `kubectl deck routes <svc/name | entry>`

Lists the public routes the cluster declares for a Service: the HTTPRoutes and Ingresses that send traffic to it, the
Istio VirtualServices that route to it, and its LoadBalancer address. It only reads the cluster.

```bash
kubectl deck routes svc/grafana -n monitoring
kubectl deck routes Grafana -o json
```

The table has ADDRESS, KIND, NAME and STATE. The routes are found and checked as for `list -o wide` and the detail pane
(see [discovery](discovery.md#public-routes-to-a-service)): deck sends a request to each route found on the current
cluster under the default `checkLinks` as with `"all"`. With
`checkLinks` `"off"` deck looks at no route and says so. `-o json` prints an array of the routes with the fields of
`routes` in `list -o json`, notes included; it is `[]` when there are none.

When there are none, standard error names the Service and the kinds deck looked at. A kind your account may not list is
named there too ("could not read HTTPRoute: ..."), and "read only in namespace ..." means a route in another namespace
may be missed. A name that is neither an entry nor `svc/<name>` is an error, as is a Service that does not exist. An
entry that comes from an HTTPRoute or an Ingress lists the routes of the first Service that object sends traffic to in
its own namespace; when it names none, `routes` says so. See [exit codes](#exit-codes).

## `kubectl deck doctor <entry | kind/name>`

Says why the web page of an entry, a Service or a workload does not load. It only reads the cluster.

```bash
kubectl deck doctor grafana
kubectl deck doctor svc/vllm -n models
kubectl deck doctor Grafana -o json
```

The checks run in this order and stop at the first real cause, each with a one-line fix:

| Check | Cause |
|-------|-------|
| `service` | the Service or workload of the entry, or the backend Service of a route's link, is not there, or the entry is disabled |
| `pods`, `endpoints` | no pod is ready, or the Service has no ready endpoint |
| `route` | a production context has no public route that opens the page, or the cluster rejected the route that publishes a link |
| `page` | the address of a link, one a route publishes included, does not answer as a web page |
| `certificate` | the certificate of the route or link has ended, does not name the host, or is not trusted here |
| `login` | a login wall answers in front. This does not fail the check: you sign in on the page |
| `permissions` | your account may not make a read the port-forward needs, or may not forward and may not use the service proxy; the message names the verb, the resource and the [Role](permissions.md) |

A certificate that ends within two weeks, a route that does not work when a port-forward does, and a kind of route your
account may not list are notes. A read your account may not make is a note too when a route or a link opens the page
without it, or when the service proxy serves it instead of the port-forward. When a route or link answers as a web
page, what the cluster says of the pods behind it is a note. A link to this machine is asked once, and any answer counts.
A request goes to a route or a link only when [`checkLinks`](settings.md) allows it.

| Flag | Meaning |
|------|---------|
| `-o`, `--output` | `text` (default) or `json`: `entry`, `namespace`, `target`, `loads`, `way`, `address`, `cause` (`check`, `summary`, `fix`) and `notes` |

Exit status: 0 when the page should load, 1 when it does not, 2 for a usage error (a command entry has no page), 3 when
the entry or object is not found.

## Exit codes

`up -- <command>` exits with the command's status once the command has run; the codes below apply until then.

The menu, `up`, `status`, `routes`, `open` and `annotate` ask the cluster's API server once before anything else,
showing `connecting to <context>` when standard error is a terminal. When it cannot be reached, `up`, `status`, `routes`
and `annotate`, and `open` of anything that is not a link or a command of your settings file, end with status 1 and one
line, such as `docker-desktop: cannot reach https://127.0.0.1:6443: connection refused`. The menu starts with the entries
of your settings file and notes that give the server and the reason. `list` and `settings` work from the settings file.

| Code | `routes` | `status` | `up` | `stop` |
|------|----------|----------|------|--------|
| 0 | the routes were listed, none included | a pod is ready | stopped by Ctrl-C or SIGTERM | every chosen forward stopped, `--all` with nothing up, or you answered no |
| 1 | the cluster cannot be reached, or a problem with what was found: not a Service, no Service backend, an ambiguous name, a failed read | the cluster cannot be reached, no pod is ready, or the same problems | the cluster cannot be reached, a forward failed to start, or one held by another deck could not be taken over | no forward of the name is up, the name is ambiguous, or a forward was not stopped |
| 2 | usage error | usage error | usage error | usage error, or no terminal and no `--yes` |
| 3 | the entry or Service is not found | the entry or object is not found | a name or the tags match nothing | not used |

## `kubectl deck policy`

Prints the YAML that [labels a cluster](production.md#the-clusters-label) for the menu: the ConfigMap
`kube-public/kubectl-deck-policy`, and the Role and RoleBinding `kubectl-deck-policy-reader` that let every
authenticated account get it. It reads no cluster and applies nothing.

| Flag | Meaning |
|------|---------|
| `--display-name` | the name of the cluster to show, at most 64 characters |
| `--environment` | the environment shown beside it, such as `PCI`, at most 64 characters |

```sh
kubectl deck policy --display-name prod-eu-west --environment PCI
```

## `kubectl deck annotate <svc/name>`

Print the annotations that make a Service a menu entry, filled from what deck learns, for you to review and apply
yourself. deck never applies them and never writes to the cluster. See the [annotations reference](annotations.md) for what
each one means.

| Flag | Meaning |
|------|---------|
| `-o`, `--output` | `yaml` (default), a `metadata.annotations` block to paste into the manifest, or `command`, a `kubectl annotate` line |

```sh
kubectl deck annotate svc/headlamp -n headlamp
kubectl deck annotate svc/grafana -n monitoring -o command
```

```text
$ kubectl deck annotate svc/headlamp -n headlamp
# kubectl deck annotate svc/headlamp -n headlamp: review, then add to the object's metadata
# port http: HTTP 200 text/html in 5 ms
metadata:
  annotations:
    gethomepage.dev/enabled: "true"
    gethomepage.dev/name: "headlamp"
    deck.kubemoot.org/target-port: "http"
    # deck.kubemoot.org/credential: use one of secret:<name>/<key> or token:<serviceaccount>; deck never reads or fills it
```

- **Kinds.** Only Services: `svc/<name>`, `service/<name>` or `services/<name>`. The namespace is `-n`, else the namespace
  of your kubeconfig context, else `default`.
- **Name, group, description, user and path.** When deck already lists the Service (the built-in catalog or its
  annotations match it), the entry's name, group, description, user and path (other than `/`) are used. Otherwise the name
  is the Service's name and the others are left out.
- **Port.** The port of a listed entry, else the one `open` chooses: the only port, else the first named `http`, `https`,
  `web`, `ui` or `http-web`. With several ports and none named so, deck looks at all of them and suggests the only one that
  serves a web page, else none. A comment says what the look found and how fast the port answered. The look is a short
  port-forward, as `open` makes; deck stops it when the command ends. When the look fails, the annotations print with the
  reason in a comment.
- **Annotations the Service already holds.** They print with their values, cleaned as every value is (control
  characters are dropped and runs of white space become one space), with a comment where deck suggests another value. With
  `-o command`, the line sets only the annotations the Service does not hold, and a comment names each held value that deck
  would change: kubectl needs `--overwrite` to change it, and you decide.
- **Credential.** A commented placeholder names the forms deck accepts (`secret:<name>/<key>` and `token:<serviceaccount>`).
  deck never reads a Secret for this and never fills the line.
- **Cleaned values.** Every value is cleaned to one line of printable text and quoted for YAML, or for a POSIX shell with
  `-o command`, so a hostile name or description cannot end a line, start a command or add a key.

## `kubectl deck settings`

With no subcommand, start the [settings page](usage.md#the-settings-page) and open it in your browser. It listens on `127.0.0.1` only, stops
when you close the page, when no page opens within a minute, or on Ctrl+C, and asks in this terminal before a command added in the
browser is saved.

| Command | What it does |
|---------|--------------|
| `settings path` | print the settings file's path, whether or not the file exists |
| `settings validate` | check the file against the schema and the rules a schema cannot state, and the [shared files](settings.md#shared-files) it lists, and print every note `list` and the menu report, and the [skin](settings.md#skin) in use; a missing file is valid |
| `settings edit` | open a copy in `$VISUAL` or `$EDITOR` (`vi`, or `notepad` on Windows), validate it, and put it in place only if it is valid |

When the file has shared files, overrides or pages, `settings validate` reads the cluster, so it finds a new name that
another entry has and an override that matches no entry. It exits with an error for an invalid file or a problem in a
shared file, not for the other notes. It waits 10 seconds for the cluster; when
it cannot read all of it (unreachable, refused, too slow, or `-n`), it says that names are not checked against the
cluster, leaves out the notes on overrides that match no entry, and judges the file without it.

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
