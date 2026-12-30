# Config file

Shelf reads one TOML file, `/config/shelf.toml` (`-config` names another). It refuses to start on anything it does not understand or that is unsafe, before it opens a port. It then logs one `ERROR` line per problem, with the key, and with the line and column for an unknown key, a wrong type or a syntax error. A key in the wrong case gets the key only. Log lines never quote the file's values.

This page is the contract for the keys. `internal/config` implements it.

## Sample

```toml
host            = "shelf.example.ts.net"
auth_mode       = "tailscale"
trusted_proxies = ["127.0.0.1"]
files_port      = 8443

[groups]
admins = ["alice@example.com"]

[[folder]]
name = "media"
path = "/data/media"

[[rules]]
group  = "admins"
folder = "media"
access = "modify"
```

With two groups and every optional key at its default:

```toml
host              = "shelf.example.ts.net"
auth_mode         = "tailscale"
trusted_proxies   = ["127.0.0.1"]
files_port        = 8443
app_port          = 443
app_listen_port   = 8080
files_listen_port = 8443
read_only         = false

[groups]
admins = ["alice@example.com"]
family = ["bob@example.com"]

[[folder]]
name = "media"
path = "/data/media"

[[rules]]
group  = "admins"
folder = "media"
access = "modify"

[[rules]]
group  = "family"
folder = "media"
access = "view"
```

## Keys

Keys are lower case, exactly as written here. Any other key, or the same key in other case, stops Shelf.

| Key | Required | Value |
|---|---|---|
| `host` | yes | The name browsers use, such as the Tailscale name. A lower-case DNS name: no scheme, port, path or IP address |
| `auth_mode` | yes | `"tailscale"`, the only mode in v1 |
| `trusted_proxies` | yes | The addresses Shelf accepts a login from. Must include `127.0.0.1`, the only one Tailscale Serve connects from. Other loopback IP addresses are accepted beside it, but no names or ranges. List only `127.0.0.1`: another address gains nothing, and widens who can name a login |
| `files_port` | yes | The public port of the files origin. There is no default. In the container it must be 8443, where the init points Serve |
| `app_port` | no, 443 | The public port of the app origin. Must differ from `files_port`. In the container leave it at 443, where the init points Serve |
| `app_listen_port` | no, 8080 | The port Shelf's app listener opens on `127.0.0.2`. In the container leave it at 8080, where the init points Serve |
| `files_listen_port` | no, 8443 | The port Shelf's files listener opens on `127.0.0.2`. Must differ from `app_listen_port`. In the container leave it at 8443 |
| `read_only` | no, `false` | `true` removes every route that changes files, whatever the rules allow |
| `[groups]` | no | Group name to a list of Tailscale logins. Names and logins may not be empty, or have control characters or spaces around them. A login that is not plain ASCII must be in its [encoded form](#logins) |
| `[[folder]]` | no | `name`: unique, and used in web addresses: not empty, `.` or `..`, with no `/`, `\`, control characters or spaces around it. `path`: an absolute path to a directory that exists, with no trailing slash, `.`, `..` or double slash. It may not [overlap Shelf's own directories](#private-directories) (so not `/` or `/config`). Folders may nest, but see [below](#nested-folders) |
| `[[rules]]` | no | `group` and `folder`: names defined above. `access`: `"view"` or `"modify"` |

An account's access is the union of the rules for its groups. No rule means no access to a folder: an account that a group lists but no rule covers can sign in, and sees no folders. An account in no group is refused.

<a id="private-directories"></a>**No folder may overlap Shelf's own directories.** A `[[folder]]` may not contain, be or sit inside the config file's directory or the [state directory](#the-state-directory). If the config file is a link, the same goes for the directory its target is in. If the config file is a mount of its own, no folder may be mounted from a directory that holds it.

Shelf checks the path as written, then the directory it opened. So it also refuses a link to one of these directories, and a mount of one, of a directory above it or of one below it. It cannot recognise every such mount: [install.md](install.md#4-add-the-container) says which ones it misses. To see where directories are mounted from, it reads `/proc`. If it cannot tell, or `/proc` is not available, it refuses to start.

On NFS it cannot tell directories apart: the kernel gives `/` as the source of every NFS mount. So Shelf refuses a folder if it and `/config` are separate mounts from the same NFS export, and can warn of [nested folders](#nested-folders) that are not nested.

<a id="nested-folders"></a>**Nested folders share access.** If one folder's directory lies inside another's, also through a link in its `path` or a mount, everything in it can be reached through the outer folder too. The inner folder's own rules do not protect it: whoever may view the outer folder may view all of it. Keep a private folder outside every folder that others may open.

Shelf logs a `config warning` at start for each inner folder that some account can view through the outer one against the inner folder's own rules, another if some account can modify it that way, and then starts. It says nothing if the rules agree, or about modify access while `read_only` is on. It counts folders in the order of the file, from 1. No warning is not proof: Shelf notices folders that are nested on one filesystem, also when each is its own mount, but not two views of one disk (on Unraid, `/mnt/cache` or `/mnt/diskN` against `/mnt/user`), nor a mount deeper inside a folder that shows another one.

<a id="logins"></a>**Logins match exactly**, including case. Write each one as Tailscale Serve sends it. Serve encodes a login that is not plain ASCII (RFC 2047): `zoë@example.com` arrives as `=?utf-8?q?zo=C3=AB@example.com?=`, and that is what the config must hold. Shelf refuses to start on a login that is not plain ASCII, or that starts with `=?` and is not encoded exactly as Serve does it. The `ERROR` line gives the login's place in its group, counted from 1, and not the login.

To get the encoded form, start Shelf without that login and sign in with it. Shelf refuses it, and the [audit entry](audit.md) shows the login as it arrived, in `sub`. Copy that into the config and restart Shelf.

Ports are whole numbers from 1 to 65535. The public ports are the ones browsers see, on Tailscale Serve. The listen ports are the ones Serve forwards to.

Shelf listens on `127.0.0.2`, while `trusted_proxies` holds `127.0.0.1`. Both are right: Serve's connections come from `127.0.0.1` whatever loopback address they go to. In its userspace mode Tailscale also passes every tailnet connection that Serve does not handle to the same port on `127.0.0.1`. If Shelf listened there, anyone on the tailnet could reach it from a trusted address with a forged login (threat S1).

### Origins

- **App origin:** `https://<host>:<app_port>`, without the port when it is 443. Changes are accepted only from this origin (INV-07).
- **Files origin:** `https://<host>:<files_port>`, also without the port when it is 443. App pages may load images and media from it (INV-06). `app_port` never affects it.

## The file itself

- It must be a regular file that its group and others cannot write. If they can, Shelf refuses to start and logs the `chmod` to run.
- It should belong to a user other than the one Shelf runs as, for example root with mode 0644. If Shelf's own user owns it, Shelf logs one `config warning` and starts.
- Its directory should also belong to another user and be writable by nobody else, for example root with mode 0755. Whoever can write a directory can put another file in place of one in it, whatever that file's own owner and mode. If Shelf's own user owns the directory, or can write it as its group, as others or through an ACL, Shelf logs a `config warning` with the commands to run, and starts. A sticky directory such as `/tmp` is fine if neither it nor the file in it belongs to Shelf's user. If the config file is a link, the same goes for the directory its target is in. Shelf does not check the directories above these, nor, if the link leads to another link, the directories of the links in between.
- If the directory holds other things that Shelf's user must write, move the config file to a directory of its own instead of running those commands. Move `state/` with it: Shelf looks for it [next to the config file](#the-state-directory).
- Shelf should not run as root: neither check means anything then. It logs one `config warning` saying so, and starts.
- It holds no secrets in v1.

## The state directory

Shelf keeps its own files in the directory `state` next to the config file: `/config/state` for `/config/shelf.toml`, `/x/state` for `-config /x/a.toml`. No key changes this. It holds the audit log in `audit/` ([audit.md](audit.md)) and the thumbnails in `thumbs/`, up to 512 MB ([routes.md](routes.md#thumbnails)). You can delete `thumbs/` at any time, also while Shelf runs: Shelf makes the thumbnails again.

- **The operator creates it**, writable by the user Shelf runs as ([install.md](install.md) gives the commands). Shelf never creates it, because it writes nothing directly in the config file's directory.
- If it is missing or Shelf cannot write it, Shelf logs one `ERROR` line at start and runs, but audits to stdout only, and keeps no thumbnails, so it makes each one again. Once it is fixed, the next audit entry reaches the file. Where [Landlock](#landlock) is enforced, a directory that was missing at start needs a restart of Shelf.
- Two Shelf processes must not share one. The second runs, but audits to stdout only.
- A `[[folder]]` cannot reach it, because no folder may contain, be or sit inside the config file's directory. Shelf cannot recognise every mount of these directories, so never mount any part of Shelf's appdata as a folder ([install.md](install.md#4-add-the-container) says what it misses).

## Landlock

Landlock is a Linux feature that limits what a process can reach. Shelf uses it as a second layer under its own path checks, and no key turns it off. At start, once the folders and the audit log are open, Shelf limits itself for good to:

| Path | Shelf may |
|---|---|
| each `[[folder]]` | read, and also write if some rule gives `modify` on it and `read_only` is off |
| the config file | read |
| the state directory | read and write |

Everything else is refused by the kernel, Tailscale's state included. Shelf then tries to open its own binary, which must fail. It logs one line about the outcome:

| Line | Meaning | Shelf |
|---|---|---|
| `INFO` `landlock enforced` | It works. The line gives the kernel's Landlock version (`abi`) and the number of rules | serves |
| `WARN` `landlock unavailable` | The kernel cannot give it, and `reason` says why. Shelf's own path checks (`os.Root`) are then the only boundary. Unraid 7 is in this case | serves |
| `ERROR` `landlock failed` | The kernel has it, but the step in `step` failed | does not start |
| `ERROR` `landlock not enforced` | Every step worked, but the test read was not refused. Shelf's binary must not be in a served folder | does not start |

The Landlock ADR (`_bmad-output/initiative-shelf-v1/decision-record-landlock/decision-record-landlock.md`) gives the exact rights.
