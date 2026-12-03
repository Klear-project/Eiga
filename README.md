# Eiga

A lightweight, self-hosted private media server written in Go for **Movies**, **TV Shows**, **Anime**, and **general Videos**, with SQLite authentication, per-user watch progress, and a clean web player.

## Features

- **Four Library Categories**: Dedicated sections for **Movies**, **TV Shows**, **Anime**, and **Videos**, loaded either from one shared root folder or separate directories per category.
- **Continue Watching Showcase**: Featured backdrop-merged Continue Watching banner with instant resume, next-episode queuing, and a secondary grid when multiple titles are in progress.
- **Embedded Single Binary**: Web UI assets are compiled directly into the `eiga` binary via `go:embed` with zero CGO (`modernc.org/sqlite`).
- **Multi-User Auth & Admin Gate**: Password-protected accounts (bcrypt + SHA-256 `HttpOnly` session cookies), first-user admin setup, configurable `allow_registration`, and private per-user progress/history.
- **Smart Library Scanner & Subtitles**: Supports `Season XX` / `SXX` folders, `SxxExx` / `1x02` / numeric episode sorting, `Movies`, `OVA`, `Specials`, nested video collections, `poster.*` / `backdrop.*` artwork, sidecar `.srt`/`.vtt` subtitles (converted on the fly to WebVTT), remote subtitle search & download via **OpenSubtitles** and **SubSource** (with read-only fallback cache), and periodic/manual rescans.
- **Browser Compatibility Remuxing**: Automatically detects MPEG-TS streams inside `.mp4` files via `ffprobe` and remuxes them with `ffmpeg` into an LRU-bounded local cache (`max_cache_gb`).
- **Google Cast & Plugins**: Ephemeral HMAC stream tokens for Google Cast and process-isolated JSON-RPC 2.0 / frontend UI plugins.

---

## Prerequisites

1. **Go 1.27 or newer** (see `go.mod`)
   - Download from [go.dev/dl](https://go.dev/dl/)
   - Verify with `go version`

2. **FFmpeg and FFprobe** *(recommended, required for `.mp4` MPEG-TS compatibility remuxing)*
   - **Windows** (`winget`):
     ```powershell
     winget install Gyan.FFmpeg
     ```
   - **macOS** (`Homebrew`):
     ```sh
     brew install ffmpeg
     ```
   - **Debian / Ubuntu / Raspberry Pi OS**:
     ```sh
     sudo apt update && sudo apt install -y ffmpeg
     ```
   - Optional environment variable overrides if not on `PATH`: `EIGA_FFMPEG` and `EIGA_FFPROBE`.

---

## Setup & Build

1. **Copy `config.toml.example` to `config.toml`**:
   - Linux / macOS: `cp config.toml.example config.toml`
   - Windows (PowerShell): `Copy-Item config.toml.example config.toml`

2. **Edit `config.toml`** to point to a shared `[media].root` folder or individual directories (`movies`, `tv`, `anime`, `videos`).

3. **Build the binary**:
   - Linux / macOS:
     ```sh
     go build -o eiga ./cmd/eiga
     ```
   - Windows:
     ```powershell
     go build -o eiga.exe ./cmd/eiga
     ```

4. **Run the server** *(auto-generates `config.toml` if missing; static assets are embedded)*:
   - Linux / macOS: `./eiga`
   - Windows: `.\eiga.exe`

### Docker and Compose

Multi-architecture images (`linux/amd64`, `linux/arm64`, `linux/arm/v7`) with FFmpeg bundled are published to `ghcr.io/klear-project/eiga`:

```bash
docker compose up -d
```

See [compose.yml](compose.yml) (exposes port `8082` and mounts `./config`, `./data`, `./plugins`, and `./Media` under `/eiga`).

### Subtitle Providers (OpenSubtitles & SubSource)

Configure `[subtitles.opensubtitles]` and/or `[subtitles.subsource]` in `config.toml` (or via environment variables) to search and download `.srt`/`.vtt` subtitles directly from the player:

- **OpenSubtitles** (`api_key`, `user_agent`, plus `username` / `password` for Bearer JWT downloads): `EIGA_OPENSUBTITLES_API_KEY`, `EIGA_OPENSUBTITLES_USER_AGENT`, `EIGA_OPENSUBTITLES_USERNAME`, `EIGA_OPENSUBTITLES_PASSWORD`
- **SubSource** (`api_key`): `EIGA_SUBSOURCE_API_KEY`

Downloaded subtitles are saved as `<video>.<lang>.(srt|vtt)` beside the video file, or under `[subtitles].cache_path` (`./data/subtitles`) when media directories are read-only.

5. **Open in your browser**:
   Visit `http://localhost:8082` (or the address configured in `config.toml`) and create your first user account.

---

## CLI Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-config` | `config.toml` | Path to TOML configuration file |
| `-addr` | `:8082` *(if no config)* | Listen address |
| `-media` | `./Media` *(if no config)* | Shared media root folder |
| `-movies` | *(empty)* | Override Movies directory |
| `-tv` | *(empty)* | Override TV Shows directory |
| `-anime` | *(empty)* | Override Anime directory |
| `-videos` | *(empty)* | Override general Videos directory |
| `-db` | `./data/eiga.db` *(if no config)* | Path to SQLite database file |

---

## Media Directory Layout

When using a shared `[media].root` folder:

```text
Media/
├── Movies/
│   ├── Inception (2010)/
│   │   ├── poster.jpg
│   │   ├── backdrop.png
│   │   └── Inception.mp4
│   ├── Arrival.mkv
│   └── Arrival.jpg                  # Optional poster for loose file
├── TV Shows/
│   └── Dark/
│       ├── poster.jpg
│       ├── backdrop.jpg
│       └── Season 01/               # Also supports S01, S1, etc.
│           ├── Dark.S01E01.mkv
│           └── Dark.S01E02.mkv
├── Anime/
│   └── Bleach/
│       ├── poster.jpg
│       ├── backdrop.png
│       ├── Season 01/
│       │   └── Episode 1.mp4
│       ├── Movies/
│       ├── OVA/
│       └── Specials/
└── Videos/
    ├── Home Clip.mp4
    └── Travel/                      # Subfolders scanned recursively
        ├── poster.jpg
        └── Kyoto/
            └── Day 1.mp4
```

- **Supported video extensions**: `.mp4`, `.m4v`, `.webm`, `.mkv`, `.mov`, `.avi`, `.ogv`
- **Supported artwork extensions**: `.jpg`, `.jpeg`, `.png`, `.webp`

---

## License

Licensed under the [GNU Affero General Public License v3.0](LICENSE).
