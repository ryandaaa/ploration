package videoplayer

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/ui"
)

const (
	mpvFormatString = 1
	mpvFormatFlag   = 3
	mpvFormatInt64  = 4
	mpvFormatDouble = 5

	mpvRenderParamInvalid   = 0
	mpvRenderParamAPIType   = 1
	mpvRenderParamSWSize    = 17
	mpvRenderParamSWFormat  = 18
	mpvRenderParamSWStride  = 19
	mpvRenderParamSWPointer = 20

	mpvEventNone       = 0
	mpvEventShutdown   = 1
	mpvEventEndFile    = 7
	mpvEventFileLoaded = 8
)

type mpvRenderParam struct {
	Type int32
	_    int32
	Data unsafe.Pointer
}

type mpvEvent struct {
	EventID       int32
	Error         int32
	ReplyUserdata uint64
	Data          unsafe.Pointer
}

type mpvAPI struct {
	create               func() uintptr
	initialize           func(ctx uintptr) int32
	terminateDestroy     func(ctx uintptr)
	free                 func(data *byte)
	command              func(ctx uintptr, args **byte) int32
	setProperty          func(ctx uintptr, name *byte, format int32, data unsafe.Pointer) int32
	setPropertyString    func(ctx, name, data *byte) int32
	setPropertyStringRaw func(ctx uintptr, name, data *byte) int32
	getProperty          func(ctx uintptr, name *byte, format int32, data unsafe.Pointer) int32
	waitEvent            func(ctx uintptr, timeout float64) *mpvEvent
	renderContextCreate  func(res *uintptr, mpv uintptr, params *mpvRenderParam) int32
	renderContextSetCB   func(ctx uintptr, cb uintptr, cbCtx uintptr)
	renderContextUpdate  func(ctx uintptr) uint64
	renderContextRender  func(ctx uintptr, params *mpvRenderParam) int32
	renderContextFree    func(ctx uintptr)
}

var (
	mpvOnce sync.Once
	mpvLib  *mpvAPI
	mpvErr  error
)

func mpvCandidates() []string {
	var paths []string
	if p := strings.TrimSpace(os.Getenv("PLORATION_MPV_PATH")); p != "" {
		paths = append(paths, p)
	}
	var names []string
	switch runtime.GOOS {
	case "darwin":
		names = []string{"libmpv.2.dylib", "libmpv.dylib"}
	case "windows":
		names = []string{"libmpv-2.dll", "mpv-2.dll"}
	default:
		names = []string{"libmpv.so.2", "libmpv.so"}
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		for _, n := range names {
			paths = append(paths, filepath.Join(dir, n))
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, n := range names {
			paths = append(paths, filepath.Join(home, ".local", "lib", n))
		}
	}
	for _, n := range names {
		paths = append(paths, filepath.Join("/usr/local/lib", n), filepath.Join("/usr/lib", n), n)
	}
	return paths
}

func loadMPV() (*mpvAPI, error) {
	mpvOnce.Do(func() {
		var lib uintptr
		var lastErr error
		for _, p := range mpvCandidates() {
			if p == "" {
				continue
			}
			h, err := openSharedLib(p)
			if err == nil && h != 0 {
				lib = h
				break
			}
			lastErr = err
		}
		if lib == 0 {
			mpvErr = fmt.Errorf("mpv library not found: %v", lastErr)
			return
		}
		a := &mpvAPI{}
		purego.RegisterLibFunc(&a.create, lib, "mpv_create")
		purego.RegisterLibFunc(&a.initialize, lib, "mpv_initialize")
		purego.RegisterLibFunc(&a.terminateDestroy, lib, "mpv_terminate_destroy")
		purego.RegisterLibFunc(&a.free, lib, "mpv_free")
		purego.RegisterLibFunc(&a.command, lib, "mpv_command")
		purego.RegisterLibFunc(&a.setProperty, lib, "mpv_set_property")
		purego.RegisterLibFunc(&a.setPropertyStringRaw, lib, "mpv_set_property_string")
		purego.RegisterLibFunc(&a.getProperty, lib, "mpv_get_property")
		purego.RegisterLibFunc(&a.waitEvent, lib, "mpv_wait_event")
		purego.RegisterLibFunc(&a.renderContextCreate, lib, "mpv_render_context_create")
		purego.RegisterLibFunc(&a.renderContextSetCB, lib, "mpv_render_context_set_update_callback")
		purego.RegisterLibFunc(&a.renderContextUpdate, lib, "mpv_render_context_update")
		purego.RegisterLibFunc(&a.renderContextRender, lib, "mpv_render_context_render")
		purego.RegisterLibFunc(&a.renderContextFree, lib, "mpv_render_context_free")
		mpvLib = a
	})
	return mpvLib, mpvErr
}

type mpvInstance struct {
	api        *mpvAPI
	handle     uintptr
	renderCtx  uintptr
	bitmap     *ui.Bitmap
	frameBuf   *image.RGBA
	postBuf    *image.RGBA
	pendingImg *image.RGBA
	frameDirty bool
	onChange   func()

	mu         sync.Mutex
	ready      bool
	playing    bool
	ended      bool
	muted      bool
	volume     float64
	speed      float64
	dur        time.Duration
	pos        time.Duration
	vidW       int
	vidH       int
	rotate     int
	brightness int
	contrast   int
	saturation int
	gamma      int
	errMsg     string
	closed     bool
	renderW    int
	renderH    int
	tracks     []TrackInfo
	chapters   []ChapterInfo
	audioID    int
	subID      int
	videoCodec string
	audioCodec string
	fps        float64

	wakeup   chan struct{}
	forceCh  chan struct{}
	stopCh   chan struct{}
	doneCh   chan struct{}
	cbHandle uintptr
}

var (
	swAPIType = []byte("sw\x00")
	swFormat  = []byte("rgba\x00")
)

var (
	cbRegistryMu sync.Mutex
	cbRegistry   = map[uintptr]*mpvInstance{}
	cbNextID     uintptr = 1
	sharedWakeCB         = purego.NewCallback(func(ctx uintptr) uintptr {
		cbRegistryMu.Lock()
		inst := cbRegistry[ctx]
		cbRegistryMu.Unlock()
		if inst != nil {
			select {
			case inst.wakeup <- struct{}{}:
			default:
			}
		}
		return 0
	})
)

var (
	cLocaleBytes = []byte("C\x00")
)

func ensureCNumericLocale() {
	var libs []string
	var lcNumeric int32
	switch runtime.GOOS {
	case "darwin":
		libs = []string{"libSystem.B.dylib"}
		lcNumeric = 4
	case "windows":
		libs = []string{"ucrtbase.dll", "msvcrt.dll"}
		lcNumeric = 4
	default:
		libs = []string{"libc.so.6", "libc.so"}
		lcNumeric = 1
	}
	for _, name := range libs {
		h, err := openSharedLib(name)
		if err != nil || h == 0 {
			continue
		}
		var setlocale func(category int32, locale *byte) uintptr
		purego.RegisterLibFunc(&setlocale, h, "setlocale")
		setlocale(lcNumeric, &cLocaleBytes[0])
		return
	}
}

func openMPV(path string, headlessAudio bool, onChange func()) (*mpvInstance, error) {
	ensureCNumericLocale()
	a, err := loadMPV()
	if err != nil {
		return nil, err
	}
	h := a.create()
	if h == 0 {
		return nil, errors.New("mpv: failed to create handle")
	}

	setStr := func(k, v string) {
		kb := cstr(k)
		vb := cstr(v)
		a.setPropertyStringRaw(h, &kb[0], &vb[0])
	}
	setStr("vo", "libmpv")
	if headlessAudio {
		setStr("ao", "null")
	} else {
		setStr("ao", "pulse,alsa,coreaudio,wasapi,null")
	}
	setStr("hwdec", "auto-safe")
	setStr("keep-open", "yes")
	setStr("sub-auto", "fuzzy")
	setStr("volume-max", "150")
	setStr("terminal", "no")
	setStr("msg-level", "all=error")

	if rc := a.initialize(h); rc < 0 {
		a.terminateDestroy(h)
		return nil, fmt.Errorf("mpv: initialize failed (code %d)", rc)
	}

	var rctx uintptr
	params := []mpvRenderParam{
		{Type: mpvRenderParamAPIType, Data: unsafe.Pointer(&swAPIType[0])},
		{Type: mpvRenderParamInvalid, Data: nil},
	}
	if rc := a.renderContextCreate(&rctx, h, &params[0]); rc < 0 || rctx == 0 {
		a.terminateDestroy(h)
		return nil, fmt.Errorf("mpv: render context create failed (code %d)", rc)
	}

	inst := &mpvInstance{
		api:       a,
		handle:    h,
		renderCtx: rctx,
		bitmap:    ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 9))),
		onChange:  onChange,
		volume:    0.85,
		speed:     1.0,
		playing:   true,
		renderW:   960,
		renderH:   540,
		wakeup:    make(chan struct{}, 1),
		forceCh:   make(chan struct{}, 1),
		stopCh:    make(chan struct{}),
		doneCh:    make(chan struct{}),
	}

	cbRegistryMu.Lock()
	id := cbNextID
	cbNextID++
	cbRegistry[id] = inst
	cbRegistryMu.Unlock()
	inst.cbHandle = id

	a.renderContextSetCB(rctx, sharedWakeCB, id)

	if err := inst.cmd("loadfile", path, "replace"); err != nil {
		inst.close()
		return nil, err
	}

	go inst.loop()
	return inst, nil
}

func (m *mpvInstance) cmd(args ...string) error {
	cstrs := make([][]byte, len(args))
	ptrs := make([]*byte, len(args)+1)
	for i, s := range args {
		cstrs[i] = cstr(s)
		ptrs[i] = &cstrs[i][0]
	}
	rc := m.api.command(m.handle, &ptrs[0])
	runtime.KeepAlive(cstrs)
	runtime.KeepAlive(ptrs)
	if rc < 0 {
		return fmt.Errorf("mpv command %q failed (code %d)", strings.Join(args, " "), rc)
	}
	return nil
}

func (m *mpvInstance) setFlag(name string, v bool) {
	var flag int32
	if v {
		flag = 1
	}
	k := cstr(name)
	m.api.setProperty(m.handle, &k[0], mpvFormatFlag, unsafe.Pointer(&flag))
}

func (m *mpvInstance) setDouble(name string, v float64) {
	k := cstr(name)
	m.api.setProperty(m.handle, &k[0], mpvFormatDouble, unsafe.Pointer(&v))
}

func (m *mpvInstance) setInt64(name string, v int64) {
	k := cstr(name)
	m.api.setProperty(m.handle, &k[0], mpvFormatInt64, unsafe.Pointer(&v))
}

func (m *mpvInstance) setString(name, v string) {
	k := cstr(name)
	val := cstr(v)
	m.api.setPropertyStringRaw(m.handle, &k[0], &val[0])
}

func (m *mpvInstance) getString(name string) (string, bool) {
	var ptr *byte
	k := cstr(name)
	if m.api.getProperty(m.handle, &k[0], mpvFormatString, unsafe.Pointer(&ptr)) < 0 || ptr == nil {
		return "", false
	}
	s := cstrToGo(ptr)
	m.api.free(ptr)
	return s, true
}

func cstrToGo(p *byte) string {
	if p == nil {
		return ""
	}
	base := unsafe.Pointer(p)
	n := 0
	for n < 1<<20 && *(*byte)(unsafe.Add(base, n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}

func (m *mpvInstance) getDouble(name string) (float64, bool) {
	var out float64
	k := cstr(name)
	if m.api.getProperty(m.handle, &k[0], mpvFormatDouble, unsafe.Pointer(&out)) < 0 {
		return 0, false
	}
	return out, true
}

func (m *mpvInstance) getInt64(name string) (int64, bool) {
	var out int64
	k := cstr(name)
	if m.api.getProperty(m.handle, &k[0], mpvFormatInt64, unsafe.Pointer(&out)) < 0 {
		return 0, false
	}
	return out, true
}

func (m *mpvInstance) getFlag(name string) (bool, bool) {
	var out int32
	k := cstr(name)
	if m.api.getProperty(m.handle, &k[0], mpvFormatFlag, unsafe.Pointer(&out)) < 0 {
		return false, false
	}
	return out != 0, true
}

func (m *mpvInstance) loop() {
	defer close(m.doneCh)
	ticker := time.NewTicker(40 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-m.stopCh:
			return
		case <-m.wakeup:
			m.renderIfUpdated(false)
			m.drainEvents()
		case <-m.forceCh:
			m.renderIfUpdated(true)
		case <-ticker.C:
			m.renderIfUpdated(false)
			m.drainEvents()
			m.pollMetrics()
		}
	}
}

func (m *mpvInstance) requestRender() {
	select {
	case m.forceCh <- struct{}{}:
	default:
	}
}

func (m *mpvInstance) renderIfUpdated(force bool) {
	m.mu.Lock()
	if m.closed || m.renderCtx == 0 {
		m.mu.Unlock()
		return
	}
	flags := m.api.renderContextUpdate(m.renderCtx)
	if flags&1 == 0 && !force {
		m.mu.Unlock()
		return
	}
	w, h := m.vidW, m.vidH
	if w <= 0 || h <= 0 {
		if dw, ok := m.getInt64("width"); ok && dw > 0 {
			w = int(dw)
		}
		if dh, ok := m.getInt64("height"); ok && dh > 0 {
			h = int(dh)
		}
	}
	if w <= 0 || h <= 0 {
		w, h = 640, 360
	}
	// Cap render target to keep CPU/GPU crisp and lightweight while matching coded frame dimensions.
	if w > 1280 {
		h = max(1, h*1280/w)
		w = 1280
	}
	if h > 1280 {
		w = max(1, w*1280/h)
		h = 1280
	}
	if m.frameBuf == nil || m.frameBuf.Rect.Dx() != w || m.frameBuf.Rect.Dy() != h {
		m.frameBuf = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	size := [2]int32{int32(w), int32(h)}
	stride := uintptr(m.frameBuf.Stride)
	params := []mpvRenderParam{
		{Type: mpvRenderParamSWSize, Data: unsafe.Pointer(&size[0])},
		{Type: mpvRenderParamSWFormat, Data: unsafe.Pointer(&swFormat[0])},
		{Type: mpvRenderParamSWStride, Data: unsafe.Pointer(&stride)},
		{Type: mpvRenderParamSWPointer, Data: unsafe.Pointer(&m.frameBuf.Pix[0])},
		{Type: mpvRenderParamInvalid, Data: nil},
	}
	rc := m.api.renderContextRender(m.renderCtx, &params[0])
	runtime.KeepAlive(size)
	runtime.KeepAlive(stride)
	runtime.KeepAlive(m.frameBuf)
	if rc == 0 {
		rot, bri, con, sat, gam := m.rotate, m.brightness, m.contrast, m.saturation, m.gamma
		processed := applyVideoPostProcessInto(m.postBuf, m.frameBuf, rot, bri, con, sat, gam)
		if processed != m.frameBuf {
			m.postBuf = processed
		}
		pw, ph := processed.Rect.Dx(), processed.Rect.Dy()
		if m.pendingImg == nil || m.pendingImg.Rect.Dx() != pw || m.pendingImg.Rect.Dy() != ph {
			m.pendingImg = image.NewRGBA(image.Rect(0, 0, pw, ph))
		}
		copy(m.pendingImg.Pix, processed.Pix)
		m.frameDirty = true
		m.ready = true
	}
	cb := m.onChange
	m.mu.Unlock()
	if rc == 0 && cb != nil {
		cb()
	}
}

// syncBitmap uploads an immutable snapshot of the latest processed frame into ui.Bitmap on the UI thread.
func (m *mpvInstance) syncBitmap() *ui.Bitmap {
	m.mu.Lock()
	var fresh *image.RGBA
	if m.frameDirty && m.pendingImg != nil {
		fresh = image.NewRGBA(m.pendingImg.Rect)
		copy(fresh.Pix, m.pendingImg.Pix)
		m.frameDirty = false
	}
	m.mu.Unlock()
	if fresh != nil {
		m.bitmap.Update(fresh)
	}
	return m.bitmap
}

func (m *mpvInstance) setPostParams(rotate, brightness, contrast, saturation, gamma int) {
	m.mu.Lock()
	m.rotate = rotate
	m.brightness = brightness
	m.contrast = contrast
	m.saturation = saturation
	m.gamma = gamma
	if m.frameBuf != nil {
		processed := applyVideoPostProcessInto(m.postBuf, m.frameBuf, rotate, brightness, contrast, saturation, gamma)
		if processed != m.frameBuf {
			m.postBuf = processed
		}
		pw, ph := processed.Rect.Dx(), processed.Rect.Dy()
		if m.pendingImg == nil || m.pendingImg.Rect.Dx() != pw || m.pendingImg.Rect.Dy() != ph {
			m.pendingImg = image.NewRGBA(image.Rect(0, 0, pw, ph))
		}
		copy(m.pendingImg.Pix, processed.Pix)
		m.frameDirty = true
	}
	cb := m.onChange
	m.mu.Unlock()
	if cb != nil {
		cb()
	}
}

func (m *mpvInstance) snapshotRGBA() *image.RGBA {
	m.mu.Lock()
	defer m.mu.Unlock()
	src := m.pendingImg
	if src == nil {
		src = m.frameBuf
	}
	if src == nil {
		return nil
	}
	cp := image.NewRGBA(src.Rect)
	copy(cp.Pix, src.Pix)
	return cp
}

func (m *mpvInstance) drainEvents() {
	changed := false
	for {
		ev := m.api.waitEvent(m.handle, 0)
		if ev == nil || ev.EventID == mpvEventNone {
			break
		}
		switch ev.EventID {
		case mpvEventFileLoaded:
			m.mu.Lock()
			m.ready = true
			m.errMsg = ""
			if d, ok := m.getDouble("duration"); ok && d > 0 {
				m.dur = time.Duration(d * float64(time.Second))
			}
			if w, ok := m.getInt64("width"); ok {
				m.vidW = int(w)
			}
			if h, ok := m.getInt64("height"); ok {
				m.vidH = int(h)
			}
			m.refreshMetadataLocked()
			m.mu.Unlock()
			changed = true
		case mpvEventEndFile:
			m.mu.Lock()
			if ev.Error < 0 {
				m.errMsg = fmt.Sprintf("mpv: playback error (code %d)", ev.Error)
			} else {
				m.ended = true
				m.playing = false
			}
			m.mu.Unlock()
			changed = true
		case mpvEventShutdown:
			return
		}
	}
	if changed && m.onChange != nil {
		m.onChange()
	}
}

func (m *mpvInstance) refreshMetadataLocked() {
	if raw, ok := m.getString("track-list"); ok && raw != "" {
		var items []struct {
			ID       int    `json:"id"`
			Type     string `json:"type"`
			Title    string `json:"title"`
			Lang     string `json:"lang"`
			Codec    string `json:"codec"`
			Selected bool   `json:"selected"`
			External bool   `json:"external"`
		}
		if json.Unmarshal([]byte(raw), &items) == nil {
			tracks := make([]TrackInfo, 0, len(items))
			aid, sid := 0, 0
			for _, it := range items {
				tracks = append(tracks, TrackInfo{
					ID:       it.ID,
					Type:     it.Type,
					Title:    it.Title,
					Lang:     it.Lang,
					Codec:    it.Codec,
					Selected: it.Selected,
					External: it.External,
				})
				if it.Selected {
					switch it.Type {
					case "audio":
						aid = it.ID
					case "sub":
						sid = it.ID
					}
				}
			}
			m.tracks = tracks
			m.audioID = aid
			m.subID = sid
		}
	}
	if raw, ok := m.getString("chapter-list"); ok && raw != "" {
		var chs []struct {
			Title string  `json:"title"`
			Time  float64 `json:"time"`
		}
		if json.Unmarshal([]byte(raw), &chs) == nil {
			out := make([]ChapterInfo, 0, len(chs))
			for i, ch := range chs {
				title := strings.TrimSpace(ch.Title)
				if title == "" {
					title = fmt.Sprintf("Chapter %d", i+1)
				}
				out = append(out, ChapterInfo{
					Title: title,
					Time:  time.Duration(ch.Time * float64(time.Second)),
				})
			}
			m.chapters = out
		}
	}
	if vc, ok := m.getString("video-codec"); ok {
		m.videoCodec = vc
	}
	if ac, ok := m.getString("audio-codec-name"); ok {
		m.audioCodec = ac
	}
	if fps, ok := m.getDouble("container-fps"); ok && fps > 0 {
		m.fps = fps
	} else if fps, ok := m.getDouble("estimated-vf-fps"); ok && fps > 0 {
		m.fps = fps
	}
}

func (m *mpvInstance) pollMetrics() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	if d, ok := m.getDouble("duration"); ok && d > 0 {
		m.dur = time.Duration(d * float64(time.Second))
	}
	if p, ok := m.getDouble("time-pos"); ok && p >= 0 {
		m.pos = time.Duration(p * float64(time.Second))
	}
	if paused, ok := m.getFlag("pause"); ok {
		m.playing = !paused
	}
	if eof, ok := m.getFlag("eof-reached"); ok {
		m.ended = eof
	}
	if m.vidW == 0 && m.vidH == 0 {
		if w, ok := m.getInt64("width"); ok && w > 0 {
			m.vidW = int(w)
		}
		if h, ok := m.getInt64("height"); ok && h > 0 {
			m.vidH = int(h)
		}
	}
	if len(m.tracks) == 0 {
		m.refreshMetadataLocked()
	}
	m.mu.Unlock()
}

func (m *mpvInstance) close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	close(m.stopCh)
	m.mu.Unlock()

	<-m.doneCh

	cbRegistryMu.Lock()
	delete(cbRegistry, m.cbHandle)
	cbRegistryMu.Unlock()

	m.mu.Lock()
	if m.renderCtx != 0 {
		m.api.renderContextSetCB(m.renderCtx, 0, 0)
		m.api.renderContextFree(m.renderCtx)
		m.renderCtx = 0
	}
	if m.handle != 0 {
		m.api.terminateDestroy(m.handle)
		m.handle = 0
	}
	m.mu.Unlock()
}

func cstr(s string) []byte {
	return append([]byte(s), 0)
}

var _ = atomic.Bool{}
