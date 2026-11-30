# Eiga — MVP Specification

**Project:** Eiga  
**Tagline:** Your media. Your space.  
**Repository:** `eiga`  
**Type:** Open-source, self-hosted media server  
**License:** MIT (proposed)

## 1. Overview

Eiga is a lightweight, self-hosted media server for organizing and streaming personal video collections through a browser-based interface.

It supports movies, series, anime, documentaries, concerts, music videos, home videos, educational videos, sports recordings, and other user-defined video collections.

Eiga should adapt to the user's existing media organization rather than force every file into a rigid category structure.

### Core principles

- Keep idle memory footprint and background CPU usage extremely low.
- Prefer the Go standard library and avoid unnecessary dependencies.
- Do not use a heavyweight frontend framework.
- Stream files directly; never load entire videos into memory.
- Avoid transcoding during normal playback.
- Make library locations configurable.
- Keep the media catalogue filesystem-driven.
- Store accounts, sessions, settings, and watch progress in SQLite.
- Keep the backend independent of the frontend.

## 2. MVP scope

- Multiple independently configured media libraries.
- Flexible directory and folder browsing.
- Discovery of movies and episodic series.
- General-purpose video collections.
- Artwork discovery.
- User authentication and separate watch histories.
- Continue Watching and Recently Added.
- Dedicated video player.
- Resume playback and progress tracking.
- Next Episode for episodic content.
- HTTP Range streaming and seeking.
- Sidecar subtitles (.srt, .vtt) discovery and WebVTT playback.
- Ephemeral stream tokens for casting and media requests.
- Download from the player.
- Browser-based Google Cast sender support for compatible Chromecast devices.
- Responsive desktop and mobile web interface.
- Process-isolated plugin system (JSON-RPC lifecycle hooks, frontend extensions).
- TOML configuration.

Do not add features outside this scope unless required for correctness, security, or a working MVP.

## 3. Technology

| Component | Technology |
|---|---|
| Backend | Go |
| Frontend | HTML, CSS, vanilla JavaScript |
| Database | SQLite |
| Configuration | TOML |
| Playback | HTML5 Video |
| Streaming | Go HTTP server with Range support |
| Media inspection | FFprobe, only when needed |
| Container remuxing | FFmpeg, only when required |
| Authentication | Server-side sessions |
| Password hashing | bcrypt |
| Plugin runtime | Process-isolated child processes + JSON-RPC 2.0 |

Prefer standard-library functionality and existing dependencies already present in the project. Any new dependency must have a clear, necessary justification.

## 4. Architecture

Keep the architecture small and modular:

```text
eiga/
├── cmd/
│   └── eiga/
│       └── main.go
├── internal/
│   ├── config/
│   ├── server/
│   ├── auth/
│   ├── database/
│   ├── library/
│   ├── scanner/
│   ├── media/
│   ├── streaming/
│   ├── progress/
│   └── plugin/
├── web/
│   ├── index.html
│   ├── css/
│   ├── js/
│   └── assets/
├── plugins/
├── data/
├── config.toml
├── go.mod
└── README.md
```

Do not create a package for every small operation. Reuse existing code and keep abstractions proportional to actual needs.

## 5. Libraries and configuration

A library is a named collection with a type and filesystem path. Support multiple libraries of the same type, each with its own path.

Initial library types may include Movies, Shows, and Videos. These are organizational presets, not restrictions. Anime and documentary series use the same episodic model as other shows. Users should be able to name libraries as they wish.

Example configuration:

```toml
[server]
address = ":8081"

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

[media.scanner]
scan_interval_seconds = 300

[casting]
enabled = true

[plugins]
enabled = true
directory = "./plugins"
```

Requirements:
- Relative paths resolve against the application working directory; absolute paths are supported.
- Libraries can be enabled or disabled independently.
- Validate paths and permissions at startup.
- A broken library must not prevent valid libraries from loading.
- Provide manual scanning.
- Never hardcode media locations.

## 6. Filesystem organization and scanning

Support conventional media layouts without requiring one exact naming convention.

### Movies

```text
Movies/
├── Interstellar (2014)/
│   ├── poster.jpg
│   ├── backdrop.jpg
│   └── Interstellar (2014).mkv
├── Inception (2010)/
│   ├── poster.jpg
│   └── Inception (2010).mp4
└── Standalone Movie.mp4
```

Treat each movie as a standalone item. Support a movie inside its own folder and a file directly in the library root. Extract title and year from names when reasonably possible.

### Episodic series

```text
TV Shows/
└── Breaking Bad/
    ├── poster.jpg
    ├── backdrop.jpg
    ├── Season 01/
    │   ├── S01E01.mkv
    │   └── S01E02.mkv
    └── Season 02/
        ├── S02E01.mkv
        └── S02E02.mkv
```

Support series, seasons, and episodes. Recognize common numbering patterns such as `S01E01` and `Season 01`; sort numerically. Anime, documentary series, and ordinary TV shows all use this same model. Do not implement special OVA or Specials categories or separate handling.

### General video collections

```text
Videos/
├── Travel/
│   ├── Japan Trip/
│   │   └── Day 01.mp4
│   └── Kerala/
│       └── Beach.mp4
├── Concerts/
│   ├── Live Performance 01.mkv
│   └── Live Performance 02.mp4
└── Educational/
    └── Tutorial 01.mp4
```

Preserve arbitrary folder nesting and allow users to browse it. Videos in these libraries do not need movie, season, or episode metadata.

### Scanner behavior

- Scan enabled libraries at startup and on demand.
- Optionally rescan periodically; avoid unnecessary continuous polling.
- Discover supported video files and artwork.
- Handle inaccessible directories and malformed naming gracefully.
- Do not inspect every media file with FFprobe during each scan.
- Do not read whole media files into memory.
- Keep scanner CPU, memory, and filesystem activity low.

Initial extensions:

```text
.mp4 .mkv .webm .mov .m4v .avi .ts
```

The extension is not proof of codec or playback compatibility.

### Artwork

Recognize case-insensitive filenames `poster.jpg`, `backdrop.jpg`, `cover.jpg`, and `fanart.jpg`. Support JPG, JPEG, PNG, and WebP. Artwork is optional; show a consistent placeholder when absent. Do not require online metadata or artwork services in the MVP.

### Subtitles

Discover local sidecar subtitles named `<basename>.<lang>.srt`, `<basename>.<lang>.vtt`, `<basename>.srt`, or `<basename>.vtt` (e.g. `Movie.en.srt`). Parse and serve converted to WebVTT on-the-fly for HTML5 `<track>` tags.

### Media duration

During scans, duration is left 0 or null to avoid calling FFprobe on every file. Duration is discovered lazily when media is first inspected/played or reported by the client video element.

### Stable IDs

Generate media IDs from a stable library identifier and normalized relative path, not an absolute filesystem path. Changing a library's root should not automatically invalidate watch progress.

## 7. Media model

Use a small shared model:

- **Library:** ID, name, type, root path, enabled.
- **Media item:** ID, library ID, parent ID, type, title, relative path, artwork, duration, optional year.
- **Series:** ID, title, artwork.
- **Season:** ID, series ID, number, optional title.
- **Episode:** ID, season ID, number, title, relative path.

Media types should cover only what the application needs, such as Movie, Series, Season, Episode, Video, and Folder.

The filesystem is the source of truth for the media catalogue. To provide fast search, pagination, recently added queries, and sorting without repeatedly spinning up disks or walking large trees on every API call, library scans persist a lightweight catalogue cache in SQLite (`media_items` table with file path, size, modification time, and metadata). Scans only refresh changed entries.

## 8. Database and user accounts

Use SQLite for catalogue caching, users, sessions, watch progress, and settings.

Suggested fields:

- **Users:** ID, username, password hash, created timestamp.
- **Sessions:** ID, user ID, hashed session token, created timestamp, expiry timestamp.
- **Watch progress:** user ID, media ID, position, duration, last-watched timestamp, completed flag.
- **Settings:** user ID, key, value.

Enforce a unique constraint on `(user_id, media_id)` for watch progress.

On first run, show account setup if no users exist. The first account becomes the administrator.

Support registration, login, and logout. Hash passwords with bcrypt. Generate cryptographically random session tokens and store only their hashes. Use HttpOnly, SameSite=Lax cookies and Secure cookies when HTTPS is enabled. Use an approximately 30-day session lifetime.

Derive user identity only from the authenticated server-side session. Never trust a client-supplied user ID.

## 9. Frontend

Use HTML, CSS, and vanilla JavaScript. Keep the interface responsive and lightweight.

### Navigation

- Home
- Configured libraries
- Search
- Profile

Display configured libraries dynamically rather than hardcoding anime, movies, or TV categories.

### Home

Include Continue Watching, Recently Added, and library shortcuts. A simple featured item is optional. Do not build complex recommendation algorithms.

### Library browsing

- Poster or thumbnail grid where artwork exists.
- Folder browsing for general video collections.
- Sorting by name and recently added; year where available.
- Clear empty and loading states.
- Detail views for movies and series.

### Detail views

- **Movies:** title, optional year and duration, artwork, watch state, Play/Resume.
- **Series:** series artwork, season selector, episode list, and per-episode progress.
- **General videos:** title, folder location, optional artwork and duration, Play/Resume.

### Search

Search the locally discovered catalogue across all enabled libraries. Include movies, series, episodes, and general videos.

## 10. Dedicated player and progress

Provide a dedicated player page with HTML5 video, media title, episode title where applicable, back navigation, play/pause, seek, volume, fullscreen, progress display, subtitle track selection (with off/default options), Next Episode when applicable, Download, and Cast when available.

### Progress

Save progress periodically and on pause, seek, navigation away, and playback end. Avoid excessive database writes; throttle periodic updates.

Resume from the saved position. Mark an item completed at approximately 90% of its duration.

Continue Watching should show incomplete items. Completed items should not appear there unless replayed.

### Next Episode

For episodic content, find the next episode numerically, including across seasons. Do not cross into another series or unrelated folder. Hide or disable the control when no next episode exists.

Standalone movies and videos have no Next Episode control.

### Download

Download is available only from the player. Preserve the original filename, stream large files, require authentication, and enforce the same path and access checks as playback.

## 11. Streaming and media compatibility

Use Go HTTP streaming and support:
- HTTP Range requests and `206 Partial Content`.
- Seeking.
- Large files without whole-file buffering.
- Correct content types and response headers.
- Authentication and authorization for every media request.

Serve original files whenever the client supports the container and codecs. Do not transcode by default.

Use FFprobe only when playback or casting compatibility needs to be checked. Inspect container, video/audio codecs, resolution, duration, and available streams.

### Optional remuxing

If a supported codec is inside a browser-incompatible container, remux without re-encoding when possible:

```bash
ffmpeg -hide_banner -loglevel error -y \
  -i input \
  -map 0:v:0 \
  -map 0:a:0? \
  -c copy \
  -movflags +faststart \
  output.mp4
```

Requirements:
- Never modify the original.
- Use the configurable cache directory.
- Reuse validated cached outputs.
- Enforce LRU cache eviction when total cache size exceeds `max_cache_gb`.
- Write to a temporary file and atomically rename after success.
- Invoke FFmpeg with an argument array, never shell interpolation.
- Run only when playback requires it.
- Handle unsupported streams and remux failures gracefully.

Allow executable paths to be configured through `EIGA_FFMPEG` / `WEEBSTREAM_FFMPEG` and `EIGA_FFPROBE` / `WEEBSTREAM_FFPROBE`.

### Media authentication & stream tokens
Media streaming endpoints (`/media/:id`) accept session cookies or a signed, short-lived media stream token (`?token=...`). Authenticated clients generate these tokens when preparing playback or Chromecast casting sessions, allowing receivers that do not transmit cookies to stream securely.

## 12. Chromecast

Support browser-based casting to compatible Chromecast receivers using the Google Cast Web Sender SDK.

The Chromecast 3rd generation is a receiver, not an Android TV device; it receives media sessions from a sender and does not install an Eiga app.

The web client should:
- Show Cast controls when the SDK and a receiver are available.
- Discover receivers and start/stop sessions.
- Send a media URL reachable by the Chromecast.
- Show casting state.
- Support play/pause and seeking where available.
- Synchronize progress with Eiga.

The server and Chromecast must communicate over the local network. Never send `localhost` URLs to the receiver. Advertise a reachable server address.

Initially prioritize compatible H.264/AAC media in MP4 containers. Inspect compatibility before casting. Use remuxing only where appropriate; do not promise universal codec support.

A custom receiver and native mobile sender apps are outside the MVP. Start with the supported browser sender flow.

## 13. Plugin system

Eiga provides a lightweight, process-isolated plugin system for extending backend metadata/notifications and injecting frontend themes and UI controls without compromising Eiga's low memory footprint.

### Structure
Each plugin lives in its own subdirectory under `./plugins/<plugin-id>/` with a `manifest.json`:

```json
{
  "id": "discord-notify",
  "name": "Discord Notifier",
  "version": "1.0.0",
  "description": "Notifies Discord channels when new media is added or playback finishes",
  "entry": "./notify.sh",
  "hooks": ["media.scanned", "playback.finish"],
  "client": {
    "script": "client.js",
    "style": "theme.css"
  }
}
```

### Backend: Subprocess & JSON-RPC
- Plugins can be written in any language (Go, Python, Node, Shell script).
- When a hook triggers, Eiga invokes the plugin executable with JSON-RPC 2.0 over standard I/O:
  `{"jsonrpc": "2.0", "method": "media.scanned", "params": {"media": {...}}}`
- Supported lifecycle hooks:
  - `media.scanned`: fired when media item is discovered/updated; can enrich title, year, or artwork path.
  - `playback.start`: fired when playback begins.
  - `playback.progress`: throttled progress reports.
  - `playback.finish`: fired when an item reaches completed status (>90%).
- Process supervision:
  - Hooks execute with a strict 5-second timeout to avoid stalling server operations.
  - Failures in a plugin never crash Eiga or corrupt the database.

### Frontend: Client extensions
- Eiga serves plugin client scripts and styles at `/api/plugins/:id/assets/*`.
- Loaded plugins are injected into the frontend shell, providing access to `window.eiga`:
  - `eiga.registerTheme({ id, name, cssPath })`
  - `eiga.registerPlayerButton({ id, icon, tooltip, onClick(media) })`
  - `eiga.registerDetailPanel({ id, title, render(container, media) })`
  - `eiga.registerMenuItem({ id, label, onClick() })`

## 14. API

Use a consistent REST API with JSON responses and appropriate status codes.

```text
GET  /api/auth/status
POST /api/auth/setup
POST /api/auth/register
POST /api/auth/login
POST /api/auth/logout
GET  /api/auth/me

GET  /api/libraries
GET  /api/libraries/:id
POST /api/libraries/:id/scan

GET  /api/media
GET  /api/media/:id
GET  /api/media/:id/episodes
GET  /api/media/:id/subtitles
GET  /api/media/:id/stream-token
GET  /api/media/:id/metadata

GET  /media/:id
GET  /media/:id/subtitles/:sub_id

GET  /api/progress
POST /api/progress
GET  /api/history

GET  /api/search?q=

GET  /api/plugins
POST /api/plugins/:id/reload
GET  /api/plugins/:id/assets/*
```

Validate inputs, authenticate protected endpoints, do not expose absolute filesystem paths, use stable media IDs, return safe errors, and enforce authorization on media streams as well as JSON APIs.

## 15. Security

- bcrypt password hashing.
- Cryptographically random session tokens; store hashes.
- HttpOnly cookies and appropriate SameSite/Secure settings.
- CSRF protection for state-changing cookie-authenticated requests.
- Authentication and authorization on media requests.
- Path traversal prevention and strict library-root validation.
- Safe path resolution; never allow arbitrary filesystem access.
- Safe FFmpeg invocation without shell interpolation.
- Process isolation and execution timeouts on plugins.
- Input and request-size validation.
- Session expiration and invalidation.
- User-scoped progress and history.

## 16. Performance requirements

Low resource usage is a core product requirement, not a deployment afterthought.

The previous prototype reportedly ran at approximately **10 MB RAM**. Treat that as a performance reference to investigate and preserve where feasible, not a guaranteed measurement.

- Measure baseline idle RSS and document the measurement method.
- Avoid heavyweight dependencies and frameworks.
- Avoid unnecessary goroutines, timers, background workers, and caches.
- Do not preload media metadata or video data into memory unnecessarily.
- Stream files directly from disk.
- Keep SQLite queries and writes efficient.
- Throttle progress updates.
- Make periodic scanning configurable and conservative by default.
- Avoid running FFprobe or FFmpeg unless needed.
- Profile memory and CPU before adding optimization complexity.
- Report actual idle and playback memory usage in release notes.

Do not introduce transcoding, large in-memory caches, or resource-intensive services into the MVP.

## 17. Deployment

1. Obtain the Eiga binary.
2. Start Eiga (`./eiga`). If `config.toml` is absent, Eiga generates a default configuration file automatically and creates `./data`.
3. Open the web interface at the address printed to stdout (default `http://localhost:8081`).
4. Create the first account (administrator).
5. Customize library paths in `config.toml` or the UI as needed.

```bash
./eiga
```

Provide clear startup errors for invalid configuration, database failures, and inaccessible library paths.

Document installation, configuration, supported directory layouts, playback compatibility, casting requirements, and troubleshooting.

## 18. Out of scope for MVP

- Online plugin marketplace / automatic installer (local discovery and drop-in plugins are supported).
- Automatic online metadata retrieval without plugins.
- Machine-learning recommendations.
- Default or background transcoding.
- Hardware-accelerated transcoding.
- Native Android or iOS applications.
- Native Apple TV application.
- Samsung Tizen or LG webOS applications.
- Multi-server federation.
- Cloud streaming infrastructure.
- Complex roles and permissions.
- Advanced analytics.
- Live television.
- Music streaming.
- Automated subtitle downloading.

## 19. Development milestones

1. **Foundation:** Configuration, SQLite, HTTP server, authentication, and sessions.
2. **Libraries:** Configurable libraries, movie and series scanning, general folder browsing, artwork, stable IDs, and API.
3. **Plugins & Extensions:** Plugin discovery (`./plugins`), manifest validation, JSON-RPC hook runner, frontend asset serving, and `window.eiga` client API.
4. **Frontend:** Home, dynamic library navigation, folder browsing, details, search, Continue Watching, and plugin UI hooks.
5. **Playback:** Dedicated player, Range streaming, seeking, resume, progress, Next Episode, WebVTT subtitles, ephemeral tokens, and download.
6. **Casting:** Browser sender integration, receiver discovery, reachable media URLs, controls, and progress synchronization.
7. **Validation and release:** Security review, memory/CPU profiling, error handling, documentation, and release builds.

## 20. Acceptance criteria

### Libraries
- Multiple independent libraries work, including multiple libraries of the same type.
- Paths are configurable.
- Manual scanning discovers new media.
- Artwork is displayed when present.
- Seasons and episodes are numerically sorted.
- General video folders remain browsable.
- Anime uses the same episodic model as other series.
- No OVA or Specials-specific implementation exists.

### Plugins
- Discovers valid plugins in `./plugins` with `manifest.json`.
- Dispatches `media.scanned`, `playback.start`, `playback.progress`, and `playback.finish` hooks over JSON-RPC.
- Plugin crashes or timeouts do not crash Eiga or stall scans/playback.
- Serves plugin scripts/styles and initializes `window.eiga` API in the frontend.

### Accounts
- First-run setup works.
- Registration, login, and logout work.
- Sessions persist and expire.
- Each user has independent watch progress and history.

### Playback
- Compatible H.264/AAC MP4 plays.
- Range seeking works.
- Resume works.
- Sidecar subtitles (.srt / .vtt) display in player and can be switched/disabled.
- Ephemeral stream tokens authorize media and subtitle streams.
- Progress is saved without excessive writes.
- Completion is detected.
- Next Episode works within a series.
- Download works from the player.
- Standalone videos do not show Next Episode.

### Casting
- Compatible receivers are detected.
- Chromecast can reach the server.
- Compatible media can be cast.
- Playback controls work.
- Progress is synchronized.

### Quality and performance
- No unnecessary background work.
- No whole-file buffering.
- Memory and CPU usage are measured.
- Startup and scan failures are handled gracefully.
- The project can be installed using its documentation.

---

## Product definition

**Eiga is a lightweight, open-source, self-hosted media server built with Go. It organizes and streams movies, series, anime, documentaries, concerts, home videos, and other personal video collections through one flexible interface.**

Eiga should adapt to the user's media collection rather than dictate how it must be organized.

**Eiga — Your media. Your space.**
