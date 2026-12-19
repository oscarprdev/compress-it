# compress-it

A tiny, local-first file compressor. Drop any file, get a lighter version, and download it in any compatible format, whenever you want.

**[Try it live](https://compress-it-production.up.railway.app/)** · Everything stays on your machine

- **Storage is local.** Files live in your browser (IndexedDB). They survive reloads and never go to a remote service.
- **Compression is local.** A small Go server on `127.0.0.1` does the work and keeps nothing.
- **One page.** A dropzone and a grid of every file you compressed. Change the format of any card at any time and download again.

## Stack

| Part | Tech |
| --- | --- |
| Page | Astro (static) |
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
4. Optional: add `MAX_MB` or `QUALITY` under **Variables**.

Every push to `main` deploys again. To try the image locally: `docker build -t compress-it . && docker run -p 8080:8080 compress-it`.

On a public URL anyone can use the server to compress files, and there is no login or rate limit. Files are still stored only in each visitor's browser.

## API

```
POST /api/compress?name=photo.png&format=jpeg
Body: raw file bytes
```

Returns the compressed file with headers `X-Format` (chosen format), `X-Formats` (all formats for this file) and `X-Filename` (URL-encoded download name). Leave `format` empty to let the server pick the default.

## Structure

```
backend/
  cmd/server            entrypoint, wires the strategies
  internal/compress     Compressor interface, image / media / archive strategies, service
  internal/server       HTTP handler
frontend/
  src/pages/index.astro the only page
  src/components        Dropzone, FileGrid
  src/scripts           FileStore, CompressClient, GridView, App
```

Adding a new file type means writing a new `Compressor` and registering it in `cmd/server/main.go`.
