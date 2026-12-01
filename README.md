# Eiga

**Your media. Your space.**

Eiga is a lightweight, self-hosted media server written in Go with SQLite (`modernc.org/sqlite`), a process-isolated JSON-RPC 2.0 plugin system, and a zero-framework vanilla HTML/CSS/JavaScript web interface.

## Core Principles

- **Low Footprint:** Minimal idle CPU and memory usage; no background polling loops or whole-file buffering.
- **Direct Disk Streaming:** Serves media via HTTP Range requests (`206 Partial Content`) with `http.ServeContent`.
- **No Unnecessary Transcoding:** Plays compatible containers directly; optional on-demand remuxing via FFmpeg (`-c copy`) with an LRU-bounded disk cache.
- **Filesystem-Driven:** Adapts to your existing Movies, TV Shows, Anime, and General Video folders while caching metadata in SQLite.
- **Multi-User & Secure:** First-run admin setup, bcrypt passwords, SHA-256 hashed session tokens in `HttpOnly` `SameSite=Lax` cookies, CSRF protection, strict library-root path containment, and HMAC-signed ephemeral stream tokens.

## Quick Start

```bash
go build -o eiga ./cmd/eiga
./eiga
```

On first run, if `config.toml` does not exist, Eiga generates a default `config.toml`, creates `./data` and `./plugins`, and starts listening on `http://localhost:8081`.

Open the printed URL in your browser to create the initial administrator account.

### CLI Flags

- `-config <path>` — Path to TOML configuration file (default: `config.toml`)
- `-addr <host:port>` — Override `[server].address` (e.g., `:8081` or `127.0.0.1:8081`)

## Configuration (`config.toml`)

Relative paths resolve against the working directory; absolute paths are supported.

```toml
[server]
address = ":8081"
public_url = "" # Optional LAN/HTTPS URL advertised to Chromecast receivers (e.g. "http://192.168.1.50:8081")

[database]
path = "./data/eiga.db"

[libraries.movies]
enabled = true
name = "Movies"
type = "movies"
path = "./Media/Movies"

[libraries.tv]
enabled = true
name = "TV Shows"
type = "shows"
path = "./Media/TV Shows"

[libraries.anime]
enabled = true
name = "Anime"
type = "shows"
path = "./Media/Anime"

[libraries.home]
enabled = true
name = "Home Videos"
type = "videos"
path = "./Media/Home Videos"

[media]
cache_path = "./data/cache"
max_cache_gb = 10
download_enabled = true
scan_interval_seconds = 300
token_secret = "" # Set a persistent secret so stream tokens survive restarts

[casting]
enabled = true

[plugins]
enabled = true
directory = "./plugins"
```

### FFmpeg / FFprobe Overrides

When optional container remuxing is needed (`?remux=true`, e.g., MKV to faststart MP4 for Chromecast), Eiga checks:

1. `EIGA_FFMPEG` / `WEEBSTREAM_FFMPEG` and `EIGA_FFPROBE` / `WEEBSTREAM_FFPROBE`
2. System `PATH` (`ffmpeg`, `ffprobe`)

## Supported Directory Layouts

Supported video extensions: `.mp4`, `.mkv`, `.webm`, `.mov`, `.m4v`, `.avi`, `.ts`.

### Movies (`type = "movies"`)

```text
Movies/
├── Interstellar (2014)/
│   ├── poster.jpg
│   ├── backdrop.jpg
│   ├── Interstellar (2014).en.srt
│   └── Interstellar (2014).mkv
└── Standalone Movie.mp4
```

### Episodic Series (`type = "shows"`)

Used uniformly for TV Shows, Anime, and Documentary series:

```text
TV Shows/
└── Breaking Bad/
    ├── poster.jpg
    ├── Season 01/
    │   ├── S01E01.mkv
    │   └── S01E02.mkv
    └── Season 02/
        └── 05 - Ozymandias.mkv
```

### General Video Collections (`type = "videos"`)

Preserves arbitrary folder nesting with breadcrumb navigation:

```text
Home Videos/
└── Travel/
    └── Japan Trip/
        └── Day 01.mp4
```

### Artwork & Sidecar Subtitles

- **Artwork:** Case-insensitive `poster`, `cover`, `backdrop`, `fanart` with `.jpg`, `.jpeg`, `.png`, or `.webp` extensions.
- **Subtitles:** `<videoname>.<lang>.srt`, `<videoname>.<lang>.vtt`, `<videoname>.srt`, or `<videoname>.vtt`. `.srt` files are converted to WebVTT on the fly.

## Plugin Development Guide

Drop plugins into `./plugins/<plugin-id>/` with a `manifest.json`:

```json
{
  "id": "discord-notify",
  "name": "Discord Notifier",
  "version": "1.0.0",
  "description": "Notifies when new media is scanned or playback finishes",
  "entry": "notify.sh",
  "hooks": ["media.scanned", "playback.start", "playback.finish"],
  "client": {
    "script": "client.js",
    "style": "theme.css"
  }
}
```

### Backend JSON-RPC 2.0 Hooks

When a subscribed hook triggers, Eiga spawns `entry` in an isolated subprocess with a strict 5-second timeout (killing the process group on timeout) and writes a JSON-RPC 2.0 request to `stdin`:

```json
{"jsonrpc":"2.0","id":1,"method":"playback.finish","params":{"user_id":"...","media_id":"...","position":950,"duration":1000}}
```

Plugins respond on `stdout` with a JSON-RPC 2.0 response (`{"jsonrpc":"2.0","id":1,"result":{...}}`).

### Frontend `window.eiga` API

Declared `client.script` and `client.style` assets are served via `/api/plugins/<id>/assets/*` and loaded at startup:

- `eiga.registerTheme({ id, name, cssPath })`
- `eiga.registerPlayerButton({ id, icon, tooltip, onClick(media) })`
- `eiga.registerDetailPanel({ id, title, render(container, media) })`
- `eiga.registerMenuItem({ id, label, onClick() })`

## Chromecast Setup

Chromecast devices are external receivers on your local network and cannot reach `http://localhost:8081` or `http://127.0.0.1:8081`.

- Open Eiga in Chrome using your machine's LAN IP (displayed in the startup banner as `Network URL`), **or**
- Set `server.public_url = "http://<LAN-IP>:8081"` in `config.toml`.

When casting starts, Eiga issues a short-lived HMAC-signed stream token (`/api/media/:id/stream-token`) and passes reachable media and WebVTT subtitle URLs to the Chromecast receiver.

## Verified Benchmarks & Testing

Run the full unit and integration test suite:

```bash
go test ./...
```

### Idle Memory Measurement

Measured on Linux x86_64 with Go 1.27 (`modernc.org/sqlite` pure-Go driver):

- **Go Heap (`runtime.MemStats.Alloc` after `runtime.GC()` in `test/integration/memory_test.go`):** `0.73 MB`
- **Standalone `./eiga` process idle RSS (`VmRSS` via `/proc/<pid>/status` after startup with auto-generated `config.toml` and SQLite WAL):** `15,768 kB` (~`15.4 MB`)
