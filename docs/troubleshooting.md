---
title: "Troubleshooting"
linkTitle: "Troubleshooting"
weight: 90
description: "What to check when the menu is empty or a dashboard does not open."
aliases: ["/troubleshooting.html"]
---

# Troubleshooting

## The menu is empty or shorter than expected

Read the notes under the header (in the text UI) or on standard error (`kubectl deck list`). They say which
objects deck could not read.

- "you cannot list Services across all namespaces, so only these namespaces were read": your RBAC does not allow a
  cluster-wide list. Pass the namespaces with `-n`, or add entries to the settings file.
- "no object carries the annotation gethomepage.dev/enabled": nothing is annotated. See
  [annotations](annotations.md).
- An entry shows `refused` with a reason: an annotation value was not valid, for example a credential form other than
  `secret:<name>/<key>`, `token:<serviceaccount>` or `none`.

## "no kubernetes context"

Your kubeconfig has no current context. Pass `--context`, or run `kubectl config use-context`.

## An entry is disabled

- "no port to forward": the Service has no ports and no `deck.kubemoot.org/target-port`.
- The entry names a different `context` than the one deck pinned. Start deck with that `--context`.

## The page does not load

Run `kubectl deck doctor <entry>` first, or press `=` on the entry in the menu. It checks the pods, the route, the
certificate, the login and your rights in order and says the first cause it finds, with a fix (see
[doctor](commands.md#kubectl-deck-doctor-entry--kindname)). What follows helps when it finds nothing.

- Check the forward state in the menu. `reconnecting` means no ready pod is behind the Service yet; deck waits and
  reforwards on the same port when one appears.
- `no pod matches its selector` means nothing is there to wait for: scale the workload up, or check the Service's selector.
- When your account may watch neither EndpointSlices nor pods, a forward that waits for a ready pod does not notice one
  appear, and a new connection does not wake it: stop it and open it again.
- A local port already in use by another program is reported as such. Remove `deck.kubemoot.org/local-port`, or
  pick another.
- On WSL, see [platform notes](platforms.md#wsl).

## The credential did not copy

deck prints why and still opens the browser. Usual causes: no clipboard tool (`wl-copy`, `xclip`, `xsel`,
`pbcopy`), a Secret key that does not exist, or RBAC that does not allow reading the Secret. deck never prints the
credential, so read it yourself: `kubectl -n <ns> get secret <name> -o jsonpath='{.data.<key>}' | base64 -d`.

## "refusing to load ... other users can write it" or "owned by another user"

Run `chmod 600 <file>` (or `chown $(id -u) <file>`). deck writes the file with mode `0600`; another tool may have
changed it. deck runs the commands the file lists, so it will not load a file someone else can change. If you know
why the file is shared, `--insecure-settings` loads it anyway, with a warning.

## The wrong browser opens

deck opens a dashboard link with your platform's opener, which uses your default web browser. The settings page is opened from a small `.html` launcher file, and a person can have one browser registered for `.html` files and another for web links. deck therefore hands the launcher to the program registered for `https`, with the file address as its argument, and never puts the one-time address on a command line. How it finds that program:

- Windows and WSL: PowerShell asks Windows (`AssocQueryString`, the executable for `https`) and starts it with the file address; on WSL the Windows path comes from `wslpath -w`.
- macOS: the bundle id of the `https` handler from LaunchServices (`defaults read com.apple.LaunchServices/com.apple.launchservices.secure LSHandlers`), then `open -b <bundle id> <file>`.
- Linux: `xdg-settings get default-web-browser` names a `.desktop` file, started with `gtk-launch`, or `gio launch` when `gtk-launch` is missing.

`$BROWSER` wins over all of these. When the handler cannot be found, deck falls back to the plain opener (`rundll32`, `open`, `xdg-open`, PowerShell `Start-Process`), which follows the `.html` association. To see which browser deck would use, run `kubectl deck settings --no-browser` and open the printed address yourself, or set `BROWSER` to the program you want.

## "opened, but the page answered 404: check the path"

deck made one request to the page through the forward and the application answered 404. The `path` of the entry is
usually wrong for this installation (an application served under a sub-path, such as Kiali under `/kiali` or the Kubemoot
dashboard under `/dashboard`). Set the right one with the `deck.kubemoot.org/path` annotation or a `path` override in your
file; see [How deck finds dashboards](discovery.md#3-the-json-file).

## An app I expect is not in the menu

The built-in catalog finds well-known dashboards by their standard labels, and a chart that changes them is missed. Check
that the catalog is on (`settings.catalog` is not `false`), that you can list Services in that namespace (the menu notes
say when you cannot), and then annotate the Service or add an entry or override in your file. See
[How deck finds dashboards](discovery.md).

## `settings validate` fails

The message names the field and the rule. The schema lives at
`https://kubemoot.github.io/kubectl-deck/settings.schema.json`; put it in `$schema` so your editor shows the problem
as you type. After a failed `settings edit`, your edit is kept in the copy whose path the error prints.

## Two terminals

If a second `kubectl deck open` finds the first one's forward, it uses it and says so. Closing the first terminal
ends the forward for both. If deck was killed, its lock record is stale and the next deck removes it.

## Still stuck

Open an issue with the output of `kubectl deck version`, your operating system, and the command you ran. Do not paste a
credential, a token, or a kubeconfig.
