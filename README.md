# Eiga

A lightweight, self-hosted private media server written in Go for **Movies**, **TV Shows**, **Anime**, and **general Videos**, with SQLite authentication, per-user watch progress, and a clean web player.

## Features

- **Four Library Categories**: Dedicated sections for **Movies**, **TV Shows**, **Anime**, and **Videos**, loaded either from one shared root folder or separate directories per category.
- **Continue Watching Showcase**: Featured backdrop-merged Continue Watching banner with instant resume, next-episode queuing, and a secondary grid when multiple titles are in progress.
- **Multi-User Auth & History**: Password-protected accounts (bcrypt + SHA-256 `HttpOnly` session cookies), guided first-run account setup, and private per-user progress/history in SQLite.
- **Smart Library Scanner**: Supports `Season XX` / `SXX` folders, `SxxExx` / `1x02` / numeric episode sorting, `Movies`, `OVA`, `Specials`, standalone movie/video files, nested video collections, and `poster.*` / `backdrop.*` artwork.
- **Browser Compatibility Remuxing**: Automatically detects MPEG-TS streams inside `.mp4` files via `ffprobe` and remuxes them with `ffmpeg` into cached, fast-start MP4 files.
- **Zero CGO Required**: Uses `modernc.org/sqlite` (pure Go SQLite).

---

## Prerequisites

1. **Go 1.22 or newer**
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

4. **Run the server** *(from the repository root so `./web` static assets are found)*:
   - Linux / macOS: `./eiga`
   - Windows: `.\eiga.exe`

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

Licensed under the [MIT License](LICENSE).
