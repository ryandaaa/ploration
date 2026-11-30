package model

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

var (
	ErrEmptyPath         = errors.New("path is empty")
	ErrNotFound          = errors.New("file does not exist")
	ErrIsDirectory       = errors.New("path is a directory")
	ErrEmptyFile         = errors.New("file is empty")
	ErrUnsupportedFormat = errors.New("unsupported file format")
	ErrInvalidUTF8       = errors.New("markdown file contains invalid UTF-8 or binary data")
	ErrCorruptHeader     = errors.New("file header does not match format")
)

type MediaType string

const (
	MediaUnknown  MediaType = ""
	MediaVideo    MediaType = "video"
	MediaMusic    MediaType = "music"
	MediaPDF      MediaType = "pdf"
	MediaMarkdown MediaType = "markdown"
	MediaEPUB     MediaType = "epub"
	MediaImage    MediaType = "image"
)

func (m MediaType) Label() string {
	switch m {
	case MediaVideo:
		return "Video"
	case MediaMusic:
		return "Music"
	case MediaPDF:
		return "PDF"
	case MediaMarkdown:
		return "Markdown"
	case MediaEPUB:
		return "EPUB"
	case MediaImage:
		return "Image"
	default:
		return "Unknown"
	}
}

func (m MediaType) IsReader() bool {
	return m == MediaPDF || m == MediaMarkdown || m == MediaEPUB
}

func (m MediaType) IsPlayer() bool {
	return m == MediaVideo || m == MediaMusic
}

var extToMedia = map[string]MediaType{
	".mp4":      MediaVideo,
	".mkv":      MediaVideo,
	".webm":     MediaVideo,
	".mov":      MediaVideo,
	".avi":      MediaVideo,
	".m4v":      MediaVideo,
	".ts":       MediaVideo,
	".mp3":      MediaMusic,
	".flac":     MediaMusic,
	".ogg":      MediaMusic,
	".oga":      MediaMusic,
	".wav":      MediaMusic,
	".m4a":      MediaMusic,
	".aac":      MediaMusic,
	".opus":     MediaMusic,
	".pdf":      MediaPDF,
	".md":       MediaMarkdown,
	".markdown": MediaMarkdown,
	".epub":     MediaEPUB,
	".png":      MediaImage,
	".jpg":      MediaImage,
	".jpeg":     MediaImage,
	".webp":     MediaImage,
	".gif":      MediaImage,
	".bmp":      MediaImage,
	".tif":      MediaImage,
	".tiff":     MediaImage,
}

func MediaTypeForExt(path string) MediaType {
	return extToMedia[strings.ToLower(filepath.Ext(path))]
}

func SupportedExtensions() []string {
	return []string{
		".mp4", ".mkv", ".webm", ".mov", ".avi", ".m4v",
		".mp3", ".flac", ".ogg", ".wav", ".m4a", ".aac",
		".pdf", ".md", ".markdown", ".epub",
		".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".tif", ".tiff",
	}
}

// DetectMediaType validates the path and inspects file headers to catch
// missing files, directories, empty files, corrupt binary data, and format mismatches.
func DetectMediaType(path string) (MediaType, error) {
	if strings.TrimSpace(path) == "" {
		return MediaUnknown, ErrEmptyPath
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return MediaUnknown, fmt.Errorf("%w: %s", ErrNotFound, path)
		}
		return MediaUnknown, err
	}
	if info.IsDir() {
		return MediaUnknown, fmt.Errorf("%w: %s", ErrIsDirectory, path)
	}

	extType := MediaTypeForExt(path)
	if info.Size() == 0 {
		// An empty markdown file can still be opened as an empty note/doc,
		// whereas binary media/documents cannot.
		if extType == MediaMarkdown {
			return MediaMarkdown, nil
		}
		return MediaUnknown, fmt.Errorf("%w: %s", ErrEmptyFile, path)
	}

	f, err := os.Open(path)
	if err != nil {
		return MediaUnknown, err
	}
	defer f.Close()

	var head [512]byte
	n, err := io.ReadFull(f, head[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return MediaUnknown, err
	}
	buf := head[:n]

	switch extType {
	case MediaPDF:
		if !bytes.Contains(buf, []byte("%PDF-")) {
			return MediaUnknown, fmt.Errorf("%w: expected %%PDF- header", ErrCorruptHeader)
		}
		return MediaPDF, nil
	case MediaEPUB:
		if len(buf) < 4 || buf[0] != 'P' || buf[1] != 'K' {
			return MediaUnknown, fmt.Errorf("%w: expected ZIP header for EPUB", ErrCorruptHeader)
		}
		if err := validateEPUBZip(path); err != nil {
			return MediaUnknown, err
		}
		return MediaEPUB, nil
	case MediaMarkdown:
		if bytes.IndexByte(buf, 0) >= 0 || !utf8.Valid(trimPartialUTF8(buf)) {
			return MediaUnknown, ErrInvalidUTF8
		}
		return MediaMarkdown, nil
	case MediaMusic:
		if err := validateAudioHeader(strings.ToLower(filepath.Ext(path)), buf); err != nil {
			return MediaUnknown, err
		}
		return MediaMusic, nil
	case MediaVideo:
		if err := validateVideoHeader(strings.ToLower(filepath.Ext(path)), buf); err != nil {
			return MediaUnknown, err
		}
		return MediaVideo, nil
	case MediaImage:
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return MediaUnknown, err
		}
		if _, _, err := image.DecodeConfig(f); err != nil {
			return MediaUnknown, fmt.Errorf("%w: invalid image file: %v", ErrCorruptHeader, err)
		}
		return MediaImage, nil
	default:
		// Sniff magic bytes when extension is unknown or omitted.
		if bytes.HasPrefix(buf, []byte("%PDF-")) {
			return MediaPDF, nil
		}
		if len(buf) >= 4 && buf[0] == 'P' && buf[1] == 'K' {
			if validateEPUBZip(path) == nil {
				return MediaEPUB, nil
			}
		}
		if bytes.HasPrefix(buf, []byte("fLaC")) || bytes.HasPrefix(buf, []byte("ID3")) || bytes.HasPrefix(buf, []byte("OggS")) {
			return MediaMusic, nil
		}
		if len(buf) >= 12 && bytes.Equal(buf[0:4], []byte("RIFF")) && bytes.Equal(buf[8:12], []byte("WAVE")) {
			return MediaMusic, nil
		}
		if len(buf) >= 4 && bytes.Equal(buf[0:4], []byte{0x1a, 0x45, 0xdf, 0xa3}) {
			return MediaVideo, nil
		}
		if len(buf) >= 12 && bytes.Equal(buf[4:8], []byte("ftyp")) {
			brand := string(buf[8:12])
			if brand == "M4A " || brand == "M4B " {
				return MediaMusic, nil
			}
			return MediaVideo, nil
		}
		if _, err := f.Seek(0, io.SeekStart); err == nil {
			if _, _, err := image.DecodeConfig(f); err == nil {
				return MediaImage, nil
			}
		}
		return MediaUnknown, fmt.Errorf("%w: %s", ErrUnsupportedFormat, filepath.Ext(path))
	}
}

func trimPartialUTF8(b []byte) []byte {
	for i := 0; i < 3 && len(b) > 0; i++ {
		if utf8.Valid(b) {
			return b
		}
		b = b[:len(b)-1]
	}
	return b
}

func validateEPUBZip(path string) error {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrCorruptHeader, err)
	}
	defer zr.Close()
	hasContainer := false
	for _, zf := range zr.File {
		if zf.Name == "META-INF/container.xml" {
			hasContainer = true
			break
		}
	}
	if !hasContainer {
		return fmt.Errorf("%w: missing META-INF/container.xml", ErrCorruptHeader)
	}
	return nil
}

func validateAudioHeader(ext string, buf []byte) error {
	if len(buf) < 4 {
		return fmt.Errorf("%w: audio file too short", ErrCorruptHeader)
	}
	switch ext {
	case ".wav":
		if len(buf) < 12 || !bytes.Equal(buf[:4], []byte("RIFF")) || !bytes.Equal(buf[8:12], []byte("WAVE")) {
			return fmt.Errorf("%w: expected RIFF/WAVE header", ErrCorruptHeader)
		}
	case ".flac":
		if !bytes.Equal(buf[:4], []byte("fLaC")) && !bytes.Equal(buf[:3], []byte("ID3")) {
			return fmt.Errorf("%w: expected fLaC header", ErrCorruptHeader)
		}
	case ".ogg", ".oga", ".opus":
		if !bytes.Equal(buf[:4], []byte("OggS")) {
			return fmt.Errorf("%w: expected OggS header", ErrCorruptHeader)
		}
	case ".mp3":
		if !bytes.Equal(buf[:3], []byte("ID3")) && !(buf[0] == 0xFF && (buf[1]&0xE0) == 0xE0) {
			return fmt.Errorf("%w: expected ID3 or MP3 frame sync", ErrCorruptHeader)
		}
	case ".m4a":
		if len(buf) < 8 || !bytes.Equal(buf[4:8], []byte("ftyp")) {
			return fmt.Errorf("%w: expected MP4 ftyp box", ErrCorruptHeader)
		}
	case ".aac":
		if !bytes.Equal(buf[:3], []byte("ID3")) && !(buf[0] == 0xFF && (buf[1]&0xF0) == 0xF0) {
			return fmt.Errorf("%w: expected ADTS/ID3 header", ErrCorruptHeader)
		}
	}
	return nil
}

func validateVideoHeader(ext string, buf []byte) error {
	if len(buf) < 4 {
		return fmt.Errorf("%w: video file too short", ErrCorruptHeader)
	}
	switch ext {
	case ".mp4", ".m4v", ".mov":
		if len(buf) < 8 || !bytes.Equal(buf[4:8], []byte("ftyp")) {
			return fmt.Errorf("%w: expected ISO BMFF ftyp box", ErrCorruptHeader)
		}
	case ".mkv", ".webm":
		if !bytes.Equal(buf[:4], []byte{0x1a, 0x45, 0xdf, 0xa3}) {
			return fmt.Errorf("%w: expected EBML header", ErrCorruptHeader)
		}
	case ".avi":
		if len(buf) < 12 || !bytes.Equal(buf[:4], []byte("RIFF")) || !bytes.Equal(buf[8:12], []byte("AVI ")) {
			return fmt.Errorf("%w: expected RIFF/AVI header", ErrCorruptHeader)
		}
	}
	return nil
}

type RecentItem struct {
	Path       string    `json:"path"`
	Title      string    `json:"title"`
	MediaType  MediaType `json:"mediaType"`
	Position   float64   `json:"position"`   // seconds for audio/video, scroll ratio for MD/EPUB
	Duration   float64   `json:"duration"`   // seconds for audio/video
	Page       int       `json:"page"`       // 0-based page for PDF
	TotalPages int       `json:"totalPages"` // total pages for PDF
	Chapter    int       `json:"chapter"`    // 0-based chapter for EPUB
	LastOpened int64     `json:"lastOpened"`
	FileSize   int64     `json:"fileSize"`
	Missing    bool      `json:"missing"`
}

type Bookmark struct {
	ID        int64     `json:"id"`
	FilePath  string    `json:"filePath"`
	MediaType MediaType `json:"mediaType"`
	Title     string    `json:"title"`
	Page      int       `json:"page"`
	Chapter   int       `json:"chapter"`
	Position  float64   `json:"position"`
	CreatedAt int64     `json:"createdAt"`
}

// HighlightRect stores normalized [0..1] page coordinates so highlights
// scale cleanly across any zoom level or viewport size.
type HighlightRect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

type Highlight struct {
	ID        int64           `json:"id"`
	FilePath  string          `json:"filePath"`
	MediaType MediaType       `json:"mediaType"`
	Page      int             `json:"page"`
	Chapter   int             `json:"chapter"`
	CharStart int             `json:"charStart"`
	CharLen   int             `json:"charLen"`
	Quote     string          `json:"quote"`
	Color     string          `json:"color"` // "yellow", "mint", "rose", "sky"
	Note      string          `json:"note"`
	Rects     []HighlightRect `json:"rects"`
	CreatedAt int64           `json:"createdAt"`
}

type Note struct {
	ID        int64   `json:"id"`
	FilePath  string  `json:"filePath"`
	Title     string  `json:"title"`
	Body      string  `json:"body"`
	Page      int     `json:"page"`
	Chapter   int     `json:"chapter"`
	Position  float64 `json:"position"`
	CreatedAt int64   `json:"createdAt"`
	UpdatedAt int64   `json:"updatedAt"`
}

type QueueItem struct {
	Path     string  `json:"path"`
	Title    string  `json:"title"`
	Artist   string  `json:"artist"`
	Album    string  `json:"album"`
	Duration float64 `json:"duration"`
}

type TOCItem struct {
	Title    string    `json:"title"`
	Target   string    `json:"target"` // slug for MD, href for EPUB
	Level    int       `json:"level"`
	Page     int       `json:"page"`
	Chapter  int       `json:"chapter"`
	Children []TOCItem `json:"children,omitempty"`
}

type SearchMatch struct {
	Page      int             `json:"page"`
	Chapter   int             `json:"chapter"`
	CharStart int             `json:"charStart"`
	CharLen   int             `json:"charLen"`
	Snippet   string          `json:"snippet"`
	Rects     []HighlightRect `json:"rects,omitempty"`
}

type RepeatMode string

const (
	RepeatOff RepeatMode = "off"
	RepeatAll RepeatMode = "all"
	RepeatOne RepeatMode = "one"
)

type ReaderTheme string

const (
	ReaderPaper ReaderTheme = "paper"
	ReaderLight ReaderTheme = "light"
	ReaderSepia ReaderTheme = "sepia"
	ReaderDark  ReaderTheme = "dark"
)

type AppSettings struct {
	Wash           string      `json:"wash"`       // "paper", "plain", "mist", "meadow", "tide", "dune", "dusk", "apricot", "aurora", "rex"
	Appearance     string      `json:"appearance"` // "system", "light", "dark"
	ReaderTheme    ReaderTheme `json:"readerTheme"`
	ReaderFontSize float32     `json:"readerFontSize"`
	SidebarHidden  bool        `json:"sidebarHidden"`
	RightHidden    bool        `json:"rightHidden"`
	SidebarWidth   float32     `json:"sidebarWidth"`
	RightWidth     float32     `json:"rightWidth"`
	MusicVolume    float64     `json:"musicVolume"`
	PlaybackSpeed  float64     `json:"playbackSpeed"`
	Shuffle        bool        `json:"shuffle"`
	Repeat         RepeatMode  `json:"repeat"`
	LastFolder     string      `json:"lastFolder"`
	ExplorerView   string      `json:"explorerView"` // "details", "list", "grid"
	ShowPreview    bool        `json:"showPreview"`
	ShowHidden     bool        `json:"showHidden"`
	UIZoom         float32     `json:"uiZoom"`
}

func DefaultSettings() AppSettings {
	return AppSettings{
		Wash:           "paper",
		Appearance:     "light",
		ReaderTheme:    ReaderPaper,
		ReaderFontSize: 16,
		SidebarWidth:   250,
		RightWidth:     320,
		MusicVolume:    0.85,
		PlaybackSpeed:  1.0,
		Repeat:         RepeatOff,
		ExplorerView:   "details",
		ShowPreview:    true,
		UIZoom:         1.0,
	}
}
