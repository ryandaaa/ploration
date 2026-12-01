package explorer

import (
	"os"
	"time"

	"ploration/internal/model"
)

type ViewMode string

const (
	ViewDetails ViewMode = "details"
	ViewList    ViewMode = "list"
	ViewGrid    ViewMode = "grid"
)

type SortField string

const (
	SortName SortField = "name"
	SortDate SortField = "date"
	SortType SortField = "type"
	SortSize SortField = "size"
)

type Entry struct {
	Name      string
	Path      string
	Ext       string
	TypeLabel string
	IsDir     bool
	Hidden    bool
	ReadOnly  bool
	Size      int64
	ModTime   time.Time
	Mode      os.FileMode
	MediaType model.MediaType
	IsImage   bool
	IsArchive bool
	Encrypted bool
}

type BreadcrumbSegment struct {
	Label string
	Path  string
}

type QuickPlace struct {
	ID    string
	Label string
	Path  string
	Kind  string // "home", "desktop", "downloads", "documents", "music", "pictures", "videos", "pin", "drive"
}

type TreeNode struct {
	Name     string
	Path     string
	Expanded bool
	Loaded   bool
	Err      string
	Children []*TreeNode
}

type ConflictChoice int

const (
	ConflictAsk ConflictChoice = iota
	ConflictReplace
	ConflictSkip
	ConflictKeepBoth
)

type ConflictPrompt struct {
	SrcPath   string
	DstPath   string
	IsDir     bool
	Remaining int
}

type ConflictReply struct {
	Choice   ConflictChoice
	ApplyAll bool
	Cancel   bool
}

type BatchProgress struct {
	Op      string
	Current string
	Done    int
	Total   int
	Err     error
}

type Properties struct {
	Name      string
	Path      string
	ParentDir string
	TypeLabel string
	IsDir     bool
	Multi     bool
	Size      int64
	Files     int
	Folders   int
	ModTime   time.Time
	Mode      os.FileMode
	ReadOnly  bool
	Hidden    bool
}
