# Handoff

Base: `b73bb43` (release `v0.1.0-build.21`). Snapshot ini WIP, `go vet ./...` lolos, `go test` BELUM dijalankan setelah edit terakhir.

## Sudah rilis
- Hover/drag tanpa border (build.18)
- Tema Monochrome, dropdown `flatSelect`, panel kanan kontekstual (build.21)

## 8 request: status

| # | Item | Status |
|---|------|--------|
| 1 | Animasi buka/tutup popup & dropdown | Sebagian: `elevation.go` (`animatePopup`, `flatSelect`), `overlays.go` (palette, settings). Belum: context menu, New Item, Conflict, Confirm Delete, Properties, progress banner, menu chevron di `explorer_ui.go` |
| 2 | Resize kolom Details + header rata kiri | Belum. State `ColDragCol`/`ColDragStartW` sudah ada. Perlu: `Name` pakai `Grow(1)` sehingga `ColWidths[0]` diabaikan; header pakai `.Justify(ui.Start)`; samakan padding header (0,12) dengan baris (0,8); `explorerDetailsHeader`, `colDividerDrag`, `sortHeaderBtn` |
| 3 | Satu pill address+search, klik untuk ketik path, chevron ke subfolder | Sebagian: nav pill, klik-untuk-edit, chevron klik (`OpenBreadcrumbChevron`). Belum: render popup `ChevOpen` di `explorerOverlays` (animasi, clamp, "No subfolders", Escape/klik luar) |
| 4 | Image viewer (PNG/JPG/WebP/GIF/BMP/TIFF) | Kode ada: `model.go`, `app.go`, `viewers.go`, `layout.go`, `icons.go`, `theme.go`. Belum dites |
| 5 | "Open in New Tab" untuk file | `OpenPathInNewTab` sudah ada di `explorer_ctrl.go`. Belum: tampilkan di `explorerContextMenu` dan `inspectorPreview` untuk file media |
| 6 | Rename WannaWave jadi Ploration | Belum (hanya judul window di `app.go`). Sisanya: `go.mod`, import, `mygo.json`, `scripts/build.sh`, workflow, UI, docs. Cari dengan `git grep -il wannawave` (34 file) |
| 7 | Pilihan warna keluar dialog | `flatSelect` kini scroll (MaxHeight 220) di Surface Tint. Perlu cek selector highlight PDF/EPUB di `viewers.go` |
| 8 | Delete gagal di Linux | `explorer.TrashOS` (XDG Trash) di `ops.go`, undo di `undo.go`, dipasang di `initExplorer()`. Belum dites |

## Langkah lanjut
1. `go vet ./... && go test -race -count=1 ./...`, perbaiki yang gagal.
2. Selesaikan item 1, 2, 3, 5 di `explorer_ui.go`.
3. Rename (item 6) terakhir agar diff tidak bercampur.
4. Tambah tes E2E untuk image viewer, trash, chevron, resize kolom. Ambil screenshot.
5. Push ke `main` memicu `.github/workflows/build.yml`.
