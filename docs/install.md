# Install Shelf on Unraid 7

These notes are for the author's first install. The setup guide for other people comes with the first release.

Shelf runs as one container that holds Shelf and Tailscale. Browsers reach it over your tailnet only, at `https://<name>.<tailnet>.ts.net`. The container publishes no port. It starts Tailscale and sets up both Tailscale Serve ports itself; you only open its sign-in link once.

To record the install time, start a clock when you click **Add Container** (step 4) and stop it when you see your folders (step 6).

## 1. Prepare the tailnet

In the [Tailscale admin console](https://login.tailscale.com/admin/dns), under **DNS**, turn on **MagicDNS** and **HTTPS Certificates**. Without certificates Tailscale Serve cannot serve HTTPS.

## 2. Let the server pull the image

Unraid pulls the image from GitHub's registry, `ghcr.io/zttimmerman/shelf:edge`. CI publishes it there after a merge to `main`, once every check has passed on that image. It is a pre-release: signed images come with the first release.

While the package is private, the server must sign in to the registry. Make a [classic token](https://github.com/settings/tokens/new?scopes=read:packages) with only the `read:packages` scope. Then, in Unraid's terminal, run this and paste the token as the password:

```sh
docker login ghcr.io -u zttimmerman
```

Unraid keeps this sign-in in memory, so it is gone after a reboot. The container still starts, because the image is already on the server, but sign in again before you update it.

## 3. Prepare `/config`

Do this before the first start, in Unraid's terminal, from a checkout of this repository:

```sh
cd /path/to/shelf
dir=/mnt/user/appdata/shelf
mkdir -p $dir/state $dir/tailscale
cp deploy/unraid/shelf.toml $dir/shelf.toml
chown root:root $dir $dir/shelf.toml
chmod 0755 $dir
chmod 0644 $dir/shelf.toml
chown 99:100 $dir/state $dir/tailscale
chmod 0700 $dir/state $dir/tailscale
nano $dir/shelf.toml
```

In `shelf.toml`, set:

- `host`: the device's full Tailscale name. The template names the device `shelf`, so this is `shelf.` plus your tailnet's name from the admin console's **DNS** page;
- `admins`: your Tailscale login, exactly as the admin console shows it. If it is not plain ASCII, it needs its [encoded form](config.md#logins);
- one `[[folder]]` and its `[[rules]]` for each folder you want to see. [config.md](config.md) describes every key.

Leave `trusted_proxies`, `files_port`, `app_port` and the listen ports as they are: the container sets up Serve for those ports.

| In `/config` | Owner | Mode | What it is |
|---|---|---|---|
| the folder itself | root | 0755 | If Shelf's user owned it, a bug in Shelf could put another `shelf.toml` in place. Shelf logs a `config warning` at start if its user can |
| `shelf.toml` | root | 0644 | The access rules. Shelf reads them and can never change them |
| `state/` | 99:100 | 0700 | Shelf's own files: the [audit log](audit.md) in `audit/`, and up to 512 MB of thumbnails in `thumbs/` |
| `tailscale/` | 99:100 | 0700 | Tailscale's state. Keep it private: with a copy, someone else can act as this device |

Nothing else belongs there. Shelf runs as 99:100, Unraid's `nobody:users`. Always edit `shelf.toml` in a terminal as root: an edit through a network share can change its owner. Shelf reads it only when it starts, so restart the container after a change.

## 4. Add the container

```sh
cp deploy/unraid/shelf.xml /boot/config/plugins/dockerMan/templates-user/my-shelf.xml
```

In Unraid, open **Docker**, click **Add Container** and choose **shelf** under **Template**. Then:

- set **Folder: media** to the folder on the server;
- for each further `[[folder]]`, add a path whose container path is the folder's `path`, such as `/data/photos`. Set its access mode to **Read Only**, unless a rule gives `modify` on it;
- leave the network on **Bridge**. Never use **Host**, and add no port;
- leave Unraid's own **Use Tailscale** off. It sets up only one Serve port, resets Serve at each start and needs root;
- never mount any part of Shelf's appdata as a folder, nor a folder that holds it, such as all of `appdata` or `/mnt/user`. Shelf could then serve its own access rules, its audit log or Tailscale's key, and it cannot catch every such mount:
  - it refuses to start if a folder is mounted from the same path on the server as `/config` or `/config/state`, from a folder above it on the same filesystem, or from one below it, such as `tailscale/`;
  - it does **not** notice one that comes by another path to the same disk, such as `/mnt/cache/appdata/shelf` or `/mnt/disk1/appdata/shelf` when `/config` is `/mnt/user/appdata/shelf`;
  - it does **not** notice a mount deeper inside a folder that shows them, such as one at `/data/media/x`. This includes a folder above appdata if appdata is a filesystem of its own inside it, such as a ZFS dataset: Docker shows that as a mount deeper inside;
  - it does **not** notice a folder that shares its source with a separate mount below `/config`, other than `/config/state`. So do not mount `/config/tailscale` from elsewhere;
- keep the **Extra Parameters** (advanced view): they name the device, drop every capability and forbid new privileges. If you add a memory limit, leave room: Shelf alone can take about 500 MB for a moment while it makes a thumbnail of a large photo, and Tailscale runs in the same container.

Click **Apply**, and turn on **Autostart**.

## 5. Sign in to Tailscale

Open the container's **Logs**. Find the line `init: Tailscale is not signed in`, open the link below it and approve the device. The log then shows:

```text
init: Tailscale Serve sends port 443 to the app and port 8443 to the files listener
```

If the log shows another link, such as one to enable HTTPS, open it too. The container keeps trying.

In the admin console, under **Machines**:

- check that the device is called `shelf`. If that name was taken, Tailscale adds a number: rename one of the devices, or change `host` in `shelf.toml`, then restart the container;
- open the device's menu and choose **Disable key expiry**. Otherwise Shelf goes offline when the key expires, 180 days later by default. If that happens, restart the container and open the new link.

The container signs in once and sets up Serve again at every start. If the automatic setup does not work, run the same commands yourself:

```sh
docker exec shelf tailscale up
docker exec shelf tailscale serve --bg --https=443 http://127.0.0.2:8080
docker exec shelf tailscale serve --bg --https=8443 http://127.0.0.2:8443
docker exec shelf tailscale serve status
```

The address is `127.0.0.2`, not `127.0.0.1`: Tailscale passes other tailnet connections on to `127.0.0.1`, so Shelf does not listen there. Never turn on Tailscale Funnel for this device. It opens the port to the internet.

## 6. Open Shelf

Open `https://shelf.<tailnet>.ts.net/` on a device signed in to your tailnet. The first page can take some seconds, while Tailscale gets the certificate. You should see your folders.

If the page says **Forbidden**, your login does not match `shelf.toml`. The `audit` line in the container's log shows it as it arrived, in `sub`.

## 7. Check it on the server

Record the results in the Notes of story 1.7 (`_bmad-output/initiative-shelf-v1/tickets/epic-sign-in-and-browse/tickets/story-shelf-runs-as-one-container-on-unraid-7.md`). CI runs the same checks on the image, except those that need a tailnet.

**Do this before step 8.** Two checks, the unlisted account and the tailnet side door, need a tailnet policy that lets those devices reach every port of `shelf`, as a new tailnet's default does. Under a stricter policy Tailscale itself blocks them, and they say nothing about Shelf.

| Record | How | Want |
|---|---|---|
| Install time (E01-REQ-41, OKR-2) | The clock from the top of this page | Minutes: 15 is good, 30 passable |
| Sign-in and certificate (E01-REQ-35) | Open `https://shelf.<tailnet>.ts.net/` on your phone | Your folders, and no certificate warning |
| Files port (E01-REQ-35) | Open `https://shelf.<tailnet>.ts.net:8443/anything` | 404 from Shelf. **If the two ports do not both work, stop: the architecture depends on them, and story 1.8 waits** |
| Restart (E01-REQ-35) | Restart the container and open both addresses again | Both still work, with no new sign-in link |
| Unlisted account (E01-REQ-14) | Open Shelf from a tailnet account that `shelf.toml` does not list | Shelf's own page, headed **Forbidden**, with a request ID, and a new `audit` line in the container's log with that login in `sub` and `"result":"refused"`. If the page does not load at all, Tailscale blocked it and the check proves nothing |
| Another container (E01-REQ-36) | Command A, with port 8080 and then 8443 | `Connection refused` |
| Tailnet side door (E01-REQ-36) | Command B, on another tailnet computer. Port 8080 only: 8443 is a Serve port and answers | `Connection refused`. A timeout proves nothing: the policy or the network blocked it |
| Users (E01-REQ-33) | `docker exec shelf ps -o pid,user,args` | `tailscaled` and `/shelf`, neither as root |
| Hardening (E01-REQ-39) | Command C | `bridge ["ALL"] ["no-new-privileges:true"]`, then `false` for each view-only folder |
| Config file (E01-REQ-55) | Command D | `0 0 644`, then two refusals |
| `/config` (E01-REQ-55) | `ls -A /mnt/user/appdata/shelf` after a restart | `shelf.toml`, `state`, `tailscale` |
| Memory (E01-REQ-38) | Command E, after 5 idle minutes | 100000 kB or less |
| Listing time (E01-REQ-28, OKR-5) | See below | `duration_ms` 2000 or less |
| Search time (E01-REQ-32) | See below | `duration_ms`. Over 2000, also tell the architect: Shelf may need an index |
| Sorting (E01-REQ-24) | On your phone, open a folder and tap **Name**, **Size** and **Modified**, each twice. Open a subfolder, then **Up** | The order changes each time, folders stay first, and the order stays when you move |
| Either process ends (E01-REQ-34) | `docker exec shelf sh -c 'kill -9 $(pidof tailscaled)'`. Start the container again, then the same with `shelf` | The container stops each time |
| Unraid's own Tailscale (E01-REQ-57) | See below | What you found, with the Unraid version |

```sh
# A: another container, with a forged login
ip=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' shelf)
docker run --rm --entrypoint wget ghcr.io/zttimmerman/shelf:edge -T 5 -O - --header 'Tailscale-User-Login: alice@example.com' http://$ip:8080/

# B: from another computer on the tailnet, with your own login
curl -m 10 -H 'Tailscale-User-Login: alice@example.com' http://shelf.<tailnet>.ts.net:8080/

# C
docker inspect -f '{{.HostConfig.NetworkMode}} {{json .HostConfig.CapDrop}} {{json .HostConfig.SecurityOpt}}' shelf
docker inspect -f '{{range .Mounts}}{{.Destination}} {{.RW}}{{"\n"}}{{end}}' shelf

# D
docker exec shelf stat -c '%u %g %a' /config/shelf.toml
docker exec shelf sh -c 'echo x >>/config/shelf.toml'
docker exec shelf chmod 0666 /config/shelf.toml

# E: Shelf alone; docker stats also counts Tailscale
docker exec shelf sh -c 'grep VmRSS /proc/$(pidof shelf)/status'
```

**Listing time (E01-REQ-28).** Open a folder with about 1,000 files in the browser. If you have none, make one in a served folder on the server, and delete it afterwards:

```sh
mkdir /mnt/user/<share>/shelf-1000 && cd /mnt/user/<share>/shelf-1000 && for i in $(seq 1000); do echo x >file-$i.txt; done
```

Then read the last request line for a listing below the top of a folder, and note its `duration_ms` in the Notes of story 1.8 (`story-browse-and-sort-a-permitted-folder.md`, next to story 1.7's file). The log holds no path, so open nothing else in between:

```sh
docker logs shelf 2>&1 | grep '"route":"GET /browse/{folder}/{path...}"' | tail -n 1
```

**Search time (E01-REQ-32).** Search once only: the server keeps in memory what it has read, so a second search is faster. Do it after a quiet time, such as first thing in the morning, when neither Shelf nor anything else has been reading the folder. Open the top of your largest folder and search for `zzqqxxzz`, a text that no name contains, so that the search reads the whole folder. Right after it, before any other search, read its request line:

```sh
docker logs shelf 2>&1 | grep '"route":"GET /search/{folder}"' | tail -n 1
```

Note its `duration_ms` and roughly how many files the folder holds in the Notes of story 1.9 (`story-search-file-names-across-a-folder-and-its-subfolders.md`, in the same place). If the page says that the search stopped after 10 seconds, record "stopped after 10 seconds" as well.

**Unraid's own Tailscale (E01-REQ-57).** The question is whether Unraid's per-container **Use Tailscale** option can serve ports 443 and 8443 to Shelf's listeners, `127.0.0.2:8080` and `127.0.0.2:8443`. If it can, Shelf's image may not need Tailscale at all; that is for the architect to decide. Try it on a second, temporary container with its own copy of the appdata folder (without `tailscale/`), never on the real one. Record whether it starts with the template's Extra Parameters, what `docker exec <name> tailscale serve status` shows, whether a second port survives a restart, and the Unraid version. Then delete that container, its folder and its device in the admin console.

## 8. Limit the tailnet to two ports

A new tailnet lets every device reach every port of every other device. Shelf does not depend on this step, but it is a second layer. In the admin console, under **Access controls**, name the device by its Tailscale address and allow only the two ports to it:

```json
{
  "hosts": { "shelf": "100.64.0.10" },
  "grants": [
    { "src": ["alice@example.com"], "dst": ["shelf"], "ip": ["tcp:443", "tcp:8443"] }
  ]
}
```

Rules only ever add access. While the default rule that allows everything (`"src": ["*"], "dst": ["*"]`) is still there, this one changes nothing. Replace the default with rules for your other devices first, or you lose access to them.

## Updates and restarts

- **Update:** on Unraid's **Docker** page, click **Check for Updates**, then **apply update** beside Shelf. `/config` stays. Tailscale comes with the image, so this updates it too. To stay on one version, or go back to one, set **Repository** to a `sha-<commit>` tag instead of `edge`.
- **A restart ends every session.** The next request signs you in again without asking.
- **The container stops when Shelf or Tailscale does,** and nothing inside restarts it. To let Docker try again, add `--restart=on-failure:5` to the Extra Parameters. After a refused config the log says what is wrong.

## Backups

Shelf keeps nothing outside `/config`, so Unraid's Appdata Backup plugin is enough. For the audit log, know this:

- **The backup is an off-box copy of the audit log only if its destination is off the server.** A copy on the same server can be changed by whoever changed the original.
- The plugin's **retention setting** limits how much off-box history you have.
- The plugin **stops the container** while it runs. That ends every session, until the next request signs in again.
- **Never move or delete rotated audit files** (`state/audit/audit-NNNNNN.jsonl`). Shelf deletes old ones itself. If you do it, their numbers come round again, and a backup may already hold those names.
- **Leave the thumbnails out.** `state/thumbs/` can take 512 MB, and Shelf makes them again. Exclude its full path, `/mnt/user/appdata/shelf/state/thumbs`, in the plugin's settings for the `shelf` container. They are small copies of your photos, so if you do keep them in a backup, keep it as private as the photos.
- The backup also holds `tailscale/`, so keep it as private as the server. After a restore, check the owners and modes in step 3.

## Logs

The container's log holds Shelf's log, a copy of every audit entry, and Tailscale's messages. While the audit file cannot be written, this copy is the only record.

- **Unraid caps the log.** Under **Settings > Docker** (Docker stopped, advanced view), **Docker LOG maximum size** and **Docker LOG number of files** decide when old lines are dropped, audit lines included. Raise them if you rely on this copy.
- **Do not use Docker's `mode=non-blocking` log option.** It drops lines when its buffer is full.
- **Optional: send the log to a syslog server.** Add this to the Extra Parameters:

  ```text
  --log-driver=syslog --log-opt syslog-address=tcp+tls://<host>:6514 --log-opt syslog-tls-ca-cert=/path/ca.pem
  ```

  Add `syslog-tls-cert` and `syslog-tls-key` if the server asks for a client certificate. The paths are on the Unraid server.
  - With `tcp` or `tcp+tls`, **the container does not start while the syslog server is unreachable.**
  - **Do not use `udp://`.** It drops entries without telling anyone and sends them unencrypted.

## Accepted risks

- **Hard links.** Someone with a shell on the server who can write in a served folder can hard-link a file from elsewhere on the same disk into it, and Shelf then shows that file. Do not let users you do not trust write there.
- **Mount points inside a served folder are followed.** Whatever is mounted there is served too.
- **A signed-in, unlocked device has its account's access.** Lock your devices, and remove a lost one in the admin console.
- **The audit log can be changed by a compromised Shelf,** because its user owns the files. Keep a copy off the server (see Backups).
- **Shelf and Tailscale run as the same user,** so a serious bug in Shelf could read Tailscale's state and act as this device on your tailnet. Step 8 does not prevent that; it limits only what may connect to Shelf. If you suspect it, remove the device in the admin console. This is still open, and waits for the E01-REQ-57 finding.
- **Unraid's kernel has no Landlock,** so Shelf's own path checks and the container are what keep it inside the served folders. Mount only those folders. Shelf logs one `landlock unavailable` warning at each start ([config.md](config.md#landlock)).
