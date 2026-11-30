package videoplayer

import (
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	"wannawave/internal/model"
)

type Backend string

const (
	BackendMPV    Backend = "mpv"
	BackendSystem Backend = "system"
)

type State struct {
	Path     string
	Title    string
	Backend  Backend
	Ready    bool
	Playing  bool
	Ended    bool
	Muted    bool
	Volume   float64
	Speed    float64
	Position time.Duration
	Duration time.Duration
	Width    int
	Height   int
	Error    string
}

type Player struct {
	mu       sync.Mutex
	path     string
	title    string
	backend  Backend
	mpv      *mpvInstance
	sys      *ui.VideoPlayer
	volume   float64
	muted    bool
	speed    float64
	onChange func()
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
		path:     filePath,
		title:    filepath.Base(filePath),
		volume:   0.85,
		speed:    1.0,
		onChange: opts.OnChange,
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
	if p == nil {
		return
	}
	p.mu.Lock()
	mpv := p.mpv
	sys := p.sys
	p.mu.Unlock()
	if mpv != nil {
		ui.Image(c, mpv.syncBitmap()).Fill().Fit(ui.Contain)
		return
	}
	if sys != nil {
		ui.Video(c, sys).Fill().Fit(ui.Contain)
	}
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
	v = min(max(v, 0), 1)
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
		p.sys.SetVolume(v)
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
	speed = min(max(speed, 0.25), 3.0)
	p.mu.Lock()
	p.speed = speed
	p.mu.Unlock()
	if p.mpv != nil {
		p.mpv.setDouble("speed", speed)
	} else if p.sys != nil {
		p.sys.SetRate(speed)
	}
}

func (p *Player) State() State {
	p.mu.Lock()
	st := State{
		Path:    p.path,
		Title:   p.title,
		Backend: p.backend,
		Volume:  p.volume,
		Muted:   p.muted,
		Speed:   p.speed,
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
