<!-- release: 0.3.0 -->
**kubectl deck 0.3.0** fits deck to the terminal you already use, keeps forwards working through sleep and network changes, and runs your own commands with their forwards.

### New

- **Your k9s skin, by default.** If you use k9s, deck now uses the same skin, including a skin set per context and `K9S_SKIN`. No k9s? Pick one of the built-in skins (Dracula, Solarized Dark and Light, Nord, Gruvbox Dark) in the settings page or with `--skin`. `skin: deck` keeps deck's own colors. deck warns when a skin's text is hard to read.
- **Forwards that survive.** A forward lost when the machine sleeps, wakes or changes network reconnects on the same local port, so open browser tabs keep working.
- **Start on first use.** `kubectl deck up --on-first-use`, or `start: on-first-use` on an entry, holds the port and starts the forward when the first connection arrives.
- **Run a command with its forwards.** `kubectl deck up grafana prometheus -- ./my-test.sh` starts the forwards, waits until they are ready, and gives the command `DECK_<NAME>_URL` and `DECK_<NAME>_PORT`. When the command exits, deck stops the forwards and exits with the command's status. Ctrl-C and SIGTERM reach the command.
- **Logins without the clipboard.** `login: header`, or `open --login header`, has deck add the entry's credential to each request as an `Authorization` header through a local proxy, for one browser session. Nothing is copied.
- **Cluster routes checked by default.** For a Service with a route on the cluster (HTTPRoute, Ingress, LoadBalancer, Istio VirtualService), `open` opens the first route that answers in place of a port-forward. `checkLinks: off` turns it off.

### Fixed

- The settings page is now also tested in WebKit, the engine of Safari, and a shared settings file is tested over a real https server.

### Faster

- **A smaller binary.** deck builds only the Kubernetes clients it uses, so the binary is about 20% smaller.
