# WannaWave

A lightweight, zero-cgo all-in-one multimedia and reader application built in pure Go with **MyGo Native UI** (`github.com/egoist/mygo`), styled after Kero's **Paper / Petal** aesthetic across Desktop (Linux, macOS, Windows) and Mobile (Android, iOS).

## Features
- **Video (`MP4`, `MKV`, `WebM`, `MOV`, `AVI`)**: Zero-cgo `libmpv` software-rendered GPU bitmap player via `purego` (`internal/videoplayer`), with automatic fallback to MyGo's native `ui/video` (GStreamer / AVFoundation / Media Foundation), speed control, volume/mute, seek, and timestamp resume. Automatically pauses background music when a video opens.
- **Music (`MP3`, `FLAC`, `OGG`, `WAV`, `M4A`, `AAC`)**: Pure-Go streaming audio via `mygo/audio` (`internal/audioplayer`), folder auto-queue, ID3 tag metadata, shuffle, repeat (`off` / `all` / `one`), pitch-preserving speed control, OS `NowPlaying` media keys/MPRIS integration, and a persistent **Mini-Player bar** while reading.
- **PDF (`PDF`)**: Zero-cgo **PDFium** via `purego` (`internal/pdf`) with LRU page cache, zoom, outline/TOC, full-text search with bounding boxes, click-to-select phrases, colored highlights, bookmarks, and notes.
- **Markdown (`MD`, `Markdown`)**: Native GPU-rendered Markdown via `mygo/ui/markdown` (`internal/markdown`) with hierarchical Outline/TOC, block-accurate search, local image loading, safe relative link navigation, and Paper/Light/Sepia/Dark reader themes.
- **EPUB (`EPUB 2/3`)**: Pure-Go EPUB parser (`internal/epub`) supporting metadata, cover & inline images, NCX/EPUB3 Nav TOC, chapter navigation, full-book search, click-to-highlight blocks, bookmarks, notes, font sizing, and reader themes.
- **Persistence (`internal/store`)**: Zero-cgo SQLite database storing recent files, resume positions, bookmarks, highlights, notes, music queue, and UI preferences.
- **Adaptive Kero-Inspired UI**: 3-column desktop layout (collapsible Recent/Library sidebar, floating rounded main card, collapsible contextual TOC/Marks/Notes/Queue inspector), `Ctrl/Cmd+K` Quick Switcher, and responsive mobile Drawer + Sheet (`< 720dp`).

## Requirements & Running
- **Go 1.27.4+** (`mygo` CLI v0.10.0)
- **Linux runtime**: `libgtk-3-0`, `libmpv2` (or GStreamer), and `libpdfium.so` in `~/.local/lib` (automatically configured by `.agents/environment.json`).

```bash
# Run tests (including race detector & headless UI tests)
go test -race ./...

# Run live in development mode
go tool mygo dev

# Package for Linux / Windows / macOS
go tool mygo build
```
