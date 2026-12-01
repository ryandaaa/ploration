package videoplayer

import (
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	"ploration/internal/model"
)

type Backend string

const (
	BackendMPV    Backend = "mpv"
	BackendSystem Backend = "system"
)

type TrackInfo struct {
	ID       int
	Type     string
	Title    string
	Lang     string
	Codec    string
	Selected bool
	External bool
}

type ChapterInfo struct {
	Title string
	Time  time.Duration
}

type State struct {
	Path            string
	Title           string
	Backend         Backend
	Ready           bool
	Playing         bool
	Ended           bool
	Muted           bool
	Volume          float64
	Speed           float64
	PitchCorrection bool
	Position        time.Duration
	Duration        time.Duration
	Width           int
	Height          int
	Error           string

	Tracks     []TrackInfo
	Chapters   []ChapterInfo
	AudioID    int
	SubID      int
	AudioDelay float64
	SubDelay   float64
	SubScale   float64
	SubPos     int
	Aspect     string
	Rotate     int
	Zoom       float64
	Panscan    float64
	Brightness int
	Contrast   int
	Saturation int
	Gamma      int
	ABLoopA    float64
	ABLoopB    float64
	VideoCodec string
	AudioCodec string
	FPS        float64
}

type Player struct {
	mu              sync.Mutex
	path            string
	title           string
	backend         Backend
	mpv             *mpvInstance
	sys             *ui.VideoPlayer
	volume          float64
	muted           bool
	speed           float64
	pitchCorr       bool
	audioDelay      float64
	subDelay        float64
	subScale        float64
	subPos          int
	aspect          string
	rotate          int
	zoom            float64
	panscan         float64
	brightness      int
	contrast        int
	saturation      int
	gamma           int
	abLoopA         float64
	abLoopB         float64
	onChange        func()
}

type OpenOptions struct {
	HeadlessAudio bool
	PreferSystem  bool
	OnChange      func()
}

func Open(filePath string, opts OpenOptions) (*Player, error) {
	mt, err := model.DetectMediaType(filePath)
	if err != nil {
		return nil, err
	}
	if mt != model.MediaVideo {
		return nil, fmt.Errorf("%w: expected video, got %s", model.ErrUnsupportedFormat, mt.Label())
	}

	p := &Player{
		path:      filePath,
		title:     filepath.Base(filePath),
		volume:    0.85,
		speed:     1.0,
		pitchCorr: true,
		subScale:  1.0,
		subPos:    100,
		abLoopA:   -1,
		abLoopB:   -1,
		onChange:  opts.OnChange,
	}

	if !opts.PreferSystem {
		if inst, err := openMPV(filePath, opts.HeadlessAudio, opts.OnChange); err == nil {
			p.backend = BackendMPV
			p.mpv = inst
			return p, nil
		}
	}

	sysPlayer, err := video.Open(filePath)
	if err != nil {
		return nil, err
	}
	p.backend = BackendSystem
	p.sys = sysPlayer
	return p, nil
}

func (p *Player) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	mpv := p.mpv
	sys := p.sys
	p.mpv = nil
	p.sys = nil
	p.mu.Unlock()
	if mpv != nil {
		mpv.close()
	}
	if sys != nil {
		sys.Close()
	}
}

// Render draws the video element into the current MyGo UI context.
func (p *Player) Render(c *ui.Context) {
	w, h := c.Size()
	p.RenderIn(c, w, h)
}

// RenderIn draws the video element inside an explicit (availW, availH) stage box,
// honoring Aspect Ratio, Rotation, Fill/Crop (Panscan), and Zoom.
func (p *Player) RenderIn(c *ui.Context, availW, availH float32) {
	if p == nil {
		return
	}
	p.mu.Lock()
	mpv := p.mpv
	sys := p.sys
	aspect := p.aspect
	panscan := p.panscan
	zoom := p.zoom
	p.mu.Unlock()

	if mpv != nil {
		bmp := mpv.syncBitmap()
		bw, bh := bmp.Size()
		if bw <= 0 || bh <= 0 || availW <= 0 || availH <= 0 {
			fit := ui.Contain
			if panscan > 0.5 {
				fit = ui.Cover
			}
			ui.Image(c, bmp).Fill().Fit(fit)
			return
		}
		dispW, dispH := computeVideoDisplaySize(bw, bh, availW, availH, aspect, panscan, zoom)
		ui.Image(c, bmp).Size(dispW, dispH).Fit(ui.FillBox)
		return
	}
	if sys != nil {
		ui.Video(c, sys).Fill().Fit(ui.Contain)
	}
}

func computeVideoDisplaySize(bw, bh int, availW, availH float32, aspect string, panscan, zoom float64) (float32, float32) {
	targetAR := float32(bw) / float32(bh)
	switch aspect {
	case "16:9":
		targetAR = 16.0 / 9.0
	case "4:3":
		targetAR = 4.0 / 3.0
	case "21:9":
		targetAR = 21.0 / 9.0
	case "1:1":
		targetAR = 1.0
	}
	var dispW, dispH float32
	if panscan > 0.5 {
		if availW/availH > targetAR {
			dispW = availW
			dispH = availW / targetAR
		} else {
			dispH = availH
			dispW = availH * targetAR
		}
	} else {
		if availW/availH > targetAR {
			dispH = availH
			dispW = availH * targetAR
		} else {
			dispW = availW
			dispH = availW / targetAR
		}
	}
	if zoom != 0 {
		scale := float32(math.Pow(2, zoom))
		dispW *= scale
		dispH *= scale
	}
	return dispW, dispH
}

func (p *Player) Bitmap() *ui.Bitmap {
	if p == nil || p.mpv == nil {
		return nil
	}
	return p.mpv.syncBitmap()
}

func (p *Player) Play() {
	if p == nil {
		return
	}
	if p.mpv != nil {
		p.mpv.setFlag("pause", false)
		p.mpv.mu.Lock()
		p.mpv.playing = true
		p.mpv.ended = false
		p.mpv.mu.Unlock()
	} else if p.sys != nil {
		p.sys.Play()
	}
}

func (p *Player) Pause() {
	if p == nil {
		return
	}
	if p.mpv != nil {
		p.mpv.setFlag("pause", true)
		p.mpv.mu.Lock()
		p.mpv.playing = false
		p.mpv.mu.Unlock()
	} else if p.sys != nil {
		p.sys.Pause()
	}
}

func (p *Player) TogglePlay() {
	st := p.State()
	if st.Playing {
		p.Pause()
	} else {
		if st.Ended {
			p.Seek(0)
		}
		p.Play()
	}
}

func (p *Player) Seek(pos time.Duration) {
	if p == nil {
		return
	}
	if pos < 0 {
		pos = 0
	}
	if p.mpv != nil {
		_ = p.mpv.cmd("seek", fmt.Sprintf("%.3f", pos.Seconds()), "absolute")
		p.mpv.mu.Lock()
		p.mpv.pos = pos
		p.mpv.mu.Unlock()
	} else if p.sys != nil {
		p.sys.Seek(pos)
	}
}

func (p *Player) SetVolume(v float64) {
	v = min(max(v, 0), 1.5)
	p.mu.Lock()
	p.volume = v
	if v > 0 {
		p.muted = false
	}
	p.mu.Unlock()
	if p.mpv != nil {
		p.mpv.setDouble("volume", v*100)
		p.mpv.setFlag("mute", false)
	} else if p.sys != nil {
		p.sys.SetVolume(min(v, 1.0))
		p.sys.SetMuted(false)
	}
}

func (p *Player) SetMuted(m bool) {
	p.mu.Lock()
	p.muted = m
	p.mu.Unlock()
	if p.mpv != nil {
		p.mpv.setFlag("mute", m)
	} else if p.sys != nil {
		p.sys.SetMuted(m)
	}
}

func (p *Player) SetSpeed(speed float64) {
	speed = min(max(speed, 0.25), 4.0)
	p.mu.Lock()
	p.speed = speed
	p.mu.Unlock()
	if p.mpv != nil {
		p.mpv.setDouble("speed", speed)
	} else if p.sys != nil {
		p.sys.SetRate(speed)
	}
}

func (p *Player) SetPitchCorrection(enabled bool) {
	p.mu.Lock()
	p.pitchCorr = enabled
	p.mu.Unlock()
	if p.mpv != nil {
		p.mpv.setFlag("audio-pitch-correction", enabled)
	}
}

func (p *Player) FrameStep() {
	if p != nil && p.mpv != nil {
		_ = p.mpv.cmd("frame-step")
		p.mpv.mu.Lock()
		p.mpv.playing = false
		p.mpv.mu.Unlock()
		p.mpv.requestRender()
	}
}

func (p *Player) FrameBackStep() {
	if p == nil || p.mpv == nil {
		return
	}
	p.mpv.setFlag("pause", true)
	if err := p.mpv.cmd("frame-back-step"); err != nil {
		st := p.State()
		fps := st.FPS
		if fps <= 0 {
			fps = 24
		}
		step := 1.0 / fps
		target := max(st.Position.Seconds()-step, 0)
		_ = p.mpv.cmd("seek", fmt.Sprintf("%.3f", target), "absolute+exact")
		p.mpv.mu.Lock()
		p.mpv.pos = time.Duration(target * float64(time.Second))
		p.mpv.mu.Unlock()
	}
	p.mpv.mu.Lock()
	p.mpv.playing = false
	p.mpv.mu.Unlock()
	p.mpv.requestRender()
}

func (p *Player) SetAudioTrack(id int) {
	if p == nil || p.mpv == nil {
		return
	}
	if id <= 0 {
		p.mpv.setString("aid", "no")
	} else {
		p.mpv.setInt64("aid", int64(id))
	}
	p.mpv.mu.Lock()
	p.mpv.audioID = id
	p.mpv.refreshMetadataLocked()
	p.mpv.mu.Unlock()
}

func (p *Player) SetSubtitleTrack(id int) {
	if p == nil || p.mpv == nil {
		return
	}
	if id <= 0 {
		p.mpv.setString("sid", "no")
	} else {
		p.mpv.setInt64("sid", int64(id))
	}
	p.mpv.mu.Lock()
	p.mpv.subID = id
	p.mpv.refreshMetadataLocked()
	p.mpv.mu.Unlock()
}

func (p *Player) AddSubtitle(subPath string) error {
	if p == nil || p.mpv == nil {
		return fmt.Errorf("external subtitles require mpv backend")
	}
	if err := p.mpv.cmd("sub-add", subPath, "select"); err != nil {
		return err
	}
	p.mpv.mu.Lock()
	p.mpv.refreshMetadataLocked()
	p.mpv.mu.Unlock()
	return nil
}

func (p *Player) CycleSubtitleTrack() string {
	st := p.State()
	var subs []TrackInfo
	for _, t := range st.Tracks {
		if t.Type == "sub" {
			subs = append(subs, t)
		}
	}
	if len(subs) == 0 {
		return "No subtitles"
	}
	if st.SubID <= 0 {
		p.SetSubtitleTrack(subs[0].ID)
		return trackLabel(subs[0])
	}
	for i, s := range subs {
		if s.ID == st.SubID {
			if i+1 < len(subs) {
				p.SetSubtitleTrack(subs[i+1].ID)
				return trackLabel(subs[i+1])
			}
			p.SetSubtitleTrack(0)
			return "Subtitles: Off"
		}
	}
	p.SetSubtitleTrack(subs[0].ID)
	return trackLabel(subs[0])
}

func (p *Player) CycleAudioTrack() string {
	st := p.State()
	var auds []TrackInfo
	for _, t := range st.Tracks {
		if t.Type == "audio" {
			auds = append(auds, t)
		}
	}
	if len(auds) <= 1 {
		return "Single audio track"
	}
	for i, a := range auds {
		if a.ID == st.AudioID {
			next := auds[(i+1)%len(auds)]
			p.SetAudioTrack(next.ID)
			return trackLabel(next)
		}
	}
	p.SetAudioTrack(auds[0].ID)
	return trackLabel(auds[0])
}

func trackLabel(t TrackInfo) string {
	if t.Title != "" && t.Lang != "" {
		return fmt.Sprintf("%s (%s)", t.Title, t.Lang)
	}
	if t.Title != "" {
		return t.Title
	}
	if t.Lang != "" {
		return fmt.Sprintf("Track %d (%s)", t.ID, t.Lang)
	}
	return fmt.Sprintf("Track %d", t.ID)
}

func (p *Player) SetSubDelay(sec float64) {
	sec = min(max(sec, -30), 30)
	p.mu.Lock()
	p.subDelay = sec
	p.mu.Unlock()
	if p.mpv != nil {
		p.mpv.setDouble("sub-delay", sec)
		p.mpv.requestRender()
	}
}

func (p *Player) SetAudioDelay(sec float64) {
	sec = min(max(sec, -10), 10)
	p.mu.Lock()
	p.audioDelay = sec
	p.mu.Unlock()
	if p.mpv != nil {
		p.mpv.setDouble("audio-delay", sec)
	}
}

func (p *Player) SetSubScale(scale float64) {
	scale = min(max(scale, 0.4), 2.5)
	p.mu.Lock()
	p.subScale = scale
	p.mu.Unlock()
	if p.mpv != nil {
		p.mpv.setDouble("sub-scale", scale)
		p.mpv.requestRender()
	}
}

func (p *Player) SetSubPos(pos int) {
	pos = min(max(pos, 10), 150)
	p.mu.Lock()
	p.subPos = pos
	p.mu.Unlock()
	if p.mpv != nil {
		p.mpv.setInt64("sub-pos", int64(pos))
		p.mpv.requestRender()
	}
}

func (p *Player) SetAspect(ratio string) {
	p.mu.Lock()
	p.aspect = ratio
	cb := p.onChange
	p.mu.Unlock()
	if cb != nil {
		cb()
	}
}

func (p *Player) CycleAspect() string {
	opts := []string{"", "16:9", "4:3", "21:9", "1:1"}
	cur := p.State().Aspect
	next := ""
	for i, o := range opts {
		if o == cur {
			next = opts[(i+1)%len(opts)]
			break
		}
	}
	p.SetAspect(next)
	if next == "" {
		return "Aspect: Auto"
	}
	return "Aspect: " + next
}

func (p *Player) SetRotate(deg int) {
	deg = ((deg % 360) + 360) % 360
	p.mu.Lock()
	p.rotate = deg
	bri, con, sat, gam := p.brightness, p.contrast, p.saturation, p.gamma
	mpv := p.mpv
	p.mu.Unlock()
	if mpv != nil {
		mpv.setPostParams(deg, bri, con, sat, gam)
	}
}

func (p *Player) Rotate90() int {
	next := (p.State().Rotate + 90) % 360
	p.SetRotate(next)
	return next
}

func (p *Player) SetZoom(z float64) {
	z = min(max(z, -0.5), 2.0)
	p.mu.Lock()
	p.zoom = z
	cb := p.onChange
	p.mu.Unlock()
	if cb != nil {
		cb()
	}
}

func (p *Player) SetPanscan(ps float64) {
	ps = min(max(ps, 0), 1)
	p.mu.Lock()
	p.panscan = ps
	cb := p.onChange
	p.mu.Unlock()
	if cb != nil {
		cb()
	}
}

func (p *Player) SetEQ(brightness, contrast, saturation, gamma int) {
	clamp := func(v int) int { return min(max(v, -100), 100) }
	brightness = clamp(brightness)
	contrast = clamp(contrast)
	saturation = clamp(saturation)
	gamma = clamp(gamma)
	p.mu.Lock()
	p.brightness = brightness
	p.contrast = contrast
	p.saturation = saturation
	p.gamma = gamma
	rot := p.rotate
	mpv := p.mpv
	p.mu.Unlock()
	if mpv != nil {
		mpv.setPostParams(rot, brightness, contrast, saturation, gamma)
	}
}

func (p *Player) ResetEQ() {
	p.SetEQ(0, 0, 0, 0)
	p.SetZoom(0)
	p.SetPanscan(0)
	p.SetRotate(0)
	p.SetAspect("")
}

func (p *Player) ToggleABLoop() string {
	st := p.State()
	curSec := st.Position.Seconds()
	p.mu.Lock()
	defer p.mu.Unlock()

	switch {
	case p.abLoopA < 0:
		p.abLoopA = curSec
		p.abLoopB = -1
		if p.mpv != nil {
			p.mpv.setDouble("ab-loop-a", curSec)
			p.mpv.setString("ab-loop-b", "no")
		}
		return fmt.Sprintf("Loop A set (%.1fs)", curSec)
	case p.abLoopB < 0:
		b := max(curSec, p.abLoopA+0.2)
		p.abLoopB = b
		if p.mpv != nil {
			p.mpv.setDouble("ab-loop-b", b)
		}
		return fmt.Sprintf("A-B Loop active (%.1fs - %.1fs)", p.abLoopA, b)
	default:
		p.abLoopA = -1
		p.abLoopB = -1
		if p.mpv != nil {
			p.mpv.setString("ab-loop-a", "no")
			p.mpv.setString("ab-loop-b", "no")
		}
		return "A-B Loop cleared"
	}
}

func (p *Player) ClearABLoop() {
	p.mu.Lock()
	p.abLoopA = -1
	p.abLoopB = -1
	p.mu.Unlock()
	if p.mpv != nil {
		p.mpv.setString("ab-loop-a", "no")
		p.mpv.setString("ab-loop-b", "no")
	}
}

func (p *Player) Screenshot(dstPath string) error {
	if p == nil {
		return fmt.Errorf("no active video")
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	if p.mpv != nil {
		st := p.State()
		hasPost := st.Rotate != 0 || st.Brightness != 0 || st.Contrast != 0 || st.Saturation != 0 || st.Gamma != 0
		if !hasPost {
			if err := p.mpv.cmd("screenshot-to-file", dstPath, "subtitles"); err == nil {
				return nil
			}
		}
		if img := p.mpv.snapshotRGBA(); img != nil {
			f, err := os.Create(dstPath)
			if err != nil {
				return err
			}
			encErr := png.Encode(f, img)
			closeErr := f.Close()
			if encErr != nil {
				return encErr
			}
			return closeErr
		}
	}
	return fmt.Errorf("screenshot unavailable on current backend")
}

func (p *Player) State() State {
	p.mu.Lock()
	st := State{
		Path:            p.path,
		Title:           p.title,
		Backend:         p.backend,
		Volume:          p.volume,
		Muted:           p.muted,
		Speed:           p.speed,
		PitchCorrection: p.pitchCorr,
		AudioDelay:      p.audioDelay,
		SubDelay:        p.subDelay,
		SubScale:        p.subScale,
		SubPos:          p.subPos,
		Aspect:          p.aspect,
		Rotate:          p.rotate,
		Zoom:            p.zoom,
		Panscan:         p.panscan,
		Brightness:      p.brightness,
		Contrast:        p.contrast,
		Saturation:      p.saturation,
		Gamma:           p.gamma,
		ABLoopA:         p.abLoopA,
		ABLoopB:         p.abLoopB,
	}
	mpv := p.mpv
	sys := p.sys
	p.mu.Unlock()

	if mpv != nil {
		mpv.mu.Lock()
		st.Ready = mpv.ready
		st.Playing = mpv.playing
		st.Ended = mpv.ended
		st.Position = mpv.pos
		st.Duration = mpv.dur
		st.Width = mpv.vidW
		st.Height = mpv.vidH
		st.Error = mpv.errMsg
		st.Tracks = slices.Clone(mpv.tracks)
		st.Chapters = slices.Clone(mpv.chapters)
		st.AudioID = mpv.audioID
		st.SubID = mpv.subID
		st.VideoCodec = mpv.videoCodec
		st.AudioCodec = mpv.audioCodec
		st.FPS = mpv.fps
		mpv.mu.Unlock()
	} else if sys != nil {
		st.Ready = sys.Ready()
		st.Playing = sys.Playing()
		st.Ended = sys.Ended()
		st.Position = sys.Position()
		st.Duration = sys.Duration()
		st.Width, st.Height = sys.Size()
		if err := sys.Err(); err != nil {
			st.Error = err.Error()
		}
	}
	return st
}
