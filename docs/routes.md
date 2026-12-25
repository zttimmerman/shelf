# Route registry

Every route on both listeners is registered through `internal/authz`, and declares the access it needs. Nothing else adds a handler. This page is the contract; later stories add their routes to it.

## A route

| Field | Meaning |
|---|---|
| `Method` | `GET`, `HEAD` or `POST`. `GET` also answers `HEAD` |
| `Pattern` | A `net/http` path pattern with no method or host. It may not end in `/`; use `{$}` or `{name...}` |
| `Access` | One of the access names below |
| `Change` | The route changes state. It must be `POST`, and every `POST` route must set it |
| `Handler` | The handler |

## Access names

| Name | Listener | Needs |
|---|---|---|
| `public` | app | Nothing. Only for the patterns on the public allowlist |
| `signed-in` | app | A listed account |
| `view` | app | View access to the folder in the path |
| `modify` | app | Modify access to the folder in the path |
| `viewing-link` | files | A valid viewing link |

The public allowlist is `/healthz` and `/static/{name}`. INV-03 also names `/login`, `/oidc/callback` and `/s/{token}`; each joins the list with the feature that needs it, after v1.

## Rules

- `Audit()` reports a route with no access or an unknown one, a public route that is not on the allowlist, a files route that does not need a viewing link, a change route that is not `POST`, a `POST` route not marked as a change, a change route with no CSRF guard, and a pattern that is invalid or conflicts.
- The audit runs in the tests and at every start. Shelf does not start if it finds anything.
- The registry puts the checks in front of the handler: first the authorizer, then the CSRF guard for a change route.
- With no authorizer, a route that is not public answers 403 on the app listener and 404 on the files listener. Story 1.6 supplies the app's authorizer.
- With `read_only = true`, change routes are not registered.
- The listener decides which routes exist, never the `Host` header.
- A path that is not canonical (`//x`, `/a/../b`) gets 404, never a redirect. On the files listener everything without a route is 404, whatever the method.

## Changes (INV-07)

A change request needs exactly one `Origin` header equal to the app origin, port included, and exactly one `X-CSRF-Token` header holding the session's token. Anything else gets 403 and the handler does not run. A form field never carries the token. htmx sends the header with `hx-headers`. Until story 1.6 supplies the token lookup, every change is refused.

## Routes

| Listener | Method | Pattern | Access | Change |
|---|---|---|---|---|
| app | GET | `/healthz` | `public` | no |
| app | GET | `/static/{name}` | `public` | no |

The files listener has no routes yet: every request gets 404.
