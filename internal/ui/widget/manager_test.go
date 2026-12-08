package widget_test

import (
	"errors"
	"math"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"

	"murmur/internal/collector"
	"murmur/internal/config"
	"murmur/internal/i18n"
	"murmur/internal/model"
	"murmur/internal/platform"
	"murmur/internal/ui/theme"
	"murmur/internal/ui/widget"
)

type fakeWindow struct {
	cfg     app.Config
	pageCfg ui.PageConfig
	frame   gfx.Rect
	hasRect bool
	closed  bool
	onClose func()
}

func (w *fakeWindow) Close() {
	if w.closed {
		return
	}
	w.closed = true
	if w.onClose != nil {
		w.onClose()
	}
}

func (w *fakeWindow) Closed() bool {
	return w.closed
}

func (w *fakeWindow) Frame() (gfx.Rect, bool) {
	return w.frame, w.hasRect
}

func (w *fakeWindow) triggerWake() {
	if w.cfg.OnWake != nil {
		w.cfg.OnWake()
	}
}

func (w *fakeWindow) triggerMove(x, y float32) {
	w.frame = gfx.Rect{X: x, Y: y, Width: float32(w.cfg.Width), Height: float32(w.cfg.Height)}
	w.hasRect = true
	if w.cfg.OnFrameChange != nil {
		w.cfg.OnFrameChange(w.frame)
	}
}

type fakeOpener struct {
	opened              map[string]*fakeWindow
	openOrder           []string
	failTitle           string
	failErr             error
	returnNil           bool
	syncCloseOn         bool
	closeDuringOpen     bool
	syncFrameOnOpen     *gfx.Rect
	overrideFrameOnOpen *gfx.Rect
}

func newFakeOpener() *fakeOpener {
	return &fakeOpener{opened: make(map[string]*fakeWindow)}
}

func (o *fakeOpener) OpenWindow(cfg app.Config, page ui.PageConfig) (widget.WindowHandle, error) {
	if o.failTitle != "" && cfg.Title == o.failTitle {
		return nil, o.failErr
	}
	if o.returnNil {
		return nil, nil
	}
	w := &fakeWindow{cfg: cfg, pageCfg: page}
	if cfg.Origin != nil {
		w.frame = gfx.Rect{
			X:      cfg.Origin.X,
			Y:      cfg.Origin.Y,
			Width:  float32(cfg.Width),
			Height: float32(cfg.Height),
		}
		w.hasRect = true
	}
	if o.overrideFrameOnOpen != nil {
		w.frame = *o.overrideFrameOnOpen
		w.hasRect = true
	}
	if o.syncCloseOn {
		w.onClose = func() {
			if cfg.OnClosed != nil {
				cfg.OnClosed()
			}
		}
	}
	o.opened[cfg.Title] = w
	o.openOrder = append(o.openOrder, cfg.Title)
	if o.syncFrameOnOpen != nil && cfg.OnFrameChange != nil {
		w.frame = *o.syncFrameOnOpen
		w.hasRect = true
		cfg.OnFrameChange(*o.syncFrameOnOpen)
	}
	if o.closeDuringOpen && cfg.OnClosed != nil {
		cfg.OnClosed()
	}
	return w, nil
}

type platformCall struct {
	op      string
	title   string
	handle  platform.WindowHandle
	enabled bool
}

type fakePlatform struct {
	nextHandle      platform.WindowHandle
	handlesByTitle  map[string]platform.WindowHandle
	calls           []platformCall
	findErrs        map[string][]error
	hintsErr        error
	shellOwnerErr   error
	clickThroughErr error
	bottomErr       error
}

func newFakePlatform() *fakePlatform {
	return &fakePlatform{
		nextHandle:     0x2000,
		handlesByTitle: make(map[string]platform.WindowHandle),
		findErrs:       make(map[string][]error),
	}
}

func (p *fakePlatform) FindWidgetWindow(title string) (platform.WindowHandle, error) {
	p.calls = append(p.calls, platformCall{op: "find", title: title})
	if queue := p.findErrs[title]; len(queue) > 0 {
		err := queue[0]
		p.findErrs[title] = queue[1:]
		if err != nil {
			return 0, err
		}
	}
	if h, ok := p.handlesByTitle[title]; ok {
		return h, nil
	}
	p.nextHandle++
	h := p.nextHandle
	p.handlesByTitle[title] = h
	return h, nil
}

func (p *fakePlatform) ApplyWidgetFrameHints(h platform.WindowHandle) error {
	p.calls = append(p.calls, platformCall{op: "hints", handle: h})
	return p.hintsErr
}

func (p *fakePlatform) AttachShellOwner(h platform.WindowHandle) error {
	p.calls = append(p.calls, platformCall{op: "shell_owner", handle: h})
	return p.shellOwnerErr
}

func (p *fakePlatform) SetClickThrough(h platform.WindowHandle, enabled bool) error {
	p.calls = append(p.calls, platformCall{op: "click_through", handle: h, enabled: enabled})
	return p.clickThroughErr
}

func (p *fakePlatform) SendToBottom(h platform.WindowHandle) error {
	p.calls = append(p.calls, platformCall{op: "bottom", handle: h})
	return p.bottomErr
}

func TestManager_SyncConfigOpenCloseAndPlacement(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	opener.syncCloseOn = true
	plat := newFakePlatform()
	mgr := widget.NewManager(widget.Options{
		Opener:   opener,
		Platform: plat,
	})
	defer mgr.CloseAll()

	cfg := config.Default()
	cfg.Widgets[model.WidgetNetwork] = config.WidgetPlacement{Enabled: false}
	cfg.Widgets[model.WidgetGPU] = config.WidgetPlacement{Enabled: false}
	cfg.Widgets[model.WidgetCPU] = config.WidgetPlacement{
		Enabled:     true,
		HasPosition: true,
		X:           150,
		Y:           80,
	}
	cfg.Widgets[model.WidgetMemory] = config.WidgetPlacement{
		Enabled:     true,
		HasPosition: false,
	}

	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(default) failed: %v", err)
	}
	if mgr.OpenCount() != 2 {
		t.Fatalf("OpenCount() = %d, want 2", mgr.OpenCount())
	}
	if !mgr.IsOpen(model.WidgetCPU) || !mgr.IsOpen(model.WidgetMemory) {
		t.Error("CPU and Memory widgets should be open")
	}
	if mgr.IsOpen(model.WidgetNetwork) || mgr.IsOpen(model.WidgetDisk) {
		t.Error("Network and Disk widgets should remain closed")
	}

	cpuWin := opener.opened[widget.TitleCPU]
	if cpuWin == nil || cpuWin.cfg.Origin == nil || *cpuWin.cfg.Origin != (gfx.Point{X: 150, Y: 80}) {
		t.Errorf("CPU Origin = %+v, want {150, 80}", cpuWin.cfg.Origin)
	}
	memWin := opener.opened[widget.TitleMemory]
	if memWin == nil || memWin.cfg.Origin == nil {
		t.Fatalf("Memory Origin = %+v, want non-nil staggered default origin when HasPosition is false", memWin)
	}
	if *memWin.cfg.Origin == *cpuWin.cfg.Origin {
		t.Errorf("Memory default Origin %+v unexpectedly collided with CPU Origin %+v", *memWin.cfg.Origin, *cpuWin.cfg.Origin)
	}

	// Disable CPU, enable Disk.
	cfg.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: false}
	cfg.Widgets[model.WidgetDisk] = config.WidgetPlacement{
		Enabled:     true,
		HasPosition: true,
		X:           420,
		Y:           310,
	}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(toggle) failed: %v", err)
	}
	if !cpuWin.Closed() {
		t.Error("CPU window should be closed after disabling")
	}
	if mgr.IsOpen(model.WidgetCPU) || !mgr.IsOpen(model.WidgetMemory) || !mgr.IsOpen(model.WidgetDisk) {
		t.Error("unexpected open widget set after SyncConfig toggle")
	}
	if mgr.OpenCount() != 2 {
		t.Errorf("OpenCount() = %d, want 2", mgr.OpenCount())
	}
	diskWin := opener.opened[widget.TitleDisk]
	if diskWin == nil || diskWin.cfg.Origin == nil || *diskWin.cfg.Origin != (gfx.Point{X: 420, Y: 310}) {
		t.Errorf("Disk Origin = %+v, want {420, 310}", diskWin.cfg.Origin)
	}
}

func TestManager_FirstWakePlatformBindingAndBestEffortShellOwner(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	plat := newFakePlatform()
	plat.shellOwnerErr = platform.ErrShellOwnerUnavailable

	var reported []error
	mgr := widget.NewManager(widget.Options{
		Opener:   opener,
		Platform: plat,
		OnError: func(_ model.WidgetID, err error) {
			reported = append(reported, err)
		},
	})
	defer mgr.CloseAll()

	cfg := config.Default()
	cfg.WidgetsLocked = true
	cfg.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: false}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}

	cpuWin := opener.opened[widget.TitleCPU]
	if _, ok := mgr.PlatformHandle(model.WidgetCPU); ok {
		t.Fatal("PlatformHandle should not be bound before first OnWake")
	}

	// First OnWake binds the handle and applies hints in documented order even
	// when AttachShellOwner fails with ErrShellOwnerUnavailable.
	cpuWin.triggerWake()

	h, ok := mgr.PlatformHandle(model.WidgetCPU)
	if !ok || !h.Valid() {
		t.Fatalf("PlatformHandle(CPU) = (%#x, %v), want valid handle", h, ok)
	}

	wantOps := []platformCall{
		{op: "find", title: widget.TitleCPU},
		{op: "hints", handle: h},
		{op: "shell_owner", handle: h},
		{op: "click_through", handle: h, enabled: true},
		{op: "bottom", handle: h},
	}
	if !slices.Equal(plat.calls, wantOps) {
		t.Errorf("platform calls = %+v, want %+v", plat.calls, wantOps)
	}
	if len(reported) != 1 || !errors.Is(reported[0], platform.ErrShellOwnerUnavailable) {
		t.Errorf("reported errors = %v, want single ErrShellOwnerUnavailable", reported)
	}

	// Second OnWake must NOT repeat platform binding.
	callCount := len(plat.calls)
	cpuWin.triggerWake()
	if len(plat.calls) != callCount {
		t.Errorf("second OnWake made %d extra platform calls, want 0", len(plat.calls)-callCount)
	}
}

func TestManager_TransientFindWindowRetry(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	plat := newFakePlatform()
	plat.findErrs[widget.TitleCPU] = []error{platform.ErrWindowNotFound}

	var errCount int
	mgr := widget.NewManager(widget.Options{
		Opener:   opener,
		Platform: plat,
		OnError:  func(_ model.WidgetID, _ error) { errCount++ },
	})
	defer mgr.CloseAll()

	cfg := config.Default()
	cfg.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: false}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}

	cpuWin := opener.opened[widget.TitleCPU]
	cpuWin.triggerWake()
	if _, ok := mgr.PlatformHandle(model.WidgetCPU); ok {
		t.Fatal("handle should remain unbound after ErrWindowNotFound")
	}
	if errCount != 1 {
		t.Fatalf("errCount = %d, want 1", errCount)
	}

	// Retry succeeds on second wake.
	cpuWin.triggerWake()
	if h, ok := mgr.PlatformHandle(model.WidgetCPU); !ok || !h.Valid() {
		t.Fatalf("expected valid handle after retry, got (%#x, %v)", h, ok)
	}
}

func TestManager_SetLockedUpdatesOpenWidgetsAndReappliesBottomOnUnlock(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	plat := newFakePlatform()
	mgr := widget.NewManager(widget.Options{
		Opener:   opener,
		Platform: plat,
	})
	defer mgr.CloseAll()

	cfg := config.Default()
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}

	opener.opened[widget.TitleCPU].triggerWake()
	opener.opened[widget.TitleMemory].triggerWake()
	cpuHandle, _ := mgr.PlatformHandle(model.WidgetCPU)
	memHandle, _ := mgr.PlatformHandle(model.WidgetMemory)
	plat.calls = nil

	// Locking sets click-through = true on both open widgets and updates cards.
	if err := mgr.SetLocked(true); err != nil {
		t.Fatalf("SetLocked(true) failed: %v", err)
	}
	if !mgr.Locked() || !mgr.CPUCard().Locked() || !mgr.MemoryCard().Locked() {
		t.Error("lock state did not propagate to manager and cards")
	}
	wantLock := []platformCall{
		{op: "click_through", handle: cpuHandle, enabled: true},
		{op: "click_through", handle: memHandle, enabled: true},
	}
	if !slices.Equal(plat.calls, wantLock) {
		t.Errorf("lock calls = %+v, want %+v", plat.calls, wantLock)
	}

	// Redundant SetLocked(true) is a no-op.
	plat.calls = nil
	if err := mgr.SetLocked(true); err != nil {
		t.Fatalf("idempotent SetLocked(true) failed: %v", err)
	}
	if len(plat.calls) != 0 {
		t.Errorf("redundant SetLocked(true) made %d calls, want 0", len(plat.calls))
	}

	// Unlocking disables click-through and re-applies SendToBottom.
	if err := mgr.SetLocked(false); err != nil {
		t.Fatalf("SetLocked(false) failed: %v", err)
	}
	wantUnlock := []platformCall{
		{op: "click_through", handle: cpuHandle, enabled: false},
		{op: "bottom", handle: cpuHandle},
		{op: "click_through", handle: memHandle, enabled: false},
		{op: "bottom", handle: memHandle},
	}
	if !slices.Equal(plat.calls, wantUnlock) {
		t.Errorf("unlock calls = %+v, want %+v", plat.calls, wantUnlock)
	}
}

func TestManager_DebouncedPositionPersistence(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		opener := newFakeOpener()
		plat := newFakePlatform()

		type posEvent struct {
			id   model.WidgetID
			x, y int
		}
		var saved []posEvent

		mgr := widget.NewManager(widget.Options{
			Opener:           opener,
			Platform:         plat,
			PositionDebounce: 300 * time.Millisecond,
			OnPositionChanged: func(id model.WidgetID, x, y int) {
				saved = append(saved, posEvent{id: id, x: x, y: y})
			},
		})
		defer mgr.CloseAll()

		cfg := config.Default()
		cfg.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: false}
		if err := mgr.SyncConfig(cfg); err != nil {
			t.Fatalf("SyncConfig failed: %v", err)
		}

		cpuWin := opener.opened[widget.TitleCPU]
		cpuWin.triggerWake()
		plat.calls = nil

		// Simulate a multi-pixel drag across 200ms.
		cpuWin.triggerMove(100.2, 200.4)
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		cpuWin.triggerMove(125.6, 214.8)
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		cpuWin.triggerMove(180.4, 240.6)

		// Before debounce settles (200ms < 300ms), nothing is persisted.
		time.Sleep(200 * time.Millisecond)
		synctest.Wait()
		cpuWin.triggerWake()
		if len(saved) != 0 {
			t.Fatalf("saved before debounce elapsed: %+v", saved)
		}

		// After final 100ms (total 300ms since last drag), wake flushes once.
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		cpuWin.triggerWake()

		if len(saved) != 1 || saved[0] != (posEvent{id: model.WidgetCPU, x: 180, y: 241}) {
			t.Fatalf("saved = %+v, want [{cpu 180 241}]", saved)
		}

		// Settled drag re-applies SendToBottom.
		h, _ := mgr.PlatformHandle(model.WidgetCPU)
		wantBottom := []platformCall{{op: "bottom", handle: h}}
		if !slices.Equal(plat.calls, wantBottom) {
			t.Errorf("post-drag platform calls = %+v, want %+v", plat.calls, wantBottom)
		}

		// Identical coordinates or non-finite values do not trigger saves.
		cpuWin.triggerMove(180.1, 240.9)
		cpuWin.triggerMove(float32(math.NaN()), 50)
		time.Sleep(400 * time.Millisecond)
		synctest.Wait()
		cpuWin.triggerWake()
		if len(saved) != 1 {
			t.Errorf("unexpected extra saves: %+v", saved)
		}

		// Closing a widget with an unsaved drag flushes final coordinates immediately.
		cpuWin.triggerMove(99999, -99999)
		mgr.CloseAll()
		if len(saved) != 2 || saved[1] != (posEvent{
			id: model.WidgetCPU,
			x:  config.MaxWidgetCoord,
			y:  config.MinWidgetCoord,
		}) {
			t.Fatalf("close-flush saved = %+v, want clamped max/min coords", saved)
		}
	})
}

func TestManager_ApplyUpdatesOnlyOpenWidgets(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	mgr := widget.NewManager(widget.Options{Opener: opener})
	defer mgr.CloseAll()

	const gb = uint64(1) << 30
	cpuRB := collector.NewRingBuffer()
	cpuRB.Push(55)
	downRB := collector.NewRingBuffer()
	downRB.Push(2048)

	snap := &collector.Snapshot{
		CPU: collector.CPUMetrics{TotalPercent: 55},
		Memory: collector.MemoryMetrics{
			UsedBytes:   16 * gb,
			TotalBytes:  32 * gb,
			UsedPercent: 50,
			SwapPercent: 10,
		},
		Network: collector.NetworkMetrics{
			UploadBytesPerSec:   1024,
			DownloadBytesPerSec: 2048,
			LocalIP:             netip.MustParseAddr("10.0.0.5"),
		},
		Disk: collector.DiskMetrics{
			UsedBytes:        200 * gb,
			TotalBytes:       500 * gb,
			UsedPercent:      40,
			ReadBytesPerSec:  4096,
			WriteBytesPerSec: 8192,
		},
	}
	hist := widget.HistoryViews{CPU: cpuRB, Download: downRB}

	// All widgets disabled -> Apply short-circuits and updates zero cards.
	if mgr.Apply(snap, hist) {
		t.Fatal("Apply with 0 open widgets = true, want false")
	}
	if mgr.CPUCard().PercentText() != "0%" || mgr.MemoryCard().PercentText() != "0%" {
		t.Error("closed cards should not be updated while all widgets are disabled")
	}

	// Enable ONLY CPU widget -> pre-populated with cached snapshot on open.
	cfg := config.Default()
	cfg.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: false}
	cfg.Widgets[model.WidgetNetwork] = config.WidgetPlacement{Enabled: false}
	cfg.Widgets[model.WidgetGPU] = config.WidgetPlacement{Enabled: false}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}
	if mgr.CPUCard().PercentText() != "55%" {
		t.Errorf("newly opened CPUCard.PercentText() = %q, want %q", mgr.CPUCard().PercentText(), "55%")
	}
	if mgr.MemoryCard().PercentText() != "0%" || mgr.NetworkCard().IPText() != "Offline" || mgr.DiskCard().PercentText() != "0%" {
		t.Error("disabled cards must remain untouched")
	}

	// Identical steady-state Apply returns false (no redraw needed).
	if mgr.Apply(snap, hist) {
		t.Error("steady-state Apply with unchanged open CPU card = true, want false")
	}

	// Updating only Memory while Memory is closed must still return false.
	snap.Memory.UsedPercent = 82
	if mgr.Apply(snap, hist) {
		t.Error("changing closed Memory widget metrics must not request invalidate")
	}

	// Updating open CPU returns true.
	snap.CPU.TotalPercent = 73
	if !mgr.Apply(snap, hist) {
		t.Error("changing open CPU widget metrics should return true")
	}
	if mgr.CPUCard().PercentText() != "73%" {
		t.Errorf("CPUCard.PercentText() = %q, want %q", mgr.CPUCard().PercentText(), "73%")
	}
}

func TestManager_ErrorHandlingAndStaleCallbacks(t *testing.T) {
	t.Parallel()

	// Nil opener reports error cleanly without panicking.
	mgrNil := widget.NewManager(widget.Options{})
	if err := mgrNil.SyncConfig(config.Default()); !errors.Is(err, widget.ErrNilWindowOpener) {
		t.Fatalf("SyncConfig with nil opener = %v, want ErrNilWindowOpener", err)
	}
	if mgrNil.OpenCount() != 0 {
		t.Errorf("OpenCount() after failed open = %d, want 0", mgrNil.OpenCount())
	}

	// Partial failure opens remaining healthy widgets.
	opener := newFakeOpener()
	opener.failTitle = widget.TitleCPU
	opener.failErr = errors.New("boom")
	mgr := widget.NewManager(widget.Options{Opener: opener})
	defer mgr.CloseAll()

	cpuMemCfg := config.Default()
	cpuMemCfg.Widgets[model.WidgetNetwork] = config.WidgetPlacement{Enabled: false}
	cpuMemCfg.Widgets[model.WidgetGPU] = config.WidgetPlacement{Enabled: false}

	err := mgr.SyncConfig(cpuMemCfg)
	if err == nil {
		t.Fatal("expected error when CPU window open fails")
	}
	if mgr.IsOpen(model.WidgetCPU) || !mgr.IsOpen(model.WidgetMemory) || mgr.OpenCount() != 1 {
		t.Errorf("unexpected state after partial failure: cpu=%v mem=%v count=%d",
			mgr.IsOpen(model.WidgetCPU), mgr.IsOpen(model.WidgetMemory), mgr.OpenCount())
	}

	// Stale OnClosed callback from an older window instance must not clobber a
	// newly reopened window.
	opener.failTitle = ""
	cfg := cpuMemCfg.Clone()
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("re-open CPU failed: %v", err)
	}
	firstCPU := opener.opened[widget.TitleCPU]

	cfg.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: false}
	_ = mgr.SyncConfig(cfg)
	cfg.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: true}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("second open CPU failed: %v", err)
	}

	// Fire stale OnClosed from firstCPU.
	if firstCPU.cfg.OnClosed != nil {
		firstCPU.cfg.OnClosed()
	}
	if !mgr.IsOpen(model.WidgetCPU) || mgr.OpenCount() != 2 {
		t.Errorf("stale OnClosed corrupted live CPU widget: open=%v count=%d", mgr.IsOpen(model.WidgetCPU), mgr.OpenCount())
	}

	// Nil WindowHandle returned with nil error is rejected safely.
	nilHandleOpener := newFakeOpener()
	nilHandleOpener.returnNil = true
	mgrNilHandle := widget.NewManager(widget.Options{Opener: nilHandleOpener})
	if err := mgrNilHandle.SyncConfig(config.Default()); !errors.Is(err, widget.ErrNilWindowHandle) {
		t.Errorf("SyncConfig with nil WindowHandle = %v, want ErrNilWindowHandle", err)
	}
	if mgrNilHandle.OpenCount() != 0 {
		t.Errorf("OpenCount() after nil WindowHandle = %d, want 0", mgrNilHandle.OpenCount())
	}
}

func TestManager_ImmediateDebounceAndOpaqueFallbackCallbacks(t *testing.T) {
	t.Parallel()

	preferOpaque := false
	opener := newFakeOpener()
	var gotID model.WidgetID
	var gotX, gotY, calls int
	mgr := widget.NewManager(widget.Options{
		Opener:           opener,
		PositionDebounce: -1,
		PreferOpaqueSurfaces: func() bool {
			return preferOpaque
		},
		OnPositionChanged: func(id model.WidgetID, x, y int) {
			gotID, gotX, gotY = id, x, y
			calls++
		},
	})
	defer mgr.CloseAll()

	cfg := config.Default()
	cfg.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: false}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}

	cpuWin := opener.opened[widget.TitleCPU]
	cpuWin.triggerMove(333, 444)
	if calls != 1 || gotID != model.WidgetCPU || gotX != 333 || gotY != 444 {
		t.Fatalf("immediate debounce got (%d, %q, %d, %d), want (1, cpu, 333, 444)", calls, gotID, gotX, gotY)
	}

	// Transparent callback and PreferOpaqueSurfaces refresh toggle card fill and
	// corner radius cleanly and independently.
	if !cpuWin.cfg.Transparent || cpuWin.cfg.ClearColor != (app.Color{}) || cpuWin.cfg.WindowBackdrop != nil || cpuWin.cfg.OnBackdropChange != nil {
		t.Fatalf("opened CPU WindowConfig = (Transparent=%v, ClearColor=%+v, WindowBackdrop!=nil:%v, OnBackdropChange!=nil:%v), want (true, zero, false, false)",
			cpuWin.cfg.Transparent, cpuWin.cfg.ClearColor, cpuWin.cfg.WindowBackdrop != nil, cpuWin.cfg.OnBackdropChange != nil)
	}
	if mgr.CPUCard().OpaqueFallback() || mgr.CPUCard().CornerRadius() != theme.WidgetRadius {
		t.Fatalf("CPUCard initial state = (OpaqueFallback=%v, CornerRadius=%v), want (false, %v)",
			mgr.CPUCard().OpaqueFallback(), mgr.CPUCard().CornerRadius(), theme.WidgetRadius)
	}

	// Live accessibility toggle via RefreshAppearance switches fill to opaque
	// while keeping crisp R20 corners on composited windows.
	preferOpaque = true
	if !mgr.RefreshAppearance() {
		t.Error("RefreshAppearance() after preferOpaque=true returned false, want true")
	}
	if !mgr.CPUCard().OpaqueFallback() || mgr.CPUCard().CornerRadius() != theme.WidgetRadius {
		t.Errorf("preferOpaque=true state = (OpaqueFallback=%v, CornerRadius=%v), want (true, %v)",
			mgr.CPUCard().OpaqueFallback(), mgr.CPUCard().CornerRadius(), theme.WidgetRadius)
	}
	if mgr.RefreshAppearance() {
		t.Error("unchanged RefreshAppearance() returned true, want false")
	}

	// Newly opened widget inherits active PreferOpaqueSurfaces immediately.
	cfg.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: true}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig enabling Memory failed: %v", err)
	}
	if !mgr.MemoryCard().OpaqueFallback() || mgr.MemoryCard().CornerRadius() != theme.WidgetRadius {
		t.Errorf("newly opened MemoryCard state = (OpaqueFallback=%v, CornerRadius=%v), want (true, %v)",
			mgr.MemoryCard().OpaqueFallback(), mgr.MemoryCard().CornerRadius(), theme.WidgetRadius)
	}

	// Clearing preferOpaque via SyncConfig updates already-open widgets.
	// Keep CPU's explicit dragged position so SyncConfig updates it in place.
	cfg.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: true, HasPosition: true, X: 333, Y: 444}
	preferOpaque = false
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig restoring translucent appearance failed: %v", err)
	}
	if mgr.CPUCard().OpaqueFallback() || mgr.MemoryCard().OpaqueFallback() {
		t.Error("SyncConfig did not refresh PreferOpaqueSurfaces=false onto open widgets")
	}

	// Non-composited window fallback flattens corner radius to 0 and restores R20 when transparent again.
	cpuWin = opener.opened[widget.TitleCPU]
	cpuWin.cfg.OnTransparentChange(false)
	if !mgr.CPUCard().OpaqueFallback() || mgr.CPUCard().CornerRadius() != 0 {
		t.Errorf("OnTransparentChange(false) state = (OpaqueFallback=%v, CornerRadius=%v), want (true, 0)",
			mgr.CPUCard().OpaqueFallback(), mgr.CPUCard().CornerRadius())
	}
	cpuWin.cfg.OnTransparentChange(true)
	if mgr.CPUCard().OpaqueFallback() || mgr.CPUCard().CornerRadius() != theme.WidgetRadius {
		t.Errorf("OnTransparentChange(true) state = (OpaqueFallback=%v, CornerRadius=%v), want (false, %v)",
			mgr.CPUCard().OpaqueFallback(), mgr.CPUCard().CornerRadius(), theme.WidgetRadius)
	}
}

func TestManager_ReattachShellOwners(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	plat := newFakePlatform()
	mgr := widget.NewManager(widget.Options{
		Opener:   opener,
		Platform: plat,
	})
	defer mgr.CloseAll()

	cfg := config.Default()
	cfg.Widgets[model.WidgetNetwork] = config.WidgetPlacement{Enabled: false}
	cfg.Widgets[model.WidgetGPU] = config.WidgetPlacement{Enabled: false}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}
	opener.opened[widget.TitleCPU].triggerWake()
	opener.opened[widget.TitleMemory].triggerWake()
	cpuH, _ := mgr.PlatformHandle(model.WidgetCPU)
	memH, _ := mgr.PlatformHandle(model.WidgetMemory)
	plat.calls = nil

	if err := mgr.ReattachShellOwners(); err != nil {
		t.Fatalf("ReattachShellOwners failed: %v", err)
	}
	want := []platformCall{
		{op: "shell_owner", handle: cpuH},
		{op: "bottom", handle: cpuH},
		{op: "shell_owner", handle: memH},
		{op: "bottom", handle: memH},
	}
	if !slices.Equal(plat.calls, want) {
		t.Errorf("ReattachShellOwners calls = %+v, want %+v", plat.calls, want)
	}
}

type headlessWindowHandle struct {
	session *headless.Session
	page    *ui.Page
	cfg     app.Config
	closed  bool
}

func (h *headlessWindowHandle) Close() {
	if h.closed {
		return
	}
	h.closed = true
	h.session.Close()
	h.page.Close()
}

func (h *headlessWindowHandle) Closed() bool {
	return h.closed
}

func (h *headlessWindowHandle) Frame() (gfx.Rect, bool) {
	return gfx.Rect{Width: float32(h.cfg.Width), Height: float32(h.cfg.Height)}, true
}

type headlessOpener struct {
	t       *testing.T
	handles map[string]*headlessWindowHandle
}

func (o *headlessOpener) OpenWindow(cfg app.Config, pageCfg ui.PageConfig) (widget.WindowHandle, error) {
	o.t.Helper()
	page := ui.NewPage(pageCfg)
	session, err := headless.Open(ui.Configure(page, cfg), nil, headless.Options{
		ReferenceText: true,
	})
	if err != nil {
		page.Close()
		return nil, err
	}
	h := &headlessWindowHandle{session: session, page: page, cfg: cfg}
	o.handles[cfg.Title] = h
	return h, nil
}

func TestManager_HeadlessIntegrationAllFourWidgets(t *testing.T) {
	t.Parallel()

	opener := &headlessOpener{
		t:       t,
		handles: make(map[string]*headlessWindowHandle),
	}
	plat := newFakePlatform()
	mgr := widget.NewManager(widget.Options{
		Opener:   opener,
		Platform: plat,
	})
	defer mgr.CloseAll()

	// Enable all 5 widgets simultaneously.
	cfg := config.Default()
	for _, id := range model.AllWidgetIDs() {
		cfg.Widgets[id] = config.WidgetPlacement{Enabled: true}
	}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(all enabled) failed: %v", err)
	}
	if mgr.OpenCount() != 5 {
		t.Fatalf("OpenCount() = %d, want 5", mgr.OpenCount())
	}

	snap, hist := benchmarkSnapshot()
	if !mgr.Apply(snap, hist) {
		t.Fatal("Apply should report dirty for newly populated open widgets")
	}

	// Render every open headless session and verify layout cleanliness, naming,
	// and unlocked move-region hit-testing.
	for _, id := range model.AllWidgetIDs() {
		title, _ := widget.WindowTitle(id)
		h := opener.handles[title]
		if err := h.session.Frame(); err != nil {
			t.Fatalf("%s Frame(): %v", title, err)
		}
		assertLayoutCleanAndNamed(t, h.session)
		if got := h.session.PressAt(20, 14); got != app.PressMove {
			t.Errorf("%s unlocked PressAt(20, 14) = %v, want PressMove", title, got)
		}
	}

	// Lock all widgets and verify drag move regions are disabled across all 5.
	if err := mgr.SetLocked(true); err != nil {
		t.Fatalf("SetLocked(true) failed: %v", err)
	}
	for _, id := range model.AllWidgetIDs() {
		title, _ := widget.WindowTitle(id)
		h := opener.handles[title]
		if err := h.session.Frame(); err != nil {
			t.Fatalf("%s Frame() after lock: %v", title, err)
		}
		if got := h.session.PressAt(20, 14); got == app.PressMove {
			t.Errorf("%s locked PressAt(20, 14) = PressMove, want disabled", title)
		}
		assertLayoutCleanAndNamed(t, h.session)
	}
}

func TestWidgetCountMatchesModel(t *testing.T) {
	t.Parallel()

	ids := model.AllWidgetIDs()
	if len(ids) != 5 {
		t.Fatalf("len(model.AllWidgetIDs()) = %d, want 5", len(ids))
	}

	titles := make(map[string]struct{}, len(ids))
	cfg := config.Default()
	for _, id := range ids {
		title, ok := widget.WindowTitle(id)
		if !ok || title == "" {
			t.Fatalf("WindowTitle(%q) = (%q, %v), want valid non-empty title", id, title, ok)
		}
		if _, dup := titles[title]; dup {
			t.Fatalf("duplicate widget window title %q", title)
		}
		titles[title] = struct{}{}
		cfg.Widgets[id] = config.WidgetPlacement{Enabled: true}
	}

	mgr := widget.NewManager(widget.Options{Opener: newFakeOpener()})
	defer mgr.CloseAll()
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(all) failed: %v", err)
	}
	if mgr.OpenCount() != len(ids) {
		t.Errorf("OpenCount() = %d, want len(model.AllWidgetIDs()) = %d", mgr.OpenCount(), len(ids))
	}
}

func TestManager_PerStepPlatformHintRecovery(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	plat := newFakePlatform()
	plat.hintsErr = errors.New("transient hints error")
	plat.clickThroughErr = errors.New("transient click-through error")
	plat.bottomErr = errors.New("transient bottom error")

	mgr := widget.NewManager(widget.Options{
		Opener:   opener,
		Platform: plat,
	})
	defer mgr.CloseAll()

	cfg := config.Default()
	cfg.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: false}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}

	cpuWin := opener.opened[widget.TitleCPU]

	// Wake 1: FindWidgetWindow succeeds, but all 3 required hints fail.
	cpuWin.triggerWake()
	h, ok := mgr.PlatformHandle(model.WidgetCPU)
	if !ok || !h.Valid() {
		t.Fatalf("PlatformHandle should be cached after FindWidgetWindow succeeded")
	}

	// Clear transient errors: wake 2 must retry ONLY the failed hints without
	// calling FindWidgetWindow or AttachShellOwner again.
	plat.hintsErr = nil
	plat.clickThroughErr = nil
	plat.bottomErr = nil
	plat.calls = nil

	cpuWin.triggerWake()
	wantRetry := []platformCall{
		{op: "hints", handle: h},
		{op: "click_through", handle: h, enabled: false},
		{op: "bottom", handle: h},
	}
	if !slices.Equal(plat.calls, wantRetry) {
		t.Errorf("wake 2 retry calls = %+v, want %+v", plat.calls, wantRetry)
	}

	// Wake 3: fully synced, zero platform calls.
	plat.calls = nil
	cpuWin.triggerWake()
	if len(plat.calls) != 0 {
		t.Errorf("wake 3 made %d calls after recovery, want 0", len(plat.calls))
	}
}

func TestManager_SetLockedRetriesFailedClickThrough(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	plat := newFakePlatform()
	mgr := widget.NewManager(widget.Options{
		Opener:   opener,
		Platform: plat,
	})
	defer mgr.CloseAll()

	cfg := config.Default()
	cfg.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: false}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}
	opener.opened[widget.TitleCPU].triggerWake()
	h, _ := mgr.PlatformHandle(model.WidgetCPU)

	// Fail SetClickThrough during SetLocked(true).
	plat.clickThroughErr = errors.New("click-through denied")
	plat.calls = nil
	if err := mgr.SetLocked(true); err == nil {
		t.Fatal("SetLocked(true) = nil, want error when SetClickThrough fails")
	}

	// Even though mgr.Locked() is already true, re-calling SetLocked(true)
	// (or SyncConfig with WidgetsLocked=true) must retry the failed widget.
	plat.clickThroughErr = nil
	plat.calls = nil
	cfg.WidgetsLocked = true
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig retry failed: %v", err)
	}
	wantRetry := []platformCall{
		{op: "click_through", handle: h, enabled: true},
	}
	if !slices.Equal(plat.calls, wantRetry) {
		t.Errorf("SyncConfig click-through recovery calls = %+v, want %+v", plat.calls, wantRetry)
	}

	// Once synced, another SetLocked(true) is a no-op.
	plat.calls = nil
	if err := mgr.SetLocked(true); err != nil {
		t.Fatalf("SetLocked(true) after recovery failed: %v", err)
	}
	if len(plat.calls) != 0 {
		t.Errorf("redundant SetLocked(true) after sync made %d calls, want 0", len(plat.calls))
	}
}

func TestManager_ReattachShellOwnersHealsUnboundWidgets(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	plat := newFakePlatform()
	plat.findErrs[widget.TitleCPU] = []error{
		platform.ErrWindowNotFound,
		platform.ErrWindowNotFound,
		platform.ErrWindowNotFound,
	}

	mgr := widget.NewManager(widget.Options{
		Opener:   opener,
		Platform: plat,
	})
	defer mgr.CloseAll()

	cfg := config.Default()
	cfg.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: false}
	cfg.Widgets[model.WidgetNetwork] = config.WidgetPlacement{Enabled: false}
	cfg.Widgets[model.WidgetGPU] = config.WidgetPlacement{Enabled: false}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}

	cpuWin := opener.opened[widget.TitleCPU]
	for range 4 {
		cpuWin.triggerWake()
	}
	if _, ok := mgr.PlatformHandle(model.WidgetCPU); ok {
		t.Fatal("expected CPU handle to remain unbound after exhausting retries")
	}

	// Explorer restarts -> ReattachShellOwners resets retry budget and heals binding.
	plat.calls = nil
	if err := mgr.ReattachShellOwners(); err != nil {
		t.Fatalf("ReattachShellOwners failed: %v", err)
	}
	h, ok := mgr.PlatformHandle(model.WidgetCPU)
	if !ok || !h.Valid() {
		t.Fatalf("PlatformHandle after ReattachShellOwners = (%#x, %v), want valid", h, ok)
	}
	wantHeal := []platformCall{
		{op: "find", title: widget.TitleCPU},
		{op: "hints", handle: h},
		{op: "shell_owner", handle: h},
		{op: "click_through", handle: h, enabled: false},
		{op: "bottom", handle: h},
	}
	if !slices.Equal(plat.calls, wantHeal) {
		t.Errorf("ReattachShellOwners heal calls = %+v, want %+v", plat.calls, wantHeal)
	}
}

func TestManager_SyncCloseDuringOpenWindowClosesReturnedHandle(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	opener.closeDuringOpen = true
	mgr := widget.NewManager(widget.Options{Opener: opener})
	defer mgr.CloseAll()

	cfg := config.Default()
	cfg.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: false}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}

	cpuWin := opener.opened[widget.TitleCPU]
	if cpuWin == nil {
		t.Fatal("expected fakeOpener to record CPU window")
	}
	if !cpuWin.Closed() {
		t.Error("returned WindowHandle was not closed after synchronous OnClosed during OpenWindow")
	}
	if mgr.IsOpen(model.WidgetCPU) || mgr.OpenCount() != 0 {
		t.Errorf("manager state after sync close during open: open=%v count=%d", mgr.IsOpen(model.WidgetCPU), mgr.OpenCount())
	}
}

func TestManager_DebouncedPostFlushViaHeadlessDriver(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		opener := &headlessOpener{
			t:       t,
			handles: make(map[string]*headlessWindowHandle),
		}
		type posEvent struct {
			id   model.WidgetID
			x, y int
		}
		var saved []posEvent

		mgr := widget.NewManager(widget.Options{
			Opener:           opener,
			PositionDebounce: 150 * time.Millisecond,
			OnPositionChanged: func(id model.WidgetID, x, y int) {
				saved = append(saved, posEvent{id: id, x: x, y: y})
			},
		})
		defer mgr.CloseAll()

		cfg := config.Default()
		cfg.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: false}
		if err := mgr.SyncConfig(cfg); err != nil {
			t.Fatalf("SyncConfig failed: %v", err)
		}

		h := opener.handles[widget.TitleCPU]
		// Fire OnFrameChange on the live headless Viva driver so Invalidator.Post
		// queues flushWidgetPosition directly onto the Viva UI driver.
		h.cfg.OnFrameChange(gfx.Rect{X: 310, Y: 420, Width: 220, Height: 124})

		time.Sleep(150 * time.Millisecond)
		synctest.Wait()

		// Frame() drains posted Invalidator.Post callbacks before painting.
		if err := h.session.Frame(); err != nil {
			t.Fatalf("headless session Frame(): %v", err)
		}
		if len(saved) != 1 || saved[0] != (posEvent{id: model.WidgetCPU, x: 310, y: 420}) {
			t.Fatalf("Invalidator.Post flushed positions = %+v, want [{cpu 310 420}]", saved)
		}
	})
}

func TestManager_FlushDuePositionsDirect(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		opener := newFakeOpener()
		type posEvent struct {
			id   model.WidgetID
			x, y int
		}
		var saved []posEvent

		mgr := widget.NewManager(widget.Options{
			Opener:           opener,
			PositionDebounce: 300 * time.Millisecond,
			OnPositionChanged: func(id model.WidgetID, x, y int) {
				saved = append(saved, posEvent{id: id, x: x, y: y})
			},
		})
		defer mgr.CloseAll()

		if err := mgr.SyncConfig(config.Default()); err != nil {
			t.Fatalf("SyncConfig failed: %v", err)
		}

		opener.opened[widget.TitleCPU].triggerMove(111, 222)
		time.Sleep(150 * time.Millisecond)
		synctest.Wait()
		opener.opened[widget.TitleMemory].triggerMove(333, 444)

		// At t=300ms, CPU is due while Memory still has 150ms left.
		time.Sleep(150 * time.Millisecond)
		synctest.Wait()
		mgr.FlushDuePositions()

		if len(saved) != 1 || saved[0] != (posEvent{id: model.WidgetCPU, x: 111, y: 222}) {
			t.Fatalf("after 300ms FlushDuePositions saved = %+v, want CPU only", saved)
		}

		// At t=450ms, Memory becomes due too.
		time.Sleep(150 * time.Millisecond)
		synctest.Wait()
		mgr.FlushDuePositions()

		if len(saved) != 2 || saved[1] != (posEvent{id: model.WidgetMemory, x: 333, y: 444}) {
			t.Fatalf("after 450ms FlushDuePositions saved = %+v, want CPU + Memory", saved)
		}
	})
}

func TestManager_ExternalWindowCloseFlushesStopsTimerAndReopens(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		opener := newFakeOpener()
		plat := newFakePlatform()
		var savedCount int
		var lastX, lastY int

		mgr := widget.NewManager(widget.Options{
			Opener:           opener,
			Platform:         plat,
			PositionDebounce: 300 * time.Millisecond,
			OnPositionChanged: func(_ model.WidgetID, x, y int) {
				savedCount++
				lastX, lastY = x, y
			},
		})
		defer mgr.CloseAll()

		cfg := config.Default()
		cfg.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: false}
		cfg.Widgets[model.WidgetNetwork] = config.WidgetPlacement{Enabled: false}
		cfg.Widgets[model.WidgetGPU] = config.WidgetPlacement{Enabled: false}
		if err := mgr.SyncConfig(cfg); err != nil {
			t.Fatalf("SyncConfig failed: %v", err)
		}

		cpuWin := opener.opened[widget.TitleCPU]
		cpuWin.triggerWake()
		cpuWin.triggerMove(512, 384)

		// External OS close while openSeq matches must flush pending move, stop
		// debounce timer, clear platform handle, and decrement OpenCount.
		cpuWin.cfg.OnClosed()

		if savedCount != 1 || lastX != 512 || lastY != 384 {
			t.Fatalf("external OnClosed flush = (%d, %d, %d), want (1, 512, 384)", savedCount, lastX, lastY)
		}
		if mgr.IsOpen(model.WidgetCPU) || mgr.OpenCount() != 0 {
			t.Fatalf("after external OnClosed: open=%v count=%d", mgr.IsOpen(model.WidgetCPU), mgr.OpenCount())
		}
		if _, ok := mgr.PlatformHandle(model.WidgetCPU); ok {
			t.Error("PlatformHandle should be cleared after external OnClosed")
		}

		// Advancing past debounce must NOT trigger a duplicate position save.
		time.Sleep(500 * time.Millisecond)
		synctest.Wait()
		if savedCount != 1 {
			t.Errorf("savedCount after debounce elapsed = %d, want 1", savedCount)
		}

		// SyncConfig can cleanly reopen the widget afterward.
		if err := mgr.SyncConfig(cfg); err != nil {
			t.Fatalf("SyncConfig reopen failed: %v", err)
		}
		if !mgr.IsOpen(model.WidgetCPU) || mgr.OpenCount() != 1 {
			t.Fatalf("after reopen: open=%v count=%d", mgr.IsOpen(model.WidgetCPU), mgr.OpenCount())
		}
	})
}

func TestManager_SyncConfigPositionResetAndResetPositions(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	var savedCount int
	mgr := widget.NewManager(widget.Options{
		Opener:           opener,
		PositionDebounce: 300 * time.Millisecond,
		OnPositionChanged: func(_ model.WidgetID, _, _ int) {
			savedCount++
		},
	})
	defer mgr.CloseAll()

	// Open CPU without saved position and Memory with explicit saved position.
	cfg := config.Default()
	cfg.Widgets[model.WidgetNetwork] = config.WidgetPlacement{Enabled: false}
	cfg.Widgets[model.WidgetGPU] = config.WidgetPlacement{Enabled: false}
	cfg.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: true, HasPosition: false}
	cfg.Widgets[model.WidgetMemory] = config.WidgetPlacement{
		Enabled:     true,
		HasPosition: true,
		X:           200,
		Y:           300,
	}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(initial) failed: %v", err)
	}
	initialOpens := len(opener.openOrder)
	if initialOpens != 2 {
		t.Fatalf("initial open count = %d, want 2", initialOpens)
	}

	// Re-syncing identical config must NOT flicker/reopen CPU even though HasPosition is false.
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(idempotent) failed: %v", err)
	}
	if len(opener.openOrder) != initialOpens {
		t.Fatalf("idempotent SyncConfig reopened windows: openOrder=%v", opener.openOrder)
	}

	// Drag CPU (gives it an explicit position + pending unsaved drag).
	firstCPU := opener.opened[widget.TitleCPU]
	firstMem := opener.opened[widget.TitleMemory]
	firstCPU.triggerMove(640, 220)

	// Settings "Reset Widget Positions" sets HasPosition=false for both widgets.
	cfg.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: true, HasPosition: false}
	cfg.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: true, HasPosition: false}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(reset) failed: %v", err)
	}

	if !firstCPU.Closed() || !firstMem.Closed() {
		t.Error("expected old positioned windows to be closed during position reset")
	}
	if savedCount != 0 {
		t.Errorf("position reset should discard pending unsaved drag, got %d saves", savedCount)
	}
	reopenedCPU := opener.opened[widget.TitleCPU]
	reopenedMem := opener.opened[widget.TitleMemory]
	if reopenedCPU == nil || reopenedCPU.cfg.Origin == nil || reopenedMem == nil || reopenedMem.cfg.Origin == nil {
		t.Fatal("reopened windows after position reset must have non-nil staggered default origins")
	}
	if *reopenedCPU.cfg.Origin == *reopenedMem.cfg.Origin {
		t.Errorf("reopened CPU (%+v) and Memory (%+v) origins overlap", *reopenedCPU.cfg.Origin, *reopenedMem.cfg.Origin)
	}
	if math.Abs(float64(reopenedCPU.cfg.Origin.X-reopenedMem.cfg.Origin.X)) < float64(theme.WidgetWidth) &&
		math.Abs(float64(reopenedCPU.cfg.Origin.Y-reopenedMem.cfg.Origin.Y)) < float64(theme.WidgetHeight) {
		t.Errorf("reopened CPU (%+v) and Memory (%+v) bounds overlap", *reopenedCPU.cfg.Origin, *reopenedMem.cfg.Origin)
	}
	if mgr.OpenCount() != 2 {
		t.Errorf("OpenCount() after reset = %d, want 2", mgr.OpenCount())
	}

	// Explicit ResetPositions reopens all open widgets at staggered default
	// origins and leaves closed widgets closed.
	secondCPU := opener.opened[widget.TitleCPU]
	secondCPU.triggerMove(700, 120)
	if err := mgr.ResetPositions(); err != nil {
		t.Fatalf("ResetPositions() failed: %v", err)
	}
	if !secondCPU.Closed() {
		t.Error("ResetPositions() did not close previous CPU window")
	}
	resetCPU := opener.opened[widget.TitleCPU]
	resetMem := opener.opened[widget.TitleMemory]
	if resetCPU == nil || resetCPU.cfg.Origin == nil || resetMem == nil || resetMem.cfg.Origin == nil {
		t.Fatal("ResetPositions() must reopen with non-nil default origins")
	}
	if *resetCPU.cfg.Origin == *resetMem.cfg.Origin {
		t.Errorf("ResetPositions() CPU (%+v) and Memory (%+v) origins collided", *resetCPU.cfg.Origin, *resetMem.cfg.Origin)
	}
	if *resetCPU.cfg.Origin != *reopenedCPU.cfg.Origin {
		t.Errorf("ResetPositions() CPU origin = %+v, want deterministic default %+v", *resetCPU.cfg.Origin, *reopenedCPU.cfg.Origin)
	}
	if mgr.IsOpen(model.WidgetNetwork) || mgr.IsOpen(model.WidgetDisk) {
		t.Error("ResetPositions() must not open disabled widgets")
	}
	if savedCount != 0 {
		t.Errorf("ResetPositions() should discard pending drags, got %d saves", savedCount)
	}
}

func TestManagerAndCards_SetCatalogHotSwitch(t *testing.T) {
	t.Parallel()

	opener := &headlessOpener{
		t:       t,
		handles: make(map[string]*headlessWindowHandle),
	}
	mgr := widget.NewManager(widget.Options{Opener: opener})
	defer mgr.CloseAll()

	cfg := config.Default()
	for _, id := range model.AllWidgetIDs() {
		cfg.Widgets[id] = config.WidgetPlacement{Enabled: true}
	}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}

	snap, hist := benchmarkSnapshot()
	snap.Network.LocalIP = netip.Addr{} // exercise offline localized status on NetworkCard
	mgr.Apply(snap, hist)

	if mgr.Catalog() != i18n.EN {
		t.Fatalf("default Catalog() = %v, want EN", mgr.Catalog().Code)
	}

	// Switch to ZH and verify all 4 open cards hot-switch cleanly.
	mgr.SetCatalog(i18n.ZH)
	if mgr.Catalog() != i18n.ZH {
		t.Fatalf("Catalog() = %v, want ZH", mgr.Catalog().Code)
	}
	if got := mgr.NetworkCard().IPText(); got != i18n.ZH.Offline {
		t.Errorf("NetworkCard.IPText() = %q, want %q", got, i18n.ZH.Offline)
	}
	if !strings.HasPrefix(mgr.DiskCard().ReadText(), i18n.ZH.DiskReadPrefix) {
		t.Errorf("DiskCard.ReadText() = %q, want prefix %q", mgr.DiskCard().ReadText(), i18n.ZH.DiskReadPrefix)
	}
	if !strings.HasPrefix(mgr.DiskCard().WriteText(), i18n.ZH.DiskWritePrefix) {
		t.Errorf("DiskCard.WriteText() = %q, want prefix %q", mgr.DiskCard().WriteText(), i18n.ZH.DiskWritePrefix)
	}
	if !strings.Contains(mgr.CPUCard().CoresSummary(), i18n.ZH.WidgetCoreUnit) {
		t.Errorf("CPUCard.CoresSummary() = %q, want unit %q", mgr.CPUCard().CoresSummary(), i18n.ZH.WidgetCoreUnit)
	}

	wantCardTitles := map[model.WidgetID]string{
		model.WidgetCPU:     i18n.ZH.MetricCPU,
		model.WidgetMemory:  i18n.ZH.MetricMemory,
		model.WidgetNetwork: i18n.ZH.MetricNetwork,
		model.WidgetDisk:    i18n.ZH.MetricDisk,
		model.WidgetGPU:     i18n.ZH.MetricGPU,
	}
	for _, id := range model.AllWidgetIDs() {
		winTitle, _ := widget.WindowTitle(id)
		h := opener.handles[winTitle]
		if err := h.session.Frame(); err != nil {
			t.Fatalf("%s Frame() in ZH: %v", winTitle, err)
		}
		assertLayoutCleanAndNamed(t, h.session)
		if !h.session.HasText(wantCardTitles[id]) {
			t.Errorf("%s missing ZH title %q; texts=%v", winTitle, wantCardTitles[id], h.session.Texts())
		}
	}

	// Nil catalog falls back safely to EN.
	mgr.SetCatalog(nil)
	if mgr.Catalog() != i18n.EN {
		t.Fatalf("SetCatalog(nil) = %v, want EN", mgr.Catalog().Code)
	}
	if got := mgr.NetworkCard().IPText(); got != i18n.EN.Offline {
		t.Errorf("NetworkCard.IPText() after EN reset = %q, want %q", got, i18n.EN.Offline)
	}
}

func TestManager_SetNetUnitPropagatesToNetworkCard(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	mgr := widget.NewManager(widget.Options{Opener: opener})
	defer mgr.CloseAll()

	cfg := config.Default()
	cfg.Widgets[model.WidgetNetwork] = config.WidgetPlacement{Enabled: true}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}

	snap := &collector.Snapshot{
		Network: collector.NetworkMetrics{
			UploadBytesPerSec:   1_000_000,
			DownloadBytesPerSec: 5_000_000,
		},
	}
	mgr.Apply(snap, widget.HistoryViews{})
	mgr.SetNetUnit(model.NetUnitBits)

	if mgr.NetUnit() != model.NetUnitBits {
		t.Fatalf("Manager.NetUnit() = %v, want NetUnitBits", mgr.NetUnit())
	}
	if mgr.NetworkCard().UploadText() != "↑ 8.0 Mbps" || mgr.NetworkCard().DownloadText() != "↓ 40.0 Mbps" {
		t.Fatalf("NetworkCard rates = (%q, %q), want (↑ 8.0 Mbps, ↓ 40.0 Mbps)",
			mgr.NetworkCard().UploadText(), mgr.NetworkCard().DownloadText())
	}
}

func TestManager_SyncFrameChangeDuringOpenDoesNotPersistOrMarkExplicit(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	opener.syncCloseOn = true
	opener.syncFrameOnOpen = &gfx.Rect{
		X:      1670,
		Y:      24,
		Width:  float32(theme.WidgetWidth),
		Height: float32(theme.WidgetHeight),
	}

	var saved []struct {
		id   model.WidgetID
		x, y int
	}
	area := platform.WorkArea{X: 0, Y: 0, Width: 1920, Height: 1040, Scale: 1.0}
	mgr := widget.NewManager(widget.Options{
		Opener:           opener,
		PositionDebounce: -1, // immediate reporting if a drag is ever recorded
		WorkArea: func() (platform.WorkArea, bool) {
			return area, true
		},
		OnPositionChanged: func(id model.WidgetID, x, y int) {
			saved = append(saved, struct {
				id   model.WidgetID
				x, y int
			}{id: id, x: x, y: y})
		},
	})
	defer mgr.CloseAll()

	cfg := config.Default()
	cfg.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: true, HasPosition: false}
	cfg.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: true, HasPosition: false}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(initial) failed: %v", err)
	}

	if len(saved) != 0 {
		t.Fatalf("synchronous OnFrameChange during OpenWindow invoked OnPositionChanged: %+v", saved)
	}

	// Re-syncing identical config (HasPosition: false) must NOT close/reopen
	// widgets because the initial OS placement event must not mark hasExplicitPos.
	opensBefore := len(opener.openOrder)
	firstCPU := opener.opened[widget.TitleCPU]
	firstMem := opener.opened[widget.TitleMemory]
	if firstCPU.cfg.Origin == nil || firstMem.cfg.Origin == nil || *firstCPU.cfg.Origin == *firstMem.cfg.Origin {
		t.Fatalf("expected distinct staggered default origins, got CPU=%+v Mem=%+v", firstCPU.cfg.Origin, firstMem.cfg.Origin)
	}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(idempotent) failed: %v", err)
	}
	if len(opener.openOrder) != opensBefore {
		t.Fatalf("idempotent SyncConfig reopened windows after sync OnFrameChange during open: %v", opener.openOrder)
	}
	if firstCPU.Closed() || firstMem.Closed() {
		t.Fatal("idempotent SyncConfig unexpectedly closed widgets")
	}

	// Delivering the exact same frame origin reported during open must remain a no-op.
	firstCPU.triggerMove(1670, 24)
	if len(saved) != 0 {
		t.Fatalf("identical frame change after open unexpectedly persisted: %+v", saved)
	}

	// A genuine subsequent drag to a new position MUST invoke OnPositionChanged.
	firstCPU.triggerMove(1200, 340)
	if len(saved) != 1 || saved[0].id != model.WidgetCPU || saved[0].x != 1200 || saved[0].y != 340 {
		t.Fatalf("subsequent drag saved = %+v, want [{cpu 1200 340}]", saved)
	}
}

func TestManager_DefaultPlacementFrameBaselineRefreshAndPlatformWakeWiring(t *testing.T) {
	t.Parallel()

	// Simulate an OS/WM clamping the window's initial frame slightly away from
	// DefaultOrigin without emitting a synchronous OnFrameChange during open.
	clamped := gfx.Rect{
		X:      1640,
		Y:      36,
		Width:  float32(theme.WidgetWidth),
		Height: float32(theme.WidgetHeight),
	}
	opener := newFakeOpener()
	opener.syncCloseOn = true
	opener.overrideFrameOnOpen = &clamped
	plat := newFakePlatform()

	var saved []struct {
		id   model.WidgetID
		x, y int
	}
	area := platform.WorkArea{X: 0, Y: 0, Width: 1920, Height: 1040, Scale: 1.0}
	mgr := widget.NewManager(widget.Options{
		Opener:           opener,
		Platform:         plat,
		PositionDebounce: -1,
		WorkArea: func() (platform.WorkArea, bool) {
			return area, true
		},
		OnPositionChanged: func(id model.WidgetID, x, y int) {
			saved = append(saved, struct {
				id   model.WidgetID
				x, y int
			}{id: id, x: x, y: y})
		},
	})
	defer mgr.CloseAll()

	cfg := config.Default()
	cfg.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: true, HasPosition: false}
	cfg.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: false}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(initial) failed: %v", err)
	}

	cpuWin := opener.opened[widget.TitleCPU]
	if cpuWin == nil {
		t.Fatal("CPU widget window was not opened")
	}
	if cpuWin.cfg.Origin == nil {
		t.Fatal("CPU widget Origin = nil, want non-nil staggered default origin")
	}
	if cpuWin.cfg.Origin.X == clamped.X && cpuWin.cfg.Origin.Y == clamped.Y {
		t.Fatalf("test setup: clamped frame %+v unexpectedly matched DefaultOrigin %+v", clamped, *cpuWin.cfg.Origin)
	}

	// (a) Because openSlot refreshed the baseline from win.Frame() for a
	// default-placed widget, a subsequent OnFrameChange at the OS-clamped
	// origin must NOT trigger OnPositionChanged or mark hasExplicitPos.
	cpuWin.triggerMove(clamped.X, clamped.Y)
	if len(saved) != 0 {
		t.Fatalf("OnFrameChange at OS-clamped initial frame triggered OnPositionChanged: %+v", saved)
	}
	opensBefore := len(opener.openOrder)
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(idempotent) failed: %v", err)
	}
	if len(opener.openOrder) != opensBefore || cpuWin.Closed() {
		t.Fatalf("idempotent SyncConfig reopened default-placed widget after baseline refresh: %v", opener.openOrder)
	}

	// A real subsequent user drag to a different position still persists.
	cpuWin.triggerMove(1100, 260)
	if len(saved) != 1 || saved[0].id != model.WidgetCPU || saved[0].x != 1100 || saved[0].y != 260 {
		t.Fatalf("subsequent drag saved = %+v, want [{cpu 1100 260}]", saved)
	}

	// (b) openSlot must wire a non-nil Invalidator and bind platform hints on
	// the immediate first wake when Platform != nil.
	if cpuWin.cfg.Invalidator == nil {
		t.Fatal("openSlot did not attach a non-nil Invalidator to widget window config")
	}
	if _, bound := mgr.PlatformHandle(model.WidgetCPU); bound {
		t.Fatal("PlatformHandle unexpectedly bound before first OnWake")
	}
	cpuWin.triggerWake()
	if _, bound := mgr.PlatformHandle(model.WidgetCPU); !bound {
		t.Fatal("PlatformHandle was not bound on immediate first OnWake")
	}
}

func TestManagerAndCards_LightModeAndPreferOpaqueFallback(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	opener.syncCloseOn = true
	preferOpaque := false
	mgr := widget.NewManager(widget.Options{
		Opener: opener,
		PreferOpaqueSurfaces: func() bool {
			return preferOpaque
		},
	})
	defer mgr.CloseAll()

	if !mgr.Dark() {
		t.Fatal("new Manager.Dark() = false, want true")
	}
	if mgr.SetDark(true) {
		t.Fatal("Manager.SetDark(true) when already dark = true, want false")
	}

	cfg := config.Default()
	for _, id := range model.AllWidgetIDs() {
		cfg.Widgets[id] = config.WidgetPlacement{Enabled: true}
	}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}

	// Apply realistic snapshot so all 5 cards have live state (including GPU VRAM).
	const gib = uint64(1) << 30
	snap := &collector.Snapshot{
		CPU: collector.CPUMetrics{TotalPercent: 72},
		Memory: collector.MemoryMetrics{
			UsedBytes:   16 * gib,
			TotalBytes:  32 * gib,
			UsedPercent: 50,
			SwapPercent: 75,
		},
		Network: collector.NetworkMetrics{
			DownloadBytesPerSec: 10 << 20,
			UploadBytesPerSec:   2 << 20,
			LocalIP:             netip.MustParseAddr("192.168.1.10"),
		},
		Disk: collector.DiskMetrics{
			PrimaryMount:     "/",
			UsedBytes:        250 * gib,
			TotalBytes:       500 * gib,
			UsedPercent:      50,
			ReadBytesPerSec:  30 << 20,
			WriteBytesPerSec: 10 << 20,
		},
		GPU: collector.GPUMetrics{
			Adapters: [collector.MaxGPUs]collector.GPUAdapterMetrics{
				{
					ID:             "gpu0",
					Name:           "RTX 4070",
					UtilPercent:    45,
					VRAMUsedBytes:  10 * gib,
					VRAMTotalBytes: 12 * gib, // 83% -> warning tier
					CoreCount:      5888,
					IsDiscrete:     true,
					Valid:          true,
				},
			},
			Count:       1,
			ActiveIndex: 0,
			Available:   true,
		},
	}
	snap.CPU.SetCores([]float32{20, 40, 75, 90})
	mgr.Apply(snap, widget.HistoryViews{})

	// Switch to light mode across all 5 cards.
	if !mgr.SetDark(false) {
		t.Fatal("Manager.SetDark(false) = false, want true")
	}
	if mgr.Dark() {
		t.Fatal("Manager.Dark() = true after SetDark(false)")
	}
	if mgr.CPUCard().Dark() || mgr.MemoryCard().Dark() || mgr.NetworkCard().Dark() || mgr.DiskCard().Dark() || mgr.GPUCard().Dark() {
		t.Fatal("expected all 5 widget cards to switch to light mode")
	}

	light := theme.LightPalette()
	if mgr.DiskCard().PageConfig().Theme.Primary != light.AccentDisk {
		t.Errorf("light DiskCard Theme.Primary = %+v, want %+v", mgr.DiskCard().PageConfig().Theme.Primary, light.AccentDisk)
	}

	// Verify all 5 cards render cleanly in headless light mode.
	cards := []struct {
		name string
		win  app.Config
		page ui.PageConfig
	}{
		{"CPU", mgr.CPUCard().WindowConfig(config.WidgetPlacement{Enabled: true}), mgr.CPUCard().PageConfig()},
		{"Memory", mgr.MemoryCard().WindowConfig(config.WidgetPlacement{Enabled: true}), mgr.MemoryCard().PageConfig()},
		{"Network", mgr.NetworkCard().WindowConfig(config.WidgetPlacement{Enabled: true}), mgr.NetworkCard().PageConfig()},
		{"Disk", mgr.DiskCard().WindowConfig(config.WidgetPlacement{Enabled: true}), mgr.DiskCard().PageConfig()},
		{"GPU", mgr.GPUCard().WindowConfig(config.WidgetPlacement{Enabled: true}), mgr.GPUCard().PageConfig()},
	}
	for _, tc := range cards {
		session := openCardHeadless(t, tc.win, tc.page)
		if err := session.Frame(); err != nil {
			t.Fatalf("light %s card Frame(): %v", tc.name, err)
		}
		assertLayoutCleanAndNamed(t, session)
	}

	// PreferOpaqueFill fallback in light mode uses light opaque card/panel surfaces.
	preferOpaque = true
	if !mgr.RefreshAppearance() {
		t.Fatal("RefreshAppearance() = false when toggling PreferOpaqueSurfaces to true")
	}
	if !mgr.CPUCard().OpaqueFallback() {
		t.Fatal("CPUCard.OpaqueFallback() = false, want true")
	}
	if mgr.CPUCard().PageConfig().Theme.Card != light.CardBackgroundSolid {
		t.Errorf("light opaque CPUCard Theme.Card = %+v, want %+v", mgr.CPUCard().PageConfig().Theme.Card, light.CardBackgroundSolid)
	}
	// Non-transparent window fallback in light mode paints light PanelBackgroundSolid page background.
	mgr.CPUCard().SetTransparent(false)
	if *mgr.CPUCard().PageConfig().Background != light.PanelBackgroundSolid {
		t.Errorf("light non-transparent CPUCard Background = %+v, want %+v", *mgr.CPUCard().PageConfig().Background, light.PanelBackgroundSolid)
	}
	mgr.CPUCard().SetTransparent(true)

	// Switching back to dark preserves DiskCard dark indigo accent.
	if !mgr.SetDark(true) {
		t.Fatal("Manager.SetDark(true) = false, want true")
	}
	if mgr.DiskCard().PageConfig().Theme.Primary != theme.DarkPalette().AccentDisk {
		t.Errorf("dark DiskCard Theme.Primary = %+v, want %+v", mgr.DiskCard().PageConfig().Theme.Primary, theme.DarkPalette().AccentDisk)
	}
}

func TestCards_LightModeSteadyStateZeroAllocs(t *testing.T) {
	snap, hist := benchmarkSnapshot()

	cpu := widget.NewCPUCard()
	mem := widget.NewMemoryCard()
	net := widget.NewNetworkCard()
	disk := widget.NewDiskCard()
	gpu := widget.NewGPUCard()

	cpu.SetDark(false)
	mem.SetDark(false)
	net.SetDark(false)
	disk.SetDark(false)
	gpu.SetDark(false)

	cpu.Apply(snap, hist)
	mem.Apply(snap, hist)
	net.Apply(snap, hist)
	disk.Apply(snap, hist)
	gpu.Apply(snap, hist)

	applyAllocs := testing.AllocsPerRun(500, func() {
		_ = cpu.Apply(snap, hist)
		_ = mem.Apply(snap, hist)
		_ = net.Apply(snap, hist)
		_ = disk.Apply(snap, hist)
		_ = gpu.Apply(snap, hist)
	})
	if applyAllocs != 0 {
		t.Fatalf("light mode widget cards Apply allocated %.2f allocs/op, want 0", applyAllocs)
	}

	setDarkAllocs := testing.AllocsPerRun(200, func() {
		cpu.SetDark(true)
		mem.SetDark(true)
		net.SetDark(true)
		disk.SetDark(true)
		gpu.SetDark(true)
		cpu.SetDark(false)
		mem.SetDark(false)
		net.SetDark(false)
		disk.SetDark(false)
		gpu.SetDark(false)
	})
	if setDarkAllocs != 0 {
		t.Fatalf("widget cards SetDark toggle allocated %.2f allocs/op, want 0", setDarkAllocs)
	}
}
