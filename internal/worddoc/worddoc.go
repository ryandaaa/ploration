package worddoc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

var (
	// ErrCLIMissing is returned when wordcraft-cli cannot be located on demand.
	ErrCLIMissing = errors.New("wordcraft-cli not found in PATH")
	// ErrPasswordRequired indicates the Word document is encrypted and requires a password.
	ErrPasswordRequired = errors.New("word document is password-protected")
)

// ConvertOptions configures an on-demand Word-to-PDF preview conversion.
type ConvertOptions struct {
	SrcPath  string
	BinPath  string
	CacheDir string
	Password string
	Markup   bool
}

// Result describes the PDF preview artifact produced for a Word document.
type Result struct {
	PDFPath   string
	FromCache bool
	Temporary bool
}

// FindBinary locates wordcraft-cli on demand without requiring it at app startup.
func FindBinary(override string) (string, error) {
	if p := strings.TrimSpace(override); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
		return "", fmt.Errorf("%w (%s)", ErrCLIMissing, p)
	}
	name := "wordcraft-cli"
	if runtime.GOOS == "windows" {
		name = "wordcraft-cli.exe"
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	for _, cand := range candidateBinaryPaths() {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand, nil
		}
	}
	return "", ErrCLIMissing
}

func candidateBinaryPaths() []string {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		var out []string
		if la := os.Getenv("LOCALAPPDATA"); la != "" {
			out = append(out, filepath.Join(la, "wordcraft-cli", "wordcraft-cli.exe"),
				filepath.Join(la, "Programs", "wordcraft-cli", "wordcraft-cli.exe"))
		}
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			out = append(out, filepath.Join(pf, "WordCraft", "wordcraft-cli.exe"))
		}
		return out
	case "darwin":
		out := []string{"/opt/homebrew/bin/wordcraft-cli", "/usr/local/bin/wordcraft-cli"}
		if home != "" {
			out = append(out, filepath.Join(home, ".local", "bin", "wordcraft-cli"))
		}
		return out
	default:
		out := []string{"/usr/bin/wordcraft-cli", "/usr/local/bin/wordcraft-cli"}
		if home != "" {
			out = append(out, filepath.Join(home, ".local", "bin", "wordcraft-cli"))
		}
		return out
	}
}

// DefaultCacheDir returns the user cache directory reserved for converted PDF previews.
func DefaultCacheDir() string {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "ploration", "word-cache")
}

// CacheKey returns a stable hash derived from canonical path, file size, mtime, and markup mode.
func CacheKey(srcPath string, markup bool) (string, error) {
	abs, err := filepath.Abs(srcPath)
	if err != nil {
		abs = srcPath
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d|%t", filepath.Clean(abs), info.Size(), info.ModTime().UnixNano(), markup)))
	return hex.EncodeToString(sum[:16]), nil
}

// CachedPDF returns an already-converted non-empty cached PDF path if present and fresh.
func CachedPDF(srcPath, cacheDir string, markup bool) (string, bool) {
	if cacheDir == "" {
		cacheDir = DefaultCacheDir()
	}
	key, err := CacheKey(srcPath, markup)
	if err != nil {
		return "", false
	}
	p := filepath.Join(cacheDir, key+".pdf")
	if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Size() > 0 {
		now := time.Now()
		_ = os.Chtimes(p, now, info.ModTime())
		return p, true
	}
	return "", false
}

// ConvertToPDF converts a Word document (.docx/.doc/.odt/.rtf) into a PDF preview
// using wordcraft-cli on demand, reusing a bounded on-disk cache when unencrypted.
func ConvertToPDF(ctx context.Context, opts ConvertOptions) (Result, error) {
	srcAbs, err := filepath.Abs(opts.SrcPath)
	if err != nil {
		srcAbs = opts.SrcPath
	}
	cacheDir := opts.CacheDir
	if cacheDir == "" {
		cacheDir = DefaultCacheDir()
	}

	if opts.Password == "" {
		if cached, ok := CachedPDF(srcAbs, cacheDir, opts.Markup); ok {
			return Result{PDFPath: cached, FromCache: true}, nil
		}
	}

	bin, err := FindBinary(opts.BinPath)
	if err != nil {
		return Result{}, err
	}

	var outPath string
	temporary := opts.Password != ""
	if temporary {
		tmpDir := os.TempDir()
		key, kerr := CacheKey(srcAbs, opts.Markup)
		if kerr != nil {
			key = "doc"
		}
		outPath = filepath.Join(tmpDir, fmt.Sprintf("ploration-word-%s-%d.pdf", key, time.Now().UnixNano()))
	} else {
		if err := os.MkdirAll(cacheDir, 0o755); err != nil {
			return Result{}, err
		}
		key, kerr := CacheKey(srcAbs, opts.Markup)
		if kerr != nil {
			return Result{}, kerr
		}
		outPath = filepath.Join(cacheDir, key+".pdf")
	}

	tmpOut := fmt.Sprintf("%s.tmp.%d.pdf", outPath, os.Getpid())
	args := []string{"convert", srcAbs, tmpOut, "--update-fields"}
	if opts.Markup {
		args = append(args, "--markup")
	}

	cmd := exec.CommandContext(ctx, bin, args...)
	if opts.Password != "" {
		cmd.Env = append(os.Environ(), "WORDCRAFT_PASSWORD="+opts.Password)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		_ = os.Remove(tmpOut)
		msg := strings.TrimSpace(stderr.String())
		low := strings.ToLower(msg)
		if strings.Contains(low, "password") || strings.Contains(low, "encrypted") {
			return Result{}, fmt.Errorf("%w: %s", ErrPasswordRequired, msg)
		}
		if msg != "" {
			return Result{}, fmt.Errorf("wordcraft-cli convert failed: %s", msg)
		}
		return Result{}, fmt.Errorf("wordcraft-cli convert failed: %w", err)
	}

	if st, err := os.Stat(tmpOut); err != nil || st.Size() == 0 {
		_ = os.Remove(tmpOut)
		return Result{}, errors.New("wordcraft-cli produced an empty PDF")
	}
	if err := os.Rename(tmpOut, outPath); err != nil {
		_ = os.Remove(tmpOut)
		return Result{}, err
	}
	if !temporary {
		pruneCache(cacheDir, 32)
	}
	return Result{PDFPath: outPath, FromCache: false, Temporary: temporary}, nil
}

func pruneCache(dir string, maxEntries int) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= maxEntries {
		return
	}
	type item struct {
		path string
		mod  time.Time
	}
	var pdfs []item
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".pdf" {
			continue
		}
		if info, err := e.Info(); err == nil {
			pdfs = append(pdfs, item{path: filepath.Join(dir, e.Name()), mod: info.ModTime()})
		}
	}
	if len(pdfs) <= maxEntries {
		return
	}
	sort.Slice(pdfs, func(i, j int) bool { return pdfs[i].mod.After(pdfs[j].mod) })
	for _, p := range pdfs[maxEntries:] {
		_ = os.Remove(p.path)
	}
}
