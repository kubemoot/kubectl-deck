<!-- release: 0.5.0 -->
**kubectl deck 0.5.0: it tells you why a page will not load, and it proves itself on every release.** `kubectl deck doctor` finds the first real reason a web UI does not open, every permission refusal names the exact right that is missing, the clipboard can be turned off entirely, and each published release is now installed and checked on a real cluster the way you would install it.

### New

- **`kubectl deck doctor <entry>`, and the `=` key in the menu.** Checks in order and stops at the first real cause: the Service or its pods are missing or not ready, no ready endpoints, the cluster rejected the route, the page does not answer, the certificate ended or does not match, a login wall, or a right your account lacks. Each cause comes with a one-line fix. `-o json` and exit codes for scripts. doctor decides between the route and the forward exactly as `open` and the menu do.
- **A clipboard opt-out.** Set `KUBECTL_DECK_NO_CLIPBOARD=1`, or `settings.clipboard: false`, and deck never copies a login: it shows where the login is read from instead. Useful on shared machines and X11 desktops, where a copied login cannot be hidden from clipboard managers. A login sent as a header still works. It is an opt-out, not a lock.
- **Release acceptance checks.** After each release, a workflow installs it as a user would, builds the tutorial on kind and checks six things: the catalog finds Grafana, an annotated app appears in its group, opening Grafana signs in, the same address survives a pod replacement, quitting cleans up, and a routes-only account can list but not forward or copy. The result is added to the release notes. Run the same checks yourself with `scripts/acceptance.sh`; see the Acceptance page.

### Fixed

- **Every permission refusal names the verb, the resource and the Role** in the docs that grants it, for example "may not create pods/portforward in monitoring", so nobody grants more than deck needs.
- In a production context the details pane says on the login line that no login is sent.
- `list` shows the local port of a forward another terminal holds.
- A readiness probe failure from before the pod became ready is no longer shown on a healthy app.
- The note about a namespace your account may not read names it once, and the permissions page explains the kube-system note.
- The tutorial uses the maintained Grafana chart.

### Changed

- **Installing from source** is now `go install github.com/kubemoot/kubectl-deck/cmd/kubectl-deck@latest`: the command moved to `cmd/kubectl-deck`. krew, the release archives and the GitHub Action install as before.
