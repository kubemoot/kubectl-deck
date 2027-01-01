---
title: "Security"
linkTitle: "Security"
weight: 100
description: "What deck defends, what it assumes and the risks that remain."
aliases: ["/security.html"]
---

# Security

kubectl deck handles three things that attackers want: your cluster access, the logins to your web UIs, and
text that other people can write into your cluster. This page says what it defends, what it assumes, and what it
cannot do. To report a problem, see [SECURITY.md](../SECURITY.md).

## What deck is

A local program that runs as you. It has the access your kubeconfig gives kubectl, and adds none. It has no server,
no account, no telemetry and no network traffic of its own beyond two things, both named below: it talks to your Kubernetes API
server, and your browser talks to the loopback address deck forwards. The link check, which colors a row's dot, sends
one request to a link; by default (`settings.checkLinks` `own`) only to the entries in your settings file, to loopback
addresses and to the [public routes](#public-routes) found on the cluster you are talking to, and only when you set it to
`all` to an address an annotation or the catalog named, which is a host someone else chose. `off` sends none. A page you open in your browser goes wherever that address
points; deck makes no request to it after it hands the address over.

## Assets

- the credentials of your web UIs (passwords, tokens);
- your kubeconfig and the cluster access it holds;
- the commands deck can run for you, listed in your settings file;
- the integrity of what you see in the menu and what the browser opens.

## Threats

| Threat | Example |
|--------|---------|
| Hostile cluster text | someone who can annotate an object puts a terminal escape sequence in a name, a link that is not a web address, or a credential reference to another team's Secret |
| A malicious or mistaken annotation | an annotation names a Secret in another namespace to read it through you |
| Another user on this machine | reads a lock file, a clipboard, or a listening port |
| Another machine on your network | connects to a forwarded port |
| Another program on this machine | reads the clipboard, or the process list |
| Log and screen capture | a credential in a log, an error, a status line or a screenshot |
| A tampered settings file | a command entry changed to run something else |
| A tampered release | a modified binary |
| A web page you visit, or another program on this machine, driving the settings page | a page that posts to deck's local settings server to add a command entry |
| Another user on this machine reading a command line | the process list shows the arguments of the browser opener, so a one-time settings address passed to it is readable |
| A hostile annotation aimed at an internal address, or used as a beacon | an annotation supplies a link to a cluster-internal or cloud metadata address, or to a server its author watches, and deck's link check requests it. By default (`settings.checkLinks` `"own"`) deck probes the entries in your own file, loopback addresses and the public routes found on the current cluster; links from annotations and the catalog are probed only with `"all"`, and none with `"off"` |

## Assumptions

- The machine and your account are not compromised. A program running as you can already read your kubeconfig and
  your clipboard, and deck cannot defend against it.
- Your RBAC is meant to be what it says. deck neither widens nor checks it, and a failed read is shown as a failed read.
- You trust the people who write your settings file. Anyone who can edit it can add a command that runs as you.

## The settings file is trusted

deck treats the settings file as code you wrote. It checks the file's mode and owner (a file others can write or
another user owns is refused unless you pass `--insecure-settings`), and after that it does what the file says. A
credential `source` in it, a `command` credential and an `env` credential can name anything you can read or run: a
Secret in any namespace, a program, an environment variable of the deck process. An entry of kind `command` runs a
program you list, with no shell. An override can set `kind`, `command`, `url`, `namespace`, `target` and `credential`
on a discovered entry, so anyone who can edit the file can turn a dashboard in the menu into a different address or a
different program. The built-in catalog and the annotations the cluster holds never supply a credential source other than
a Secret or token in the object's own namespace, and the catalog supplies none at all. An annotation credential stays in its
object's namespace even when an override changes the entry's namespace or target.

## Shared files

The files listed under `shared` are written by other people, so they are not trusted as the settings file is. They can
set only a name, a group, an order, hiding, tags and a description of a discovered entry; a command, a credential, an
address or a port in one is ignored and reported. The architecture rule `shared-settings-run-nothing` holds that line.
What such a file can do is mislead: rename, hide or regroup entries. Check what the detail line says an entry opens,
and list only files whose authors you trust with the look of your menu.

An address must be `https`. deck sends a `GET` with no cookie, login or kubeconfig credential, follows only `https`
redirects, reads at most 1 MiB and gives up after 5 seconds. The server learns your machine's network address and when
you run deck. The last good answer is kept, with its `ETag`, in `$XDG_CACHE_HOME/kubectl-deck` (default
`~/.cache/kubectl-deck`) with mode `0600`, and is used, with a note, when the fetch fails or answers something that is not a shared file. An address that carries a
token in its path or query is stored in your settings file and shown in notes, so do not use one.

## Protections

- **Least privilege.** deck uses your kubeconfig as kubectl does. It lists object metadata first and fetches
  only the annotated objects. It asks the API server whether you may list cluster-wide before it tries, and falls
  back to the namespaces you can name.
- **Untrusted cluster text.** Every string from the cluster or the file passes one sanitizer before it is drawn or
  printed: control characters, terminal escape sequences, bidirectional overrides and zero-width characters are removed. The text
  UI cannot even import the types that hold raw values; it draws cleaned rows only. Both output streams are
  wrapped in the same filter.
- **Annotation credentials stay in their namespace.** A credential in an annotation can name `secret:<name>/<key>`,
  `token:<serviceaccount>` or `none`, always in the annotated object's own namespace. There is no syntax for another
  namespace, a command or an environment variable.
- **Credentials are handled in memory only.** A credential is a value that cannot be printed by accident: it prints
  as `[redacted]` through every formatting, JSON and logging path. It is revealed only to copy it, or, for a
  [header login](#the-header-login-listener), to set the header.
  It is never logged, never in an error, a status line or a panic, never written to a file, and never put in the
  environment. deck has no logging.
- **Clipboard hygiene.** deck clears the clipboard after the configured time, but only if the clipboard still holds
  what deck put there, compared by SHA-256, so it never erases something you copied since. The helper process gets
  the fingerprint on standard input, not in its argument list. On Windows, WSL, macOS and Wayland the entry is
  marked so clipboard history skips it, where the platform's tools allow it
  ([which, and when not](platforms.md#the-clipboard)).
- **Clipboard opt-out.** With `settings.clipboard: false` or the variable `KUBECTL_DECK_NO_CLIPBOARD`
  ([usage](usage.md#turning-the-clipboard-off)), deck copies no login anywhere. It does not read the credential either,
  unless an entry sends it as a header. It is an opt-out that a person sets for themselves, not a lock: it restricts
  nobody, and access is what RBAC gives. The address copy key (`y`) and the text of a report are not logins and are still
  copied.
- **Loopback only.** A forward binds `127.0.0.1` and `::1` and nothing else. The single function that opens a listener lives in one
  package, and a test fails the build if another package opens one, names a wildcard address, or lets the loopback
  package name any address but those two. Pages open as `http://<name>.localhost:<port>` (or `http://localhost:<port>` for an entry whose application pins its origin to it), which browsers resolve to those two addresses; deck's own checks of a page dial the loopback addresses and send the host `localhost`. A name is made of letters, digits and hyphens only, so an entry name cannot put another host, a port or a path in the address.
  A forward that starts on first use listens on the same two addresses and passes each connection to a port-forward it
  starts on a second loopback port; any local user who can reach the first port can start it, as they could use a running
  forward. A forward that is `lost` because the cluster did not answer also holds its port, on the same two addresses:
  it reads nothing from a connection, closes it, and checks the cluster once.
- **No shell, except PowerShell for Windows.** Programs start from an argument array. A `command` entry is not expanded,
  split or interpreted, and neither is the command after `up --`: it is the one you typed, run as you. It gets the
  addresses and ports of the forwards in its environment, never a credential, and deck does not filter its input or
  output. On Windows and WSL deck runs PowerShell for a few jobs: on WSL two fixed scripts read and set
  the clipboard (the text travels on standard input); a fixed script finds the Windows application data folder (WSL)
  and another the program that opens `https` (Windows and WSL); and, on WSL, a `Start-Process` line opens an address,
  the settings launcher file or that program. Only the `Start-Process` lines hold values (an address, which may come
  from the cluster, a file path, a program path). Each value is inside a single-quoted PowerShell string with every
  quote character doubled, and the whole script is passed encoded.
- **Browser.** Only `http` and `https` addresses with a host open, with no shell.
- **One context.** deck resolves your context once and identifies the cluster by API address and the `kube-system`
  UID, so a `kubectl config use-context` in another terminal cannot make an entry open against another cluster
  while you are looking at the first. deck shows a notice under its header when the current context moves away; the notice reads the kubeconfig for display only and never changes the pinned cluster.
- **The settings file.** One package writes it, atomically, with mode `0600`, in a folder of mode `0700`. deck warns
  when it is writable by others or owned by another user (`--insecure-settings` overrides, with a warning), serializes
  writers with a lock file in the folder so two decks cannot lose each other's change, and validates the file against the schema before and after you edit it. The file
  never holds a secret.
- **k9s skins.** A skin, and k9s's own `config.yaml` files that name it, are read as untrusted input: only a regular
  file, at most 256 KiB, never waiting on a pipe. Only colors and a skin name are taken; a name from k9s with a path in
  it is refused, and an error never quotes the file. deck writes none of them.
- **Lock files.** They hold ports and names, no secrets, in a private folder, guarded by an OS file lock. They also record the pid, the entry, the context and a name for the terminal, so another deck can say whose a forward is.
- **Looking at a busy port.** When a usual port is taken, deck reads what the operating system shows an ordinary user for that one port: on Linux the listening sockets in `/proc/net` and the file descriptors of your own processes under `/proc/<pid>/fd` (another user's descriptors are not readable and are not tried as another user), on macOS `lsof` through the no-shell starter, on Windows the listener table. What it shows depends on the system: your own processes on Linux and macOS (by name and pid, a `kubectl port-forward` named as such), and on Windows the pid of any listener, with the program's name only for a process you may open, else `another user's process (pid N)`. It keeps only the program's name and pid, never the command line, and prints them cleaned. It lists nothing else on the machine. Looking at a busy port signals nothing.
- **Stop requests.** To stop one forward of another deck, deck writes `<record>.stop` next to the record in the private runtime folder (mode 0600, written atomically): the record's name, the pid, the port and a random nonce. A deck acts only on a request that matches a record it holds, by name, its own pid and port, and the only thing a request can do is stop that forward. The trust boundary is the folder: any process running as you can write a request, as it could already end your deck, and no other user can. A request holds no secret and is read only when it is a regular file of at most 4 KiB.
- **Passing a signal to your command.** While `up -- <command>` runs, deck passes a SIGINT or SIGTERM it receives to
  that command and to nothing else. It is safe without the checks below because deck started the process and still holds
  it: no process id is looked up, and no name or record is believed. No other signal is passed on.
- **Ending another deck.** Only `kubectl deck stop` and `s` in the live-forwards panel signal a process deck did not start, only when its deck did not answer a stop request and after a confirmation of its own (or `--force`), and only a process deck has verified: alive, running kubectl-deck, and listening on the port of a lock record that names its pid. The records are files any process running as you can write, so they are never believed alone. A record that fails the check is left as it is and nothing is signalled; deck removes only a record whose lock no deck holds. Linux (a pidfd) and Windows (a process handle) pin the process before the checks, so the signal reaches the process that was checked. macOS has no such handle and keeps a small window in which a process id can be reused.
- **Lock records are data, not authority.** A record is a file in your private runtime folder that any process running as you can write, so deck treats it as input: it reads only a regular file of at most 4 KiB (a FIFO, a link or a larger file is ignored), accepts a local port of 1 to 65535 only, and cleans and caps the text fields at 128 characters before they are shown. The terminal name in a record comes from environment variables (`TMUX_PANE`, `STY`, `WT_SESSION`, `TERM_SESSION_ID`) or the terminal device, and is a hint for a person to tell terminals apart, not a security boundary: a process can claim any name.
- **Files deck writes.** Three kinds, in three folders, each with one writer: the settings file in
  `$XDG_CONFIG_HOME/kubectl-deck`, the state file `state.json` (the page open last in each context, no secrets) in
  `$XDG_STATE_HOME/kubectl-deck` (default `~/.local/state/kubectl-deck`), and the lock records in
  `$XDG_RUNTIME_DIR/kubectl-deck`. A check fails the build if the writing packages name any other file.
- **Releases.** Versions come from git tags. Each release has a keyless Sigstore signature on its checksum file and
  SLSA build provenance, and builds byte for byte the same: two builds of one commit give the same archives. Dependencies and actions are pinned by digest and kept current by Renovate.

The rules are in `architecture/adl/`, and each has a check that fails the build when code breaks it.

## The settings page

`kubectl deck settings` (and `s` in the text UI) runs a local web server that edits the settings file. The file
can name commands deck runs, so a page that writes it is a path to code execution if anything but you can drive it.
The protections, each with a test:

| Threat | Protection |
|--------|------------|
| Another machine reaches the server | it listens on `127.0.0.1` only, on a random port, through the one loopback package; an architecture rule fails the build if the settings package opens a listener any other way |
| A program or user on this machine opens the address | the address ends in a random 256-bit code that works once, then the server issues an HttpOnly, SameSite=Strict, Path=/ session cookie on a small 200 page that moves on to `/` by a meta refresh (a redirect would not carry the cookie: the address is opened from a `file://` launcher page, a cross-site initiator, and browsers withhold SameSite=Strict cookies from a navigation that starts there and from its redirects; the refresh starts a same-site navigation); with no valid cookie every route except that one answers 403 |
| DNS rebinding: a hostile site resolves its name to `127.0.0.1` and reads the page | every request's `Host` must be exactly `127.0.0.1:<port>`, including the one-time address |
| A cross-site request: a page you visit posts a form to the server | every POST needs an `Origin` equal to the page's own origin and a CSRF token tied to the session; SameSite=Strict keeps the cookie off cross-site requests; no CORS header is ever sent |
| Script injection and framing | `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self'; frame-ancestors 'none'; form-action 'self'; base-uri 'none'`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Cache-Control: no-store` on every response; the page has no inline script or style; templates escape every value; htmx is one pinned file inside the binary (its SHA-256 is checked by a test) and nothing loads from a network |
| A command added through the page | adding or changing a command entry, a command in an override, or a credential read from a command or an environment variable is held as pending; the terminal that runs deck asks `Allow command for <name>: <argv>? [y/N]` and only `y` writes it; a POST alone never changes a command |
| An invalid or partial write | each change is validated by the same code as `settings validate` and written atomically through the settings store, which keeps the mode and owner checks and the folder lock |
| The JSON editor replaces the whole file | its Save checks the text with the same code as `settings validate`, sends a command or credential change through the same terminal answer as a form, and refuses when the file no longer has the fingerprint the page was drawn from (checked under the folder's lock, so a change made after the page is never overwritten); a file that cannot be read is shown as text and replaced only the same way |
| Secrets on the page | the page shows only where a credential is read from; no value is read, logged or sent |
| The one-time address on a command line | the browser is given a launcher file (`settings-*.html`, mode 0600, in `$XDG_RUNTIME_DIR/kubectl-deck`, or a private per-user temp folder where there is none), which holds a meta refresh and a link to the address; only `file://<path>` is an argument of the opener. The file is deleted when the address is redeemed, when it cannot be opened, and when the server stops. On WSL a Windows browser cannot read the Linux runtime folder, so the file goes in `kubectl-deck` under the Windows user's `%LOCALAPPDATA%` (reached through `/mnt/c`, whose Windows ACL admits only that user, SYSTEM and the administrators) and is opened through its Windows path with PowerShell; when that folder cannot be found (the Windows folder must already exist; deck makes only its own `kubectl-deck` folder in it, never a Linux folder under `/mnt/c`), deck prints the address in the terminal and starts no browser. A launcher file left behind, for example after a crash, is harmless: its address works once, and only until the server stops |
| A save that sends an existing credential somewhere new | a change of `url`, `target`, `namespace` or `path` on an entry or override that has a credential, a change of a credential's source, namespace, name or key, adding a credential to an entry, and turning a header login on for one, are held as pending like commands; the terminal's question shows the old and the new value |
| The link check set to `all` | changing `checkLinks` to `all` is saved from the page without a question in the terminal. It sends a body-less HEAD to links a cluster annotation or the catalog named, never a credential, never a redirect followed, never a literal link-local or metadata address; it can make no change anywhere and reveals only that this machine can reach a host. A command or a credential move can run code or send a secret, which is why those wait for your answer; this setting does neither, and it is a setting you can turn off the same way |
| A change allowed after the file moved | each pending change records the settings file's fingerprint, and allowing it refuses with "the settings changed since; review it again" when the file is different, checked under the file lock |
| A save that drops fields | a browser save lays the posted fields over the existing entry, so context, order and every field the form does not post stay, and a credential cannot move to another cluster by omission |
| A prompt that is cut off, or answered by accident | the terminal question is a modal that wraps all its text, ignores every key for 300 ms after it is first drawn and held keys, accepts only `y`, `n` and Esc, and ignores the mouse; every argument of a command is shown in quotes, so `sh -c "a b"` and `sh -c a b` read differently |
| One forwarded dashboard reads or replaces another's cookies | a browser scopes a cookie by host and not by port, so forwards that all open on `localhost` share one cookie jar: the session cookie of one dashboard is sent to the others, and a login or logout of one replaces the other's. Each forward opens on `<name>.localhost`, a host of its own that is unique among the entries listed, and a cookie set without a `Domain` stays on that host. An entry on plain `localhost` (the fallback for an application that pins its origin) shares its jar with the other entries on plain `localhost`. This keeps dashboards from signing each other out; it is not a barrier against a hostile dashboard |
| The settings cookie reaches a forwarded dashboard | a browser scopes a cookie by host and not by port, and SameSite does not separate ports, so a cookie set on `http://localhost:<p1>` would be sent to every forwarded application on `http://localhost:<p2>` and reach its backend. The settings page is therefore served on `http://127.0.0.1:<port>` only (the launcher, the redirect, the Host allowlist and the Origin check all use it), while forwards open on `<name>.localhost` or `localhost`; different hosts have separate cookie jars. The Host allowlist refuses `localhost:<port>` for the settings server, the cookie holds only URL-safe token characters, and the architecture rule `settings-host-not-forwards` fails the build if the settings package names localhost |
| Another program on 127.0.0.1 receives the settings cookie | cookies ignore ports, so any other local web server on `127.0.0.1` would get a cookie scoped to `/`. The whole settings app, the redeem page, the pages, the static files and `/events`, is served under a random path prefix `/s-<128 random bits>/`, set fresh for each server. The cookie is `HttpOnly`, `SameSite=Strict`, named with a random suffix, and set with `Path=/s-<random>/`, which a browser sends only for requests under that path; every other path answers 404. The limit: a program you run on this machine can still read the port, guess nothing, but see your browser history or process list and reach the page, and it holds your account anyway. The guard (Host, cookie, Origin, CSRF) and the terminal confirmation for commands and credential moves are the defence there |
| A forgotten server | it stops 10 seconds after the last page disconnects, a minute after launch when no page connects, when deck exits, and after two hours with no request as a safety net; the `/events` stream (at most 8 at a time, a ninth is answered 429) goes through the same guard (Host, session cookie) as every route |

The architecture rule `settings-server-guarded` checks that every route is registered through the guard (Host, cookie,
Origin, CSRF) and that only the one-time address skips the cookie. An attacker who already runs code as you can edit the
settings file directly and is out of scope, as above.

## Opening a Service, workload or Pod

`kubectl deck open <kind>/<name>` reads the named Service, Deployment, ReplicaSet, StatefulSet, DaemonSet or Pod (`get`), lists the pods of a workload, and then
forwards as an entry does (`list` EndpointSlices for a Service, `list` replicasets for a Deployment with `--pod` or `--pick`, `create` on `pods/portforward`); your RBAC decides, and a
refusal names the verb and the resource. It holds no credential and copies nothing. Once the forward is up, deck looks at the forwarded port before it opens the
browser. This is a few short connections, all on loopback, within about 2 seconds: one connection that listens for
about 250 ms for a greeting and then sends one unauthenticated HEAD request (no cookie, no credential, no redirect
followed); a second connection for one GET when the server refuses HEAD; and, when the answer looks like a TLS port,
one more connection that completes a handshake and sends the same request over it. The handshake does not verify the
certificate, since it names another host; nothing but the request line and headers is sent, and the browser verifies the
certificate itself when it opens an `https` address.

`kubectl deck up` waits for the web app behind a forward it starts or uses: an unauthenticated `HEAD` (a `GET` when the
server refuses `HEAD`) to the forward's loopback address, or to `--health-path`, repeated with a growing pause until the
status is below 500 or `--wait-timeout` ends. It sends no cookie and no credential, follows no redirect and closes the
response unread. For an `https` forward the certificate is not verified: the hop is deck's own loopback port-forward
inside the API server's verified tunnel, and the answer only says that the app is there. `--wait-timeout 0` sends nothing.

With several ports to choose from, deck makes these connections to each port, forwarding to at most 32 ports and looking at 8 at a time,
all within one 3 second deadline that includes forward start-up (a port not finished by then is reported as no answer); the forwards it does not keep stop as soon as the ports have been looked at.

A pod you forward to can send back anything, so what deck reads is bounded and what it prints is cleaned. It reads
at most 64 KiB from a connection after the greeting (a greeting is read up to 256 bytes), never reads a response body,
and closes the connection when it has the status line and headers; a server that sends endless headers or a body is cut
off at the cap, and one that drips bytes is cut off at the 2 second bound. What deck prints is one line with control
characters removed, cut short, and never raw binary: a binary reply is described by its size.

### Why a pod is not ready

The detail pane of the text UI and the line `open` prints when no pod is ready read the cluster's record of the pods behind a forward: `get` and `list` on pods (and on the workload and, for a Deployment, its ReplicaSets, as the forward itself does), `list` on EndpointSlices for a Service, and, optionally, `list` on events in the namespace for the kubelet's `Unhealthy` messages (one list per shown pod, selected by the pod's name and limited in size). Without `list events` deck says `probe events need list events` in one plain line and shows the rest. deck never calls a probe endpoint of an application, and it never runs an `exec` probe or shows the command of one. Every string from the cluster, a pod's reason and message and an event's message included, is cleaned of terminal control sequences before it is drawn or printed.

## The service proxy listener

When the cluster refuses a port-forward, or you ask for `--via proxy`, deck opens one more listener: an HTTP server on `127.0.0.1` and `::1` only (the same loopback helper that opens every other listener), on the entry's stable local port and under the same lock as a forward. It reverse-proxies to `/api/v1/namespaces/<namespace>/services/<scheme>:<name>:<port>/proxy/` (or `pods/<name>:<port>/proxy/`) with the transport of your kubeconfig, so every request runs as you and your RBAC decides.

- **Host check.** Any other program on the machine, or a web page that points a name at `127.0.0.1`, can reach a loopback port. The listener answers 403 to every request whose `Host` is not `localhost`, `127.0.0.1` or `[::1]` with this listener's port, or the forward's own name (`<slug>.localhost`) with this port. The name of another forward, any other name under `.localhost`, a lookalike such as `evil.localhost.attacker.com`, and the right name on another port are refused. One primitive in the loopback package (`loopback.HostIn`) makes this check, and the settings server's Host check uses the same one.
- **Paths.** A request path with a `..` segment, plain or encoded, is refused with 400, so a request cannot climb out of the object's proxy path.
- **Headers.** `Authorization`, `Proxy-Authorization`, `Impersonate-*` and `X-Remote-*` headers from the browser are dropped before the request leaves, so a page cannot ask the API server to act as someone else. deck adds no header to a page request. Its own start-up look at the page (below) sets `User-Agent` and `Accept`. deck never logs request headers, tokens or addresses with user information. Credentials move as they do for a forward, through the clipboard.
- **Cookies.** The `Cookie` header of the browser is sent on, so an application keeps its sessions: the browser's cookies for the page's host go to the application through the API server, which sees them. A `Set-Cookie` loses its `Domain` attribute, so a cookie stays host-only and is kept for the page's own host and for no parent domain. Its `Path` is written without the API prefix.
- **Start-up look.** Before it opens the listener, deck makes one `GET` of the object's root through the API server, as you, to learn whether the port speaks HTTP; the probe line of `open` and the check of the page then go to the local listener.
- **Responses.** `Location` and cookie `Path` values that carry the API prefix are written without it, and a `Location` that names a loopback name of this port is written back on the host the browser used; an error from the API server is replaced by a short fixed text.
- **Access it needs.** `get` on `services/proxy` or `pods/proxy`, and `create` on `selfsubjectaccessreviews` to decide the fallback. Both are checked by the cluster, not by deck. A `POST` through the proxy needs `create` on the same subresource.

The proxy stops when the deck that started it stops, and closes its listeners and open connections then.

## The header login listener

An entry with `"login": "header"`, or `open --login header`, has deck send its credential itself. deck opens one more
listener in front of the entry's port-forward, on `127.0.0.1` and `::1` only, on a port of its own, and adds an
`Authorization` header to each request it passes on. The credential is the one the clipboard would have held, read with
the same access and under the same rules; it stays in memory, is never written to disk, a log, a message or the page,
and is not put on the clipboard. A change of an entry to `header` on the settings page waits for your answer in the
terminal, as every change that sends a credential somewhere new does.

| Threat | Protection |
|--------|------------|
| Another user or program on this machine uses the listener to reach the dashboard as you | every request needs a session cookie. deck opens the browser at `http://<name>.localhost:<port>/.deck/session?t=<random 256 bits>`, which works once and sets a random `HttpOnly`, `SameSite=Strict`, host-only cookie. Without it the answer is 403, "open this entry through kubectl deck" |
| Another user reads the one-time address in the process list | the browser is given a launcher file (mode 0600, in the private runtime folder; on WSL in the Windows user's `%LOCALAPPDATA%`), never the address; the file is removed when the address is used or the forward stops. With no browser, or when none starts, the address is printed in your terminal |
| A page elsewhere makes your browser send a request with the cookie | a request from another site or another port is refused with 403, by `Sec-Fetch-Site`, or by `Origin` from a browser that sends none; see [remaining risks](#remaining-risks) |
| DNS rebinding, or a request for another forward's name | the listener answers only to `<name>.localhost:<port>`; `localhost`, `127.0.0.1` and every other name are refused |
| The header is sent somewhere else | the listener dials only the forward on `127.0.0.1`, takes no proxy from the environment, and follows no redirect: the browser gets the redirect, and a browser sent to another host gets no header from deck. It sends nothing unless the forward reports that it is up |
| The browser's own header, or deck's cookie, reaches the application | the `Authorization` and `Proxy-Authorization` headers from the browser are replaced or dropped, and deck's session cookies are stripped from every request |
| The session outlives the forward | the listener, its sessions and its unused addresses end when the forward stops or deck exits |

The listener refuses the cases where it cannot keep these promises, and the credential is copied instead: a forward
another terminal runs (deck cannot tell when its port is given up), plain `localhost` (every forward on it shares
cookies), the service proxy (the API server removes the header), and a forward that still waits for its first use, which
deck does not make itself. When the application serves TLS, the listener speaks TLS to the forward without verifying the
certificate. The hop is deck's own loopback port-forward, carried inside the API server's verified tunnel, to a pod whose
certificate is usually self-signed.

The architecture rule `injected-login-stays-with-its-entry` holds that line.

## The link check

When the menu opens, and when you press `r`, deck checks each link entry once, so its dot can show whether it answers.
By default the check covers only the entries in your own file and loopback addresses, and the [public routes](#public-routes) of the current cluster (`settings.checkLinks` is `"own"`). A link from an annotation or the catalog is an address someone else chose, and probing it tells that someone your machine is up and where it is, so those are probed only when you set `"checkLinks": "all"`; `"off"` probes nothing. Private ranges stay allowed for your own entries. The address of a link can come from a cluster annotation, so the check is deliberately small: one HEAD request (a 405 or
501 answer counts as reachable), no body is fetched, no credential or cookie is sent, no redirect is followed, and it
gives up after 3 seconds. It runs only for `http` and `https` addresses with no login in them, and it refuses a literal link-local address
(`169.254.0.0/16`, `fe80::/10`) and the cloud metadata addresses (`169.254.169.254`, `fd00:ec2::254`). Only literal IPs are
checked: no name is resolved for this, so a name that points at such an address is not caught. It cannot be turned into a
read of an internal service, because it never returns more than the status code, but a hostile annotation can still make
your machine send one HEAD request to an address it names; read an entry you do not recognize before you trust its dot.

When the HEAD fails only because the certificate cannot be verified (a self-signed or private certificate), deck sends one more HEAD with verification off, purely to tell "answers, certificate not trusted here" from "no answer". That request carries nothing, its response is closed unread, and it is never used to open a page: opening hands the address to your browser, which verifies the certificate itself. It follows the same address rules as the first request.

## Public routes

For a forwarded Service, deck lists its HTTPRoutes, Ingresses, VirtualServices and Services (`list`, read only, through the
dynamic client) and its EndpointSlices, and the cert-manager Certificates and Gateways that hold a route's certificate (`list`
and `get`), and, for a route of another namespace, the ReferenceGrants of the Service's namespace (`list`). Your RBAC decides: a resource you cannot read, or a cluster without it, is skipped with no error. The rights, in
RBAC terms: `list` on `httproutes` and `gateways` (gateway.networking.k8s.io), `ingresses` (networking.k8s.io),
`referencegrants` (gateway.networking.k8s.io), `virtualservices` (networking.istio.io), `certificates` (cert-manager.io), `endpointslices` (discovery.k8s.io) and `services`.
Apart from routes, deck asks for one ConfigMap, `kubectl-deck-policy` in `kube-public`, the cluster's
[label](production.md#the-clusters-label).
deck lists across all namespaces when it may, and the Service's own namespace when it may not.

A route is a way into a Service only when the cluster vouches for it, because anyone who may create a route in their own
namespace can name a Service of another team as its backend, with a host they control:

- an HTTPRoute needs a parent, one its `spec.parentRefs` names, that reports it `Accepted` and `ResolvedRefs` in
  `status.parents` for its current generation (`observedGeneration`);
- an HTTPRoute of another namespace needs a ReferenceGrant in the Service's namespace that allows HTTPRoutes of the route's
  namespace to reach that Service (kind `Service`, with no name or with its name). When your account cannot list
  ReferenceGrants, or the cluster has none to list, such a route does not count;
- an Ingress counts only for a Service of its own namespace, and an Istio VirtualService only in the Service's own namespace.

The same holds for an annotated HTTPRoute, for every Service of another namespace it names: one that does not count is a
disabled row that says why, and it hides no catalog entry. An annotated Ingress names only Services of its own namespace.

A route that does not count is never opened and gets no request. `routes` and `list -o wide` still show it, with why.

A link never carries a login, in any context: not a route deck found, and not the address any annotation gives (an
HTTPRoute, an Ingress, or the `href` of a Service). Nothing is copied to the clipboard and no header is sent; a login rides
only on a port-forward deck makes itself to the annotated Service. `--forward`, or `p` in the menu, opens that forward,
which copies or sends the login as usual; an annotation link with a login says so in its details and when it opens. An
address you set in your own settings file is yours, and keeps its login.

The addresses come from objects someone else wrote, so deck looks at them the way it looks at a forwarded port, and more
narrowly. It sends one HEAD request (one GET when the server refuses HEAD, on a second connection), never a body, no
credential or cookie, and follows no redirect. It reads at most 64 KiB of the answer and stops after 4 seconds, whatever the
server sends. It looks only at an `http` or `https` address with no login in it, and refuses `localhost`, a loopback,
unspecified or multicast address, a literal link-local address (`169.254.0.0/16`, `fe80::/10`) and the cloud metadata
addresses. The address a name resolves to is checked again when deck connects to it, and deck refuses any loopback,
link-local (`169.254.0.0/16`, `fe80::/10`), unspecified or multicast address and `fd00:ec2::254`, even with `checkLinks`
`"all"`, so a hostname that points at one is not reached. Private RFC 1918 and ULA addresses stay allowed. A hostile route can
still make your machine send one HEAD request to the public or private host it names, the same exposure as the
link check below, under the same setting (`settings.checkLinks`). A route found on the cluster you are talking to is
checked under the default `"own"` and under `"all"`: your kubeconfig chose that cluster, and you already trust it with your
access, unlike a host that a catalog or an annotation link names, which needs `"all"`. `"off"` looks for no route. Facts that come from object
status (pods not ready, a route not accepted, an address still pending) need no request and always show; the certificate's
facts and the login wall come from the request and show only for a route that was checked. The lists above are reads of the
cluster, not requests to a route.

The TLS handshake of an `https` route does not stop on a certificate that fails verification: the facts are read (issuer,
end date, the names it holds) and the chain is checked against this machine's roots, to tell the person, and nothing but
the request line and headers is sent. Opening still hands the address to your browser, which verifies the certificate
itself. Of a login redirect deck reads the host, the path and the names of the query keys, never a value, and prints no query.
Every text from the cluster that deck prints (a condition reason, a name) is cut short and cleaned.

## Assurance case

The claim: deck uses no more access than your kubeconfig gives you; text from a cluster cannot make it run a command,
or read a credential outside the annotated object's namespace; and a web page or another user of your machine cannot
make it run a command or read your credentials from it. A forwarded port is open to every user of the machine, which is
one of the limits under [Assumptions](#assumptions) and [Remaining risks](#remaining-risks). The argument is the threat
model above, the trust boundaries and design principles below, and checks that fail the build for the rules in
`architecture/adl/`.

### Trust boundaries

| Data crosses from | Into | What holds the boundary |
|-------------------|------|-------------------------|
| Cluster objects and annotations, written by anyone allowed to edit them | the menu, the terminal and the browser opener | the sanitizer, the annotation rules (own namespace, no command), address validation |
| Servers behind a forward or a route | deck's probes | bounded reads, time limits, no credential sent, cleaned output |
| Shared files, written by other people | your menu | only names, groups, order, hiding, tags and descriptions are taken |
| A web page or another local program | the settings server and the service proxy | loopback only, the Host check, and for the settings page the session cookie, Origin and CSRF checks |
| The settings page | the settings file | validation, and a terminal confirmation for a command or a credential move |
| Other local users | the files deck writes | private folders and modes, owner checks, OS file locks |

The settings file, your account and your machine are inside the boundary: they are trusted.

### Secure design principles

| Principle | How deck applies it |
|-----------|---------------------|
| Least privilege | it uses your RBAC and adds none, installs nothing in the cluster and needs no administrator rights |
| Fail-safe defaults | by default the link check leaves alone the addresses that annotations and the catalog name, on Linux and macOS a settings file that others can write is refused, and a confirmation defaults to no |
| Complete mediation | every settings route but the one-time address passes one guard, text from the cluster or a file is sanitized before the terminal shows it, and every listener opens in one package |
| Economy of mechanism | no background service, no account, no log, no stored credential, and no shell except PowerShell for Windows |
| Separation of privilege | a browser alone cannot add a command: the terminal must answer too |
| Least common mechanism | by default each forward has a host name of its own, so applications share no cookies |
| Open design | the protections do not depend on secrecy of the code; the secrets are random values made at run time |
| Acceptable to users | it works with no setup, and the settings page asks in the terminal when a change can run something or move a credential |

### Common weaknesses

| Weakness | Countered by |
|----------|--------------|
| Command injection | programs start from an argument array, and PowerShell gets fixed or quoted scripts only, as under No shell above (rule `commands-never-through-shell`, `forbidigo`) |
| Cross-site scripting | Go's `html/template` escapes by context, and the Content Security Policy allows no inline script |
| Cross-site request forgery and DNS rebinding | the Host, Origin and CSRF checks (rule `settings-server-guarded`, `proxy-refuses-foreign-hosts`) |
| Terminal escape injection | the sanitizer (rule `terminal-strings-sanitized`), with fuzz tests |
| Server-side request forgery | the link check settings (rule `links-probed-only-when-owned`); the probes refuse literal link-local and metadata addresses, and a public route's probe also refuses loopback and checks the resolved address |
| Secret exposure | a type that prints as redacted, and no logging (rules `credentials-never-logged`, `urls-without-userinfo`) |
| Path traversal | `..` is refused by the service proxy, and each file deck writes has a fixed folder and one writer |
| Unbounded input | size and time limits on what the probes read and on shared files. Kubernetes API lists and proxied responses have no size cap of deck's own |
| Memory safety | Go; release builds use no C code (`CGO_ENABLED=0`) |
| Known vulnerabilities in dependencies | `govulncheck` fails the build on a reachable one in Go code, and Renovate proposes updates |

Tests, fuzz targets, the race detector, CodeQL and SonarQube check the code; [TESTING.md](../TESTING.md) says when each
runs.

## Remaining risks

These are not fixed by deck. You can reduce them.

| Risk | Where | What you can do |
|------|-------|-----------------|
| Other programs read the clipboard while the credential is on it | all. The concealed marker is a request, and X11 and a `wl-copy` without `--sensitive` have none | keep the clear time short; do not run clipboard managers that keep history; use a `command` credential and a password manager's own autofill |
| Clipboard history keeps the credential | a clipboard manager that ignores the concealed marker, and any where nothing is marked | exclude your browser and terminal from it, or turn it off |
| Any local program running as you can read the clipboard | all | the same as above; deck cannot stop a program you run |
| Another local user can connect to a forwarded port | multi-user machines | deck binds loopback, which every local user can reach. On a shared machine, do not forward a dashboard that you would not leave open |
| With a header login, a page from another server on `<name>.localhost` makes your browser send requests to the dashboard | a browser keeps cookies, and judges "same site", by host and not by port, so the session cookie goes with them and deck would add the credential | deck refuses them. When the browser sends `Sec-Fetch-Site`, that decides: `same-origin` and `none` pass, and `same-site` and `cross-site` are refused, which covers a foreign or sandboxed page. A browser that sends no such header is judged by `Origin`: one that is not exactly this listener's address and port, `null` included, is refused, and without any `Origin` only GET and HEAD pass, never a WebSocket. Such an old browser can still be made to send a GET, so keep the browser current, and keep the dashboard's GET requests in mind as the limit |
| With a header login, the application behind the forward receives deck's session cookie | a browser sends the cookie to every port of `<name>.localhost`, the forward's own port included, if you visit it | nothing needed: that application already receives the credential itself on every request through deck, so the cookie, which only asks deck to add that credential for it, gives it nothing new |
| With a header login, another server on `<name>.localhost` receives the session cookie | the same, for a server another user runs | a program that holds the cookie can send requests to deck's listener with any headers it likes, and be answered as you, while the forward is up. Open only addresses deck gave you, and stop forwards you do not use |
| With a header login, another program takes the forward's port in the instant it is given up | multi-user machines | deck sends only while the forward reports it is up; a forward that has just lost its port has a short moment before it says so |
| The dashboard itself is plain HTTP on loopback | all | the traffic does not leave your machine; use the dashboard's own login |
| A password in the process list | `command` credentials | deck passes no credential as an argument; your own command may |
| The first moment of a pasted credential in your browser | all | the browser holds it as any password field does |
| An attacker who can edit your settings file | all | keep it mode `0600`; keep it out of shared folders; review it after `settings edit` |
| A cluster admin who sets an annotation | all | deck shows exactly what it will forward and open, and refuses forms it does not allow; read a name you do not recognize before you open it |
| An annotation href entry opens any web site | all | an entry made from an annotation can point at any `http` or `https` address a cluster admin chose, not only your cluster. Check the entry's name and its link before you open it: the menu's detail line shows the full address, and a path that would change the host is refused. A credential annotation reaches only a Secret in the object's own namespace |
| A minted ServiceAccount token cannot be revoked before it expires | `token` credentials | deck caps the lifetime at 24 hours (default 1 hour); use the shortest that works |
| RBAC lets you read a Secret you did not mean to expose to your clipboard | all | tighten RBAC; deck reads only what you point it at |

## What deck does not do

It does not store credentials, ask the cluster for more access than you have, keep a daemon running, contact any
service other than your API server, the links the link check is set to probe (see What deck is), the addresses you list
under `shared` and the browser you
choose, or follow a context change while it runs.

## Operator actions

- Install from a signed release archive, and verify `checksums.txt` with cosign before you trust a binary.
- Set RBAC so people can read only the Secrets of dashboards they may open. Annotate only objects you mean to list.
- Keep `$XDG_RUNTIME_DIR` private (the default on systemd systems), and your settings folder mode `0700`.
- Where nothing is marked, or a clipboard manager ignores the marker, switch off clipboard history for the apps you
  copy credentials into, and keep `clipboardClear` short.
- Review the `command` entries of any settings file you receive before you use it.
- Update when a release lists a security fix.
