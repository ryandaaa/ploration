package explorer

import (
	"bufio"
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"os"
	stdpath "path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"ploration/internal/model"
)

func ListDir(dir string, showHidden bool, field SortField, asc bool) ([]Entry, error) {
	if dir == "" {
		return nil, fmt.Errorf("empty directory path")
	}
	if _, _, isArc := SplitArchivePath(dir); isArc {
		return ListArchiveDir(dir, showHidden, field, asc)
	}
	abs, err := filepath.Abs(dir)
	if err == nil {
		dir = abs
	}
	raw, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(raw))
	for _, d := range raw {
		name := d.Name()
		hidden := strings.HasPrefix(name, ".")
		if hidden && !showHidden {
			continue
		}
		full := filepath.Join(dir, name)
		info, ierr := d.Info()
		if ierr != nil {
			info, _ = os.Stat(full)
		}
		out = append(out, entryFromInfo(name, full, d.IsDir(), hidden, info))
	}
	SortEntries(out, field, asc)
	return out, nil
}

func ListSubdirs(dir string, showHidden bool) ([]Entry, error) {
	all, err := ListDir(dir, showHidden, SortName, true)
	if err != nil {
		return nil, err
	}
	var dirs []Entry
	for _, e := range all {
		if e.IsDir {
			dirs = append(dirs, e)
		}
	}
	return dirs, nil
}

func entryFromInfo(name, full string, isDir, hidden bool, info os.FileInfo) Entry {
	var size int64
	var mode os.FileMode
	var modTime time.Time
	if info != nil {
		size = info.Size()
		mode = info.Mode()
		modTime = info.ModTime()
		isDir = info.IsDir()
	}
	ext := ""
	var mt model.MediaType
	if !isDir {
		ext = strings.ToLower(filepath.Ext(name))
		mt = model.MediaTypeForExt(name)
	}
	return Entry{
		Name:      name,
		Path:      full,
		Ext:       ext,
		TypeLabel: TypeLabelForPath(name, isDir),
		IsDir:     isDir,
		Hidden:    hidden,
		ReadOnly:  info != nil && mode.Perm()&0o200 == 0,
		Size:      size,
		ModTime:   modTime,
		Mode:      mode,
		MediaType: mt,
		IsImage:   !isDir && isImageExt(ext),
		IsArchive: !isDir && IsArchiveExt(name),
	}
}

func SortEntries(entries []Entry, field SortField, asc bool) {
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		var order int
		switch field {
		case SortDate:
			order = a.ModTime.Compare(b.ModTime)
		case SortType:
			order = cmp.Compare(strings.ToLower(a.TypeLabel), strings.ToLower(b.TypeLabel))
		case SortSize:
			order = cmp.Compare(a.Size, b.Size)
		default:
			order = cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		}
		if order == 0 {
			order = cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		}
		if order == 0 {
			order = cmp.Compare(a.Name, b.Name)
		}
		if !asc {
			return order > 0
		}
		return order < 0
	})
}

func TypeLabelForPath(name string, isDir bool) string {
	if isDir {
		return "File folder"
	}
	ext := strings.ToLower(filepath.Ext(name))
	switch model.MediaTypeForExt(name) {
	case model.MediaVideo:
		return upperExt(ext) + " Video"
	case model.MediaMusic:
		return upperExt(ext) + " Audio"
	case model.MediaPDF:
		return "PDF Document"
	case model.MediaMarkdown:
		return "Markdown Document"
	case model.MediaText:
		return "Text / Code File"
	case model.MediaWord:
		return "Word Document"
	case model.MediaEPUB:
		return "EPUB eBook"
	}
	switch ext {
	case ".zip":
		return "ZIP Archive"
	case ".tar", ".gz", ".tgz", ".bz2", ".xz", ".7z":
		return upperExt(ext) + " Archive"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg":
		return upperExt(ext) + " Image"
	case ".txt", ".log", ".csv", ".json", ".yaml", ".yml", ".toml", ".xml":
		return upperExt(ext) + " File"
	case ".go", ".py", ".js", ".ts", ".rs", ".c", ".h", ".cpp", ".sh":
		return upperExt(ext) + " Source"
	case "":
		return "File"
	default:
		return upperExt(ext) + " File"
	}
}

func upperExt(ext string) string {
	s := strings.TrimPrefix(strings.ToUpper(ext), ".")
	if s == "" {
		return "FILE"
	}
	return s
}

func isImageExt(ext string) bool {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
		return true
	default:
		return false
	}
}

func SplitStemExt(name string, isDir bool) (stem, ext string) {
	if isDir {
		return name, ""
	}
	ext = filepath.Ext(name)
	if ext == "" || ext == name {
		return name, ""
	}
	return strings.TrimSuffix(name, ext), ext
}

func FormatSize(bytes int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
		tb = 1024 * gb
	)
	switch {
	case bytes < kb:
		return fmt.Sprintf("%d B", bytes)
	case bytes < mb:
		return fmt.Sprintf("%.1f KB", float64(bytes)/kb)
	case bytes < gb:
		return fmt.Sprintf("%.1f MB", float64(bytes)/mb)
	case bytes < tb:
		return fmt.Sprintf("%.2f GB", float64(bytes)/gb)
	default:
		return fmt.Sprintf("%.2f TB", float64(bytes)/tb)
	}
}

func Breadcrumbs(dir string) []BreadcrumbSegment {
	if arc, inner, ok := SplitArchivePath(dir); ok {
		base := Breadcrumbs(arc)
		if inner == "" {
			return base
		}
		acc := ""
		for _, seg := range strings.Split(inner, "/") {
			if seg == "" {
				continue
			}
			if acc == "" {
				acc = seg
			} else {
				acc = acc + "/" + seg
			}
			base = append(base, BreadcrumbSegment{Label: seg, Path: JoinArchivePath(arc, acc)})
		}
		return base
	}
	clean := filepath.Clean(dir)
	if clean == "." || clean == "" {
		return nil
	}
	var out []BreadcrumbSegment
	cur := clean
	for {
		parent := filepath.Dir(cur)
		base := filepath.Base(cur)
		if parent == cur {
			lbl := cur
			if cur == "/" {
				lbl = "Root (/)"
			}
			out = append(out, BreadcrumbSegment{Label: lbl, Path: cur})
			break
		}
		out = append(out, BreadcrumbSegment{Label: base, Path: cur})
		cur = parent
	}
	slices.Reverse(out)
	return out
}

func ParentDir(dir string) (string, bool) {
	if arc, inner, ok := SplitArchivePath(dir); ok {
		if inner == "" {
			return filepath.Dir(filepath.Clean(arc)), true
		}
		parentInner := stdpath.Dir(inner)
		if parentInner == "." {
			parentInner = ""
		}
		return JoinArchivePath(arc, parentInner), true
	}
	clean := filepath.Clean(dir)
	parent := filepath.Dir(clean)
	if parent == clean {
		return clean, false
	}
	return parent, true
}

func SearchDir(ctx context.Context, root, query string, showHidden bool, limit int) ([]Entry, error) {
	if _, _, ok := SplitArchivePath(root); ok {
		return SearchArchiveDir(ctx, root, query, showHidden, limit)
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return ListDir(root, showHidden, SortName, true)
	}
	if limit <= 0 {
		limit = 250
	}
	var out []Entry
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, werr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if werr != nil {
			// Skip unreadable subdirectories rather than aborting the whole search.
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if p == root {
			return nil
		}
		name := d.Name()
		hidden := strings.HasPrefix(name, ".")
		if hidden && !showHidden {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.Contains(strings.ToLower(name), q) {
			info, _ := d.Info()
			out = append(out, entryFromInfo(name, p, d.IsDir(), hidden, info))
			if len(out) >= limit {
				return fs.SkipAll
			}
		}
		return nil
	})
	if err != nil && err != fs.SkipAll && ctx.Err() == nil {
		return out, err
	}
	return out, ctx.Err()
}

func QuickPlaces(pinned []string) []QuickPlace {
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "android" {
		if st, err := os.Stat("/storage/emulated/0"); err == nil && st.IsDir() {
			home = "/storage/emulated/0"
		}
	}
	var out []QuickPlace
	if home != "" {
		out = append(out, QuickPlace{ID: "home", Label: "Home", Path: home, Kind: "home"})
		xdg := readXDGDirs(home)
		candidates := []struct {
			id, label, xdgKey, rel, kind string
		}{
			{"desktop", "Desktop", "XDG_DESKTOP_DIR", "Desktop", "desktop"},
			{"downloads", "Downloads", "XDG_DOWNLOAD_DIR", "Downloads", "downloads"},
			{"documents", "Documents", "XDG_DOCUMENTS_DIR", "Documents", "documents"},
			{"music", "Music", "XDG_MUSIC_DIR", "Music", "music"},
			{"pictures", "Pictures", "XDG_PICTURES_DIR", "Pictures", "pictures"},
			{"videos", "Videos", "XDG_VIDEOS_DIR", "Videos", "videos"},
		}
		if runtime.GOOS == "android" {
			candidates = append(candidates,
				struct{ id, label, xdgKey, rel, kind string }{"downloads-and", "Download", "", "Download", "downloads"},
				struct{ id, label, xdgKey, rel, kind string }{"videos-and", "Movies", "", "Movies", "videos"},
			)
		}
		for _, cand := range candidates {
			p := xdg[cand.xdgKey]
			if p == "" {
				p = filepath.Join(home, cand.rel)
			}
			if st, err := os.Stat(p); err == nil && st.IsDir() {
				out = append(out, QuickPlace{ID: cand.id, Label: cand.label, Path: p, Kind: cand.kind})
			}
		}
	}
	for i, p := range pinned {
		p = filepath.Clean(p)
		if p == "" {
			continue
		}
		lbl := filepath.Base(p)
		if lbl == "/" || lbl == "." {
			lbl = p
		}
		out = append(out, QuickPlace{
			ID:    fmt.Sprintf("pin-%d", i),
			Label: lbl,
			Path:  p,
			Kind:  "pin",
		})
	}
	return out
}

func readXDGDirs(home string) map[string]string {
	res := make(map[string]string)
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return res
	}
	f, err := os.Open(filepath.Join(cfgDir, "user-dirs.dirs"))
	if err != nil {
		return res
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"`)
		v = strings.ReplaceAll(v, "$HOME", home)
		if v != "" {
			res[strings.TrimSpace(k)] = filepath.Clean(v)
		}
	}
	return res
}

func ListDrives() []QuickPlace {
	var out []QuickPlace
	if runtime.GOOS == "windows" {
		for ch := 'A'; ch <= 'Z'; ch++ {
			root := fmt.Sprintf("%c:\\", ch)
			if _, err := os.Stat(root); err == nil {
				out = append(out, QuickPlace{ID: root, Label: fmt.Sprintf("Drive (%c:)", ch), Path: root, Kind: "drive"})
			}
		}
		return out
	}
	if runtime.GOOS == "android" {
		if st, err := os.Stat("/storage/emulated/0"); err == nil && st.IsDir() {
			out = append(out, QuickPlace{ID: "android-internal", Label: "Internal Storage", Path: "/storage/emulated/0", Kind: "drive"})
		}
	}
	out = append(out, QuickPlace{ID: "drive-root", Label: "File System (/)", Path: "/", Kind: "drive"})
	if runtime.GOOS == "darwin" {
		if ents, err := os.ReadDir("/Volumes"); err == nil {
			for _, e := range ents {
				if e.IsDir() {
					p := filepath.Join("/Volumes", e.Name())
					out = append(out, QuickPlace{ID: "vol-" + e.Name(), Label: e.Name(), Path: p, Kind: "drive"})
				}
			}
		}
		return out
	}
	// Linux: include /media and /mnt mounts from /proc/mounts without virtual FS noise.
	f, err := os.Open("/proc/mounts")
	if err != nil {
		return out
	}
	defer f.Close()
	seen := map[string]bool{"/": true}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		mp := fields[1]
		if seen[mp] {
			continue
		}
		if strings.HasPrefix(mp, "/media/") || strings.HasPrefix(mp, "/mnt/") || strings.HasPrefix(mp, "/run/media/") {
			seen[mp] = true
			out = append(out, QuickPlace{ID: "mnt-" + mp, Label: filepath.Base(mp), Path: mp, Kind: "drive"})
		}
	}
	return out
}
