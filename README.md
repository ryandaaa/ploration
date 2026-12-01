# Ploration

A lightweight, pure-Go (zero-cgo, zero-WebView) **1:1 File Explorer** and **all-in-one multimedia & document reader** built with **MyGo Native UI** (`github.com/egoist/mygo`) across Desktop (Linux, macOS, Windows) and Mobile.

## Features
- **Windows File Explorer 1:1 Workspace**:
  - **Tabs & Integrated History**: Multiple tabs (`Ctrl+T`, `Ctrl+W`, `Ctrl+Tab`); double-clicking Video, Music, PDF, Markdown, or EPUB opens inside the active tab so `Back` (`Alt+Left`) returns straight to the folder. Non-media files open with the OS default app.
  - **Navigation & Search**: Quick Access (`Home`, `Desktop`, `Downloads`, `Documents`, `Music`, `Pictures`, `Videos`, pinned folders), expandable Folder Tree, Drives/Volumes, clickable Breadcrumb bar + editable path (`Ctrl+L` / `Alt+D`), and recursive folder search.
  - **Views, Multi-Select & Preview Pane**: **Details** (resizable/sortable *Name*, *Date modified*, *Type*, *Size*), **List**, and **Grid Icons** (async image, PDF page-1, and EPUB cover thumbnails); multi-select (`Click`, `Ctrl+Click`, `Shift+Click`, `Ctrl+A`, Marquee drag-box); right-panel live **Preview Pane** (`Alt+P`).
  - **Full File Operations**: New Folder (`Ctrl+Shift+N`), New File, Cut/Copy/Paste synced with OS clipboard + Copy as Path (`Ctrl+Shift+C`), Conflict Resolution dialog (*Replace*, *Skip*, *Keep Both*, *Apply to all*, *Cancel*), Inline Rename (`F2`), OS Trash (`Del`) & Permanent Delete (`Shift+Del`), Drag & Drop onto subfolders/tabs/breadcrumbs/sidebar, Undo/Redo (`Ctrl+Z`/`Ctrl+Y`), Compress to ZIP / Extract All, Properties (`Alt+Enter`), Context Menus, and Mobile (`< 720dp`) touch bar.
- **Video (`MP4`, `MKV`, `WebM`, `MOV`, `AVI`)**: Zero-cgo `libmpv` software-rendered GPU bitmap player via `purego` (`internal/videoplayer`) with MyGo `ui/video` fallback, speed/volume/seek/resume, auto-pausing Music.
- **Music (`MP3`, `FLAC`, `OGG`, `WAV`, `M4A`, `AAC`)**: Pure-Go audio streaming (`internal/audioplayer`), folder auto-queue, ID3 tags, shuffle/repeat/speed, OS media keys/MPRIS, and persistent Mini-Player.
- **PDF (`PDF`), Markdown (`MD`), & EPUB (`EPUB 2/3`)**: Zero-cgo PDFium renderer (`internal/pdf`), native Markdown (`internal/markdown`), and pure-Go EPUB reader (`internal/epub`) with TOC, full-text search, bookmarks, colored highlights, and notes stored in zero-cgo SQLite (`internal/store`).

## Requirements & Running
- **Go 1.27.4+** (`mygo` CLI v0.10.0)
- **Linux runtime**: `libgtk-3-0` (or `libgtk-3-0t64`), `libmpv2` (optional for video), and `libpdfium.so` (bundled automatically inside `.deb` releases).

```bash
# Run full test suite (with race detector)
go test -race ./...

# Build Linux .deb, .rpm, .tar.gz and verify packaging locally
PLATFORMS="linux/amd64" ./scripts/build.sh

# Install the generated Debian package locally
sudo apt-get install -y ./build/linux-amd64/ploration_*_amd64.deb
ploration
```

## GitHub Actions CI & Releases
Workflow `.github/workflows/build.yml` runs on push (`main`, `setup/environment`, `feat/**`), pull requests, manual dispatch, and `v*` tags:
1. Runs `go vet` and `go test -race`.
2. Builds verified `linux/amd64` and `linux/arm64` `.deb` / `.rpm` / `.tar.gz` packages with `libpdfium.so` bundled and **no WebKitGTK dependency**.
3. Installs the generated `.deb` on `ubuntu-latest` and verifies startup under `xvfb-run`.
4. Uploads downloadable `.deb` packages under **Actions -> Build & Package Ploration -> Artifacts** (and attaches them to **GitHub Releases** on `v*` tags or `create_release: true`).
