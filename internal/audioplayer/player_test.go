package audioplayer

import (
	"encoding/binary"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ploration/internal/model"
)

func writeTestWAV(t *testing.T, path string, durSec float64) {
	t.Helper()
	const sampleRate = 48000
	const channels = 1
	numSamples := int(durSec * sampleRate)
	dataLen := numSamples * channels * 2
	buf := make([]byte, 44+dataLen)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataLen))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], channels)
	binary.LittleEndian.PutUint32(buf[24:28], sampleRate)
	binary.LittleEndian.PutUint32(buf[28:32], sampleRate*channels*2)
	binary.LittleEndian.PutUint16(buf[32:34], channels*2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataLen))
	for i := range numSamples {
		s := int16(12000 * math.Sin(2*math.Pi*440*float64(i)/sampleRate))
		binary.LittleEndian.PutUint16(buf[44+i*2:46+i*2], uint16(s))
	}
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAudioPlayerHappyPaths(t *testing.T) {
	dir := t.TempDir()
	track1 := filepath.Join(dir, "01_alpha.wav")
	track2 := filepath.Join(dir, "02_beta.wav")
	track3 := filepath.Join(dir, "03_gamma.wav")
	writeTestWAV(t, track1, 1.0)
	writeTestWAV(t, track2, 1.0)
	writeTestWAV(t, track3, 1.0)
	// Non-audio sibling should be ignored by ScanFolder
	if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("# Notes"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := NewManager(nil)
	defer m.Close()

	if err := m.OpenTrack(track1, true, true); err != nil {
		t.Fatalf("OpenTrack: %v", err)
	}
	st := m.State()
	if !st.Active || st.Playing || len(st.Queue) != 3 || st.Index != 0 {
		t.Fatalf("initial state = %+v", st)
	}
	if st.Duration < 900*time.Millisecond {
		t.Fatalf("unexpected duration: %v", st.Duration)
	}

	m.Play()
	if !m.State().Playing {
		t.Fatal("expected playing after Play()")
	}
	m.Seek(500 * time.Millisecond)
	if pos := m.State().Position; pos < 400*time.Millisecond {
		t.Fatalf("unexpected seek pos: %v", pos)
	}
	m.SetSpeed(1.5)
	m.SetVolume(0.4)
	m.SetMuted(true)
	if !m.State().Muted || m.State().Speed != 1.5 {
		t.Fatalf("speed/mute state = %+v", m.State())
	}

	// PauseForVideo pauses active music
	if !m.PauseForVideo() {
		t.Fatal("expected PauseForVideo to pause active music")
	}
	if m.State().Playing {
		t.Fatal("expected paused after PauseForVideo")
	}

	// Next / Prev / Repeat / Shuffle
	if err := m.Next(); err != nil {
		t.Fatalf("Next: %v", err)
	}
	if m.State().Index != 1 {
		t.Fatalf("index after Next = %d, want 1", m.State().Index)
	}
	if err := m.Prev(); err != nil {
		t.Fatalf("Prev: %v", err)
	}
	if m.State().Index != 0 {
		t.Fatalf("index after Prev = %d, want 0", m.State().Index)
	}

	if r := m.CycleRepeat(); r != model.RepeatAll {
		t.Fatalf("CycleRepeat 1 = %v", r)
	}
	if r := m.CycleRepeat(); r != model.RepeatOne {
		t.Fatalf("CycleRepeat 2 = %v", r)
	}
	m.SetShuffle(true)
	if !m.State().Shuffle {
		t.Fatal("expected Shuffle true")
	}
}

func TestAudioFormatsWithFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	wav := filepath.Join(dir, "src.wav")
	writeTestWAV(t, wav, 0.5)

	encOut, _ := exec.Command("ffmpeg", "-hide_banner", "-encoders").CombinedOutput()
	encStr := string(encOut)

	formats := []struct {
		name string
		args []string
	}{
		{"song.mp3", []string{"-metadata", "title=Wave Track", "-metadata", "artist=Ploration"}},
		{"song.flac", nil},
	}
	if strings.Contains(encStr, "libvorbis") {
		formats = append(formats, struct {
			name string
			args []string
		}{"song.ogg", []string{"-c:a", "libvorbis"}})
	} else {
		formats = append(formats, struct {
			name string
			args []string
		}{"song.m4a", []string{"-c:a", "aac"}})
	}

	m := NewManager(nil)
	defer m.Close()

	for _, tc := range formats {
		out := filepath.Join(dir, tc.name)
		args := append([]string{"-y", "-loglevel", "error", "-i", wav}, tc.args...)
		args = append(args, out)
		if msg, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg %s: %v (%s)", tc.name, err, string(msg))
		}
		if err := m.OpenTrack(out, false, true); err != nil {
			t.Fatalf("OpenTrack(%s): %v", tc.name, err)
		}
		st := m.State()
		if st.Duration < 350*time.Millisecond {
			t.Fatalf("%s duration too short: %v", tc.name, st.Duration)
		}
		if tc.name == "song.mp3" && st.Track.Title != "Wave Track" {
			t.Fatalf("ID3 title = %q, want Wave Track", st.Track.Title)
		}
	}
}

func TestAudioPlayerSadPaths(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(nil)
	defer m.Close()

	// Missing file
	if err := m.OpenTrack(filepath.Join(dir, "missing.mp3"), false, true); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("missing track err = %v", err)
	}

	// Wrong media type
	md := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(md, []byte("# Hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.OpenTrack(md, false, true); !errors.Is(err, ErrInvalidTrack) {
		t.Fatalf("wrong type err = %v", err)
	}

	// Corrupt middle track in queue should auto-skip to track 3
	t1 := filepath.Join(dir, "01.wav")
	t2Corrupt := filepath.Join(dir, "02.mp3")
	t3 := filepath.Join(dir, "03.wav")
	writeTestWAV(t, t1, 0.4)
	if err := os.WriteFile(t2Corrupt, []byte("ID3\x03\x00\x00\x00\x00\x00\x00garbage_not_audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestWAV(t, t3, 0.4)

	if err := m.OpenTrack(t1, true, true); err != nil {
		t.Fatalf("OpenTrack t1: %v", err)
	}
	if err := m.Next(); err != nil {
		t.Fatalf("Next skipping corrupt track failed: %v", err)
	}
	if m.State().Track.Path != t3 {
		t.Fatalf("expected skip to t3 (%s), got %s", t3, m.State().Track.Path)
	}

	// All corrupt queue should return ErrAllCorrupt without hanging
	bad1 := filepath.Join(dir, "bad1.wav")
	bad2 := filepath.Join(dir, "bad2.wav")
	_ = os.WriteFile(bad1, []byte("RIFF0000WAVEbad"), 0o644)
	_ = os.WriteFile(bad2, []byte("RIFF0000WAVEbad"), 0o644)
	if err := m.LoadQueue([]model.QueueItem{
		{Path: bad1, Title: "Bad 1"},
		{Path: bad2, Title: "Bad 2"},
	}, 0, true); err == nil {
		t.Fatal("expected error for corrupt track 0")
	}
	if err := m.Next(); !errors.Is(err, ErrAllCorrupt) {
		t.Fatalf("all corrupt Next err = %v, want ErrAllCorrupt", err)
	}
}
