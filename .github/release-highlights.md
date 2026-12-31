<!-- release: 0.3.0 -->
**kubectl deck 0.3.0: your cluster's web UIs, in your colors, always one keystroke away.** deck now wears your k9s skin, keeps forwards alive through sleep and network changes, logs you in without touching the clipboard, and runs your scripts with their forwards.

### New

- **Your k9s skin, automatically.** If you use k9s, deck matches it, per context too. No k9s? Choose Dracula, Solarized Dark or Light, Nord or Gruvbox Dark in the settings page or with `--skin`. deck warns when a skin's text is hard to read.
- **Forwards that survive.** Close the lid, switch Wi-Fi: forwards come back on the same port, so open browser tabs keep working.
- **Start on first use.** `up --on-first-use` holds the port and starts the forward only when something connects.
- **Run a command with its forwards.** `kubectl deck up grafana prometheus --context my-cluster -- ./my-test.sh` starts the forwards, passes their addresses in `DECK_<NAME>_URL`, and stops them when the command exits, with its exit status. Ready for scripts and CI.
- **Logins without the clipboard.** With `login: header`, deck adds the credential to each request through a local proxy for one browser session. Nothing is copied, so nothing lingers on the clipboard. Requests from other sites are refused.
- **Cluster routes first.** `open` uses a Service's HTTPRoute, Ingress, LoadBalancer or Istio route when one answers, before falling back to a port-forward.
- **Verifiable builds.** Two builds of the same release are byte-identical, so anyone can check the signed archives against the source. Renovate now watches the bundled JavaScript too.

### Faster

- **A smaller binary,** about 20% smaller: deck builds only the Kubernetes clients it uses.
