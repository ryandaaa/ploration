package audioplayer

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/aac"
	_ "github.com/egoist/mygo/audio/flac"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/mp4"
	_ "github.com/egoist/mygo/audio/vorbis"

	"ploration/internal/model"
)

var (
	ErrEmptyQueue   = errors.New("audioplayer: queue is empty")
	ErrAllCorrupt   = errors.New("audioplayer: no playable tracks in queue")
	ErrInvalidTrack = errors.New("audioplayer: track is not playable")
)

type State struct {
	Active         bool
	Playing        bool
	Muted          bool
	Shuffle        bool
	Repeat         model.RepeatMode
	Volume         float64
	Speed          float64
	PreservesPitch bool
	Position       time.Duration
	Duration       time.Duration
	Index          int
	OrderPos       int
	Order          []int
	Track          model.QueueItem
	Queue          []model.QueueItem
	LastError      string
}

type Manager struct {
	mu             sync.Mutex
	player         *audio.Player
	offEnd         func()
	releaseNP      func()
	offNPCmd       func()
	queue          []model.QueueItem
	order          []int // shuffled or linear indices into queue
	orderPos       int
	index          int
	volume         float64
	muted          bool
	speed          float64
	preservesPitch bool
	shuffle        bool
	repeat         model.RepeatMode
	lastErr        string
	onChange       func()
	closed         bool
}

func NewManager(onChange func()) *Manager {
	audio.SetLatency(audio.LatencyInteractive)
	m := &Manager{
		volume:         0.85,
		speed:          1.0,
		preservesPitch: true,
		repeat:         model.RepeatOff,
		index:          -1,
		orderPos:       -1,
		onChange:       onChange,
	}
	m.offNPCmd = mygo.NowPlaying.OnCommand(func(cmd mygo.MediaCommand, _ time.Duration) {
		switch cmd {
		case mygo.MediaNext:
			_ = m.Next()
		case mygo.MediaPrevious:
			_ = m.Prev()
		}
	})
	return m
}

func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	m.stopLocked()
	offCmd := m.offNPCmd
	m.offNPCmd = nil
	m.mu.Unlock()
	if offCmd != nil {
		offCmd()
	}
}

func (m *Manager) notify() {
	m.mu.Lock()
	fn := m.onChange
	m.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := State{
		Active:         m.player != nil,
		Muted:          m.muted,
		Shuffle:        m.shuffle,
		Repeat:         m.repeat,
		Volume:         m.volume,
		Speed:          m.speed,
		PreservesPitch: m.preservesPitch,
		Index:          m.index,
		OrderPos:       m.orderPos,
		Order:          slices.Clone(m.order),
		Queue:          slices.Clone(m.queue),
		LastError:      m.lastErr,
	}
	if m.index >= 0 && m.index < len(m.queue) {
		st.Track = m.queue[m.index]
	}
	if m.player != nil {
		st.Playing = m.player.Playing()
		st.Position = m.player.Position()
		st.Duration = m.player.Duration()
		if st.Duration > 0 && st.Track.Duration == 0 {
			st.Track.Duration = st.Duration.Seconds()
		}
	}
	return st
}

// OpenTrack opens a track, optionally scanning sibling audio files in the same folder.
func (m *Manager) OpenTrack(path string, autoQueueFolder bool, startPaused bool) error {
	mt, err := model.DetectMediaType(path)
	if err != nil {
		m.setError(err.Error())
		return err
	}
	if mt != model.MediaMusic {
		err := fmt.Errorf("%w: %s is %s", ErrInvalidTrack, path, mt.Label())
		m.setError(err.Error())
		return err
	}

	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}

	var queue []model.QueueItem
	targetIdx := 0
	if autoQueueFolder {
		queue, targetIdx = ScanFolder(abs)
	}
	if len(queue) == 0 {
		queue = []model.QueueItem{ReadMetadata(abs)}
		targetIdx = 0
	}

	m.mu.Lock()
	m.queue = queue
	m.rebuildOrderLocked(targetIdx)
	m.mu.Unlock()

	return m.PlayIndex(targetIdx, startPaused)
}

func (m *Manager) LoadQueue(items []model.QueueItem, startIdx int, startPaused bool) error {
	if len(items) == 0 {
		return ErrEmptyQueue
	}
	if startIdx < 0 || startIdx >= len(items) {
		startIdx = 0
	}
	m.mu.Lock()
	m.queue = slices.Clone(items)
	m.rebuildOrderLocked(startIdx)
	m.mu.Unlock()
	return m.PlayIndex(startIdx, startPaused)
}

func (m *Manager) PlayIndex(idx int, startPaused bool) error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return errors.New("audioplayer: closed")
	}
	if idx < 0 || idx >= len(m.queue) {
		m.mu.Unlock()
		return ErrEmptyQueue
	}
	item := m.queue[idx]
	m.mu.Unlock()

	f, err := os.Open(item.Path)
	if err != nil {
		m.setError(fmt.Sprintf("%s: %v", filepath.Base(item.Path), err))
		return err
	}
	p, err := audio.OpenStream(f)
	if err != nil {
		_ = f.Close()
		m.setError(fmt.Sprintf("%s: %v", filepath.Base(item.Path), err))
		return err
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		p.Close()
		return errors.New("audioplayer: closed")
	}
	m.stopLocked()
	m.player = p
	m.index = idx
	if pos := slices.Index(m.order, idx); pos >= 0 {
		m.orderPos = pos
	}
	m.lastErr = ""
	if item.Title == "" {
		item = ReadMetadata(item.Path)
		m.queue[idx] = item
	}
	dur := p.Duration()
	if dur > 0 {
		m.queue[idx].Duration = dur.Seconds()
	}
	effVol := m.volume
	if m.muted {
		effVol = 0
	}
	p.SetVolume(effVol).SetSpeed(m.speed).SetPreservesPitch(m.preservesPitch)
	p.SetLoop(m.repeat == model.RepeatOne)

	m.offEnd = p.OnEnd(func() {
		m.handleTrackEnded(p)
	})
	m.releaseNP = mygo.NowPlaying.Control(p)
	npState := mygo.PlaybackPaused
	if !startPaused {
		p.Play()
		npState = mygo.PlaybackPlaying
	}
	artist := item.Artist
	if artist == "" {
		artist = filepath.Base(filepath.Dir(item.Path))
	}
	mygo.NowPlaying.Set(mygo.NowPlayingInfo{
		Title:    item.Title,
		Artist:   artist,
		Album:    item.Album,
		Duration: dur,
		Rate:     m.speed,
		State:    npState,
		Commands: mygo.MediaPlay | mygo.MediaPause | mygo.MediaStop | mygo.MediaNext | mygo.MediaPrevious | mygo.MediaSeek,
	})
	m.mu.Unlock()
	m.notify()
	return nil
}

func (m *Manager) handleTrackEnded(endedPlayer *audio.Player) {
	m.mu.Lock()
	if m.closed || m.player != endedPlayer || m.repeat == model.RepeatOne {
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	if err := m.advance(1, false); err != nil {
		m.notify()
	}
}

func (m *Manager) Next() error {
	return m.advance(1, true)
}

func (m *Manager) Prev() error {
	m.mu.Lock()
	p := m.player
	pos := time.Duration(0)
	if p != nil {
		pos = p.Position()
	}
	m.mu.Unlock()
	if p != nil && pos > 3*time.Second {
		m.Seek(0)
		return nil
	}
	return m.advance(-1, true)
}

func (m *Manager) advance(delta int, userTriggered bool) error {
	m.mu.Lock()
	n := len(m.queue)
	if n == 0 || len(m.order) == 0 {
		m.mu.Unlock()
		return ErrEmptyQueue
	}
	startOrderPos := m.orderPos
	if startOrderPos < 0 {
		startOrderPos = 0
	}
	repeat := m.repeat
	m.mu.Unlock()

	var firstErr error
	for step := 1; step <= n; step++ {
		nextOrderPos := startOrderPos + delta*step
		if nextOrderPos >= n || nextOrderPos < 0 {
			if repeat == model.RepeatAll || (userTriggered && n > 1) {
				nextOrderPos = ((nextOrderPos % n) + n) % n
			} else {
				m.mu.Lock()
				if m.player != nil {
					m.player.Pause()
					mygo.NowPlaying.SetPlayback(mygo.PlaybackPaused, m.player.Position())
				}
				m.mu.Unlock()
				m.notify()
				return nil
			}
		}
		m.mu.Lock()
		if nextOrderPos < 0 || nextOrderPos >= len(m.order) {
			m.mu.Unlock()
			return ErrEmptyQueue
		}
		targetIdx := m.order[nextOrderPos]
		m.mu.Unlock()

		err := m.PlayIndex(targetIdx, false)
		if err == nil {
			return nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	err := fmt.Errorf("%w: %v", ErrAllCorrupt, firstErr)
	m.setError(err.Error())
	return err
}

func (m *Manager) Play() {
	m.mu.Lock()
	p := m.player
	if p != nil {
		p.Play()
		mygo.NowPlaying.Sync()
	}
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) Pause() {
	m.mu.Lock()
	p := m.player
	if p != nil {
		p.Pause()
		mygo.NowPlaying.Sync()
	}
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) TogglePlay() {
	m.mu.Lock()
	p := m.player
	if p != nil {
		if p.Playing() {
			p.Pause()
		} else {
			p.Play()
		}
		mygo.NowPlaying.Sync()
	}
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) PauseForVideo() bool {
	m.mu.Lock()
	p := m.player
	wasPlaying := p != nil && p.Playing()
	if wasPlaying {
		p.Pause()
		mygo.NowPlaying.Sync()
	}
	m.mu.Unlock()
	if wasPlaying {
		m.notify()
	}
	return wasPlaying
}

func (m *Manager) Stop() {
	m.mu.Lock()
	m.stopLocked()
	m.lastErr = ""
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) Seek(d time.Duration) {
	if d < 0 {
		d = 0
	}
	m.mu.Lock()
	p := m.player
	if p != nil {
		p.Seek(d)
		mygo.NowPlaying.Sync()
	}
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) SetVolume(v float64) {
	v = min(max(v, 0), 1)
	m.mu.Lock()
	m.volume = v
	if v > 0 {
		m.muted = false
	}
	if m.player != nil {
		eff := v
		if m.muted {
			eff = 0
		}
		m.player.SetVolume(eff)
	}
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) SetMuted(muted bool) {
	m.mu.Lock()
	m.muted = muted
	if m.player != nil {
		eff := m.volume
		if muted {
			eff = 0
		}
		m.player.SetVolume(eff)
	}
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) SetSpeed(speed float64) {
	speed = min(max(speed, 0.5), 2.5)
	m.mu.Lock()
	m.speed = speed
	if m.player != nil {
		m.player.SetSpeed(speed)
		mygo.NowPlaying.Sync()
	}
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) SetShuffle(shuffle bool) {
	m.mu.Lock()
	m.shuffle = shuffle
	m.rebuildOrderLocked(m.index)
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) SetRepeat(r model.RepeatMode) {
	m.mu.Lock()
	m.repeat = r
	if m.player != nil {
		m.player.SetLoop(r == model.RepeatOne)
	}
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) CycleRepeat() model.RepeatMode {
	m.mu.Lock()
	switch m.repeat {
	case model.RepeatOff:
		m.repeat = model.RepeatAll
	case model.RepeatAll:
		m.repeat = model.RepeatOne
	default:
		m.repeat = model.RepeatOff
	}
	r := m.repeat
	if m.player != nil {
		m.player.SetLoop(r == model.RepeatOne)
	}
	m.mu.Unlock()
	m.notify()
	return r
}

func (m *Manager) setError(msg string) {
	m.mu.Lock()
	m.lastErr = msg
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) stopLocked() {
	if m.offEnd != nil {
		m.offEnd()
		m.offEnd = nil
	}
	if m.releaseNP != nil {
		m.releaseNP()
		m.releaseNP = nil
	}
	if m.player != nil {
		m.player.Close()
		m.player = nil
	}
	mygo.NowPlaying.Clear()
}

func (m *Manager) rebuildOrderLocked(currentIdx int) {
	n := len(m.queue)
	m.order = make([]int, n)
	for i := range n {
		m.order[i] = i
	}
	if m.shuffle && n > 1 {
		for i := n - 1; i > 0; i-- {
			j := rand.IntN(i + 1)
			m.order[i], m.order[j] = m.order[j], m.order[i]
		}
		if currentIdx >= 0 && currentIdx < n {
			if pos := slices.Index(m.order, currentIdx); pos > 0 {
				m.order[0], m.order[pos] = m.order[pos], m.order[0]
			}
			m.orderPos = 0
			return
		}
	}
	if currentIdx >= 0 && currentIdx < n {
		m.orderPos = currentIdx
	} else if n > 0 {
		m.orderPos = 0
	} else {
		m.orderPos = -1
	}
}

// ScanFolder collects playable music files in the same directory as targetPath.
func ScanFolder(targetPath string) ([]model.QueueItem, int) {
	dir := filepath.Dir(targetPath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, -1
	}
	var paths []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if model.MediaTypeForExt(p) == model.MediaMusic {
			paths = append(paths, p)
		}
	}
	slices.SortFunc(paths, func(a, b string) int {
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})
	items := make([]model.QueueItem, 0, len(paths))
	idx := -1
	cleanTarget := filepath.Clean(targetPath)
	for i, p := range paths {
		items = append(items, ReadMetadata(p))
		if filepath.Clean(p) == cleanTarget {
			idx = i
		}
	}
	return items, idx
}

// ReadMetadata extracts basic ID3v2/ID3v1 tags (title, artist, album) when present,
// falling back cleanly to the filename without extension.
func ReadMetadata(path string) model.QueueItem {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	item := model.QueueItem{
		Path:  path,
		Title: base,
	}
	f, err := os.Open(path)
	if err != nil {
		return item
	}
	defer f.Close()

	var hdr [10]byte
	if _, err := io.ReadFull(f, hdr[:]); err == nil && string(hdr[:3]) == "ID3" {
		major := hdr[3]
		tagSize := int(hdr[6]&0x7f)<<21 | int(hdr[7]&0x7f)<<14 | int(hdr[8]&0x7f)<<7 | int(hdr[9]&0x7f)
		if tagSize > 0 && tagSize <= 2<<20 {
			buf := make([]byte, tagSize)
			if n, _ := io.ReadFull(f, buf); n > 0 {
				parseID3v2(buf[:n], major, &item)
			}
		}
	}
	if item.Title == base && item.Artist == "" {
		if info, err := f.Stat(); err == nil && info.Size() >= 128 {
			var tail [128]byte
			if _, err := f.ReadAt(tail[:], info.Size()-128); err == nil && string(tail[:3]) == "TAG" {
				if t := trimID3Text(tail[3:33]); t != "" {
					item.Title = t
				}
				if a := trimID3Text(tail[33:63]); a != "" {
					item.Artist = a
				}
				if al := trimID3Text(tail[63:93]); al != "" {
					item.Album = al
				}
			}
		}
	}
	return item
}

func parseID3v2(buf []byte, major byte, item *model.QueueItem) {
	if major < 3 || major > 4 {
		return
	}
	pos := 0
	for pos+10 <= len(buf) {
		id := string(buf[pos : pos+4])
		if id == "\x00\x00\x00\x00" || strings.TrimRight(id, "\x00") == "" {
			break
		}
		var size int
		if major == 4 {
			size = int(buf[pos+4]&0x7f)<<21 | int(buf[pos+5]&0x7f)<<14 | int(buf[pos+6]&0x7f)<<7 | int(buf[pos+7]&0x7f)
		} else {
			size = int(binary.BigEndian.Uint32(buf[pos+4 : pos+8]))
		}
		pos += 10
		if size <= 0 || pos+size > len(buf) {
			break
		}
		payload := buf[pos : pos+size]
		pos += size
		if len(payload) < 2 {
			continue
		}
		val := decodeID3String(payload[0], payload[1:])
		if val == "" {
			continue
		}
		switch id {
		case "TIT2":
			item.Title = val
		case "TPE1":
			item.Artist = val
		case "TALB":
			item.Album = val
		}
	}
}

func decodeID3String(enc byte, raw []byte) string {
	switch enc {
	case 0, 3:
		return trimID3Text(raw)
	case 1, 2:
		if len(raw) >= 2 && ((raw[0] == 0xFF && raw[1] == 0xFE) || (raw[0] == 0xFE && raw[1] == 0xFF)) {
			le := raw[0] == 0xFF
			raw = raw[2:]
			var runes []rune
			for i := 0; i+1 < len(raw); i += 2 {
				var u uint16
				if le {
					u = binary.LittleEndian.Uint16(raw[i : i+2])
				} else {
					u = binary.BigEndian.Uint16(raw[i : i+2])
				}
				if u == 0 {
					break
				}
				runes = append(runes, rune(u))
			}
			return strings.TrimSpace(string(runes))
		}
		return trimID3Text(raw)
	default:
		return trimID3Text(raw)
	}
}

func trimID3Text(b []byte) string {
	return strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
}
