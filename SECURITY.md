# Security Policy

Report vulnerabilities privately to security@kubemoot.org, or through this repository's private vulnerability
reporting (the Security tab, "Report a vulnerability"). Do not open a public issue, discussion or pull request for
a security report. Do not put a credential, token or kubeconfig in a report.

The full policy, including supported versions and coordinated disclosure, is in the
[Security page of kubemoot.org](https://kubemoot.org/docs/community/security/).

kubectl deck's own threat model, protections, remaining risks per platform and the actions an operator takes are in
[docs/security.md](docs/security.md). The rules the code keeps are in [architecture/adl/](architecture/adl/),
and each has a check that runs in CI.
