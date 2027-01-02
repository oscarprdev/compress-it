# compress-it

A tiny file compressor. Drop any file, get a lighter version, and download it in any compatible format, whenever you want. No account needed.

**[Try it live](https://compress-it-production.up.railway.app/)**

- **Compression happens on the server.** Each file is sent to a small Go server, compressed, sent back and deleted. The server keeps no copy.
- **Your files stay in this browser.** They live in IndexedDB and survive reloads, signing in and signing out. The one exception is the admin saving a file to the [bucket](#the-bucket).
- **One page.** A dropzone and a grid of every file you compressed. Change the format of any card at any time: each format is kept as its own card, stacked with the others. Click a card behind to bring it to the front.

## Stack

| Part | Tech |
| --- | --- |
| Page | Astro (static), MetaMask-inspired tokens, Inter and Sofia Sans Extra Condensed, Hugeicons |
| Client | Vanilla JavaScript (IndexedDB + `fetch`) |
| Server | Go, optional `ffmpeg` for video and audio |

## Formats

| Input | Output formats |
| --- | --- |
| JPEG, PNG, GIF, WebP, AVIF | JPEG, PNG, WebP, AVIF, GIF, GZIP, ZIP |
| Video (mp4, mov, webm, mkv…) | MP4, WEBM, MP3, M4A, GZIP, ZIP |
| Audio (mp3, wav, flac, m4a…) | MP3, M4A, OGG, GZIP, ZIP |
| Anything else | GZIP, ZIP |

Video and audio need `ffmpeg` on your `PATH` (`brew install ffmpeg`). Without it they can still be archived. If re-encoding in the same format would make a file heavier, the original is kept.

## Run it

Requirements: Go 1.26+ (older Go 1.21+ installs download it automatically), Node 22.23+.

```sh
make install   # frontend dependencies
make dev       # Go on :8080 + Astro on http://localhost:4321
```

Or build a single local app served by Go:

```sh
make start     # http://127.0.0.1:8080
```

Server flags: `-addr`, `-static`, `-max-mb` (default 1024), `-quality` (default 75, used by JPEG, WebP and AVIF). Each one can also come from an environment variable: `PORT` (listens on `0.0.0.0:$PORT`), `STATIC_DIR`, `MAX_MB` and `QUALITY`. Flags win over variables.

The [limits](#limits) apply on your machine too. Set a variable to `0` to turn that limit off.

Tests: `cd backend && go test ./...` and `cd frontend && npm test`.

WebP and AVIF are encoded in Go with [gen2brain/webp](https://github.com/gen2brain/webp) and [gen2brain/avif](https://github.com/gen2brain/avif), no CGo and nothing to install. If `libwebp` or `libavif` is installed, they use it for more speed. Animated GIFs converted to another format keep only their first frame.

## Deploy to Railway

The [Dockerfile](Dockerfile) builds the page and the Go server into one image with `ffmpeg`, and [railway.toml](railway.toml) tells Railway to use it and to check `/api/health`.

1. In Railway, create a project with **Deploy from GitHub repo** and pick this repo.
2. Railway reads `railway.toml`, builds the Dockerfile and sets `PORT` itself.
3. Under **Settings → Networking**, click **Generate Domain** to get a public URL.
4. Under **Variables**, set:
   - `CLIENT_IP_HEADER=X-Real-IP`. **Do not skip it.** Without it visitors look like Railway's proxy, so they share rate limits.
   - `AUTH_URL=https://tiny-auth-manager.vercel.app` to offer the [admin sign-in](#admin-sign-in). Optional: `AUTH_APP_ID`.
   - Optional: `MAX_MB`, `QUALITY`, the [limits](#limits) and the [bucket](#the-bucket).

Every push to `main` deploys again. To try the image locally: `docker build -t compress-it . && docker run -p 8080:8080 compress-it`.

Railway [documents](https://docs.railway.com/networking/public-networking/specs-and-limits) `X-Real-IP` as the client's address, but not what happens to one sent by the client. To check, use up the rate limit after deploying and send a fake `X-Real-IP`: the answer should still be 429.

## Limits

Anyone can use the server, so it protects itself. The admin skips all of these and only has `MAX_MB`.

| Variable | Default | What it limits | Answer |
| --- | --- | --- | --- |
| `ANON_MAX_MB` | 100 | Size of one file, never above `MAX_MB` | 413 |
| `ANON_RATE_PER_MINUTE` | 30 | Compressions per client IP (IPv6: per /64). Failed sign-in checks are counted the same way, separately | 429 |
| `ANON_MAX_JOBS` | 2 | Compressions running at once. Up to 4 times as many uploads may be in progress or waiting | 503 |
| `ANON_JOB_WAIT` | `1m` | How long a request waits for its turn | 503 |
| `ANON_JOB_TIMEOUT` | `5m` | How long a compression may run; ffmpeg is killed. An image being encoded in Go finishes first | 422 |
| `ANON_MAX_MEGAPIXELS` | 64 | Size of an image or video frame, read from the headers before decoding. Animated WebP adds up its frames; GIF to GIF allows 4 times this across frames | 413 (422 for video) |
| `ANON_TRANSFER_TIMEOUT` | `5m` | Time to send a file, and again to receive the result | 408 |
| `CLIENT_IP_HEADER` | empty | Not a limit: the header your proxy puts the client's address in. Empty uses the connection's address, because headers can be faked. With a list, the last entry counts | |

For every caller, ffmpeg may only open local files and plain media containers, so an uploaded playlist can't make it read other files or call out to the network.

The counters live in memory: they reset on restart and are per instance.

## Admin sign-in

There is no sign-up and no login wall. The page always offers **Admin sign in**; without `AUTH_URL` it only says sign-in isn't set up. With it, signing in checks the account against [Auth Manager](https://tiny-auth-manager.vercel.app), the Better Auth server shared by all the apps. The admin is whoever has the app role `admin` there. Any other account is signed out again.

| Variable | Meaning |
| --- | --- |
| `AUTH_URL` | Auth Manager URL, e.g. `https://tiny-auth-manager.vercel.app`. Empty means no sign-in. It must be `https`, or `http` on a loopback address (`localhost`, `127.0.0.1`, `[::1]`): anything else is logged as an error and the sign-in stays off. The page cannot use an IPv6 address such as `[::1]`, because a Content-Security-Policy can't name one: use `localhost` or `127.0.0.1` |
| `AUTH_APP_ID` | This app's slug in Auth Manager, default `compress-it` |

Register the app in the Auth Manager dashboard first (slug `compress-it`, origins `https://compress-it-production.up.railway.app`, `http://localhost:4321` for `make dev` and `http://127.0.0.1:8080` for `make start`).

The page signs in against Auth Manager directly, keeps the bearer token in `localStorage` and sends it as `Authorization: Bearer`. The server checks it with Auth Manager's `get-session`, checks the role on every request and answers 401 when the token is expired or unknown. Answers are cached for up to a minute, never past the session's own expiry, except for bucket saves, which always ask again. When Auth Manager can't be reached, the answer is 502 and nobody is treated as admin.

Signing out goes through the server: `DELETE /api/session` ends the session at Auth Manager, checks that it is really gone and drops it from the server's cache. Saving to the bucket never relies on that cache, so a revoked or demoted admin is refused at once.

### Accepted risk: the token is in `localStorage`

Any script that runs on the page can read it. An injected script could copy the token and use it elsewhere, including in other apps of the same Auth Manager, until it expires (30 days, extended while used) or is revoked.

What reduces it: the Content-Security-Policy only lets the page's own scripts run and only lets it talk to this server and Auth Manager, signing out ends the session at Auth Manager, and every bucket save checks the session again. Moving to an HttpOnly cookie would remove the risk and was decided against for now.

Earlier versions kept one database per account (`compress-it:<userId>`). Those files move into the shared `compress-it` database the next time that user signs in, even if they are not an admin. The old database is removed only after the copy succeeds.

## The bucket

With a bucket set up, each card of the admin offers **Save to bucket**, which sends the current compressed file to a [my-r2-bucket](https://github.com/oscarprdev/my-r2-bucket) service. Files land in the `BUCKET_FOLDER` folder (default `compress-it`) under their download name, so other apps that read the bucket, like tiny-bucket, can see them. A name that is already in the folder is never overwritten.

| Variable | Meaning |
| --- | --- |
| `BUCKET_URL` | URL of the my-r2-bucket service |
| `BUCKET_API_KEY` | One of that service's `API_KEYS`. Use a key just for this app |
| `BUCKET_FOLDER` | Folder inside the bucket, default `compress-it` |

Saving needs both a bucket and `AUTH_URL`: without a sign-in nobody is the admin, so the server leaves it off. The server checks the role on every save, the page only hides the button.

## Security headers and audit log

Every response carries a Content-Security-Policy, `Strict-Transport-Security`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer` and `X-Frame-Options: DENY`, and API answers are `Cache-Control: no-store`. The policy allows no inline scripts or styles and no third-party origins besides Auth Manager, so a new external script, font or image host has to be added in `backend/internal/server/headers.go`.

The server logs security events to stderr as `msg=audit` lines with `event`, `outcome` and, when known, `userId` and `reason`:

| Event | When |
| --- | --- |
| `auth.denied` | A caller was refused (401, 403 or 429). Only these lines have the client address. A cut off client is logged once a minute |
| `auth.unavailable` | Auth Manager couldn't answer |
| `bucket.save` | The admin saved a file, or the save failed |
| `session.revoked` | A sign-out was confirmed |

Anonymous compressions are not logged, and no line holds a token, cookie, password, email or file name. Railway keeps the logs. There are no alerts yet.

## API

```
POST /api/compress?name=photo.png&format=jpeg
Body: raw file bytes
```

Public. Returns the compressed file with headers `X-Format` (chosen format), `X-Formats` (all formats for this file) and `X-Filename` (URL-encoded download name). Leave `format` empty to let the server pick the default. The admin sends `Authorization: Bearer <token>` to skip the [limits](#limits). A token that is sent must be valid: otherwise the answer is 401, not an anonymous compression. Errors are `{"error": "..."}`.

```
PUT /api/store?name=photo.webp
Body: raw file bytes
```

Admin only. Saves a compressed file in the bucket and answers `{"key": "compress-it/photo.webp"}`: 401 without a session, 403 for another role, 404 when no bucket is set up and 409 when the name is taken.

```
DELETE /api/session
```

Signs out the `Authorization: Bearer <token>` session. 204 when Auth Manager confirms it is over (also when it already was), 401 without a token or without a sign-in set up, 429 after too many attempts (confirmed ones count against the failed sign-in limit, outages don't) and 502 when it failed or couldn't be confirmed.

```
GET /api/health
```

Public: `status`, `auth` (where to sign in, or `null`), `store` (whether there is a bucket) and `anonMaxBytes` (the largest file without signing in).

## Structure

```
backend/
  cmd/server            entrypoint, wires the strategies
  internal/compress     Compressor interface, image / media / archive strategies, pixel cap, service
  internal/auth         Verifier (Auth Manager or open), sessions and the admin role
  internal/storage      Store interface, my-r2-bucket strategy and a no-bucket one
  internal/server       HTTP handler, limits on anonymous callers, security headers and audit log
frontend/
  src/pages/index.astro the only page
  src/components        Files, SignInDialog, Dropzone, Toaster, ConfirmDialog, Icon
  src/scripts           FileStore, CompressClient, GridView, Toaster, ConfirmDialog, App
  src/styles            tokens, base, overlays, files, auth
  test                  unit tests (node --test)
```

Adding a new file type means writing a new `Compressor` and registering it in `cmd/server/main.go`. Saving to another kind of storage means writing a new `storage.Store`.
