---
title: "Shelf — Product Brief"
template: brief
version: 1.4.0
status: draft
created: "2026-12-05"
updated: "2026-12-05"
---

# Shelf — Product Brief

> Working name. The draft comes from the initial design discussion. It needs a pass with the Analyst before the PRD.

## Executive summary

Shelf is a self-hosted web file browser for servers. You put a single binary on a Linux box, point it at one or more directories, and trusted people can browse, download, upload and share files from a browser, with login handled by your existing identity provider (Pocket ID passkeys by default).

It is meant to be a smaller, safer alternative to filebrowser. Filebrowser does the job, but it carries features that give a large attack surface: a built-in command runner, hand-written path handling, user content served from the app's own origin, insecure default credentials, and a heavy single-page app. Shelf deliberately does less. It confines every filesystem operation to its root at the kernel level (Go `os.Root` plus Landlock), has no way to run commands, delegates authentication to OIDC, and serves user content so it cannot run as script in the app.

v1 covers the core job and nothing more: browsing, downloading, resumable uploads, rename/move/trash, signed share links, and an audit log, with permissions mapped from identity-provider groups.

## Problem

Self-hosters and small teams often need browser access to files on a server: media libraries, backups, project drops, sharing a file with family or a client. The options today:

- **filebrowser**: popular and convenient, but its feature set is broad (command runner and hooks, in-browser editing, many storage options), its security history includes issues of the kinds we're designing against, and it runs a large SPA on a key-value database.
- **Nextcloud-style suites**: far more than needed; heavy to run and secure.
- **SFTP/SMB**: secure enough, but not usable from a phone browser or by non-technical people, and sharing is awkward.

The cost today is exposing a large, root-adjacent attack surface to the internet just to share some files, or not sharing at all.

## Solution

A single static Go binary with its assets embedded, configured by one TOML file and run under a hardened systemd unit or as a minimal container.

- **Experience:** open `files.example.com`, sign in with a passkey through Pocket ID, see the directories your groups allow, and browse, download, upload, rename, move to trash, or create an expiring share link. Pages are server-rendered and fast, and work on a phone.
- **Security model:** described in `threat-model.md` and enforced by `docs/security-invariants.md`. In short: confined filesystem, no command execution, delegated authentication, deny-by-default permissions, user content isolated from the app origin, everything audited.

## What makes it different

- **Security comes from how it's built, not from discipline.** Path traversal is prevented by the kernel-backed `os.Root` and Landlock, not by string checks. Lint rules make unsafe file and process APIs fail CI.
- **Less code.** No command runner, no archive extraction, no database in v1, no SPA build chain. Fewer features means fewer CVEs.
- **No passwords.** Login is OIDC with passkeys through Pocket ID by default; any OIDC provider or a trusted forward-auth proxy also works.
- **Light enough for a Raspberry Pi** (targets below).

## Who it serves

- **Primary:** a self-hoster or homelab operator with one or more Linux servers who already runs (or is happy to run) Pocket ID or another OIDC provider behind Caddy or Traefik. They want family or friends to reach a media or documents folder without opening SSH, and they care about what's exposed to the internet.
- **Secondary:** small teams or freelancers sharing project drops with clients via expiring links.
- **Not for:** organizations that need document collaboration, office editing, sync clients, or multi-tenant SaaS hosting.

## Success criteria

v1 targets, to be confirmed in the PRD:

- Binary under 15 MB; idle RSS under 20 MB; cold start under 200 ms.
- No more than about 10 direct Go dependencies, enforced by `depguard`.
- The traversal, symlink and Unicode attack test corpus and the fuzz targets on `fsroot` pass in CI, and `govulncheck` and `gosec` report nothing.
- Every security invariant has an automated check (lint, test or route audit).
- A new operator goes from download to a working passkey login with Caddy and Pocket ID in under 15 minutes, following the docs.
- Starts with no default credentials and refuses to start without an auth mode configured.

## Scope

**In v1**
- Multiple named roots, each with permissions assigned per IdP group (read / write / delete / share).
- Browse, sort and search within the current directory; download files; streaming zip download of a folder.
- Chunked, resumable upload with server-enforced size limits and atomic writes.
- Rename, move, create folder, delete (to trash by default).
- HMAC-signed, expiring, read-only share links.
- OIDC login (Pocket ID as reference), trusted forward-auth mode, CLI-issued break-glass token.
- JSON-lines audit log.
- Hardened systemd unit, Landlock self-restriction, read-only mode.
- docker-compose dev environment (Caddy + Pocket ID + Shelf), signed reproducible releases with an SBOM.

**Out of v1 (some permanently)**
- Command runner or hooks: **never**.
- Archive extraction: never in core.
- In-browser editing: maybe later, plain text only.
- Image and video thumbnails: later, only with decoding in a sandboxed subprocess (needs an ADR, since it conflicts with INV-02).
- S3 or other storage backends, sync clients, WebDAV: later, if ever.
- Built-in user database or passwords.

## Vision

A file browser that a security-minded operator can read end to end in an afternoon and is comfortable exposing to the internet. Later options include per-user OS-level privilege separation (a worker process per user running with that user's real UID), optional WebDAV, and sandboxed previews.
