package videoplayer

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"wannawave/internal/model"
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
