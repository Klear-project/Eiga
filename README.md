<div align="center">

# Eiga

**Eiga is a free, open-source self-hosted media server written in Go.**

[![Go Version](https://img.shields.io/github/go-mod/go-version/Klear-project/Eiga)](https://github.com/Klear-project/Eiga/blob/main/go.mod) [![License](https://img.shields.io/github/license/Klear-project/Eiga)](https://github.com/Klear-project/Eiga/blob/main/LICENSE) [![GitHub Release](https://img.shields.io/github/v/release/Klear-project/Eiga?sort=date&display_name=tag&style=flat)](https://github.com/Klear-project/Eiga/releases/latest) ![Platforms](https://img.shields.io/badge/platforms-Linux%20%7C%20macOS%20%7C%20Windows%20%7C%20Raspberry%20Pi-blue)

</div>

Eiga puts a browser UI and HTML5 player in front of the movies, shows, anime, and video folders you already keep on disk. It ships as a single static binary with no CGo dependencies, no metadata scraper, and no background transcoder.

## Main features

* Folder-driven libraries for movies, series/anime, and nested general video directories
* Embedded web UI and HTML5 player compiled directly into one binary
* HTTP Range (`206 Partial Content`) direct streaming and file downloads
* Pure-Go SQLite (`modernc.org/sqlite`) storage for user accounts, sessions, and watch progress
* Continue Watching tracking, recently added shelves, search, and automatic next-episode lookup
* Folder-local artwork discovery (`poster`, `cover`, `backdrop`, `fanart`) with placeholder fallbacks
* Sidecar `.srt` and `.vtt` subtitle discovery, converting `.srt` to WebVTT on the fly
* On-demand FFmpeg `-c copy` MP4 remuxing with an LRU disk cache when `?remux=true` is requested
* Google Cast sender integration using short-lived HMAC stream tokens
* Process-isolated JSON-RPC 2.0 backend hooks and frontend UI/theme extensions
* Small memory footprint (`0.73 MB` Go heap, `~15.4 MB` RSS at idle), suited for Raspberry Pi and low-power boards

## Downloads

Prebuilt archives and Linux distro packages (`.deb`, `.rpm`, and Arch Linux `.pkg.tar.zst`) with no CGo dependencies are published on [GitHub Releases](https://github.com/Klear-project/Eiga/releases/latest):

| Platform | Architecture | Release target | Packages |
| --- | --- | --- | --- |
| Linux (x86_64) | `amd64` | `linux-amd64` | `.tar.gz`, `.deb`, `.rpm`, `.pkg.tar.zst` |
| Linux (Raspberry Pi 3/4/5 64-bit, ARM servers) | `arm64` | `linux-arm64` | `.tar.gz`, `.deb`, `.rpm`, `.pkg.tar.zst` |
| Linux (Raspberry Pi 2/3/4 32-bit) | `armv7` | `linux-armv7` | `.tar.gz`, `.deb`, `.rpm`, `.pkg.tar.zst` |
| Linux (Raspberry Pi Zero / Pi 1) | `armv6` | `linux-armv6` | `.tar.gz`, `.rpm`, `.pkg.tar.zst` |
| Linux (32-bit x86 / RISC-V) | `386`, `riscv64` | `linux-386`, `linux-riscv64` | `.tar.gz`, `.deb`, `.rpm`, `.pkg.tar.zst` |
| macOS (Intel / Apple Silicon) | `amd64`, `arm64` | `darwin-amd64`, `darwin-arm64` | `.tar.gz` |
| Windows | `amd64`, `arm64` | `windows-amd64`, `windows-arm64` | `.zip` |
| FreeBSD | `amd64` | `freebsd-amd64` | `.tar.gz` |

Extract the archive and run `./eiga` (or `eiga.exe` on Windows). On first run, Eiga writes a default `config.toml` if one is missing, creates `./data` and `./plugins`, and starts listening on `http://localhost:8081`. Open that URL in a browser to create the initial administrator account.

When installing a `.deb`, `.rpm`, or `.pkg.tar.zst` package, Eiga is placed at `/usr/bin/eiga` with a default config at `/etc/eiga/config.toml`, a `eiga` system user, `/var/lib/eiga` as its working directory, and a `eiga.service` systemd unit (`sudo systemctl enable --now eiga`).

You can also install directly with Go:

```bash
go install github.com/Klear-project/Eiga/cmd/eiga@latest
```

### Docker and Compose

Multi-architecture images (`linux/amd64`, `linux/arm64`, `linux/arm/v7`) with FFmpeg bundled are published to GitHub Container Registry (`ghcr.io/klear-project/eiga`):

```bash
docker compose up -d
```

See [compose.yml](compose.yml). It exposes port `8081` and persists `./config`, `./data`, `./plugins`, and `./Media` under `/eiga` inside the container (running as UID/GID `1000:1000`).

Or run directly with `docker run`:

```bash
docker run -d --name eiga -p 8081:8081 \
  -v ./config:/eiga/config \
  -v ./data:/eiga/data \
  -v ./plugins:/eiga/plugins \
  -v ./Media:/eiga/Media \
  ghcr.io/klear-project/eiga:latest
```

## Development setup

### Prerequisites

- **Go** `1.27+` (see [go.mod](go.mod))
- **FFmpeg / FFprobe** (optional, only needed for `?remux=true` container remuxing)

### Building from source

1. Clone the repository:
   ```bash
   git clone https://github.com/Klear-project/Eiga.git
   cd Eiga
   ```

2. Build the binary:
   ```bash
   go build -o eiga ./cmd/eiga
   ```

3. Cross-compile for Raspberry Pi or other boards (`CGO_ENABLED=0`):
   ```bash
   # Raspberry Pi 3/4/5 (64-bit OS)
   CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o eiga ./cmd/eiga

   # Raspberry Pi 2/3/4 (32-bit Raspberry Pi OS)
   CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o eiga ./cmd/eiga

   # Raspberry Pi Zero / Pi 1
   CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6 go build -o eiga ./cmd/eiga
   ```

### Running and startup flags

Copy [config.toml.example](config.toml.example) to `config.toml` if you want to customize libraries before first launch, or run `./eiga` directly to generate one:

- `-config <path>`: path to the TOML config file (defaults to `config.toml`)
- `-addr <host:port>`: override `[server].address` from the config file

### Running tests and checks

Run `go vet` and the unit and integration test suite:

```bash
go vet ./...
go test -count=1 ./...
```

On Linux x86_64 (Go 1.27, `modernc.org/sqlite`), `TestMemory_BaselineIdleFootprint` measured `0.73 MB` of Go heap (`runtime.MemStats.Alloc` after `runtime.GC()`). Running the compiled `./eiga` binary directly with a fresh auto-generated `config.toml` and SQLite WAL database measured `15,768 kB` (`~15.4 MB`) resident set size (`VmRSS` in `/proc/<pid>/status`).

## Configuration

Relative paths in `config.toml` resolve against your current working directory, and absolute paths work as written. See [config.toml.example](config.toml.example) for the full default template:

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

When `media.scanned`, `playback.start`, or `playback.finish` fires, Eiga spawns `entry` as an isolated child process, writes a JSON-RPC 2.0 request to `stdin`, and reads the JSON-RPC response from `stdout`. Each invocation gets a 5 second timeout; if a script hangs, Eiga kills its process group or process tree so orphaned child commands do not stick around.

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

When you start casting, the web client requests a short-lived HMAC stream token from `/api/media/:id/stream-token` and sends `/media/:id?token=...&remux=true` (along with any discovered WebVTT tracks) to the receiver.

## License

[![GNU AGPLv3](https://img.shields.io/badge/License-AGPL_v3-blue.svg)](https://www.gnu.org/licenses/agpl-3.0.en.html)

Eiga is licensed under the GNU Affero General Public License v3.0 (`AGPL-3.0`). You may copy, distribute, and modify the software under the terms of the AGPL-3.0, including making source code available to users who interact with modified versions over a network. See [LICENSE](LICENSE) for the full license text.
