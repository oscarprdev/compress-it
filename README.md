# compress-it

A tiny, local-first file compressor. Drop any file, get a lighter version, and download it in any compatible format, whenever you want.

**[Try it live](https://compress-it-production.up.railway.app/)** · Everything stays on your machine

- **Storage is local.** Files live in your browser (IndexedDB). They survive reloads and never go to a remote service. Each account gets its own database, so two users on the same browser (you and the demo) never see each other's files.
- **Compression is local.** A small Go server on `127.0.0.1` does the work and keeps nothing.
- **One page.** A dropzone and a grid of every file you compressed. Change the format of any card at any time and download again.

## Stack

| Part | Tech |
| --- | --- |
| Page | Astro (static), styled like tiny-bucket: same tokens, Figtree and Geist Mono, Hugeicons |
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

Requirements: Go 1.25+ (older Go 1.21+ installs download it automatically), Node 22.23+.

```sh
make install   # frontend dependencies
make dev       # Go on :8080 + Astro on http://localhost:4321
```

Or build a single local app served by Go:

```sh
make start     # http://127.0.0.1:8080
```

Server flags: `-addr`, `-static`, `-max-mb` (default 1024), `-quality` (default 75, used by JPEG, WebP and AVIF). Each one can also come from an environment variable: `PORT` (listens on `0.0.0.0:$PORT`), `STATIC_DIR`, `MAX_MB` and `QUALITY`. Flags win over variables.

WebP and AVIF are encoded in Go with [gen2brain/webp](https://github.com/gen2brain/webp) and [gen2brain/avif](https://github.com/gen2brain/avif), no CGo and nothing to install. If `libwebp` or `libavif` is installed, they use it for more speed. Animated GIFs converted to another format keep only their first frame.

## Deploy to Railway

The [Dockerfile](Dockerfile) builds the page and the Go server into one image with `ffmpeg`, and [railway.toml](railway.toml) tells Railway to use it and to check `/api/health`.

1. In Railway, create a project with **Deploy from GitHub repo** and pick this repo.
2. Railway reads `railway.toml`, builds the Dockerfile and sets `PORT` itself.
3. Under **Settings → Networking**, click **Generate Domain** to get a public URL.
4. Add `AUTH_URL=https://tiny-auth-manager.vercel.app` under **Variables** to require sign-in (see [Sign-in](#sign-in)). Optional: `AUTH_APP_ID`, `MAX_MB` and `QUALITY`.

Every push to `main` deploys again. To try the image locally: `docker build -t compress-it . && docker run -p 8080:8080 compress-it`.

Without `AUTH_URL`, anyone on a public URL can use the server to compress files, and there is no rate limit. Files are stored only in each visitor's browser.

## Sign-in

compress-it signs users in through [Auth Manager](https://tiny-auth-manager.vercel.app), the Better Auth server shared by all the apps. When `AUTH_URL` is set, the page asks for an account (sign in or create one) and `POST /api/compress` needs a valid session. Leave it empty and everything is open, which is fine on a laptop.

| Variable | Meaning |
| --- | --- |
| `AUTH_URL` | Auth Manager URL, e.g. `https://tiny-auth-manager.vercel.app`. Empty means no sign-in |
| `AUTH_APP_ID` | This app's slug in Auth Manager, default `compress-it` |
| `DEMO_EMAIL`, `DEMO_PASSWORD` | Optional shared demo account. The sign-in card then offers a “Try demo” toast. The server signs in with it (`POST /api/demo-login`), so the password never reaches the browser |

Register the app in the Auth Manager dashboard first (slug `compress-it`, origins `https://compress-it-production.up.railway.app`, `http://localhost:4321` for `make dev` and `http://127.0.0.1:8080` for `make start`).

The page signs in against Auth Manager directly and keeps the bearer token in `localStorage`. It sends the token as `Authorization: Bearer` with every compression. The Go server checks it with Auth Manager's `get-session` (answers are cached for a minute) and answers 401 when it is missing or expired. `GET /api/health` is public and tells the page where to sign in.

## Roles and the bucket

What a user can do comes from their role in Auth Manager, which the page reads from `get-session`:

| Role | Saves to the bucket | Files in the grid |
| --- | --- | --- |
| `admin` (permission `*`) | Yes | No limit |
| `demo` (the shared demo account) | No | 5. Remove one to add more |
| any other role | Only with the `bucket:store` permission | No limit |

With a bucket set up, each card of a user who can save gets a cloud button that sends the current compressed file to a [my-r2-bucket](https://github.com/oscarprdev/my-r2-bucket) service. Files land in the `BUCKET_FOLDER` folder (default `compress-it`) under their download name, so other apps that read the bucket, like tiny-bucket, can see them. A name that is already in the folder is never overwritten.

| Variable | Meaning |
| --- | --- |
| `BUCKET_URL` | URL of the my-r2-bucket service |
| `BUCKET_API_KEY` | One of that service's `API_KEYS`. Use a key just for this app |
| `BUCKET_FOLDER` | Folder inside the bucket, default `compress-it` |

Saving needs both a bucket and `AUTH_URL`: without a sign-in nobody has a permission, so the server leaves it off. The server checks the permission on every save (`PUT /api/store`, 403 without it). The page only hides the button.

The 5-file demo limit is applied by the page, because the files live in the browser and the server can't count them. It keeps a demo visitor from filling the grid, but it is not a hard barrier: someone who calls `POST /api/compress` directly isn't counted.

## API

```
POST /api/compress?name=photo.png&format=jpeg
Body: raw file bytes
```

With sign-in on, send `Authorization: Bearer <token>`. Returns the compressed file with headers `X-Format` (chosen format), `X-Formats` (all formats for this file) and `X-Filename` (URL-encoded download name). Leave `format` empty to let the server pick the default.

```
PUT /api/store?name=photo.webp
Body: raw file bytes
```

Saves a compressed file in the bucket and answers `{"key": "compress-it/photo.webp"}`. Needs a bearer token whose role has `bucket:store`: 401 without a session, 403 without the permission, 404 when no bucket is set up and 409 when the name is taken. `GET /api/health` also reports `store: true` when a bucket is set up.

## Structure

```
backend/
  cmd/server            entrypoint, wires the strategies
  internal/compress     Compressor interface, image / media / archive strategies, service
  internal/auth         Verifier (Auth Manager or open), sessions and permissions, demo account
  internal/storage      Store interface, my-r2-bucket strategy and a no-bucket one
  internal/server       HTTP handler
frontend/
  src/pages/index.astro the only page
  src/components        Files, Login, Dropzone, Toaster, ConfirmDialog, Icon
  src/scripts           FileStore, CompressClient, GridView, Toaster, ConfirmDialog, App
  src/styles            tokens, base, overlays, files, auth
```

Adding a new file type means writing a new `Compressor` and registering it in `cmd/server/main.go`. Saving to another kind of storage means writing a new `storage.Store`.
