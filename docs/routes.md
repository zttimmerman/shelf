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
| `signed-in` | app | A signed-in account. One whose rules give it no folder counts |
| `view` | app | View access to the folder in `{folder}`. `modify` includes it |
| `modify` | app | Modify access to the folder in `{folder}` |
| `viewing-link` | files | A valid viewing link |

The public allowlist is `/healthz` and `/static/{name}`. INV-03 also names `/login`, `/oidc/callback` and `/s/{token}`; each joins the list with the feature that needs it, after v1.

## Rules

- `Audit()` reports a route with no access or an unknown one, a public route that is not on the allowlist, a files route that does not need a viewing link, a change route that is not `POST`, a `POST` route not marked as a change, a change route with no CSRF guard, and a pattern that is invalid or conflicts.
- The audit runs in the tests and at every start. Shelf does not start if it finds anything.
- The registry puts the checks in front of the handler: first the authorizer, then the CSRF guard for a change route.
- With no authorizer, a route that is not public answers 403 on the app listener and 404 on the files listener.
- With `read_only = true`, change routes are not registered.
- The listener decides which routes exist, never the `Host` header.
- A path that is not canonical (`//x`, `/a/../b`) gets 404, never a redirect. On the files listener everything without a route is one fixed 404, whatever the method.

## Sign-in and sessions

The app's authorizer (`internal/web`) runs these steps on every request to a route that is not public:

1. **Identity.** Shelf removes the `Tailscale-*`, `X-Forwarded-*` and `Forwarded` headers, however they are spelled, from a request whose peer is not in `trusted_proxies` (INV-10). The login is then the one `Tailscale-User-Login` value. A missing, empty, repeated or malformed one is no identity. The value is compared as sent, never decoded.
2. **Session.** A session cookie works only for the login it was made for. A request from any other login, or from none, ends that session.
3. **Listed.** A login in no group, or no identity, gets 403 and no cookie.
4. **Sign-in.** A listed login with no active session gets a new one, with a new ID, on the same request and with no prompt. Its [audit entry](audit.md#events) comes first: if no copy of it can be written, the answer is 500 and there is no session. A request that a page on another site makes without opening Shelf, such as an image, a fetch or a frame (`Sec-Fetch-Site: cross-site` with a `Sec-Fetch-Dest` other than `document`), does not sign in: it gets 403, with no audit entry. A link from another site signs in, and so does a client that sends no `Sec-Fetch` headers.
5. **Folder.** For `view` and `modify`, the login's rules must allow it on `{folder}`. If not, the answer is 404, the same as for a folder that does not exist. A route whose pattern has no `{folder}` always answers 404.

An address with no route answers 404 without a sign-in.

Sessions are in memory only, so a restart ends them all (AD-5). The cookie is `__Host-session`, with `HttpOnly; Secure; SameSite=Lax; Path=/`. A session ends after 1 hour without activity, and 12 hours after it began whatever happens. `session.Store.Activity` counts as activity for requests that carry no cookie, such as those on the files port.

## Pages and errors

- Every HTML response comes from `web.RenderPage`, which sets the status, `text/html` and `Cache-Control: no-store`. A test requests every registered route and runs the page check (`web/pagecheck`) on the HTML, so a new route needs a sample request there, and a new page needs sample data in `web/web_test.go`.
- On the app listener every error, a panic included, goes through `reqlog.Error`, which sends the error page: the status text and the request ID. The cause is only in the log, under that ID.

## Changes (INV-07)

A change request needs exactly one `Origin` header equal to the app origin, port included, and exactly one `X-CSRF-Token` header holding the session's token. Anything else gets 403 and the handler does not run. A form field never carries the token. htmx sends the header with `hx-headers`. The token is made with the session, so a request that starts a new session is refused as a change.

## Routes

| Listener | Method | Pattern | Access | Change |
|---|---|---|---|---|
| app | GET | `/{$}`: the home page, which lists the account's folders | `signed-in` | no |
| app | GET | `/browse/{folder}`: the folder's page. The listing comes with story 1.8 | `view` | no |
| app | GET | `/healthz` | `public` | no |
| app | GET | `/static/{name}` | `public` | no |

The files listener has no routes yet: every request gets 404.
