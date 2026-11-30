package videoplayer

import (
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
	create                func() uintptr
	initialize            func(ctx uintptr) int32
	terminateDestroy      func(ctx uintptr)
	command               func(ctx uintptr, args **byte) int32
	setProperty           func(ctx uintptr, name *byte, format int32, data unsafe.Pointer) int32
	setPropertyString     func(ctx, name, data *byte) int32
	setPropertyStringRaw  func(ctx uintptr, name, data *byte) int32
	getProperty           func(ctx uintptr, name *byte, format int32, data unsafe.Pointer) int32
	waitEvent             func(ctx uintptr, timeout float64) *mpvEvent
	renderContextCreate   func(res *uintptr, mpv uintptr, params *mpvRenderParam) int32
	renderContextSetCB    func(ctx uintptr, cb uintptr, cbCtx uintptr)
	renderContextUpdate   func(ctx uintptr) uint64
	renderContextRender   func(ctx uintptr, params *mpvRenderParam) int32
	renderContextFree     func(ctx uintptr)
}

var (
	mpvOnce sync.Once
	mpvLib  *mpvAPI
	mpvErr  error
)

func mpvCandidates() []string {
	var paths []string
	if p := strings.TrimSpace(os.Getenv("WANNAWAVE_MPV_PATH")); p != "" {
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
	pendingImg *image.RGBA
	frameDirty bool
	onChange   func()

	mu       sync.Mutex
	ready    bool
	playing  bool
	ended    bool
	muted    bool
	volume   float64
	speed    float64
	dur      time.Duration
	pos      time.Duration
	vidW     int
	vidH     int
	errMsg   string
	closed   bool
	renderW  int
	renderH  int

	wakeup   chan struct{}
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
	sharedWakeCB         = purego.NewCallback(func(ctx uintptr) {
		cbRegistryMu.Lock()
		inst := cbRegistry[ctx]
		cbRegistryMu.Unlock()
		if inst != nil {
			select {
			case inst.wakeup <- struct{}{}:
			default:
			}
		}
	})
)

func openMPV(path string, headlessAudio bool, onChange func()) (*mpvInstance, error) {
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
			m.renderIfUpdated()
			m.drainEvents()
		case <-ticker.C:
			m.renderIfUpdated()
			m.drainEvents()
			m.pollMetrics()
		}
	}
}

func (m *mpvInstance) renderIfUpdated() {
	m.mu.Lock()
	if m.closed || m.renderCtx == 0 {
		m.mu.Unlock()
		return
	}
	flags := m.api.renderContextUpdate(m.renderCtx)
	if flags&1 == 0 {
		m.mu.Unlock()
		return
	}
	w, h := m.vidW, m.vidH
	if w <= 0 || h <= 0 {
		if dw, ok := m.getInt64("dwidth"); ok && dw > 0 {
			w = int(dw)
		}
		if dh, ok := m.getInt64("dheight"); ok && dh > 0 {
			h = int(dh)
		}
	}
	if w <= 0 || h <= 0 {
		w, h = 640, 360
	}
	// Cap render target to keep CPU/GPU crisp and lightweight.
	if w > 1280 {
		h = max(1, h*1280/w)
		w = 1280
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
		if m.pendingImg == nil || m.pendingImg.Rect.Dx() != w || m.pendingImg.Rect.Dy() != h {
			m.pendingImg = image.NewRGBA(image.Rect(0, 0, w, h))
		}
		copy(m.pendingImg.Pix, m.frameBuf.Pix)
		m.frameDirty = true
		m.ready = true
	}
	cb := m.onChange
	m.mu.Unlock()
	if rc == 0 && cb != nil {
		cb()
	}
}

// syncBitmap uploads an immutable snapshot of the latest frame into ui.Bitmap on the UI thread.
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
