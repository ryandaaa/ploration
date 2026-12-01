package model

import "testing"

func TestSuiteModesExhaustive(t *testing.T) {
	modes := AllSuiteModes()
	if len(modes) != 5 {
		t.Fatalf("expected 5 suite modes, got %d", len(modes))
	}
	seen := make(map[SuiteMode]bool)
	for _, m := range modes {
		if !m.Valid() {
			t.Fatalf("mode %q should be valid", m)
		}
		if seen[m] {
			t.Fatalf("duplicate mode %q", m)
		}
		seen[m] = true
		if m.Title() == "" {
			t.Fatalf("mode %q has empty Title()", m)
		}
		if m.FullTitle() != "Ploration "+m.Title() {
			t.Fatalf("mode %q FullTitle() = %q", m, m.FullTitle())
		}
		if m.Tagline() == "" {
			t.Fatalf("mode %q has empty Tagline()", m)
		}
	}

	if SuiteMode("invalid").Valid() {
		t.Fatal("invalid mode reported Valid()")
	}
	if ParseSuiteMode("  WAVE ") != ModeWave {
		t.Fatalf("ParseSuiteMode case/trim failed: %q", ParseSuiteMode("  WAVE "))
	}
	if ParseSuiteMode("unknown") != ModeFiles {
		t.Fatalf("ParseSuiteMode unknown should fallback to ModeFiles")
	}
	if ParseSuiteMode("") != ModeFiles {
		t.Fatalf("ParseSuiteMode empty should fallback to ModeFiles")
	}
}

func TestSuiteModeMediaMapping(t *testing.T) {
	cases := []struct {
		mt   MediaType
		want SuiteMode
	}{
		{MediaUnknown, ModeFiles},
		{MediaMusic, ModeWave},
		{MediaVideo, ModeVids},
		{MediaPDF, ModeRead},
		{MediaWord, ModeRead},
		{MediaMarkdown, ModeRead},
		{MediaText, ModeRead},
		{MediaEPUB, ModeRead},
		{MediaImage, ModeLens},
	}
	for _, tc := range cases {
		got := SuiteModeForMediaType(tc.mt)
		if got != tc.want {
			t.Fatalf("SuiteModeForMediaType(%q) = %q, want %q", tc.mt, got, tc.want)
		}
		if tc.mt != MediaUnknown && !got.MatchesMediaType(tc.mt) {
			t.Fatalf("%q should match %q", got, tc.mt)
		}
		for _, other := range AllSuiteModes() {
			if other != got && other.MatchesMediaType(tc.mt) {
				t.Fatalf("%q should not match %q", other, tc.mt)
			}
		}
	}
}

func TestCrossOSPathsAndExtensions(t *testing.T) {
	paths := []struct {
		path string
		want MediaType
	}{
		{`C:\Users\Ryanda\Music\track.MP3`, MediaMusic},
		{`\\NAS\Media\Anime\episode01.MkV`, MediaVideo},
		{`/home/user/Books/novel.EpUb`, MediaEPUB},
		{`/Users/dev/Docs/README.MARKDOWN`, MediaMarkdown},
		{`D:\Photos\cover.WebP`, MediaImage},
		{`/tmp/paper.pdf`, MediaPDF},
		{`C:\Docs\Skripsi_Final.DOCX`, MediaWord},
		{`/home/user/Draft.odt`, MediaWord},
		{`/home/user/Notes.rtf`, MediaWord},
		{`C:\src\app\main.go`, MediaText},
		{`/home/user/notes.TXT`, MediaText},
		{`/home/user/Makefile`, MediaText},
		{`/tmp/archive.zip`, MediaUnknown},
		{`/tmp/bundle.tar.gz`, MediaUnknown},
		{`/tmp/bundle.tgz`, MediaUnknown},
	}
	for _, tc := range paths {
		if got := MediaTypeForExt(tc.path); got != tc.want {
			t.Fatalf("MediaTypeForExt(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
	for _, ext := range SupportedExtensions() {
		if MediaTypeForExt("sample"+ext) == MediaUnknown {
			t.Fatalf("SupportedExtensions contains unmapped ext %q", ext)
		}
	}
}
