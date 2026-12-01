# Eiga

Eiga is a small self hosted media server in Go. If you already keep your movies, shows, anime, and random video clips organized in folders on disk, Eiga puts a browser UI and HTML5 player in front of them without requiring a metadata scraper, a CGo build toolchain, or a background transcoder.

It uses Go's standard HTTP server for Range streaming (`206 Partial Content`), `modernc.org/sqlite` for user accounts and watch progress, and plain HTML, CSS, and JavaScript embedded directly into a single binary. Because it avoids transcoding during normal playback, your browser (or Chromecast) needs to support the underlying video and audio codecs in your files. When a client requests `?remux=true` (as the Chromecast sender does for incompatible containers such as `.mkv`), Eiga remuxes the stream to MP4 on demand using FFmpeg with `-c copy` and keeps the result in an LRU disk cache.

## Quick start

Download a prebuilt archive from [GitHub Releases](https://github.com/Klear-project/Eiga/releases), install with Go, or build from source:

```bash
go install github.com/Klear-project/Eiga/cmd/eiga@latest
```

```bash
git clone https://github.com/Klear-project/Eiga.git
cd Eiga
go build -o eiga ./cmd/eiga
./eiga
```

On first run, Eiga writes a default `config.toml` if one is missing (you can also copy `config.toml.example` to `config.toml` and edit it beforehand), creates `./data` and `./plugins`, and starts listening on `http://localhost:8081`. Open that address in a browser to create the initial administrator account.

Two flags are available at startup:

- `-config <path>`: path to the TOML config file (defaults to `config.toml`)
- `-addr <host:port>`: override `[server].address` from the config file

### Building for Raspberry Pi and other architectures

Because SQLite runs in pure Go (`modernc.org/sqlite`), cross-compiling needs no C toolchain (`CGO_ENABLED=0`):

```bash
# Raspberry Pi 3/4/5 (64-bit OS)
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o eiga ./cmd/eiga

# Raspberry Pi 2/3/4 (32-bit Raspberry Pi OS)
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o eiga ./cmd/eiga

# Raspberry Pi Zero / Pi 1
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6 go build -o eiga ./cmd/eiga
```

## Configuration

Relative paths in `config.toml` resolve against your current working directory, and absolute paths work as written.

```toml
[server]
address = ":8081"
public_url = "" # Set to your LAN or HTTPS URL when casting (e.g. "http://192.168.1.50:8081")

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
token_secret = "" # Leave empty for a random per-run key, or set one to keep tokens valid across restarts

[casting]
enabled = true

[plugins]
enabled = true
directory = "./plugins"
```

If FFmpeg or FFprobe live outside your `PATH`, point Eiga at them with `EIGA_FFMPEG` and `EIGA_FFPROBE`.

## Folder layouts

The scanner looks for `.mp4`, `.mkv`, `.webm`, `.mov`, `.m4v`, `.avi`, and `.ts` files. Unreadable folders are skipped with a log warning rather than aborting the rest of your libraries.

Movies (`type = "movies"`) can live either inside their own folders or directly in the library root:

```text
Movies/
├── Interstellar (2014)/
│   ├── poster.jpg
│   ├── backdrop.jpg
│   ├── Interstellar (2014).en.srt
│   └── Interstellar (2014).mkv
└── Standalone Movie.mp4
```

Shows (`type = "shows"`) work identically for TV shows, anime, and documentary series:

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

General video libraries (`type = "videos"`) preserve whatever nested folder hierarchy you already have and expose breadcrumb navigation in the UI:

```text
Home Videos/
└── Travel/
    └── Japan Trip/
        └── Day 01.mp4
```

### Artwork and subtitles

For artwork, Eiga checks each media folder for case-insensitive `poster`, `cover`, `backdrop`, or `fanart` images (`.jpg`, `.jpeg`, `.png`, `.webp`) in that order of preference. When none exists, the UI falls back to a placeholder card.

Sidecar subtitles in the same directory as a video (`<name>.<lang>.srt`, `<name>.<lang>.vtt`, `<name>.srt`, or `<name>.vtt`) are picked up automatically. `.srt` tracks are converted to WebVTT on the fly when requested by the player or a Chromecast receiver.

## Plugins

Plugins live in subdirectories under `./plugins/<plugin-id>/` and start with a `manifest.json`:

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

### Backend hooks

When `media.scanned`, `playback.start`, or `playback.finish` fires, Eiga spawns `entry` as an isolated child process, writes a JSON-RPC 2.0 request to `stdin`, and reads the JSON-RPC response from `stdout`. Each invocation gets a 5 second timeout; if a script hangs, Eiga kills its whole process group so orphaned child commands do not stick around.

```json
{"jsonrpc":"2.0","id":1,"method":"playback.finish","params":{"user_id":"...","media_id":"...","position":950,"duration":1000}}
```

### Frontend extensions

Any `client.script` and `client.style` declared in a manifest are served from `/api/plugins/<id>/assets/*` and loaded when the app boots. Scripts can register extensions on `window.eiga`:

- `eiga.registerTheme({ id, name, cssPath })`
- `eiga.registerPlayerButton({ id, icon, tooltip, onClick(media) })`
- `eiga.registerDetailPanel({ id, title, render(container, media) })`
- `eiga.registerMenuItem({ id, label, onClick() })`

## Chromecast

A Chromecast receiver on your TV talks to Eiga over your local network, which means `http://localhost:8081` and `http://127.0.0.1:8081` will fail to load on the device. Either open the web UI in Chrome using the `Network URL` printed at startup, or set `server.public_url` in `config.toml` to a reachable LAN address.

When you start casting, the web client requests a short lived HMAC stream token from `/api/media/:id/stream-token` and sends `/media/:id?token=...&remux=true` (along with any discovered WebVTT tracks) to the receiver.

## Tests and memory usage

Run the unit and integration tests with:

```bash
go test ./...
```

On Linux x86_64 (Go 1.27, pure-Go `modernc.org/sqlite`), `TestMemory_BaselineIdleFootprint` measured `0.73 MB` of Go heap (`runtime.MemStats.Alloc` after `runtime.GC()`). Running the compiled `./eiga` binary directly with a fresh auto-generated `config.toml` and SQLite WAL database measured `15,768 kB` (~`15.4 MB`) resident set size (`VmRSS` in `/proc/<pid>/status`).

## License

Eiga is licensed under the GNU Affero General Public License v3.0 (`AGPL-3.0`). See [LICENSE](LICENSE) for the full text.
