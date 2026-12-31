# Security policy

## Report a problem

Please don't open a public issue for a security problem. On this repository's **Security** tab, choose **Report a vulnerability**. Only the maintainer sees the report.

Say what an attacker could do, how to reproduce it, and which image tag or commit you used. Shelf is maintained by one person in their spare time, so there is no promised response time.

## Supported versions

Shelf has no release yet. Fixes go to `main` and to the `edge` image only.

## How Shelf is protected

- [Security invariants](docs/security-invariants.md): the rules every change must keep.
- [Threat model](_bmad-output/initiative-shelf-v1/threat-model.md): the attacks considered, and the gaps that remain.
- [Deferred work](_bmad-output/initiative-shelf-v1/deferred-work.md): known weaknesses and open checks. You don't need to report these.

Version 1 is made to be reached over a private Tailscale network only. Putting it on the open internet, with Tailscale Funnel or a port forward, is not supported.
