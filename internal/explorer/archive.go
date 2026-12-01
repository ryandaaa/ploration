package explorer

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"ploration/internal/model"
)

// ArchiveSep separates the host archive path from its internal POSIX-style subpath.
const ArchiveSep = "::"

// IsArchiveExt reports whether path points to a supported browsable archive (.zip, .tar, .tar.gz, .tgz).
func IsArchiveExt(p string) bool {
	low := strings.ToLower(p)
	return strings.HasSuffix(low, ".zip") ||
		strings.HasSuffix(low, ".tar") ||
		strings.HasSuffix(low, ".tar.gz") ||
		strings.HasSuffix(low, ".tgz")
}

// SplitArchivePath parses a virtual archive path ("/dir/a.zip::sub/file") into host archive path and clean inner path.
func SplitArchivePath(p string) (archiveFile, innerPath string, ok bool) {
	idx := strings.Index(p, ArchiveSep)
	if idx <= 0 {
		return "", "", false
	}
	archiveFile = p[:idx]
	rawInner := p[idx+len(ArchiveSep):]
	rawInner = strings.ReplaceAll(rawInner, "\\", "/")
	rawInner = strings.Trim(rawInner, "/")
	if rawInner == "." {
		rawInner = ""
	}
	return archiveFile, rawInner, true
}

// JoinArchivePath builds a canonical virtual path inside an archive.
func JoinArchivePath(archiveFile, innerPath string) string {
	abs, err := filepath.Abs(archiveFile)
	if err == nil {
		archiveFile = abs
	}
	inner := strings.ReplaceAll(innerPath, "\\", "/")
	inner = strings.Trim(inner, "/")
	if inner == "." {
		inner = ""
	}
	return archiveFile + ArchiveSep + inner
}

// NormalizeDirPath canonicalizes either a filesystem path or a virtual archive path.
func NormalizeDirPath(dir string) string {
	if arc, inner, ok := SplitArchivePath(dir); ok {
		return JoinArchivePath(arc, inner)
	}
	if dir == "" {
		return ""
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// DisplayDirTitle returns a concise title for tab bars given a host dir or virtual archive path.
func DisplayDirTitle(dir string) string {
	if arc, inner, ok := SplitArchivePath(dir); ok {
		if inner == "" {
			return filepath.Base(arc)
		}
		return path.Base(inner)
	}
	lbl := filepath.Base(dir)
	if lbl == "/" || lbl == "." {
		return dir
	}
	return lbl
}

// SanitizeArchiveInner validates and normalizes an archive member path, rejecting traversal or drive prefixes.
func SanitizeArchiveInner(raw string) (string, bool) {
	norm := strings.ReplaceAll(raw, "\\", "/")
	if strings.HasPrefix(norm, "/") {
		return "", false
	}
	if len(norm) >= 2 && norm[1] == ':' {
		return "", false
	}
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return "", false
		}
	}
	clean := path.Clean(strings.Trim(norm, "/"))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	return clean, true
}

type archiveMember struct {
	cleanInner string
	isDir      bool
	encrypted  bool
	size       int64
	modTime    time.Time
	mode       os.FileMode
	open       func() (io.ReadCloser, error)
}

func iterArchiveMembers(archiveFile, password string, fn func(archiveMember) error) error {
	low := strings.ToLower(archiveFile)
	switch {
	case strings.HasSuffix(low, ".zip"):
		r, err := zip.OpenReader(archiveFile)
		if err != nil {
			return err
		}
		defer r.Close()
		for _, f := range r.File {
			clean, ok := SanitizeArchiveInner(f.Name)
			if !ok || f.FileInfo().Mode()&os.ModeSymlink != 0 {
				continue
			}
			fileRef := f
			m := archiveMember{
				cleanInner: clean,
				isDir:      f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/"),
				encrypted:  isEncryptedZipFile(f),
				size:       int64(f.UncompressedSize64),
				modTime:    f.Modified,
				mode:       f.Mode(),
				open:       func() (io.ReadCloser, error) { return openZipMemberReader(fileRef, password) },
			}
			if err := fn(m); err != nil {
				return err
			}
		}
		return nil

	case strings.HasSuffix(low, ".tar"), strings.HasSuffix(low, ".tar.gz"), strings.HasSuffix(low, ".tgz"):
		f, err := os.Open(archiveFile)
		if err != nil {
			return err
		}
		defer f.Close()

		var tr *tar.Reader
		if strings.HasSuffix(low, ".tar.gz") || strings.HasSuffix(low, ".tgz") {
			gz, err := gzip.NewReader(f)
			if err != nil {
				return err
			}
			defer gz.Close()
			tr = tar.NewReader(gz)
		} else {
			tr = tar.NewReader(f)
		}

		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			clean, ok := SanitizeArchiveInner(hdr.Name)
			if !ok {
				continue
			}
			if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
				continue
			}
			isDir := hdr.Typeflag == tar.TypeDir || strings.HasSuffix(hdr.Name, "/")
			if hdr.Typeflag != tar.TypeReg && !isDir {
				continue
			}
			m := archiveMember{
				cleanInner: clean,
				isDir:      isDir,
				size:       hdr.Size,
				modTime:    hdr.ModTime,
				mode:       os.FileMode(hdr.Mode),
				open: func() (io.ReadCloser, error) {
					return io.NopCloser(tr), nil
				},
			}
			if err := fn(m); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("unsupported archive format: %s", filepath.Base(archiveFile))
	}
}

func archiveEntryFromMember(archiveFile, name, cleanInner string, isDir, encrypted bool, size int64, modTime time.Time, hidden bool) Entry {
	ext := ""
	var mt model.MediaType
	if !isDir {
		ext = strings.ToLower(filepath.Ext(name))
		mt = model.MediaTypeForExt(name)
	}
	return Entry{
		Name:      name,
		Path:      JoinArchivePath(archiveFile, cleanInner),
		Ext:       ext,
		TypeLabel: TypeLabelForPath(name, isDir),
		IsDir:     isDir,
		Hidden:    hidden,
		ReadOnly:  true,
		Encrypted: encrypted,
		Size:      size,
		ModTime:   modTime,
		Mode:      0o444,
		MediaType: mt,
		IsImage:   !isDir && isImageExt(ext),
		IsArchive: false,
	}
}

// ListArchiveDir lists the immediate files and synthetic directories inside virtualDir ("archive.zip::sub").
func ListArchiveDir(virtualDir string, showHidden bool, field SortField, asc bool) ([]Entry, error) {
	archiveFile, innerDir, ok := SplitArchivePath(virtualDir)
	if !ok {
		return nil, fmt.Errorf("invalid archive path: %s", virtualDir)
	}
	if _, err := os.Stat(archiveFile); err != nil {
		return nil, err
	}

	prefix := ""
	if innerDir != "" {
		prefix = innerDir + "/"
	}

	seen := make(map[string]Entry)
	err := iterArchiveMembers(archiveFile, "", func(m archiveMember) error {
		if !strings.HasPrefix(m.cleanInner, prefix) {
			return nil
		}
		rel := strings.TrimPrefix(m.cleanInner, prefix)
		if rel == "" {
			return nil
		}
		slashIdx := strings.IndexByte(rel, '/')
		if slashIdx >= 0 {
			// Direct child folder synthesized from nested entries.
			dirName := rel[:slashIdx]
			if dirName == "" || (strings.HasPrefix(dirName, ".") && !showHidden) {
				return nil
			}
			if existing, exists := seen[dirName]; !exists || !existing.IsDir {
				subInner := prefix + dirName
				seen[dirName] = archiveEntryFromMember(archiveFile, dirName, subInner, true, false, 0, m.modTime, strings.HasPrefix(dirName, "."))
			}
			return nil
		}
		name := rel
		hidden := strings.HasPrefix(name, ".")
		if hidden && !showHidden {
			return nil
		}
		if m.isDir {
			if existing, exists := seen[name]; !exists || !existing.IsDir {
				seen[name] = archiveEntryFromMember(archiveFile, name, m.cleanInner, true, false, 0, m.modTime, hidden)
			}
			return nil
		}
		seen[name] = archiveEntryFromMember(archiveFile, name, m.cleanInner, false, m.encrypted, m.size, m.modTime, hidden)
		return nil
	})
	if err != nil {
		return nil, err
	}

	out := make([]Entry, 0, len(seen))
	for _, e := range seen {
		out = append(out, e)
	}
	SortEntries(out, field, asc)
	return out, nil
}

// SearchArchiveDir recursively searches archive entries beneath virtualDir matching query.
func SearchArchiveDir(ctx context.Context, virtualDir, query string, showHidden bool, limit int) ([]Entry, error) {
	archiveFile, innerDir, ok := SplitArchivePath(virtualDir)
	if !ok {
		return nil, fmt.Errorf("invalid archive path: %s", virtualDir)
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return ListArchiveDir(virtualDir, showHidden, SortName, true)
	}
	if limit <= 0 {
		limit = 250
	}
	prefix := ""
	if innerDir != "" {
		prefix = innerDir + "/"
	}
	var out []Entry
	seen := make(map[string]bool)
	err := iterArchiveMembers(archiveFile, "", func(m archiveMember) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !strings.HasPrefix(m.cleanInner, prefix) || m.cleanInner == innerDir {
			return nil
		}
		name := path.Base(m.cleanInner)
		hidden := strings.HasPrefix(name, ".")
		if hidden && !showHidden {
			return nil
		}
		if !strings.Contains(strings.ToLower(name), q) {
			return nil
		}
		if seen[m.cleanInner] {
			return nil
		}
		seen[m.cleanInner] = true
		out = append(out, archiveEntryFromMember(archiveFile, name, m.cleanInner, m.isDir, m.encrypted, m.size, m.modTime, hidden))
		if len(out) >= limit {
			return errors.New("stop_search")
		}
		return nil
	})
	if err != nil && err.Error() != "stop_search" {
		return out, err
	}
	return out, ctx.Err()
}

// ReadArchiveEntry reads up to maxBytes of a file entry inside a browsable archive.
func ReadArchiveEntry(virtualPath string, maxBytes int64) ([]byte, error) {
	return ReadArchiveEntryWithPassword(virtualPath, maxBytes, "")
}

// ReadArchiveEntryWithPassword reads up to maxBytes of an archive file entry using an optional password.
func ReadArchiveEntryWithPassword(virtualPath string, maxBytes int64, password string) ([]byte, error) {
	archiveFile, innerTarget, ok := SplitArchivePath(virtualPath)
	if !ok || innerTarget == "" {
		return nil, fmt.Errorf("invalid archive entry path: %s", virtualPath)
	}
	if maxBytes <= 0 {
		maxBytes = 256 * 1024
	}
	var result []byte
	var found bool
	errStop := errors.New("found_entry")
	err := iterArchiveMembers(archiveFile, password, func(m archiveMember) error {
		if m.isDir || m.cleanInner != innerTarget {
			return nil
		}
		rc, err := m.open()
		if err != nil {
			return err
		}
		data, rerr := io.ReadAll(io.LimitReader(rc, maxBytes))
		cerr := rc.Close()
		if rerr != nil {
			return rerr
		}
		if cerr != nil {
			return cerr
		}
		result = data
		found = true
		return errStop
	})
	if err != nil && !errors.Is(err, errStop) {
		return nil, err
	}
	if !found {
		return nil, os.ErrNotExist
	}
	return result, nil
}

// MaterializeArchiveEntry extracts a single archive file to a deterministic temp cache path for in-app viewing.
func MaterializeArchiveEntry(virtualPath, cacheRoot string) (string, error) {
	return MaterializeArchiveEntryWithPassword(virtualPath, cacheRoot, "")
}

// MaterializeArchiveEntryWithPassword extracts an archive file entry using an optional password.
func MaterializeArchiveEntryWithPassword(virtualPath, cacheRoot, password string) (string, error) {
	archiveFile, innerTarget, ok := SplitArchivePath(virtualPath)
	if !ok || innerTarget == "" {
		return "", fmt.Errorf("invalid archive entry path: %s", virtualPath)
	}
	info, err := os.Stat(archiveFile)
	if err != nil {
		return "", err
	}
	if cacheRoot == "" {
		cacheRoot = filepath.Join(os.TempDir(), "ploration-archive-cache")
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d|%s", archiveFile, info.Size(), info.ModTime().UnixNano(), innerTarget)))
	dir := filepath.Join(cacheRoot, hex.EncodeToString(sum[:12]))
	dstPath := filepath.Join(dir, path.Base(innerTarget))
	if st, err := os.Stat(dstPath); err == nil && !st.IsDir() {
		return dstPath, nil
	}

	var wrote bool
	errStop := errors.New("materialized")
	err = iterArchiveMembers(archiveFile, password, func(m archiveMember) error {
		if m.isDir || m.cleanInner != innerTarget {
			return nil
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		rc, err := m.open()
		if err != nil {
			return err
		}
		tmp := dstPath + ".tmp"
		out, err := os.Create(tmp)
		if err != nil {
			_ = rc.Close()
			return err
		}
		const maxPreviewBytes = 128 * 1024 * 1024
		_, copyErr := io.Copy(out, io.LimitReader(rc, maxPreviewBytes))
		closeErr := out.Close()
		rcCloseErr := rc.Close()
		if copyErr != nil || closeErr != nil || rcCloseErr != nil {
			_ = os.Remove(tmp)
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			return rcCloseErr
		}
		if err := os.Rename(tmp, dstPath); err != nil {
			_ = os.Remove(tmp)
			return err
		}
		wrote = true
		return errStop
	})
	if err != nil && !errors.Is(err, errStop) {
		return "", err
	}
	if !wrote {
		return "", os.ErrNotExist
	}
	return dstPath, nil
}

// ExtractArchive extracts all entries (when innerTargets is empty) or only matching files/subtrees
// from a .zip, .tar, .tar.gz, or .tgz archive into destDir, rejecting path traversal.
func ExtractArchive(ctx context.Context, archiveFile string, innerTargets []string, destDir string, progress func(BatchProgress)) error {
	return ExtractArchiveWithPassword(ctx, archiveFile, innerTargets, destDir, "", progress)
}

// ExtractArchiveWithPassword extracts archive entries using an optional password for encrypted ZIP entries.
func ExtractArchiveWithPassword(ctx context.Context, archiveFile string, innerTargets []string, destDir, password string, progress func(BatchProgress)) error {
	cleanTargets := make([]string, 0, len(innerTargets))
	for _, t := range innerTargets {
		if arc, inner, ok := SplitArchivePath(t); ok && filepath.Clean(arc) == filepath.Clean(archiveFile) {
			t = inner
		}
		if c, ok := SanitizeArchiveInner(t); ok {
			cleanTargets = append(cleanTargets, c)
		}
	}

	matchesTarget := func(cleanInner string) (string, bool) {
		if len(cleanTargets) == 0 {
			return cleanInner, true
		}
		for _, tgt := range cleanTargets {
			if cleanInner == tgt {
				return path.Base(cleanInner), true
			}
			if strings.HasPrefix(cleanInner, tgt+"/") {
				rel := strings.TrimPrefix(cleanInner, path.Dir(tgt)+"/")
				if path.Dir(tgt) == "." {
					rel = cleanInner
				}
				return rel, true
			}
		}
		return "", false
	}

	cleanDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}

	// Verify there are no unsafe path traversal entries in ZIP/TAR upfront when full extracting.
	if len(cleanTargets) == 0 {
		if err := verifyArchiveSafe(archiveFile); err != nil {
			return err
		}
	}

	// Fail fast before creating any destination directories if password is missing.
	if needs, nerr := ArchiveNeedsPassword(archiveFile); nerr == nil && needs && password == "" {
		return ErrArchivePasswordRequired
	}

	destCreated := false
	ensureDest := func(dir string) error {
		if !destCreated {
			if err := os.MkdirAll(cleanDest, 0o755); err != nil {
				return err
			}
			destCreated = true
		}
		return os.MkdirAll(dir, 0o755)
	}

	count := 0
	err = iterArchiveMembers(archiveFile, password, func(m archiveMember) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		relDest, keep := matchesTarget(m.cleanInner)
		if !keep {
			return nil
		}
		target := filepath.Join(cleanDest, filepath.FromSlash(relDest))
		relCheck, rerr := filepath.Rel(cleanDest, target)
		if rerr != nil || strings.HasPrefix(relCheck, "..") || filepath.IsAbs(relCheck) {
			return fmt.Errorf("unsafe archive entry %q escapes destination", m.cleanInner)
		}
		if progress != nil {
			progress(BatchProgress{Op: "Extract", Current: m.cleanInner, Done: count, Total: count + 1})
		}
		if m.isDir {
			count++
			return ensureDest(target)
		}
		rc, err := m.open()
		if err != nil {
			return err
		}
		if err := ensureDest(filepath.Dir(target)); err != nil {
			_ = rc.Close()
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, safeArchiveMode(m.mode))
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		rcCloseErr := rc.Close()
		if copyErr != nil {
			_ = os.Remove(target)
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if rcCloseErr != nil {
			_ = os.Remove(target)
			return rcCloseErr
		}
		count++
		return nil
	})
	if err != nil {
		return err
	}
	if !destCreated {
		if err := os.MkdirAll(cleanDest, 0o755); err != nil {
			return err
		}
	}
	if progress != nil {
		progress(BatchProgress{Op: "Extract", Done: count, Total: count})
	}
	return nil
}

func safeArchiveMode(m os.FileMode) os.FileMode {
	p := m.Perm()
	if p == 0 {
		return 0o644
	}
	return p & 0o755
}

func verifyArchiveSafe(archiveFile string) error {
	low := strings.ToLower(archiveFile)
	if strings.HasSuffix(low, ".zip") {
		zr, err := zip.OpenReader(archiveFile)
		if err != nil {
			return err
		}
		defer zr.Close()
		for _, f := range zr.File {
			if _, ok := SanitizeArchiveInner(f.Name); !ok {
				return fmt.Errorf("unsafe archive entry %q escapes destination", f.Name)
			}
		}
		return nil
	}
	if strings.HasSuffix(low, ".tar") || strings.HasSuffix(low, ".tar.gz") || strings.HasSuffix(low, ".tgz") {
		f, err := os.Open(archiveFile)
		if err != nil {
			return err
		}
		defer f.Close()
		var tr *tar.Reader
		if strings.HasSuffix(low, ".tar.gz") || strings.HasSuffix(low, ".tgz") {
			gz, err := gzip.NewReader(f)
			if err != nil {
				return err
			}
			defer gz.Close()
			tr = tar.NewReader(gz)
		} else {
			tr = tar.NewReader(f)
		}
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			if _, ok := SanitizeArchiveInner(hdr.Name); !ok {
				return fmt.Errorf("unsafe archive entry %q escapes destination", hdr.Name)
			}
		}
	}
	return nil
}
