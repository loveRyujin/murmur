package widget_test

import (
	"errors"
	"slices"
	"sync"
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
	cfg      app.Config
	page     ui.PageConfig
	closed   bool
	closeCnt int
	frame    gfx.Rect
}

func (w *fakeWindow) Close() {
	if w.closed {
		return
	}
	w.closed = true
	w.closeCnt++
}

func (w *fakeWindow) Closed() bool {
	return w.closed
}

func (w *fakeWindow) Frame() (gfx.Rect, bool) {
	return w.frame, true
}

func (w *fakeWindow) triggerWake() {
	if w.cfg.OnWake != nil {
		w.cfg.OnWake()
	}
}

func (w *fakeWindow) triggerMove(x, y float32) {
	w.frame.X = x
	w.frame.Y = y
	if w.cfg.OnFrameChange != nil {
		w.cfg.OnFrameChange(w.frame)
	}
}

type fakeOpener struct {
	mu              sync.Mutex
	opened          []*fakeWindow
	latest          *fakeWindow
	failNext        bool
	failErr         error
	returnNil       bool
	closeDuringOpen bool
}

func newFakeOpener() *fakeOpener {
	return &fakeOpener{}
}

func (o *fakeOpener) OpenWindow(cfg app.Config, page ui.PageConfig) (widget.WindowHandle, error) {
	o.mu.Lock()
	if o.failNext {
		err := o.failErr
		o.mu.Unlock()
		return nil, err
	}
	if o.returnNil {
		o.mu.Unlock()
		return nil, nil
	}
	win := &fakeWindow{
		cfg:  cfg,
		page: page,
		frame: gfx.Rect{
			Width:  float32(cfg.Width),
			Height: float32(cfg.Height),
		},
	}
	if cfg.Origin != nil {
		win.frame.X = cfg.Origin.X
		win.frame.Y = cfg.Origin.Y
	}
	o.opened = append(o.opened, win)
	o.latest = win
	closeDuringOpen := o.closeDuringOpen
	o.mu.Unlock()

	if closeDuringOpen && cfg.OnClosed != nil {
		cfg.OnClosed()
	}
	return win, nil
}

type platformCall struct {
	op      string
	title   string
	handle  platform.WindowHandle
	enabled bool
}

type fakePlatform struct {
	mu              sync.Mutex
	calls           []platformCall
	handles         map[string]platform.WindowHandle
	nextHandle      platform.WindowHandle
	findFailures    int
	findErr         error
	frameHintsErr   error
	shellOwnerErr   error
	clickThroughErr error
	bottomErr       error
}

func newFakePlatform() *fakePlatform {
	return &fakePlatform{
		handles:    make(map[string]platform.WindowHandle),
		nextHandle: 0x2000,
	}
}

func (p *fakePlatform) FindWidgetWindow(title string) (platform.WindowHandle, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, platformCall{op: "find", title: title})
	if p.findFailures > 0 {
		p.findFailures--
		err := p.findErr
		if err == nil {
			err = platform.ErrWindowNotFound
		}
		return 0, err
	}
	if h, ok := p.handles[title]; ok {
		return h, nil
	}
	p.nextHandle++
	p.handles[title] = p.nextHandle
	return p.nextHandle, nil
}

func (p *fakePlatform) ApplyWidgetFrameHints(hwnd platform.WindowHandle) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, platformCall{op: "hints", handle: hwnd})
	return p.frameHintsErr
}

func (p *fakePlatform) AttachShellOwner(hwnd platform.WindowHandle) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, platformCall{op: "shell_owner", handle: hwnd})
	return p.shellOwnerErr
}

func (p *fakePlatform) SetClickThrough(hwnd platform.WindowHandle, enabled bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, platformCall{op: "click_through", handle: hwnd, enabled: enabled})
	return p.clickThroughErr
}

func (p *fakePlatform) SendToBottom(hwnd platform.WindowHandle) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, platformCall{op: "bottom", handle: hwnd})
	return p.bottomErr
}

func TestManager_SyncConfigOpenCloseLayoutMetricsAndPositionPreservation(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	plat := newFakePlatform()
	var savedPositions []config.WidgetPosition
	area := platform.WorkArea{X: 0, Y: 0, Width: 1920, Height: 1040, Scale: 1.0}

	mgr := widget.NewManager(widget.Options{
		Opener:           opener,
		Platform:         plat,
		PositionDebounce: 300 * time.Millisecond,
		WorkArea:         func() (platform.WorkArea, bool) { return area, true },
		OnPositionChanged: func(x, y int) {
			savedPositions = append(savedPositions, config.WidgetPosition{X: x, Y: y, HasPosition: true})
		},
	})
	defer mgr.CloseAll()

	// Default config opens 1 unified summary window (Card, 4 metrics -> 244x142).
	cfg := config.Default()
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(default) failed: %v", err)
	}
	if !mgr.IsOpen() || mgr.OpenCount() != 1 || !mgr.IsGPUVisible() {
		t.Fatalf("state after open = (open=%v count=%d gpu=%v), want (true, 1, true)",
			mgr.IsOpen(), mgr.OpenCount(), mgr.IsGPUVisible())
	}
	win1 := opener.latest
	if win1.cfg.Title != widget.TitleSummary || win1.cfg.Width != theme.SummaryCardWidth || win1.cfg.Height != 142 {
		t.Fatalf("win1 = (%q, %dx%d), want (%q, %dx142)",
			win1.cfg.Title, win1.cfg.Width, win1.cfg.Height, widget.TitleSummary, theme.SummaryCardWidth)
	}
	if win1.cfg.Origin == nil || *win1.cfg.Origin != (gfx.Point{X: 1656, Y: 20}) {
		t.Fatalf("win1 Origin = %+v, want {1656, 20}", win1.cfg.Origin)
	}

	// Idempotent SyncConfig must NOT reopen/flicker the window.
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("idempotent SyncConfig failed: %v", err)
	}
	if len(opener.opened) != 1 || win1.Closed() {
		t.Fatalf("idempotent SyncConfig unexpectedly reopened window: opened=%d", len(opener.opened))
	}

	// Switching layout Card -> Bar while never dragged reopens at Bar's top-center default origin.
	cfg.WidgetLayout = model.WidgetLayoutBar
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(bar) failed: %v", err)
	}
	if !win1.Closed() || len(opener.opened) != 2 {
		t.Fatalf("layout switch did not recreate window cleanly: win1Closed=%v opened=%d", win1.Closed(), len(opener.opened))
	}
	win2 := opener.latest
	if win2.cfg.Height != theme.SummaryBarHeight {
		t.Fatalf("win2.Height = %d, want %d", win2.cfg.Height, theme.SummaryBarHeight)
	}
	wantBarOrigin := widget.DefaultSummaryOrigin(model.WidgetLayoutBar, win2.cfg.Width, win2.cfg.Height, area, true)
	if win2.cfg.Origin == nil || *win2.cfg.Origin != wantBarOrigin {
		t.Fatalf("win2 Origin = %+v, want %+v", win2.cfg.Origin, wantBarOrigin)
	}

	// Drag win2 (pending debounce) and then toggle Disk ON -> must flush pending drag
	// and reopen at the dragged position rather than jumping back to default!
	win2.triggerMove(512, 128)
	cfg.Widgets[model.WidgetDisk] = config.WidgetPlacement{Enabled: true}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(enable disk while drag pending) failed: %v", err)
	}
	if !win2.Closed() || len(opener.opened) != 3 {
		t.Fatalf("metric toggle did not recreate window: opened=%d", len(opener.opened))
	}
	if len(savedPositions) != 1 || savedPositions[0] != (config.WidgetPosition{X: 512, Y: 128, HasPosition: true}) {
		t.Fatalf("pending drag not flushed before resize recreate: saved=%+v", savedPositions)
	}
	win3 := opener.latest
	if win3.cfg.Origin == nil || *win3.cfg.Origin != (gfx.Point{X: 512, Y: 128}) {
		t.Fatalf("win3 Origin = %+v, want preserved {512, 128}", win3.cfg.Origin)
	}
	if win3.cfg.Width <= win2.cfg.Width {
		t.Errorf("enabling Disk did not widen Bar: win2=%d win3=%d", win2.cfg.Width, win3.cfg.Width)
	}

	// An unrelated SyncConfig while a drag is still in flight (pendingMove=true)
	// and cfg.WidgetPosition.HasPosition is still false MUST NOT discard the
	// user's pending drag or jump the window back to default.
	win3.triggerMove(900, 400)
	cfg.WidgetPosition = config.WidgetPosition{}
	cfg.WidgetsLocked = true
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(lock while drag pending) failed: %v", err)
	}
	if win3.Closed() || len(opener.opened) != 3 {
		t.Fatalf("SyncConfig during pending drag unexpectedly closed/reopened window: closed=%v opened=%d", win3.Closed(), len(opener.opened))
	}
	// Once the drag settles, clearing WidgetPosition with HasPosition=false
	// reopens at DefaultSummaryOrigin.
	mgr.FlushPendingPositions()
	if len(savedPositions) != 2 || savedPositions[1] != (config.WidgetPosition{X: 900, Y: 400, HasPosition: true}) {
		t.Fatalf("pending drag was lost during unrelated SyncConfig: saved=%+v", savedPositions)
	}
	cfg.WidgetsLocked = false
	cfg.WidgetPosition = config.WidgetPosition{}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(clear settled position) failed: %v", err)
	}
	win4 := opener.latest
	wantResetOrigin := widget.DefaultSummaryOrigin(model.WidgetLayoutBar, win4.cfg.Width, win4.cfg.Height, area, true)
	if win4.cfg.Origin == nil || *win4.cfg.Origin != wantResetOrigin {
		t.Fatalf("win4 Origin after reset = %+v, want %+v", win4.cfg.Origin, wantResetOrigin)
	}

	// Master switch OFF flushes pending drag and closes the window.
	win4.triggerMove(300, 200)
	cfg.WidgetVisible = false
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(visible=false) failed: %v", err)
	}
	if mgr.IsOpen() || mgr.OpenCount() != 0 || mgr.IsGPUVisible() {
		t.Fatalf("after WidgetVisible=false: open=%v count=%d gpu=%v", mgr.IsOpen(), mgr.OpenCount(), mgr.IsGPUVisible())
	}
	if len(savedPositions) != 3 || savedPositions[2] != (config.WidgetPosition{X: 300, Y: 200, HasPosition: true}) {
		t.Fatalf("closing on WidgetVisible=false did not flush drag: saved=%+v", savedPositions)
	}

	// Re-enabling master switch when all metrics disabled keeps widget closed.
	cfg.WidgetVisible = true
	for _, id := range model.AllWidgetIDs() {
		cfg.Widgets[id] = config.WidgetPlacement{Enabled: false}
	}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(all metrics disabled) failed: %v", err)
	}
	if mgr.IsOpen() {
		t.Fatal("summary widget opened when all metrics were disabled")
	}

	// Re-enabling CPU only -> open, IsGPUVisible() == false.
	cfg.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: true}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("SyncConfig(CPU only) failed: %v", err)
	}
	if !mgr.IsOpen() || mgr.IsGPUVisible() {
		t.Fatalf("CPU-only state = (open=%v gpu=%v), want (true, false)", mgr.IsOpen(), mgr.IsGPUVisible())
	}
}

func TestManager_FirstWakePlatformSyncLockAndReattach(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	plat := newFakePlatform()
	mgr := widget.NewManager(widget.Options{
		Opener:   opener,
		Platform: plat,
	})
	defer mgr.CloseAll()

	if err := mgr.SyncConfig(config.Default()); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}
	win := opener.latest
	win.triggerWake()

	h, ok := mgr.PlatformHandle()
	if !ok || !h.Valid() {
		t.Fatalf("PlatformHandle() = (%#x, %v), want valid", h, ok)
	}

	wantInit := []platformCall{
		{op: "find", title: widget.TitleSummary},
		{op: "hints", handle: h},
		{op: "shell_owner", handle: h},
		{op: "click_through", handle: h, enabled: false},
		{op: "bottom", handle: h},
	}
	if !slices.Equal(plat.calls, wantInit) {
		t.Fatalf("initial wake calls = %+v, want %+v", plat.calls, wantInit)
	}

	// Lock -> SetClickThrough(true) without SendToBottom.
	plat.calls = nil
	if err := mgr.SetLocked(true); err != nil {
		t.Fatalf("SetLocked(true) failed: %v", err)
	}
	if !mgr.Locked() || !mgr.SummaryCard().Locked() {
		t.Fatal("Locked() should be true")
	}
	wantLock := []platformCall{{op: "click_through", handle: h, enabled: true}}
	if !slices.Equal(plat.calls, wantLock) {
		t.Fatalf("SetLocked(true) calls = %+v, want %+v", plat.calls, wantLock)
	}

	// Unlock -> SetClickThrough(false) + SendToBottom.
	plat.calls = nil
	if err := mgr.SetLocked(false); err != nil {
		t.Fatalf("SetLocked(false) failed: %v", err)
	}
	wantUnlock := []platformCall{
		{op: "click_through", handle: h, enabled: false},
		{op: "bottom", handle: h},
	}
	if !slices.Equal(plat.calls, wantUnlock) {
		t.Fatalf("SetLocked(false) calls = %+v, want %+v", plat.calls, wantUnlock)
	}

	// ReattachShellOwners re-applies shell owner and SendToBottom.
	plat.calls = nil
	if err := mgr.ReattachShellOwners(); err != nil {
		t.Fatalf("ReattachShellOwners failed: %v", err)
	}
	wantReattach := []platformCall{
		{op: "shell_owner", handle: h},
		{op: "bottom", handle: h},
	}
	if !slices.Equal(plat.calls, wantReattach) {
		t.Fatalf("ReattachShellOwners calls = %+v, want %+v", plat.calls, wantReattach)
	}
}

func TestManager_ReattachHealsUnboundHandle(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	plat := newFakePlatform()
	plat.findFailures = 3 // exhaust initial 3 retries

	mgr := widget.NewManager(widget.Options{
		Opener:   opener,
		Platform: plat,
	})
	defer mgr.CloseAll()

	if err := mgr.SyncConfig(config.Default()); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}
	win := opener.latest
	for range 4 {
		win.triggerWake()
	}
	if _, ok := mgr.PlatformHandle(); ok {
		t.Fatal("expected handle to remain unbound after exhausting retries")
	}

	plat.calls = nil
	if err := mgr.ReattachShellOwners(); err != nil {
		t.Fatalf("ReattachShellOwners failed: %v", err)
	}
	h, ok := mgr.PlatformHandle()
	if !ok || !h.Valid() {
		t.Fatalf("PlatformHandle after heal = (%#x, %v), want valid", h, ok)
	}
	wantHeal := []platformCall{
		{op: "find", title: widget.TitleSummary},
		{op: "hints", handle: h},
		{op: "shell_owner", handle: h},
		{op: "click_through", handle: h, enabled: false},
		{op: "bottom", handle: h},
	}
	if !slices.Equal(plat.calls, wantHeal) {
		t.Fatalf("heal calls = %+v, want %+v", plat.calls, wantHeal)
	}
}

func TestManager_ApplyVisibilityGatingAndHydration(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	mgr := widget.NewManager(widget.Options{Opener: opener})
	defer mgr.CloseAll()

	snap := &collector.Snapshot{
		CPU: collector.CPUMetrics{TotalPercent: 55, LogicalCoreCount: 8},
	}
	// Closed: Apply caches snapshot but returns false and does not mutate card.
	if mgr.Apply(snap) {
		t.Fatal("Apply while closed = true, want false")
	}
	if mgr.SummaryCard().CPUPercentText() != "0%" {
		t.Fatalf("closed SummaryCard.CPUPercentText() = %q, want 0%%", mgr.SummaryCard().CPUPercentText())
	}

	// Opening hydrates immediately from cached snapshot.
	if err := mgr.SyncConfig(config.Default()); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}
	if mgr.SummaryCard().CPUPercentText() != "55%" {
		t.Fatalf("hydrated CPUPercentText() = %q, want 55%%", mgr.SummaryCard().CPUPercentText())
	}

	// Steady-state identical Apply returns false.
	if mgr.Apply(snap) {
		t.Fatal("steady-state Apply = true, want false")
	}

	// Updating visible CPU returns true.
	snap.CPU.TotalPercent = 73
	if !mgr.Apply(snap) {
		t.Fatal("changed CPU Apply = false, want true")
	}
	if mgr.SummaryCard().CPUPercentText() != "73%" {
		t.Fatalf("updated CPUPercentText() = %q, want 73%%", mgr.SummaryCard().CPUPercentText())
	}

	// Close widget, prime a newer snapshot while closed, and reopen -> frame 1
	// must reflect the primed snapshot immediately rather than stale 73%.
	closedCfg := config.Default()
	closedCfg.WidgetVisible = false
	if err := mgr.SyncConfig(closedCfg); err != nil {
		t.Fatalf("SyncConfig(close) failed: %v", err)
	}
	fresh := *snap
	fresh.CPU.TotalPercent = 88
	mgr.PrimeSnapshot(fresh)
	if mgr.SummaryCard().CPUPercentText() != "73%" {
		t.Fatalf("PrimeSnapshot while closed mutated card prematurely: %q", mgr.SummaryCard().CPUPercentText())
	}
	if err := mgr.SyncConfig(config.Default()); err != nil {
		t.Fatalf("SyncConfig(reopen) failed: %v", err)
	}
	if mgr.SummaryCard().CPUPercentText() != "88%" {
		t.Fatalf("reopened card CPUPercentText() = %q, want 88%% from PrimeSnapshot", mgr.SummaryCard().CPUPercentText())
	}
}

func TestManager_DebounceAndFlushPendingPositions(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		opener := newFakeOpener()
		var saved []config.WidgetPosition

		mgr := widget.NewManager(widget.Options{
			Opener:           opener,
			PositionDebounce: 300 * time.Millisecond,
			OnPositionChanged: func(x, y int) {
				saved = append(saved, config.WidgetPosition{X: x, Y: y, HasPosition: true})
			},
		})
		defer mgr.CloseAll()

		if err := mgr.SyncConfig(config.Default()); err != nil {
			t.Fatalf("SyncConfig failed: %v", err)
		}
		win := opener.latest
		win.triggerMove(100, 200)
		win.triggerMove(150, 250)

		// Before debounce elapses, OnPositionChanged has not fired.
		time.Sleep(150 * time.Millisecond)
		synctest.Wait()
		if len(saved) != 0 {
			t.Fatalf("saved before debounce elapsed = %+v, want empty", saved)
		}

		// FlushPendingPositions commits immediately and cancels timer.
		mgr.FlushPendingPositions()
		if len(saved) != 1 || saved[0] != (config.WidgetPosition{X: 150, Y: 250, HasPosition: true}) {
			t.Fatalf("after FlushPendingPositions saved = %+v, want [{150 250 true}]", saved)
		}

		// Waiting past original debounce must not duplicate the save.
		time.Sleep(400 * time.Millisecond)
		synctest.Wait()
		if len(saved) != 1 {
			t.Fatalf("duplicate save after FlushPendingPositions: %+v", saved)
		}
	})
}

func TestManager_ResetPositionsErrorHandlingAndHotSwitch(t *testing.T) {
	t.Parallel()

	// Nil opener reports ErrNilWindowOpener.
	mgrNil := widget.NewManager(widget.Options{})
	if err := mgrNil.SyncConfig(config.Default()); !errors.Is(err, widget.ErrNilWindowOpener) {
		t.Fatalf("nil opener err = %v, want ErrNilWindowOpener", err)
	}

	// Nil handle reports ErrNilWindowHandle.
	nilOpener := newFakeOpener()
	nilOpener.returnNil = true
	mgrNilHandle := widget.NewManager(widget.Options{Opener: nilOpener})
	if err := mgrNilHandle.SyncConfig(config.Default()); !errors.Is(err, widget.ErrNilWindowHandle) {
		t.Fatalf("nil handle err = %v, want ErrNilWindowHandle", err)
	}

	// Synchronous OnClosed during OpenWindow closes returned handle cleanly.
	syncCloseOpener := newFakeOpener()
	syncCloseOpener.closeDuringOpen = true
	mgrSyncClose := widget.NewManager(widget.Options{Opener: syncCloseOpener})
	if err := mgrSyncClose.SyncConfig(config.Default()); err != nil {
		t.Fatalf("sync close open err = %v", err)
	}
	if !syncCloseOpener.latest.Closed() || mgrSyncClose.IsOpen() {
		t.Fatal("synchronous OnClosed during OpenWindow leaked handle")
	}

	// Hot switching Dark, Catalog, NetUnit, RefreshAppearance, and ResetPositions.
	opener := newFakeOpener()
	preferOpaque := false
	mgr := widget.NewManager(widget.Options{
		Opener:               opener,
		PreferOpaqueSurfaces: func() bool { return preferOpaque },
	})
	defer mgr.CloseAll()

	if err := mgr.SyncConfig(config.Default()); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}
	if !mgr.SetDark(false) || mgr.Dark() || mgr.SummaryCard().Dark() {
		t.Fatal("SetDark(false) did not update polarity")
	}
	mgr.SetCatalog(i18n.ZH)
	if mgr.Catalog() != i18n.ZH || mgr.SummaryCard().Catalog() != i18n.ZH {
		t.Fatal("SetCatalog(ZH) did not propagate")
	}
	mgr.SetNetUnit(model.NetUnitBits)
	if mgr.NetUnit() != model.NetUnitBits || mgr.SummaryCard().NetUnit() != model.NetUnitBits {
		t.Fatal("SetNetUnit(Bits) did not propagate")
	}
	preferOpaque = true
	if !mgr.RefreshAppearance() || !mgr.SummaryCard().OpaqueFallback() {
		t.Fatal("RefreshAppearance() did not update opaque fallback")
	}

	firstWin := opener.latest
	if err := mgr.ResetPositions(); err != nil {
		t.Fatalf("ResetPositions failed: %v", err)
	}
	if !firstWin.Closed() || !mgr.IsOpen() || len(opener.opened) != 2 {
		t.Fatalf("ResetPositions state = (firstClosed=%v open=%v opened=%d)", firstWin.Closed(), mgr.IsOpen(), len(opener.opened))
	}

	// Stale OnClosed from firstWin must not clobber live second window.
	if firstWin.cfg.OnClosed != nil {
		firstWin.cfg.OnClosed()
	}
	if !mgr.IsOpen() || mgr.OpenCount() != 1 {
		t.Fatal("stale OnClosed clobbered live summary window")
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

func (h *headlessWindowHandle) Closed() bool { return h.closed }

func (h *headlessWindowHandle) Frame() (gfx.Rect, bool) {
	return gfx.Rect{Width: float32(h.cfg.Width), Height: float32(h.cfg.Height)}, true
}

type headlessOpener struct {
	t *testing.T
}

func (o headlessOpener) OpenWindow(cfg app.Config, pageCfg ui.PageConfig) (widget.WindowHandle, error) {
	page := ui.NewPage(pageCfg)
	configured := ui.Configure(page, cfg)
	session, err := headless.Open(configured, nil, headless.Options{Strict: true})
	if err != nil {
		page.Close()
		return nil, err
	}
	if err := session.Expect("layout", "clean"); err != nil {
		session.Close()
		page.Close()
		return nil, err
	}
	return &headlessWindowHandle{session: session, page: page, cfg: configured}, nil
}

func TestManager_HeadlessLifecycleBothLayouts(t *testing.T) {
	t.Parallel()

	mgr := widget.NewManager(widget.Options{
		Opener: headlessOpener{t: t},
	})
	defer mgr.CloseAll()

	mgr.Apply(worstCaseSnapshot())

	cfg := config.Default()
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("headless SyncConfig(Card) failed: %v", err)
	}
	cfg.WidgetLayout = model.WidgetLayoutBar
	cfg.Widgets[model.WidgetDisk] = config.WidgetPlacement{Enabled: true}
	if err := mgr.SyncConfig(cfg); err != nil {
		t.Fatalf("headless SyncConfig(Bar) failed: %v", err)
	}
}

func TestManager_SnapToCorner(t *testing.T) {
	t.Parallel()

	opener := newFakeOpener()
	area := platform.WorkArea{X: 0, Y: 0, Width: 1920, Height: 1040, Scale: 1.0}
	var savedPositions []config.WidgetPosition
	mgr := widget.NewManager(widget.Options{
		Opener:           opener,
		PositionDebounce: 300 * time.Millisecond,
		WorkArea:         func() (platform.WorkArea, bool) { return area, true },
		OnPositionChanged: func(x, y int) {
			savedPositions = append(savedPositions, config.WidgetPosition{X: x, Y: y, HasPosition: true})
		},
	})
	defer mgr.CloseAll()

	// Closed widget: computes target corner coordinates without opening window.
	closedPos, err := mgr.SnapToCorner(model.WidgetCornerBottomLeft)
	if err != nil {
		t.Fatalf("SnapToCorner while closed error = %v", err)
	}
	if mgr.IsOpen() || len(opener.opened) != 0 {
		t.Fatalf("SnapToCorner while closed unexpectedly opened window (open=%v opened=%d)", mgr.IsOpen(), len(opener.opened))
	}
	if !closedPos.HasPosition || closedPos.X != 20 {
		t.Fatalf("SnapToCorner(BottomLeft) while closed = %+v, want HasPosition=true X=20", closedPos)
	}

	// Open widget (Card, 4 metrics -> 244x142) and test all 4 corners.
	if err := mgr.SyncConfig(config.Default()); err != nil {
		t.Fatalf("SyncConfig failed: %v", err)
	}
	firstWin := opener.latest
	// Queue a pending drag that SnapToCorner must discard rather than flush.
	firstWin.triggerMove(500, 500)

	cases := []struct {
		corner model.WidgetCorner
		wantX  int
		wantY  int
	}{
		{model.WidgetCornerTopLeft, 20, 20},
		{model.WidgetCornerTopRight, 1656, 20},
		{model.WidgetCornerBottomLeft, 20, 878},
		{model.WidgetCornerBottomRight, 1656, 878},
	}
	for _, tc := range cases {
		prevWin := opener.latest
		pos, err := mgr.SnapToCorner(tc.corner)
		if err != nil {
			t.Fatalf("SnapToCorner(%v) error = %v", tc.corner, err)
		}
		wantPos := config.WidgetPosition{X: tc.wantX, Y: tc.wantY, HasPosition: true}
		if pos != wantPos {
			t.Fatalf("SnapToCorner(%v) pos = %+v, want %+v", tc.corner, pos, wantPos)
		}
		if !prevWin.Closed() || !mgr.IsOpen() {
			t.Fatalf("SnapToCorner(%v) did not close previous window and reopen", tc.corner)
		}
		gotWin := opener.latest
		wantPt := gfx.Point{X: float32(tc.wantX), Y: float32(tc.wantY)}
		if gotWin.cfg.Origin == nil || *gotWin.cfg.Origin != wantPt {
			t.Fatalf("SnapToCorner(%v) window Origin = %+v, want %+v", tc.corner, gotWin.cfg.Origin, wantPt)
		}
	}
	if len(savedPositions) != 0 {
		t.Fatalf("SnapToCorner unexpectedly flushed stale drag positions: %+v", savedPositions)
	}

	// Invalid corner is a safe no-op.
	countBefore := len(opener.opened)
	invalidPos, err := mgr.SnapToCorner(0)
	if err != nil || invalidPos != (config.WidgetPosition{}) || len(opener.opened) != countBefore {
		t.Fatalf("SnapToCorner(invalid) = (%+v, %v, opened=%d), want zero no-op", invalidPos, err, len(opener.opened))
	}
}
