---
title: "Platform notes"
linkTitle: "Platforms"
weight: 70
description: "Clipboard, browser, port-forward and lock-file notes for Linux, macOS and Windows, with WSL."
aliases: ["/platforms.html"]
---

# Platform notes

deck runs on Linux, macOS and Windows, on amd64 and arm64. The short test tier runs on all three operating systems on
every change.

## The clipboard

deck has its own clipboard code with no cgo, and one backend per platform. It copies the credential, and after the
clear time (45 seconds by default) a detached helper clears the clipboard only if it still holds the same content.
`--no-browser` does not change this: it only keeps deck from opening a browser (see
[Choosing the browser](usage.md#choosing-the-browser)).

| Platform | Backend | Marked as concealed |
|----------|---------|---------------------|
| Windows | the Win32 clipboard | yes: the formats that ask Clipboard history, cloud sync and monitors to skip the entry |
| macOS | `osascript` to copy, `pbcopy` to clear, `pbpaste` to read | yes: `org.nspasteboard.ConcealedType` and `org.nspasteboard.TransientType`. Without `osascript`, `pbcopy` copies and nothing is marked |
| Linux, Wayland | `wl-copy` and `wl-paste` (package `wl-clipboard`) | with a `wl-copy` that has `--sensitive`: `x-kde-passwordManagerHint`. Without it, no |
| Linux, X11 | `xclip`, else `xsel` | no |
| WSL | PowerShell to write (a Windows Forms data object) and `Get-Clipboard` to read, both through UTF-8 on standard input and output | yes: the same formats as Windows |

"Concealed" is a request that other software skip the entry. It is not a lock: any program that reads the clipboard can
still see the credential until it is cleared, and a clipboard manager that ignores the request keeps it.

- **macOS:** the markers are the ones [nspasteboard.org](http://nspasteboard.org/) describes. Maccy ignores both by
  default.
- **Wayland:** KDE's Klipper and cliphist leave a marked entry out of their history.
- **X11:** nothing is marked. A marker has to be offered beside the text, under a second type, by the program that holds
  the selection, and `xclip` and `xsel` offer the text under one type. The `-sensitive` option of `xclip` limits how often
  the text can be pasted and marks nothing.

If you would rather have no password on the clipboard, for example on X11 or a shared machine,
[turn the copying of logins off](usage.md#turning-the-clipboard-off) with `KUBECTL_DECK_NO_CLIPBOARD=1` or
`settings.clipboard: false`. It is an opt-out, not a lock.

See [security](security.md#remaining-risks).

When no backend is found, deck says so and opens the browser without copying anything.

## Opening the browser

`BROWSER`, when set, wins. The table is what opens a dashboard link without it.

| Platform | Opener for a link |
|----------|-------------------|
| Linux | `xdg-open` |
| macOS | `open` |
| Windows | `rundll32 url.dll,FileProtocolHandler` |
| WSL | `wslview` when installed, else PowerShell `Start-Process` |

The settings page is opened from a launcher file, and follows another order: `BROWSER`, then the default browser for
`https`, and only when neither resolves the program registered for `.html` files (on WSL through PowerShell, not
`wslview`). See [the wrong browser opens](troubleshooting.md#the-wrong-browser-opens).

deck opens only `http` and `https` addresses, with no shell. On WSL the address goes into PowerShell as an encoded
command inside a single-quoted string, after deck has refused every address that holds a character PowerShell could
read as syntax.

## Forwarding

Port-forwarding uses client-go over WebSocket, with SPDY as the fallback, so it works through the proxies and
API servers that handle only one of them. The listener binds loopback only, on every platform: `127.0.0.1` and, when the machine has it, `::1`. Pages open as `http://<name>.localhost:<port>` (`http://localhost:<port>` for an entry that sets `host` to `localhost`), which resolves to either.

### Browsers and the localhost names

A browser keeps cookies by host and not by port, so deck gives each forward a host of its own under `localhost`
(RFC 6761 says every `*.localhost` name is the loopback address, and browsers resolve it themselves, with no entry in a
hosts file):

| Browser | Result |
|---------|--------|
| Chrome on Linux | verified |
| Chrome, Edge and Firefox on Windows, opened from WSL | verified |
| Safari on macOS | not verified; if a `*.localhost` name does not load, set `host` to `localhost` on that entry |
| Other browsers | not verified |

Programs other than browsers may not resolve a `*.localhost` name (`curl` and most libraries do; some resolvers do not).
deck never uses the name itself: its checks dial `127.0.0.1` or `::1`. For a port that does not speak HTTP, deck prints
`localhost:<port>`.

## The cache of shared files

A [shared file](settings.md#shared-files) fetched by address is kept in `$XDG_CACHE_HOME/kubectl-deck`, or
`~/.cache/kubectl-deck`, on every platform. Deleting the folder only means the next run fetches again.

## Lock files

A forward is recorded in `$XDG_RUNTIME_DIR/kubectl-deck/` when that is set, and otherwise in a private folder under
the temporary directory, `kubectl-deck-<uid>`, mode `0700`. The record is protected by an operating system file
lock, so a record whose deck is gone is recognised as stale and removed. `kubectl deck list --forwards` and the `f` panel and the menu read these records without changing them or trying a lock: a record whose process is gone is shown as stale, never as a forward that is up. A process id that the system has given to another process, with the port answering, reads as up there; opening and stopping a forward go by the lock. Each record holds the pid, the entry, the context and a name for the terminal (a tmux pane, a screen or Windows Terminal session, or the terminal device on Linux).

## Stopping a forward another terminal holds

`kubectl deck stop` and `s` in the live-forwards panel first ask the holder to stop that one forward, with a request file
in the lock folder that the holder watches (inotify on Linux, kqueue on macOS, directory change notifications on
Windows; a folder that cannot be watched is read every second). Only when the holder does not answer, and you say so, is
the whole process ended, and then deck checks it first. Linux reads the executable and the
listening sockets of the process from `/proc`; macOS asks `ps` and `lsof`; Windows reads the image name and the listener
table. A system with none of these refuses to stop another process's forward. On Linux and macOS the holder gets SIGTERM
and cleans up; on Windows the process is ended, and the command that ended it removes the record.

## What deck can see of a busy port

When the usual local port of a forward is taken, deck says what holds it. Another deck is always known from its lock record. For anything else deck asks the operating system only what an ordinary user may see, for the one port it is blocked on, and uses only the program's name and pid (never its command line, which can hold a secret):

| System | How deck looks | What it sees |
|--------|----------------|--------------|
| Linux | `/proc/net/tcp` and `/proc/net/tcp6` for the listening socket, then the file descriptors under `/proc/<pid>/fd` | your own processes; a `kubectl port-forward` is named as such. Another user's process is not readable, so it is `a process deck cannot see` |
| macOS | `lsof -nP -iTCP:<port> -sTCP:LISTEN`, when `lsof` is installed, and `ps -o args= -p <pid>` for a `kubectl` process | your own processes, by name and pid; a `kubectl port-forward` is named as such. Without `lsof` deck sees nothing |
| Windows | `GetExtendedTcpTable` for the listener's pid, then `OpenProcess` | the pid of any listener. The program's name only for a process you may open; any other is `another user's process (pid N)` |
| other systems | none | nothing; the answer is `a process deck cannot see` |

Under WSL, deck reads the Linux side only. A program on Windows can hold the port without any Linux process showing it, so the sentence says that a Windows program may hold it and that deck cannot see Windows processes.

## WSL

Run kubectl and deck inside WSL. A dashboard link opens on Windows through `wslview` or PowerShell, and the settings page in the Windows default browser for `https`. The clipboard is set through PowerShell. The credential goes to PowerShell on standard input, never in an argument, so non-ASCII characters survive and the clear helper's fingerprint matches. The forward listens on WSL's loopback, which Windows reaches through localhost forwarding; if your
WSL has that turned off, the page does not load on the Windows side.

## Windows

`kubectl-deck.exe` is in the zip archive. Edit the settings with `kubectl deck settings edit` (`notepad` unless you set
`EDITOR`). File permission bits are not enforced on Windows, so the refusal of a writable settings file does not apply there.
