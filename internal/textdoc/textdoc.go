package textdoc

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"ploration/internal/model"
)

// MaxReadBytes bounds text/code loading to keep RAM predictable on huge log files.
const MaxReadBytes = 8 * 1024 * 1024

type SpanKind uint8

const (
	SpanPlain SpanKind = iota
	SpanKeyword
	SpanType
	SpanString
	SpanComment
	SpanNumber
)

type Span struct {
	Text string
	Kind SpanKind
}

type Document struct {
	Path       string
	Title      string
	Language   string
	Raw        string
	Lines      []string
	TOC        []model.TOCItem
	TotalBytes int64
	Truncated  bool
	CRLF       bool
}

var (
	reGoDecl    = regexp.MustCompile(`^(func|type)\s+(\([^)]*\)\s*)?([A-Za-z_][A-Za-z0-9_]*)`)
	rePyDecl    = regexp.MustCompile(`^\s*(def|class|async\s+def)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reJSDecl    = regexp.MustCompile(`^\s*(?:export\s+)?(?:async\s+)?(function|class|interface|type)\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
	reRustDecl  = regexp.MustCompile(`^\s*(?:pub\s+)?(?:async\s+)?(fn|struct|enum|trait|impl)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reCDecl     = regexp.MustCompile(`^\s*(?:typedef\s+)?(struct|enum|class|namespace)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reSection   = regexp.MustCompile(`^\[([^\[\]]+)\]\s*$`)
	reJSONKey   = regexp.MustCompile(`^  "([^"]{1,48})"\s*:`)
	reSQLStmt   = regexp.MustCompile(`(?i)^\s*(CREATE\s+(?:TABLE|VIEW|INDEX|FUNCTION)|ALTER\s+TABLE)\s+(?:IF\s+NOT\s+EXISTS\s+)?([A-Za-z_"][A-Za-z0-9_."]*)`)
)

// DetectLanguage returns a concise display language name for a text or source file path.
func DetectLanguage(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return "Go"
	case ".py":
		return "Python"
	case ".js", ".mjs", ".cjs":
		return "JavaScript"
	case ".jsx":
		return "JSX"
	case ".ts":
		return "TypeScript"
	case ".tsx":
		return "TSX"
	case ".rs":
		return "Rust"
	case ".c", ".h":
		return "C"
	case ".cpp", ".hpp", ".cc":
		return "C++"
	case ".java":
		return "Java"
	case ".kt", ".kts":
		return "Kotlin"
	case ".rb":
		return "Ruby"
	case ".php":
		return "PHP"
	case ".sh", ".bash", ".zsh", ".fish":
		return "Shell"
	case ".ps1":
		return "PowerShell"
	case ".bat":
		return "Batch"
	case ".sql":
		return "SQL"
	case ".html", ".htm":
		return "HTML"
	case ".css", ".scss":
		return "CSS"
	case ".xml", ".svg":
		return "XML"
	case ".json":
		return "JSON"
	case ".yaml", ".yml":
		return "YAML"
	case ".toml":
		return "TOML"
	case ".ini", ".conf", ".cfg", ".env":
		return "Config"
	case ".csv", ".tsv":
		return "CSV"
	case ".log":
		return "Log"
	case ".mod":
		return "Go Mod"
	case ".sum":
		return "Go Sum"
	default:
		switch strings.ToLower(filepath.Base(path)) {
		case "makefile":
			return "Makefile"
		case "dockerfile":
			return "Dockerfile"
		}
		return "Plain Text"
	}
}

// Load reads a text or source file up to MaxReadBytes, validates UTF-8, and extracts symbols.
func Load(path string) (*Document, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%w: %s", model.ErrIsDirectory, path)
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, MaxReadBytes+1))
	if err != nil {
		return nil, err
	}
	truncated := false
	if int64(len(data)) > MaxReadBytes {
		truncated = true
		data = data[:MaxReadBytes]
		for len(data) > 0 && !utf8.Valid(data) {
			data = data[:len(data)-1]
		}
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return nil, model.ErrInvalidUTF8
	}

	raw := string(data)
	crlf := strings.Contains(raw, "\r\n")
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	norm = strings.TrimSuffix(norm, "\n")

	var lines []string
	if norm == "" && len(data) == 0 {
		lines = []string{""}
	} else {
		lines = strings.Split(norm, "\n")
		for i, l := range lines {
			if strings.ContainsRune(l, '\t') {
				lines[i] = strings.ReplaceAll(l, "\t", "    ")
			}
		}
	}

	lang := DetectLanguage(path)
	return &Document{
		Path:       path,
		Title:      filepath.Base(path),
		Language:   lang,
		Raw:        raw,
		Lines:      lines,
		TOC:        extractSymbols(lang, lines),
		TotalBytes: info.Size(),
		Truncated:  truncated,
		CRLF:       crlf,
	}, nil
}

func extractSymbols(lang string, lines []string) []model.TOCItem {
	var toc []model.TOCItem
	for i, line := range lines {
		if len(toc) >= 120 {
			break
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		var title string
		switch lang {
		case "Go":
			if m := reGoDecl.FindStringSubmatch(line); len(m) >= 4 {
				title = m[1] + " " + m[3]
			}
		case "Python":
			if m := rePyDecl.FindStringSubmatch(line); len(m) >= 3 {
				title = m[1] + " " + m[2]
			}
		case "JavaScript", "JSX", "TypeScript", "TSX":
			if m := reJSDecl.FindStringSubmatch(line); len(m) >= 3 {
				title = m[1] + " " + m[2]
			}
		case "Rust":
			if m := reRustDecl.FindStringSubmatch(line); len(m) >= 3 {
				title = m[1] + " " + m[2]
			}
		case "C", "C++":
			if m := reCDecl.FindStringSubmatch(line); len(m) >= 3 {
				title = m[1] + " " + m[2]
			}
		case "SQL":
			if m := reSQLStmt.FindStringSubmatch(line); len(m) >= 3 {
				title = strings.ToUpper(m[1]) + " " + m[2]
			}
		case "TOML", "Config":
			if m := reSection.FindStringSubmatch(trimmed); len(m) >= 2 {
				title = "[" + m[1] + "]"
			}
		case "JSON":
			if m := reJSONKey.FindStringSubmatch(line); len(m) >= 2 {
				title = m[1]
			}
		}
		if title != "" {
			toc = append(toc, model.TOCItem{Title: title, Page: i})
		}
	}
	return toc
}

// Search performs case-insensitive line matching across the loaded text/code document.
func (d *Document) Search(query string) []model.SearchMatch {
	if d == nil {
		return nil
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	var matches []model.SearchMatch
	for i, line := range d.Lines {
		if idx := strings.Index(strings.ToLower(line), q); idx >= 0 {
			snip := strings.TrimSpace(line)
			if len([]rune(snip)) > 110 {
				snip = string([]rune(snip)[:110]) + "…"
			}
			matches = append(matches, model.SearchMatch{
				Page:      i,
				CharStart: idx,
				CharLen:   len(q),
				Snippet:   fmt.Sprintf("L%d: %s", i+1, snip),
			})
			if len(matches) >= 500 {
				break
			}
		}
	}
	return matches
}

var commonKeywords = map[string]bool{
	"func": true, "package": true, "import": true, "return": true, "var": true, "const": true,
	"type": true, "struct": true, "interface": true, "map": true, "chan": true, "go": true,
	"defer": true, "select": true, "case": true, "default": true, "switch": true, "break": true,
	"continue": true, "for": true, "range": true, "if": true, "else": true, "nil": true,
	"true": true, "false": true, "def": true, "class": true, "from": true, "as": true,
	"with": true, "try": true, "except": true, "finally": true, "raise": true, "async": true,
	"await": true, "yield": true, "lambda": true, "pass": true, "None": true, "True": true,
	"False": true, "function": true, "let": true, "export": true, "null": true, "undefined": true,
	"fn": true, "pub": true, "impl": true, "trait": true, "enum": true, "match": true, "mut": true,
	"use": true, "mod": true, "SELECT": true, "FROM": true, "WHERE": true, "INSERT": true,
	"UPDATE": true, "DELETE": true, "CREATE": true, "TABLE": true, "JOIN": true, "AND": true,
	"OR": true, "NOT": true, "IN": true, "ORDER": true, "BY": true, "LIMIT": true,
}

var commonTypes = map[string]bool{
	"string": true, "int": true, "int64": true, "int32": true, "uint": true, "uint64": true,
	"float64": true, "float32": true, "bool": true, "byte": true, "rune": true, "error": true,
	"any": true, "context": true, "Promise": true, "Array": true, "String": true, "Vec": true,
	"Option": true, "Result": true, "INTEGER": true, "TEXT": true, "REAL": true, "BLOB": true,
}

// TokenizeLine splits a single line of code/text into lightweight syntax spans.
func TokenizeLine(lang, line string) []Span {
	if line == "" {
		return nil
	}
	if lang == "Plain Text" || lang == "Log" || lang == "CSV" {
		return []Span{{Text: line, Kind: SpanPlain}}
	}

	hashComments := lang == "Python" || lang == "Shell" || lang == "YAML" || lang == "TOML" || lang == "Config" || lang == "Ruby" || lang == "Makefile" || lang == "Dockerfile"
	dashComments := lang == "SQL"

	var out []Span
	push := func(text string, kind SpanKind) {
		if text == "" {
			return
		}
		if len(out) > 0 && out[len(out)-1].Kind == kind {
			out[len(out)-1].Text += text
			return
		}
		out = append(out, Span{Text: text, Kind: kind})
	}

	n := len(line)
	for i := 0; i < n; {
		if line[i] == '/' && i+1 < n && line[i+1] == '/' {
			push(line[i:], SpanComment)
			break
		}
		if hashComments && line[i] == '#' {
			push(line[i:], SpanComment)
			break
		}
		if dashComments && line[i] == '-' && i+1 < n && line[i+1] == '-' {
			push(line[i:], SpanComment)
			break
		}
		if line[i] == '"' || line[i] == '\'' || line[i] == '`' {
			q := line[i]
			j := i + 1
			for j < n {
				if line[j] == '\\' && q != '`' && j+1 < n {
					j += 2
					continue
				}
				if line[j] == q {
					j++
					break
				}
				j++
			}
			push(line[i:j], SpanString)
			i = j
			continue
		}
		if line[i] >= '0' && line[i] <= '9' && (i == 0 || !isIdentChar(rune(line[i-1]))) {
			j := i + 1
			for j < n && (isIdentChar(rune(line[j])) || line[j] == '.') {
				j++
			}
			push(line[i:j], SpanNumber)
			i = j
			continue
		}
		if isIdentStart(line[i]) {
			j := i + 1
			for j < n && isIdentChar(rune(line[j])) {
				j++
			}
			word := line[i:j]
			switch {
			case commonKeywords[word] || (lang == "SQL" && commonKeywords[strings.ToUpper(word)]):
				push(word, SpanKeyword)
			case commonTypes[word]:
				push(word, SpanType)
			default:
				push(word, SpanPlain)
			}
			i = j
			continue
		}
		j := i + 1
		for j < n && !isIdentStart(line[j]) && !(line[j] >= '0' && line[j] <= '9') &&
			line[j] != '"' && line[j] != '\'' && line[j] != '`' && line[j] != '/' && line[j] != '#' && line[j] != '-' {
			j++
		}
		push(line[i:j], SpanPlain)
		i = j
	}
	return out
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}
