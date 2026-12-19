# compress-it

A tiny, local-first file compressor. Drop any file, get a lighter version, and download it in any compatible format, whenever you want.

- **Storage is local.** Files live in your browser (IndexedDB). They survive reloads and never go to a remote service.
- **Compression is local.** A small Go server on `127.0.0.1` does the work and keeps nothing.
- **One page.** A dropzone and a grid of every file you compressed. Change the format of any card at any time and download again.

## Stack

| Part | Tech |
| --- | --- |
| Page | Astro (static) |
| Client | Vanilla JavaScript (IndexedDB + `fetch`) |
| Server | Go, standard library only, optional `ffmpeg` |

## Formats

| Input | Output formats |
| --- | --- |
| JPEG, PNG, GIF | JPEG, PNG, GIF, GZIP, ZIP |
| Video (mp4, mov, webm, mkv…) | MP4, WEBM, MP3, M4A, GZIP, ZIP |
| Audio (mp3, wav, flac, m4a…) | MP3, M4A, OGG, GZIP, ZIP |
| Anything else | GZIP, ZIP |

Video and audio need `ffmpeg` on your `PATH` (`brew install ffmpeg`). Without it they can still be archived. If re-encoding in the same format would make a file heavier, the original is kept.

## Run it

Requirements: Go 1.21+, Node 22.23+.

```sh
make install   # frontend dependencies
make dev       # Go on :8080 + Astro on http://localhost:4321
```

Or build a single local app served by Go:

```sh
make start     # http://127.0.0.1:8080
```

Server flags: `-addr`, `-static`, `-max-mb` (default 1024), `-jpeg-quality` (default 75).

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
