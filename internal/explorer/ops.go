package explorer

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type BatchResult struct {
	Completed int
	Skipped   int
	Canceled  bool
	Created   []string
	Undos     []UndoAction
}

func ValidateName(name string) error {
	if name == "" || strings.TrimSpace(name) == "" {
		return fmt.Errorf("name cannot be empty")
	}
	if name == "." || name == ".." {
		return fmt.Errorf("invalid name %q", name)
	}
	if strings.ContainsRune(name, 0) || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("name cannot contain slashes or control characters")
	}
	if runtime.GOOS == "windows" {
		if strings.ContainsAny(name, `<>:"|?*`) {
			return fmt.Errorf(`name cannot contain <>:"|?*`)
		}
	}
	return nil
}

func UniqueName(dir, name string, isDir bool) string {
	target := filepath.Join(dir, name)
	if _, err := os.Lstat(target); errors.Is(err, os.ErrNotExist) {
		return name
	}
	stem, ext := SplitStemExt(name, isDir)
	for n := 2; n < 10000; n++ {
		cand := fmt.Sprintf("%s (%d)%s", stem, n, ext)
		if _, err := os.Lstat(filepath.Join(dir, cand)); errors.Is(err, os.ErrNotExist) {
			return cand
		}
	}
	return name
}

func UniqueCopyName(dir, name string, isDir bool) string {
	stem, ext := SplitStemExt(name, isDir)
	base := fmt.Sprintf("%s - Copy%s", stem, ext)
	if _, err := os.Lstat(filepath.Join(dir, base)); errors.Is(err, os.ErrNotExist) {
		return base
	}
	for n := 2; n < 10000; n++ {
		cand := fmt.Sprintf("%s - Copy (%d)%s", stem, n, ext)
		if _, err := os.Lstat(filepath.Join(dir, cand)); errors.Is(err, os.ErrNotExist) {
			return cand
		}
	}
	return base
}

func CreateFolder(dir, name string) (string, error) {
	if err := ValidateName(name); err != nil {
		return "", err
	}
	target := filepath.Join(dir, name)
	if _, err := os.Lstat(target); err == nil {
		return "", fmt.Errorf("folder %q already exists", name)
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		return "", err
	}
	return target, nil
}

func CreateFile(dir, name string) (string, error) {
	if err := ValidateName(name); err != nil {
		return "", err
	}
	target := filepath.Join(dir, name)
	f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return "", fmt.Errorf("file %q already exists", name)
		}
		return "", err
	}
	_ = f.Close()
	return target, nil
}

func Rename(oldPath, newName string) (string, error) {
	if err := ValidateName(newName); err != nil {
		return "", err
	}
	dir := filepath.Dir(oldPath)
	newPath := filepath.Join(dir, newName)
	if filepath.Clean(oldPath) == filepath.Clean(newPath) {
		return newPath, nil
	}
	if _, err := os.Lstat(oldPath); err != nil {
		return "", err
	}
	if _, err := os.Lstat(newPath); err == nil {
		return "", fmt.Errorf("an item named %q already exists", newName)
	}
	if err := os.Rename(oldPath, newPath); err != nil {
		return "", err
	}
	return newPath, nil
}

func isSameOrDescendant(src, dstDir string) bool {
	absSrc, err1 := filepath.Abs(src)
	absDst, err2 := filepath.Abs(dstDir)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(absSrc, absDst)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func CopyOrMove(
	ctx context.Context,
	srcs []string,
	dstDir string,
	move bool,
	resolve func(ConflictPrompt) ConflictReply,
	progress func(BatchProgress),
) (BatchResult, error) {
	var res BatchResult
	if len(srcs) == 0 {
		return res, fmt.Errorf("no source items specified")
	}
	dstInfo, err := os.Stat(dstDir)
	if err != nil || !dstInfo.IsDir() {
		return res, fmt.Errorf("destination folder unavailable: %s", dstDir)
	}
	opName := "Copy"
	if move {
		opName = "Move"
	}

	var sticky ConflictChoice
	for idx, rawSrc := range srcs {
		if ctx.Err() != nil {
			res.Canceled = true
			return res, ctx.Err()
		}
		src := filepath.Clean(rawSrc)
		srcInfo, err := os.Lstat(src)
		if err != nil {
			return res, err
		}
		if progress != nil {
			progress(BatchProgress{Op: opName, Current: filepath.Base(src), Done: idx, Total: len(srcs)})
		}

		if srcInfo.IsDir() && isSameOrDescendant(src, dstDir) {
			return res, fmt.Errorf("cannot %s %q into itself or a subfolder", strings.ToLower(opName), filepath.Base(src))
		}

		sameParent := filepath.Clean(filepath.Dir(src)) == filepath.Clean(dstDir)
		baseName := filepath.Base(src)
		target := filepath.Join(dstDir, baseName)

		if sameParent {
			if move {
				res.Skipped++
				continue
			}
			// Pasting a copied item back into its own folder creates "name - Copy.ext".
			cand := UniqueCopyName(dstDir, baseName, srcInfo.IsDir())
			target = filepath.Join(dstDir, cand)
		} else if _, err := os.Lstat(target); err == nil {
			choice := sticky
			if choice == ConflictAsk {
				if resolve == nil {
					choice = ConflictKeepBoth
				} else {
					reply := resolve(ConflictPrompt{
						SrcPath:   src,
						DstPath:   target,
						IsDir:     srcInfo.IsDir(),
						Remaining: len(srcs) - idx - 1,
					})
					if reply.Cancel {
						res.Canceled = true
						return res, context.Canceled
					}
					choice = reply.Choice
					if reply.ApplyAll {
						sticky = choice
					}
				}
			}
			switch choice {
			case ConflictSkip:
				res.Skipped++
				continue
			case ConflictKeepBoth:
				cand := UniqueName(dstDir, baseName, srcInfo.IsDir())
				target = filepath.Join(dstDir, cand)
			case ConflictReplace:
				if !srcInfo.IsDir() {
					if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
						return res, err
					}
				}
			}
		}

		if move {
			if srcInfo.IsDir() {
				if _, err := os.Lstat(target); err == nil {
					// Merge directory into existing destination directory and remove empty source dirs.
					if err := copyDirRecursive(ctx, src, target); err != nil {
						return res, err
					}
					if err := os.RemoveAll(src); err != nil {
						return res, err
					}
				} else if err := movePath(ctx, src, target, true); err != nil {
					return res, err
				}
			} else if err := movePath(ctx, src, target, false); err != nil {
				return res, err
			}
			res.Undos = append(res.Undos, UndoAction{Kind: UndoMove, Src: src, Dst: target, IsDir: srcInfo.IsDir()})
		} else {
			if srcInfo.IsDir() {
				if err := copyDirRecursive(ctx, src, target); err != nil {
					return res, err
				}
			} else {
				if err := copyFile(ctx, src, target, srcInfo.Mode()); err != nil {
					return res, err
				}
			}
			res.Undos = append(res.Undos, UndoAction{Kind: UndoCopy, Src: src, Dst: target, IsDir: srcInfo.IsDir()})
		}
		res.Created = append(res.Created, target)
		res.Completed++
	}
	if progress != nil {
		progress(BatchProgress{Op: opName, Done: len(srcs), Total: len(srcs)})
	}
	return res, nil
}

func movePath(ctx context.Context, src, dst string, isDir bool) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	// Fallback across volumes/filesystems: copy then delete original.
	if isDir {
		if err := copyDirRecursive(ctx, src, dst); err != nil {
			return err
		}
		return os.RemoveAll(src)
	}
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if err := copyFile(ctx, src, dst, info.Mode()); err != nil {
		return err
	}
	return os.Remove(src)
}

func copyDirRecursive(ctx context.Context, srcDir, dstDir string) error {
	srcInfo, err := os.Stat(srcDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dstDir, srcInfo.Mode().Perm()); err != nil {
		return err
	}
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}
	for _, ent := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s := filepath.Join(srcDir, ent.Name())
		d := filepath.Join(dstDir, ent.Name())
		if ent.IsDir() {
			if err := copyDirRecursive(ctx, s, d); err != nil {
				return err
			}
			continue
		}
		info, err := ent.Info()
		if err != nil {
			return err
		}
		if err := copyFile(ctx, s, d, info.Mode()); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(ctx context.Context, src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode.Perm())
	if err != nil {
		return err
	}
	buf := make([]byte, 64*1024)
	for {
		if ctx.Err() != nil {
			out.Close()
			_ = os.Remove(dst)
			return ctx.Err()
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				_ = os.Remove(dst)
				return werr
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			_ = os.Remove(dst)
			return rerr
		}
	}
	return out.Close()
}

func xdgTrashDir() (string, error) {
	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "", fmt.Errorf("cannot locate home directory for Trash")
		}
		dataHome = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dataHome, "Trash"), nil
}

func escapeTrashPath(p string) string {
	parts := strings.Split(filepath.ToSlash(p), "/")
	for i, seg := range parts {
		parts[i] = url.PathEscape(seg)
	}
	return strings.Join(parts, "/")
}

// TrashOS moves path to the user's FreeDesktop Trash directory ($XDG_DATA_HOME/Trash)
// and returns the destination path inside Trash/files so Undo can restore it cleanly.
func TrashOS(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return "", err
	}
	trashRoot, err := xdgTrashDir()
	if err != nil {
		return "", err
	}
	filesDir := filepath.Join(trashRoot, "files")
	infoDir := filepath.Join(trashRoot, "info")
	if err := os.MkdirAll(filesDir, 0o700); err != nil {
		return "", err
	}
	if err := os.MkdirAll(infoDir, 0o700); err != nil {
		return "", err
	}

	base := filepath.Base(abs)
	var trashName, dstFile, infoPath string
	var infoFile *os.File
	for idx := 0; ; idx++ {
		if idx == 0 {
			trashName = base
		} else {
			trashName = fmt.Sprintf("%s.%d", base, idx)
		}
		dstFile = filepath.Join(filesDir, trashName)
		if _, err := os.Lstat(dstFile); err == nil {
			continue
		}
		infoPath = filepath.Join(infoDir, trashName+".trashinfo")
		f, err := os.OpenFile(infoPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			if errors.Is(err, os.ErrExist) {
				continue
			}
			return "", err
		}
		infoFile = f
		break
	}

	meta := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n",
		escapeTrashPath(abs), time.Now().Format("2006-01-02T15:04:05"))
	_, werr := infoFile.WriteString(meta)
	cerr := infoFile.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(infoPath)
		if werr != nil {
			return "", werr
		}
		return "", cerr
	}

	if err := movePath(context.Background(), abs, dstFile, info.IsDir()); err != nil {
		_ = os.Remove(infoPath)
		return "", err
	}
	return dstFile, nil
}

func TrashItems(paths []string, trashFn func(string) (string, error)) ([]UndoAction, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("no items selected")
	}
	if trashFn == nil {
		return nil, fmt.Errorf("trash handler unavailable")
	}
	var undos []UndoAction
	var errs []error
	for _, p := range paths {
		info, _ := os.Lstat(p)
		isDir := info != nil && info.IsDir()
		trashedPath, err := trashFn(p)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", filepath.Base(p), err))
			continue
		}
		if trashedPath != "" {
			undos = append(undos, UndoAction{Kind: UndoTrash, Src: p, Dst: trashedPath, IsDir: isDir})
		}
	}
	return undos, errors.Join(errs...)
}

func PermanentDelete(paths []string) error {
	if len(paths) == 0 {
		return fmt.Errorf("no items selected")
	}
	var errs []error
	for _, p := range paths {
		if err := os.RemoveAll(p); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", filepath.Base(p), err))
		}
	}
	return errors.Join(errs...)
}

func CompressZIP(ctx context.Context, srcs []string, destZip string, progress func(BatchProgress)) error {
	if len(srcs) == 0 {
		return fmt.Errorf("no items selected to compress")
	}
	outFile, err := os.Create(destZip)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(outFile)
	writeFailed := true
	defer func() {
		_ = zw.Close()
		_ = outFile.Close()
		if writeFailed {
			_ = os.Remove(destZip)
		}
	}()

	for i, src := range srcs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		absSrc, err := filepath.Abs(src)
		if err != nil {
			return err
		}
		baseParent := filepath.Dir(absSrc)
		if progress != nil {
			progress(BatchProgress{Op: "Compress", Current: filepath.Base(absSrc), Done: i, Total: len(srcs)})
		}
		info, err := os.Lstat(absSrc)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			if err := addZipFile(zw, absSrc, filepath.Base(absSrc), info); err != nil {
				return err
			}
			continue
		}
		err = filepath.WalkDir(absSrc, func(p string, d fs.DirEntry, werr error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if werr != nil {
				return werr
			}
			rel, err := filepath.Rel(baseParent, p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if d.IsDir() {
				_, err := zw.Create(rel + "/")
				return err
			}
			finfo, err := d.Info()
			if err != nil {
				return err
			}
			return addZipFile(zw, p, rel, finfo)
		})
		if err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := outFile.Close(); err != nil {
		return err
	}
	writeFailed = false
	if progress != nil {
		progress(BatchProgress{Op: "Compress", Done: len(srcs), Total: len(srcs)})
	}
	return nil
}

func addZipFile(zw *zip.Writer, srcPath, arcName string, info os.FileInfo) error {
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = arcName
	hdr.Method = zip.Deflate
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

func ExtractZIP(ctx context.Context, zipPath, destDir string, progress func(BatchProgress)) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absDest, 0o755); err != nil {
		return err
	}
	total := len(zr.File)
	for i, f := range zr.File {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if progress != nil {
			progress(BatchProgress{Op: "Extract", Current: f.Name, Done: i, Total: total})
		}
		// Reject zip-slip traversal paths before creating files.
		cleaned := filepath.FromSlash(strings.TrimLeft(f.Name, `/\`))
		target := filepath.Join(absDest, cleaned)
		rel, err := filepath.Rel(absDest, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("unsafe archive entry %q escapes destination", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := f.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	if progress != nil {
		progress(BatchProgress{Op: "Extract", Done: total, Total: total})
	}
	return nil
}

func ComputeProperties(ctx context.Context, paths []string) (Properties, error) {
	if len(paths) == 0 {
		return Properties{}, fmt.Errorf("no items selected")
	}
	var prop Properties
	if len(paths) == 1 {
		p := filepath.Clean(paths[0])
		info, err := os.Lstat(p)
		if err != nil {
			return prop, err
		}
		prop = Properties{
			Name:      filepath.Base(p),
			Path:      p,
			ParentDir: filepath.Dir(p),
			TypeLabel: TypeLabelForPath(filepath.Base(p), info.IsDir()),
			IsDir:     info.IsDir(),
			ModTime:   info.ModTime(),
			Mode:      info.Mode(),
			ReadOnly:  info.Mode().Perm()&0o200 == 0,
			Hidden:    strings.HasPrefix(filepath.Base(p), "."),
		}
		if !info.IsDir() {
			prop.Size = info.Size()
			prop.Files = 1
			return prop, nil
		}
	} else {
		prop = Properties{
			Name:      fmt.Sprintf("%d selected items", len(paths)),
			ParentDir: filepath.Dir(filepath.Clean(paths[0])),
			TypeLabel: "Multiple types",
			Multi:     true,
		}
	}

	for _, raw := range paths {
		if ctx.Err() != nil {
			return prop, ctx.Err()
		}
		info, err := os.Lstat(raw)
		if err != nil {
			return prop, err
		}
		if !info.IsDir() {
			prop.Files++
			prop.Size += info.Size()
			continue
		}
		_ = filepath.WalkDir(raw, func(p string, d fs.DirEntry, werr error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if werr != nil {
				return nil
			}
			if p == raw {
				if prop.Multi {
					prop.Folders++
				}
				return nil
			}
			if d.IsDir() {
				prop.Folders++
				return nil
			}
			prop.Files++
			if fi, err := d.Info(); err == nil {
				prop.Size += fi.Size()
			}
			return nil
		})
	}
	return prop, ctx.Err()
}
