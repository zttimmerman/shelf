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

Sessions are in memory only, so a restart ends them all (AD-5). The cookie is `__Host-session`, with `HttpOnly; Secure; SameSite=Lax; Path=/`. A session ends after 1 hour without activity, and 12 hours after it began whatever happens. A request on the files port carries no session, but its [viewing link](viewing-links.md) counts as activity in the session that made it.

## Pages and errors

- Every HTML response comes from `web.RenderPage`, which sets the status, `text/html` and `Cache-Control: no-store`. A test requests every registered route and runs the page check (`web/pagecheck`) on the HTML, so a new route needs a sample request there, and a new page needs sample data in `web/web_test.go`.
- On the app listener every error, a panic included, goes through `reqlog.Error`, which sends the error page: the status text and the request ID. The cause is only in the log, under that ID.
- **Names (threat I3).** A page puts a mark in a name in place of these characters: `�` for each control character, each character that changes the text direction and each byte that is not UTF-8, and `␣` for each space at either end. So `photo` + U+202E + `gpj.exe` does not look like `photoexe.jpg`. Nothing else is marked: zero-width characters and repeated spaces inside a name are not, so two names can still look alike. Every page marks file and folder names the same way, each name in a path by itself. Links keep the real name, and the search box keeps the query as it was typed.

## Changes (INV-07)

A change request needs exactly one `Origin` header equal to the app origin, port included, and exactly one `X-CSRF-Token` header holding the session's token. Anything else gets 403 and the handler does not run. A form field never carries the token. htmx sends the header with `hx-headers`. The token is made with the session, so a request that starts a new session is refused as a change.

## Listings

A listing reads one directory, through `internal/fsroot`, on each request. It opens no file. It shows each entry's picture, name, type, size and modified time, as rows or as a grid. Subfolders link to their own page, files to their [detailed view](#the-detailed-view), and **Up** leads to the parent directory. Times are in UTC until `/static/shelf.js` turns them into the viewer's local time.

**Order.** `?sort=` is `name`, `size` or `time`, and `&dir=` is `asc` or `desc`. A missing or unknown value is the default: by name, ascending. The links on a page keep the order that its address asks for.

- Folders come before everything else in every order.
- Names are compared without case, then byte by byte.
- Folders have no size, so sorted by size they stay in name order.
- An entry without a size or a time comes last in its group, in both directions.

**Rows or grid.** `?view=grid` shows the listing as a grid, with only pictures and names. A missing or unknown value is rows. The entries, their order and the notices are the same in both. The links to sort, to subfolders, to files and Up keep the choice, and so does the way back from the detailed view. Home and the search box do not. Shelf remembers it nowhere else.

**Pictures.** A JPEG, PNG or GIF file has a [thumbnail](#thumbnails), each with a new [viewing link](viewing-links.md) of its own. The browser asks for those on or near the screen, and for the others when they come near. Everything else has a placeholder for its kind: folder, picture, video, audio, other file, link. The placeholder also shows when a thumbnail does not load, or when the path is too long for a link. Choosing the picture opens what the name opens.

A placeholder goes by the name only. `.mkv`, `.avi`, `.heic` and other known extensions get the one for their kind, although Shelf cannot show those files yet. Files ending in `.ts` get the one for other files, because they can be TypeScript or video.

**Paths (INV-04).** A path is what is left after HTTP's one decode. It must be valid UTF-8 and relative, with no NUL, no backslash and no empty, `.` or `..` element. Anything else gets 404 before `fsroot` is called; Shelf never cleans a path into a good one. So an address with a trailing slash gets 404. Because the one decode comes first, an encoded slash is a slash: `/browse/media/2024%2Ftrip` shows the same listing as `/browse/media/2024/trip`, which is the form Shelf's own links use.

Double-encoded forms (`%252e%252e`) and Unicode look-alikes of `..` are ordinary file names on Linux. `fsroot` is asked for them, and they answer 404 unless a directory has exactly that name.

**Limits (threat D2).** A listing stops at 10,000 entries or after 10 seconds. The page then shows what was read, and says which limit stopped it: at 10,000 entries some are missing, and after 10 seconds some may be. The disk gives the entries in its own order and only those that were read are sorted, so what is missing can belong anywhere in the list. Shelf does not check the time while it reads a batch of 128 entries, only before each batch and before it follows each link, and it cannot interrupt a disk read that hangs. Either can take a listing past the 10 seconds.

**Entries that cannot be read.** One bad entry does not fail the listing. An entry whose details Shelf cannot read is listed by name as `unknown`, with no size, time or link. In a directory that Shelf may read but not enter (mode 0444), that is every entry. A link inside the folder whose target cannot be read stays a `link`. The page says that some entries could not be read, but not why. An entry that goes away during the listing is left out.

**Links.** Shelf follows a symbolic link that stays inside its named folder, and shows its target's type, size and time. It never follows one that leads out, dangles or has an absolute target, not even an absolute target inside the folder: these are listed as `link`, with nothing about the target, and opening one gives 404.

**Names with no address.** A name that is not valid UTF-8, or that holds a backslash, is listed without a link.

**Errors.** A bad path, a missing directory, a file, a link that leads out and a folder the account may not see all get the same 404 (threats I1, I5). A directory the server cannot read, because of its permissions or a disk error, gets 500. The log then holds the cause under the request ID, without the path.

**In the log.** These lines have the same request ID as the `request` line, and never a path or a name:

- `listing canceled` (INFO): the browser went away, so the reading stopped. The request's status is then 503, which nobody received.
- `listing could not read some entries` (WARN): how many, and the first cause. It counts the `unknown` entries and the links inside the folder whose target could not be read, but not the links that lead out or dangle. A link that passes through an unreadable folder before it leads out does count, because Shelf cannot tell where it leads.

## Search

`GET /search/{folder}` and `/search/{folder}/{path...}` look for a query in the names of files and folders, in that directory and in everything below it. The query is `?q=`. The search box on every listing leads there, and the page says which directory was searched. It never looks inside files.

**Matching.** A name matches if it contains the query, whatever the case of either. Spaces around the query do not count. An accented letter can be stored as one character or as two, and the two forms do not match each other. A missing or empty query shows the page with its search box and reads nothing, so it does not say whether the directory exists.

**Results.** Each one shows its [picture](#listings), as rows in a listing do, its name, its type and its location, which links to the listing of the directory it is in. A folder also links to its own listing, and a file to its [detailed view](#the-detailed-view). They are sorted by location, then by name. The searched directory itself is not a result.

**Reading.** Every search walks the directories through `internal/fsroot`; there is no index. It reads them level by level, so what is near the start is found first. A search has the same access check, path rules and errors as a [listing](#listings).

**Links.** The walk never goes down through a symbolic link, so a loop cannot extend it. A link whose own name matches is a result only if it leads to something inside the named folder. Unlike a listing, a search does not show the others. If its target cannot be read, the page says that something could not be read. The directory it starts from may be reached through a link, as in a listing.

**Limits (threat D2).** A search stops at 500 results or after 10 seconds. The page then shows what was found, and says that the results are partial. Shelf cannot interrupt a disk read that hangs, so one can take a search past the 10 seconds.

**In the log.** The `request` line gives a search's time, in `duration_ms`. These lines have the same request ID, and never the query or a path:

- `search canceled` (INFO): the browser went away, so the walk stopped. The request's status is then 503, which nobody received.
- `search could not read some folders or links` (WARN): how many, and the first cause. A link counts if its name matches and its target could not be read, but not if it leads out or dangles, with the same exception as in a listing. The page says so too, and shows the other results. If it is the starting directory that cannot be read, the answer is 500, as for a listing.

## The detailed view

`GET /view/{folder}/{path...}` shows one file. The address is permanent. The page links to the file's folder, and `?sort=`, `&dir=` and `&view=` in the address are the [order and the choice of rows or grid](#listings) that link keeps. It has the same access check, path rules and errors as a listing: a bad path, a missing file, a directory or a special file, a link that leads out and a folder the account may not see all get the same 404. A file the server cannot open gets 500, with `view failed` and the cause in the log.

What it shows depends on the file's type, which comes from the file name's extension and nothing else (`internal/media`, from the [table of file types](../_bmad-output/initiative-shelf-v1/tickets/epic-view-media/file-types.md)):

- **Images and SVG:** the picture, scaled to fit the page, from a new [viewing link](viewing-links.md). If the browser cannot show it, the page says so, and that loading the page again may help: the link may have ended.
- **Video and audio:** the browser's own player with its controls, from a new viewing link. If the browser cannot play the file, or fails in the middle of it, the page says so, and that loading the page again may help. The player stays. A browser that plays a file's sound but not its picture reports no error, so then the page says nothing.
- **Everything else:** "Shelf cannot show this type", and no link. Text comes with a later story.

The page loads no script but `/static/shelf.js`: it is the one page without htmx.

## The files listener

`GET /f/{link}` sends the file that a [viewing link](viewing-links.md) names, or a range of it. The link is the only proof of access: the listener reads no cookie and no login. It removes identity and forwarding headers from a peer that is not in `trusted_proxies`, as the app listener does (INV-10).

**Headers (INV-05).** Every response of the files handler has these, errors and panics included:

| Header | Value |
|---|---|
| `Content-Security-Policy` | `sandbox; default-src 'none'` |
| `X-Content-Type-Options` | `nosniff` |
| `Referrer-Policy` | `no-referrer` |
| `Cache-Control` | `no-store` |
| `Cross-Origin-Resource-Policy` | `same-site` |
| `Content-Type`, `Content-Disposition` | a file's: from the table of file types, never from its contents. An error's: plain text, `inline` |

A file also has `Accept-Ranges: bytes`, and a range has `Content-Range`. An attachment also gives the file's name, quoted or encoded so that it cannot add or end a header.

**Answers.** A file is sent with 200, or a range of it with 206. A range outside the file gets 416, with the file's size in `Content-Range`. Everything else is one 404, byte for byte the same: a bad link, a path that is no longer a regular file, an address with no route, any method but GET and HEAD, and a file the server cannot read. Only a panic gets 500, with the request ID.

**Ranges.** A GET may ask for one range of bytes: `first-last`, `first-` or `-suffix`. The end may lie past the file's. Shelf ignores a `Range` header that is malformed, has another unit or asks for several ranges, and any on a HEAD request, and sends the whole file. It sends no `ETag` and no `Last-Modified`, so an `If-Range` can never match, and also gets the whole file. An empty file has no byte to give, so every good range of it gets 416.

**Long responses (threat D2, INV-08).** A file's response may take as long as the client keeps taking data fast enough. Before each piece of up to 64 KB, Shelf does two things:

- It counts activity in the link's session, so a film that plays keeps its session. If the session has ended, the response stops. The 12-hour limit holds while a file plays.
- It gives the client 60 seconds to take the piece. A client that does not loses the connection. That is one that is stuck, or slower than roughly 1 to 3 KB/s, far below any media. A paused player asks again from where it stopped. If it was paused for over an hour with nothing sent, its session has ended, and the page must be loaded again.

A write waits for 60 seconds at most, so a response stops within a minute of its session's end. A response that stops early closes the connection, so that the browser cannot take it for complete. Every other response of both listeners has 60 seconds in all.

The kernel's send buffer of a files connection is held at 128 KB. A write that waits goes on only when about a third of the buffer is free again, and Linux would let it grow to megabytes: a client that takes a song at 40 KB/s would then look stuck. Nothing limits how many files one account streams at once.

**In the log.** `bytes` on the `request` line is how much of the body was handed to the connection; a client that left early may have received a little less. It is on every request line of both listeners, and 0 for HEAD. These lines have the same request ID, and never the link or the path:

- `file response stopped: the session ended` (INFO): Shelf stopped sending because the link's session is over.
- `file response stopped: the client was too slow` (INFO): the client did not take a piece, or a thumbnail, within the 60 seconds. A client that went away gets no line.

`linked file could not be read` (ERROR) gives the cause under the request ID, never the link or the path. If reading fails after the file has begun, Shelf closes the connection, so that the browser cannot take the file for complete.

## Thumbnails

`GET /f/{link}/thumb` sends a small picture of the file that a viewing link names, if it is a `.jpg`, `.jpeg`, `.png` or `.gif` file. The same link gives the file itself at `/f/{link}`. The answer is `image/jpeg`, `inline`, with the [headers of the files listener](#the-files-listener). Its body has at most 512 pixels on the longer side, is never larger than the original, is turned upright as a JPEG's Exif data says, and holds none of the original's metadata. Transparent parts are white. The rotation in a PNG is not read. An animated GIF gives its first frame, and if that is smaller than the GIF, the thumbnail shows only that part. A `Range` header is ignored.

**No thumbnail.** Every other type, and a file that was refused or could not be decoded, gets the same 404 as a bad link.

**Access first (threat I1).** Shelf checks the link and opens the file before it looks in the cache. So a thumbnail in the cache is of no use to someone who cannot have the file at that moment.

**Limits (threat D5).** Go's own decoders read the file inside the Shelf process, under the limits of the [thumbnail decoding ADR](../_bmad-output/initiative-shelf-v1/decision-record-thumbnail-decoding/decision-record-thumbnail-decoding.md):

- The header must show that decoding needs at most 500 MB of memory. This is worked out before any image is allocated. It refuses some honest files too, such as an 8-bit PNG of over about 120 megapixels, or a progressive JPEG with full color of over about 33.
- The file may be at most 300 MB.
- Reading the header may take 60 seconds, so that a sleeping disk has time to start.
- After that, a decode may take 10 seconds. It stops at its next read after that, usually well within a second. If at least half of the 10 seconds went to something other than reading the disk, the file has no thumbnail. Otherwise the disk was too slow.
- Shelf cannot interrupt a disk read that hangs. Until it ends, no new thumbnail is made; those in the cache still load.
- One decode runs at a time in the whole process. Other requests wait, and the wait does not count toward the 60 seconds in which a client must take the answer. A client that leaves gives up its place, or stops its decode. If the session ends during the wait, the answer is 404.
- A decoder that panics fails that one thumbnail.

**The cache.** Shelf keeps each thumbnail in `thumbs/` in its [state directory](config.md#the-state-directory), up to 512 MB in all. The oldest-made go first. The key is a SHA-256 of the folder's name, the path, the file's size and its modified time, so a file that changes gets a new thumbnail. A file replaced by another with the same size and modified time keeps its old one until that leaves the cache. The cache also remembers that a file has none, so it is not decoded again until it changes. It does not remember a disk that could not be read or was too slow, or a client that left. An entry that is damaged is made again. If the cache cannot be written, thumbnails are made for each request.

**In the log.** Never a link, a path or a name:

- `file has no thumbnail` (INFO) gives the reason, with the request ID: the file is too large, too slow, or not a good image. It is an ERROR if the decoder panicked, which is a bug.
- `thumbnail cache cannot be written, thumbnails are made each time` (WARN) gives the cause, once. `thumbnail cache can be written again` (INFO) follows when a write works.

## Routes

| Listener | Method | Pattern | Access | Change |
|---|---|---|---|---|
| app | GET | `/{$}`: the home page, which lists the account's folders | `signed-in` | no |
| app | GET | `/browse/{folder}`: the [listing](#listings) of the folder's top directory | `view` | no |
| app | GET | `/browse/{folder}/{path...}`: the listing of a directory below it | `view` | no |
| app | GET | `/search/{folder}`: a [search](#search) of the whole folder | `view` | no |
| app | GET | `/search/{folder}/{path...}`: a search of a directory below its top | `view` | no |
| app | GET | `/view/{folder}/{path...}`: the [detailed view](#the-detailed-view) of a file | `view` | no |
| app | GET | `/healthz` | `public` | no |
| app | GET | `/static/{name}` | `public` | no |
| files | GET | `/f/{link}`: the [file](#the-files-listener) that a viewing link names | `viewing-link` | no |
| files | GET | `/f/{link}/thumb`: a [thumbnail](#thumbnails) of it | `viewing-link` | no |
