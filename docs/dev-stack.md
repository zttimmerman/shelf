# Development stack

**For development only.** The stack runs Shelf behind a stand-in for Tailscale Serve that signs in every request as one configured login. Anyone who can reach its ports is that user. Never run it on a server, and never add another service or network to it.

It is two containers in `deploy/dev/compose.yaml`:

- **`shelf`**: the production image (`deploy/Dockerfile`), with a normal config (`deploy/dev/shelf.toml`) and two sample folders (`deploy/dev/sample/`). It runs only Shelf: the stand-in plays Tailscale's part, so the image's init and `tailscaled` do not start.
- **`standin`**: a small HTTPS proxy in its own Go module, `deploy/dev/standin/`. It removes the identity and forwarding headers a client sends and sets its own, as Serve does. It shares Shelf's network, so it reaches Shelf on `127.0.0.2`, from `127.0.0.1`.

The stand-in ADR (`_bmad-output/initiative-shelf-v1/decision-record-dev-identity-stand-in/decision-record-dev-identity-stand-in.md`) says why it is built this way. `deploy/ci/check-release-exclusion.sh` proves that no release holds it ([ci-gates.md](ci-gates.md)).

## Run it

You need Docker with Compose 2.17 or later, and ports 443 and 8443 free on your machine.

```sh
docker compose -f deploy/dev/compose.yaml up --build
```

Open `https://localhost`. The files port is `https://localhost:8443`. The stand-in makes a new self-signed certificate at each start, so the browser asks you to accept it, once per port. It opens the home page as `alice@example.com`, with the folders that login may see. Open a folder to see its sample file, and `photos/gradient.png` to see a photo. The photo comes from the files port, so accept the certificate there first: open `https://localhost:8443`, which then answers "404 page not found". Until you do, the listing shows placeholders instead of thumbnails, and the page says that your browser cannot show the photo.

The config and sample folders are mounted read-only from the checkout. Shelf reads the config only when it starts: after you edit it, run `up --build --force-recreate`. Shelf refuses a config that its group can write, so if your umask is 002, run `chmod 0644 deploy/dev/shelf.toml` first. To stop: `docker compose -f deploy/dev/compose.yaml down`.

Shelf's own files, the [audit log](audit.md) and the [thumbnails](routes.md#thumbnails), are in the named volume `state`, mounted at `/config/state`. It is the only place in the container that Shelf can write, and it outlives `down`; `down --volumes` deletes it. A volume from before the move to the production image belongs to another user, and Shelf then logs an `ERROR` for the audit file: run `down --volumes` once. To read the audit log:

```sh
docker compose -f deploy/dev/compose.yaml cp shelf:/config/state/audit/audit.jsonl .
```

## Sign in as someone else

Set `STANDIN_LOGIN` (and `STANDIN_NAME`) and start again; Compose recreates the stand-in:

```sh
STANDIN_LOGIN=bob@example.com STANDIN_NAME="Bob Example" docker compose -f deploy/dev/compose.yaml up --build
```

| Login | Group | Access |
|---|---|---|
| `alice@example.com` (default) | `admins` | view and modify `photos` and `documents` |
| `bob@example.com` | `family` | view `photos` |
| any other | none | none: every page answers 403 |

## Use another port

If port 443 is taken, or your Docker cannot bind it (rootless Docker), pick another, such as 9443, and set it in three places:

1. `deploy/dev/shelf.toml`: add `app_port = 9443` above `[groups]`.
2. `deploy/dev/compose.yaml`, `STANDIN_APP_PORT`: `"9443"`.
3. `deploy/dev/compose.yaml`, `ports`: `"127.0.0.1:9443:9443"`.

Then open `https://localhost:9443`. If `STANDIN_APP_PORT` and the ports in `ports` differ, the browser cannot connect at all. If only `app_port` is wrong, pages load but Shelf refuses changes, because the browser's `Origin` does not match. The files port works the same way, with `files_port` and `STANDIN_FILES_PORT`. Do not commit the change: the checks expect 443 and 8443.

## The stand-in's settings

It refuses to start on a bad value, and names the setting.

`compose.yaml` takes only `STANDIN_LOGIN` and `STANDIN_NAME` from your shell. Set the others under `environment:` of the `standin` service in `deploy/dev/compose.yaml`; exporting them does nothing.

| Variable | Default | Value |
|---|---|---|
| `STANDIN_LOGIN` | none, required | The login every request gets. `compose.yaml` sets `alice@example.com` |
| `STANDIN_NAME` | empty | The display name |
| `STANDIN_APP_PORT` | 443 | The app's public port |
| `STANDIN_FILES_PORT` | 8443 | The files port. Must differ from the app's |
| `STANDIN_APP_BACKEND` | `127.0.0.2:8080` | Shelf's app listener. The host must be `127.0.0.2` |
| `STANDIN_FILES_BACKEND` | `127.0.0.2:8443` | Shelf's files listener. The host must be `127.0.0.2` |
| `STANDIN_BIND` | the container's one non-loopback IPv4 address | The address to listen on. Not loopback, `0.0.0.0` or `::`. Needed when there is no such address, or more than one |

## Check it

`deploy/ci/check-dev-stack.sh` starts the stack as a separate project, checks it and removes it; stop your own stack first, as both use the same ports. `deploy/ci/check-dev-stack.sh --local` makes the same requests without Docker.
