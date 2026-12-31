<!-- release: 0.4.0 -->
**kubectl deck 0.4.0: from a kind cluster on your laptop to production, and into CI.** deck now opens only the routes your cluster vouches for, adds a production seatbelt, waits until your apps answer, hands CI its addresses, and comes with a tutorial, a FAQ and a GitHub Action. Upgrade now: this release fixes a security bug in 0.3.0.

### Fixed

- **Security: route spoofing.** In 0.3.0, someone allowed to create an HTTPRoute or Ingress could point a host of their own at another team's Service, and deck would open that route with the Service's login copied. deck now opens a route only when a Gateway accepted it for its current generation, a backend in another namespace has a ReferenceGrant, and an Ingress stays in its own namespace. A link never takes a login with it; logins ride only on deck's own forwards, and a route that fails the checks hides nothing. See the security advisory.
- A forward's refusal that a later attempt overtook is no longer shown.
- A Service with no selector no longer wakes a dormant forward.
- Builds from the Makefile stamp their commit.

### New

- **A production seatbelt.** Mark a context `production: true` and deck opens routes only, copies and sends no login, forwards only with `--forward`, and shows a banner. A cluster can name itself with a `kube-public/kubectl-deck-policy` ConfigMap, and `kubectl deck policy` shows it. deck is exactly as powerful as your kubeconfig, and no more: the seatbelt guards against slips, and RBAC stays the control.
- **`up` waits until your apps answer,** not only until the forward is up, for web apps. `--health-path` picks the path and `--wait-timeout` sets the safety net. Databases and other ports are ready when their forward is.
- **`up -o env`** prints `DECK_<NAME>_URL` lines for CI to read.
- **A GitHub Action** that installs a verified deck (Sigstore signature checked) and holds forwards for later steps.
- **An empty menu shows the namespace's HTTP Services.** Press `.`, or run `kubectl deck list --all-services`.
- **More login walls recognized:** Okta, Entra ID, Google, Auth0, Authentik and Pomerium, and a 401 or 403 challenge counts as a login wall.
- **deck says why it forwards** when no public route works.
- **Concealed copies.** On macOS, WSL and Wayland, a copied login is marked so clipboard history tools skip it.
- **New docs:** a five-minute kind tutorial, a FAQ, a comparison with kubectl, k9s and other tools, a permissions page with Roles to copy, and a production guide. The docs site publishes `llms.txt` for AI agents.
