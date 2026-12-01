package videoplayer

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"ploration/internal/model"
)

func makeTestVideo(t *testing.T, path string) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	cmd := exec.Command("ffmpeg", "-y", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=size=320x180:rate=24:duration=1.5",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1.5",
		"-c:v", "libx264", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-shortest", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg video fixture %s: %v (%s)", path, err, string(out))
	}
}

func TestVideoPlayerMPVHappyPaths(t *testing.T) {
	dir := t.TempDir()
	for _, ext := range []string{"clip.mp4", "clip.mkv"} {
		t.Run(ext, func(t *testing.T) {
			vp := filepath.Join(dir, ext)
			makeTestVideo(t, vp)

			p, err := Open(vp, OpenOptions{HeadlessAudio: true})
			if err != nil {
				t.Fatalf("Open(%s): %v", ext, err)
			}
			defer p.Close()

			if p.State().Backend != BackendMPV {
				t.Fatalf("expected BackendMPV, got %v", p.State().Backend)
			}

			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				st := p.State()
				if st.Error != "" {
					t.Fatalf("mpv error: %s", st.Error)
				}
				if st.Ready && st.Duration > 0 && st.Width == 320 && st.Height == 180 {
					break
				}
				time.Sleep(30 * time.Millisecond)
			}
			st := p.State()
			if !st.Ready || st.Width != 320 || st.Height != 180 || st.Duration < time.Second {
				t.Fatalf("unexpected ready state: %+v", st)
			}

			p.Pause()
			p.SetSpeed(1.5)
			p.SetVolume(0.5)
			p.SetMuted(true)
			p.Seek(700 * time.Millisecond)
			time.Sleep(80 * time.Millisecond)
			st = p.State()
			if st.Playing || !st.Muted || st.Speed != 1.5 {
				t.Fatalf("controls state = %+v", st)
			}
			p.Play()
			time.Sleep(50 * time.Millisecond)
			if !p.State().Playing {
				t.Fatal("expected Playing true after Play()")
			}
		})
	}
}

func TestVideoPlayerSadPaths(t *testing.T) {
	dir := t.TempDir()

	if _, err := Open(filepath.Join(dir, "missing.mp4"), OpenOptions{HeadlessAudio: true}); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("missing err = %v", err)
	}

	md := filepath.Join(dir, "note.md")
	_ = os.WriteFile(md, []byte("# Not video"), 0o644)
	if _, err := Open(md, OpenOptions{HeadlessAudio: true}); !errors.Is(err, model.ErrUnsupportedFormat) {
		t.Fatalf("wrong type err = %v", err)
	}

	corruptMP4 := filepath.Join(dir, "corrupt.mp4")
	_ = os.WriteFile(corruptMP4, []byte("\x00\x00\x00\x18ftypmp42corrupt_payload"), 0o644)
	p, err := Open(corruptMP4, OpenOptions{HeadlessAudio: true})
	if err == nil {
		defer p.Close()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			st := p.State()
			if st.Error != "" || st.Ended {
				break
			}
			time.Sleep(30 * time.Millisecond)
		}
		st := p.State()
		if st.Error == "" && !st.Ended && st.Ready {
			t.Fatalf("corrupt MP4 unexpectedly became ready: %+v", st)
		}
	}
}

func TestVideoPlayerProFeatures(t *testing.T) {
	dir := t.TempDir()
	vp := filepath.Join(dir, "feature.mkv")
	makeTestVideo(t, vp)

	// Create matching .srt subtitle file so external subtitle loading works.
	srt := filepath.Join(dir, "extra.srt")
	_ = os.WriteFile(srt, []byte("1\n00:00:00,000 --> 00:00:01,500\nHello Ploration\n"), 0o644)

	p, err := Open(vp, OpenOptions{HeadlessAudio: true})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer p.Close()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st := p.State(); st.Ready && len(st.Tracks) > 0 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	st := p.State()
	if !st.Ready || len(st.Tracks) == 0 {
		t.Fatalf("expected ready state with tracks, got %+v", st)
	}

	// External subtitle + delay + scale + pos
	if err := p.AddSubtitle(srt); err != nil {
		t.Fatalf("AddSubtitle: %v", err)
	}
	p.SetSubDelay(0.4)
	p.SetAudioDelay(-0.2)
	p.SetSubScale(1.4)
	p.SetSubPos(85)

	// Aspect, Rotate, Zoom, Panscan, EQ, Volume Boost (150%), Speed (3.0x)
	if lbl := p.CycleAspect(); lbl != "Aspect: 16:9" {
		t.Fatalf("CycleAspect = %q, want Aspect: 16:9", lbl)
	}
	if deg := p.Rotate90(); deg != 90 {
		t.Fatalf("Rotate90 = %d, want 90", deg)
	}
	p.SetZoom(0.25)
	p.SetPanscan(1.0)
	p.SetEQ(15, -10, 20, 5)
	p.SetVolume(1.35)
	p.SetSpeed(3.0)
	p.SetPitchCorrection(false)

	// A-B Loop
	if msg := p.ToggleABLoop(); msg == "" {
		t.Fatal("expected Loop A message")
	}
	p.Seek(900 * time.Millisecond)
	if msg := p.ToggleABLoop(); msg == "" {
		t.Fatal("expected A-B Loop active message")
	}
	st = p.State()
	if st.ABLoopA < 0 || st.ABLoopB <= st.ABLoopA || st.Brightness != 15 || st.Rotate != 90 || st.Volume != 1.35 || st.Speed != 3.0 {
		t.Fatalf("unexpected pro state: %+v", st)
	}
	p.ClearABLoop()
	p.ResetEQ()
	if st := p.State(); st.Brightness != 0 || st.Rotate != 0 || st.Aspect != "" || st.ABLoopA >= 0 {
		t.Fatalf("ResetEQ/ClearABLoop failed: %+v", st)
	}

	// Frame Step + Snapshot
	p.FrameStep()
	shotPath := filepath.Join(dir, "snap.png")
	if err := p.Screenshot(shotPath); err != nil {
		t.Fatalf("Screenshot: %v", err)
	}
	if info, err := os.Stat(shotPath); err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty snapshot PNG, stat=%v err=%v", info, err)
	}
}

func TestVideoPlayerPixelTransformations(t *testing.T) {
	dir := t.TempDir()
	vp := filepath.Join(dir, "px.mp4")
	makeTestVideo(t, vp)

	p, err := Open(vp, OpenOptions{HeadlessAudio: true})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer p.Close()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st := p.State(); st.Ready && p.mpv.snapshotRGBA() != nil {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	p.Pause()
	time.Sleep(80 * time.Millisecond)

	base := p.mpv.snapshotRGBA()
	if base == nil {
		t.Fatal("expected initial snapshotRGBA")
	}
	t.Logf("base dims=%dx%d", base.Rect.Dx(), base.Rect.Dy())

	// 1. Rotate 90° should swap display buffer dimensions (320x180 -> 180x320)
	p.Rotate90()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snap := p.mpv.snapshotRGBA()
		if snap != nil && snap.Rect.Dx() == 180 && snap.Rect.Dy() == 320 {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	rotSnap := p.mpv.snapshotRGBA()
	if rotSnap.Rect.Dx() != 180 || rotSnap.Rect.Dy() != 320 {
		t.Fatalf("expected rotated buffer 180x320, got %dx%d", rotSnap.Rect.Dx(), rotSnap.Rect.Dy())
	}
	p.SetRotate(0)
	time.Sleep(100 * time.Millisecond)

	// 2. Aspect Ratio 4:3, Zoom, and Panscan display sizing
	dw, dh := computeVideoDisplaySize(320, 180, 800, 600, "4:3", 0, 0)
	if dw != 800 || dh != 600 {
		t.Fatalf("expected 4:3 inside 800x600 -> 800x600, got %.0fx%.0f", dw, dh)
	}
	dwCrop, dhCrop := computeVideoDisplaySize(320, 180, 800, 600, "", 1.0, 0)
	if dwCrop <= 800 || dhCrop != 600 {
		t.Fatalf("expected panscan cover for 16:9 inside 800x600 -> >800x600, got %.0fx%.0f", dwCrop, dhCrop)
	}
	dwZoom, dhZoom := computeVideoDisplaySize(320, 180, 800, 600, "1:1", 0, 1.0)
	if dwZoom != 1200 || dhZoom != 1200 {
		t.Fatalf("expected 1:1 with zoom=1.0 -> 1200x1200, got %.0fx%.0f", dwZoom, dhZoom)
	}

	// 3. Brightness EQ (+60) while paused should visibly brighten pixel values!
	beforeEQ := p.mpv.snapshotRGBA()
	sumRGB := func(r []byte) int64 {
		var s int64
		for i := 0; i < len(r); i += 4 {
			s += int64(r[i]) + int64(r[i+1]) + int64(r[i+2])
		}
		return s
	}
	lumaBefore := sumRGB(beforeEQ.Pix)
	p.SetEQ(60, 0, 0, 0)
	afterEQ := p.mpv.snapshotRGBA()
	lumaAfter := sumRGB(afterEQ.Pix)
	t.Logf("luma before=%d after=%d", lumaBefore, lumaAfter)
	if lumaAfter <= lumaBefore {
		t.Fatalf("expected Brightness +60 to increase frame luma (before=%d after=%d)", lumaBefore, lumaAfter)
	}
}

func TestVideoPlayerNonCLocaleInit(t *testing.T) {
	t.Setenv("LC_NUMERIC", "en_US.UTF-8")
	dir := t.TempDir()
	vp := filepath.Join(dir, "loc.mp4")
	makeTestVideo(t, vp)

	p, err := Open(vp, OpenOptions{HeadlessAudio: true})
	if err != nil {
		t.Fatalf("Open under non-C LC_NUMERIC: %v", err)
	}
	defer p.Close()
	if p.State().Backend != BackendMPV {
		t.Fatalf("expected BackendMPV after ensureCNumericLocale, got %v", p.State().Backend)
	}
}
