package app

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"

	"murmur/internal/collector"
	"murmur/internal/config"
	"murmur/internal/i18n"
	"murmur/internal/model"
	"murmur/internal/platform"
	"murmur/internal/tray"
	"murmur/internal/ui/panel"
	"murmur/internal/ui/settings"
	"murmur/internal/ui/theme"
	"murmur/internal/ui/widget"
)

// fakeWindow implements Window for deterministic coordinator tests.
type fakeWindow struct {
	mu      sync.Mutex
	cfg     vivaapp.Config
	page    ui.PageConfig
	closed  bool
	hidden  bool
	shows   int
	hides   int
	closes  int
	frame   gfx.Rect
	hasRect bool
	onClose func(vivaapp.Config)
}

func (w *fakeWindow) Close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	w.closes++
	cfg := w.cfg
	onCloseHook := w.onClose
	onClosed := w.cfg.OnClosed
	w.mu.Unlock()
	if onCloseHook != nil {
		onCloseHook(cfg)
	}
	if onClosed != nil {
		onClosed()
	}
}

func (w *fakeWindow) Closed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}

func (w *fakeWindow) Hide() {
	w.mu.Lock()
	w.hidden = true
	w.hides++
	w.mu.Unlock()
}

func (w *fakeWindow) Show() {
	w.mu.Lock()
	w.hidden = false
	w.shows++
	w.mu.Unlock()
}

func (w *fakeWindow) Frame() (gfx.Rect, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.frame, w.hasRect
}

func (w *fakeWindow) triggerFrameChange(r gfx.Rect) {
	w.mu.Lock()
	w.frame = r
	w.hasRect = true
	fn := w.cfg.OnFrameChange
	w.mu.Unlock()
	if fn != nil {
		fn(r)
	}
}

func (w *fakeWindow) triggerWake() {
	w.mu.Lock()
	fn := w.cfg.OnWake
	w.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// fakeStatusItem implements tray.StatusItemSink for deterministic tests.
type fakeStatusItem struct {
	mu            sync.Mutex
	cfg           vivaapp.StatusItemConfig
	iconUpdates   int
	tooltipCalls  int
	lastTooltip   string
	menuRefreshes int
	removed       bool
}

func (s *fakeStatusItem) SetIcon(vivaapp.StatusIcon) error {
	s.mu.Lock()
	s.iconUpdates++
	s.mu.Unlock()
	return nil
}

func (s *fakeStatusItem) SetTooltip(tooltip string) {
	s.mu.Lock()
	s.tooltipCalls++
	s.lastTooltip = tooltip
	s.mu.Unlock()
}

func (s *fakeStatusItem) RefreshMenu() {
	s.mu.Lock()
	s.menuRefreshes++
	s.mu.Unlock()
}

func (s *fakeStatusItem) Remove() {
	s.mu.Lock()
	s.removed = true
	s.mu.Unlock()
}

// fakeRuntime implements Runtime with realistic Viva semantics:
//   - Wake(inv) coalesces a zero-allocation OnWake flag for the window owning
//     inv (matching Viva's platform.Waker + Invalidator.Invalidate).
//   - Post(fn) queues closures with posts = posts[1:] (matching Viva's
//     Application.Post) so benchmarks never mask Post slice allocations.
type fakeRuntime struct {
	mu                     sync.Mutex
	windows                []*fakeWindow
	statusItems            []*fakeStatusItem
	openWinErr             error
	statusErr              error
	posts                  []func()
	postCount              atomic.Int64
	wakeCount              atomic.Int64
	wakeInv                atomic.Pointer[vivaapp.Invalidator]
	quitCalled             atomic.Int32
	appearanceFn           func()
	appearanceWatchStopped atomic.Int32
	systemAppearance       vivaapp.Appearance
	nativeAppearances      []vivaapp.Appearance
	appearanceEvents       []string
	onOpenPageWindow       func(vivaapp.Config)
	onCloseWindow          func(vivaapp.Config)
}

func (r *fakeRuntime) OpenWindow(cfg vivaapp.Config, _ *gfx.Canvas) (Window, error) {
	r.mu.Lock()
	err := r.openWinErr
	r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	w := &fakeWindow{cfg: cfg}
	r.mu.Lock()
	r.windows = append(r.windows, w)
	r.mu.Unlock()
	return w, nil
}

func (r *fakeRuntime) OpenPageWindow(cfg vivaapp.Config, page ui.PageConfig) (Window, error) {
	r.mu.Lock()
	onOpen := r.onOpenPageWindow
	onClose := r.onCloseWindow
	r.mu.Unlock()
	if onOpen != nil {
		onOpen(cfg)
	}
	w := &fakeWindow{cfg: cfg, page: page, onClose: onClose}
	r.mu.Lock()
	r.windows = append(r.windows, w)
	r.mu.Unlock()
	return w, nil
}

func (r *fakeRuntime) AddStatusItem(cfg vivaapp.StatusItemConfig) (tray.StatusItemSink, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.statusErr != nil {
		return nil, r.statusErr
	}
	item := &fakeStatusItem{cfg: cfg, lastTooltip: cfg.Tooltip}
	r.statusItems = append(r.statusItems, item)
	return item, nil
}

func (r *fakeRuntime) Wake(inv *vivaapp.Invalidator) {
	if inv == nil {
		return
	}
	r.wakeCount.Add(1)
	r.wakeInv.Store(inv)
}

func (r *fakeRuntime) Post(fn func()) {
	if fn == nil {
		return
	}
	r.postCount.Add(1)
	r.mu.Lock()
	r.posts = append(r.posts, fn)
	r.mu.Unlock()
}

func (r *fakeRuntime) Quit() {
	r.quitCalled.Add(1)
}

func (r *fakeRuntime) WatchSystemAppearance(changed func()) (stop func()) {
	r.mu.Lock()
	r.appearanceFn = changed
	r.appearanceEvents = append(r.appearanceEvents, "watch")
	r.mu.Unlock()
	return sync.OnceFunc(func() {
		r.mu.Lock()
		r.appearanceFn = nil
		r.mu.Unlock()
		r.appearanceWatchStopped.Add(1)
	})
}

func (r *fakeRuntime) triggerAppearanceChange() {
	r.mu.Lock()
	fn := r.appearanceFn
	r.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (r *fakeRuntime) SystemAppearance() vivaapp.Appearance {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.systemAppearance
}

func (r *fakeRuntime) SetNativeAppearance(a vivaapp.Appearance) {
	r.mu.Lock()
	r.nativeAppearances = append(r.nativeAppearances, a)
	r.appearanceEvents = append(r.appearanceEvents, "set_native")
	r.mu.Unlock()
}

func (r *fakeRuntime) recordedAppearanceEvents() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.appearanceEvents)
}

func (r *fakeRuntime) setSystemAppearance(a vivaapp.Appearance) {
	r.mu.Lock()
	r.systemAppearance = a
	r.mu.Unlock()
}

func (r *fakeRuntime) recordedNativeAppearances() []vivaapp.Appearance {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.nativeAppearances)
}

func (r *fakeRuntime) drainWakes() int {
	inv := r.wakeInv.Swap(nil)
	if inv == nil {
		return 0
	}
	r.mu.Lock()
	var target *fakeWindow
	for _, w := range slices.Backward(r.windows) {
		if w.cfg.Invalidator == inv && !w.Closed() {
			target = w
			break
		}
	}
	r.mu.Unlock()
	if target == nil {
		return 0
	}
	target.triggerWake()
	return 1
}

func (r *fakeRuntime) drainPosts() int {
	executed := 0
	for {
		r.mu.Lock()
		if len(r.posts) == 0 {
			r.mu.Unlock()
			return executed
		}
		fn := r.posts[0]
		r.posts = r.posts[1:]
		r.mu.Unlock()
		fn()
		executed++
	}
}

func (r *fakeRuntime) findWindowByTitle(title string) *fakeWindow {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, w := range slices.Backward(r.windows) {
		if w.cfg.Title == title {
			return w
		}
	}
	return nil
}

func (r *fakeRuntime) findWindow(title string, mode vivaapp.WindowMode) *fakeWindow {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, w := range slices.Backward(r.windows) {
		if w.cfg.Title == title && w.cfg.WindowMode == mode {
			return w
		}
	}
	return nil
}

func (r *fakeRuntime) countWindowsByTitle(title string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, w := range r.windows {
		if w.cfg.Title == title {
			n++
		}
	}
	return n
}

// fakeAutoStart implements platform.AutoStartManager for tests.
type fakeAutoStart struct {
	mu        sync.Mutex
	supported bool
	enabled   bool
	setErr    error
	setCalls  []bool
}

func (a *fakeAutoStart) Enabled() (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.enabled, nil
}

func (a *fakeAutoStart) SetEnabled(enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.setCalls = append(a.setCalls, enabled)
	if a.setErr != nil {
		return a.setErr
	}
	a.enabled = enabled
	return nil
}

func (a *fakeAutoStart) Supported() bool {
	return a.supported
}

// fakeDesktopPlatform implements platform.WidgetWindowManager for tests.
type fakeDesktopPlatform struct {
	mu                sync.Mutex
	nextHandle        platform.WindowHandle
	handles           map[string]platform.WindowHandle
	clickThrough      map[platform.WindowHandle]bool
	shellAttaches     int
	bottomCalls       int
	onSetClickThrough func(platform.WindowHandle, bool)
}

func newFakeDesktopPlatform() *fakeDesktopPlatform {
	return &fakeDesktopPlatform{
		nextHandle:   100,
		handles:      make(map[string]platform.WindowHandle),
		clickThrough: make(map[platform.WindowHandle]bool),
	}
}

func (p *fakeDesktopPlatform) FindWidgetWindow(title string) (platform.WindowHandle, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if h, ok := p.handles[title]; ok {
		return h, nil
	}
	p.nextHandle++
	p.handles[title] = p.nextHandle
	return p.nextHandle, nil
}

func (p *fakeDesktopPlatform) ApplyWidgetFrameHints(platform.WindowHandle) error { return nil }

func (p *fakeDesktopPlatform) AttachShellOwner(platform.WindowHandle) error {
	p.mu.Lock()
	p.shellAttaches++
	p.mu.Unlock()
	return nil
}

func (p *fakeDesktopPlatform) SetClickThrough(h platform.WindowHandle, enabled bool) error {
	p.mu.Lock()
	p.clickThrough[h] = enabled
	hook := p.onSetClickThrough
	p.mu.Unlock()
	if hook != nil {
		hook(h, enabled)
	}
	return nil
}

func (p *fakeDesktopPlatform) SendToBottom(platform.WindowHandle) error {
	p.mu.Lock()
	p.bottomCalls++
	p.mu.Unlock()
	return nil
}

type staticHostProvider struct{}

func (staticHostProvider) Uptime(context.Context) (time.Duration, error) {
	return 2 * time.Hour, nil
}

func sampleSnapshot(cpu float32, mem float32, down, up float64) collector.Snapshot {
	snap := collector.Snapshot{
		Timestamp: time.Unix(1_700_000_000, 0),
		Uptime:    3*time.Hour + 15*time.Minute,
		CPU: collector.CPUMetrics{
			TotalPercent: cpu,
		},
		Memory: collector.MemoryMetrics{
			TotalBytes:     32 << 30,
			UsedBytes:      16 << 30,
			AvailableBytes: 16 << 30,
			UsedPercent:    mem,
			SwapPercent:    5,
		},
		Network: collector.NetworkMetrics{
			DownloadBytesPerSec: down,
			UploadBytesPerSec:   up,
			LocalIP:             netip.MustParseAddr("192.168.1.42"),
			InterfaceName:       "en0",
		},
		Disk: collector.DiskMetrics{
			TotalBytes:       500 << 30,
			UsedBytes:        200 << 30,
			FreeBytes:        300 << 30,
			UsedPercent:      40,
			ReadBytesPerSec:  1024 * 1024,
			WriteBytesPerSec: 512 * 1024,
		},
	}
	snap.CPU.SetCores([]float32{cpu, cpu, cpu, cpu})
	return snap
}

func TestCoordinatorStartFailurePathsAndShutdownBeforeStart(t *testing.T) {
	t.Parallel()

	// Shutdown and ShutdownBackground before Start must be safe no-ops.
	unstarted1 := NewCoordinator(Options{DisableSampler: true})
	if err := unstarted1.Shutdown(); err != nil {
		t.Fatalf("Shutdown before Start error = %v", err)
	}
	unstarted2 := NewCoordinator(Options{DisableSampler: true})
	if err := unstarted2.ShutdownBackground(); err != nil {
		t.Fatalf("ShutdownBackground before Start error = %v", err)
	}

	coord := NewCoordinator(Options{
		LoadConfig:     func() (config.Config, error) { return config.Default(), nil },
		SaveConfig:     func(config.Config) error { return nil },
		DisableSampler: true,
	})

	// Nil runtime fails with ErrNilRuntime.
	if err := coord.Start(nil); !errors.Is(err, ErrNilRuntime) {
		t.Fatalf("Start(nil) error = %v, want %v", err, ErrNilRuntime)
	}

	// Keeper OpenWindow failure must roll back started state so a retry succeeds.
	wantErr := errors.New("graphics unavailable")
	failRT := &fakeRuntime{openWinErr: wantErr}
	if err := coord.Start(failRT); !errors.Is(err, wantErr) {
		t.Fatalf("Start(failing keeper) error = %v, want %v", err, wantErr)
	}

	okRT := &fakeRuntime{}
	if err := coord.Start(okRT); err != nil {
		t.Fatalf("retry Start() error = %v", err)
	}
	t.Cleanup(func() { _ = coord.Shutdown() })

	// Duplicate Start fails with ErrAlreadyStarted.
	if err := coord.Start(okRT); !errors.Is(err, ErrAlreadyStarted) {
		t.Fatalf("second Start() error = %v, want %v", err, ErrAlreadyStarted)
	}
}

func TestCoordinatorCorruptConfigFallbackAndKeeperCloseRequest(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, config.FileName), []byte("{corrupt json"), 0o600); err != nil {
		t.Fatalf("write corrupt config: %v", err)
	}

	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		ConfigDir:      dir,
		DisableSampler: true,
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	want := config.Default()
	if got := coord.Config(); !got.Equal(want) {
		t.Fatalf("Config() after corrupt file = %+v, want default %+v", got, want)
	}

	// Hidden keeper window uses "Murmur" title (for macOS app menu),
	// WindowNotification mode, and starts immediately hidden.
	keeper := rt.findWindow(keeperWindowTitle, vivaapp.WindowNotification)
	if keeper == nil {
		t.Fatal("keep-alive window was not opened")
	}
	if keeper.cfg.Title != "Murmur" {
		t.Errorf("keeper Title = %q, want %q", keeper.cfg.Title, "Murmur")
	}
	if !keeper.hidden {
		t.Error("keeper window was not immediately hidden")
	}

	// OS logoff / WM_CLOSE on keeper must trigger graceful Shutdown and call allow().
	allowed := false
	keeper.cfg.OnCloseRequest(func() { allowed = true })
	if !allowed {
		t.Fatal("keeper OnCloseRequest did not call allow() (would block OS logoff)")
	}
	if rt.quitCalled.Load() != 1 {
		t.Errorf("keeper OnCloseRequest quit count = %d, want 1", rt.quitCalled.Load())
	}
	if !rt.statusItems[0].removed {
		t.Error("keeper OnCloseRequest did not remove status item during graceful shutdown")
	}
}

func TestCoordinatorCoalescedWakeAndVisibilityGating(t *testing.T) {
	t.Parallel()

	allDisabled := config.Default()
	for _, id := range model.AllWidgetIDs() {
		allDisabled.Widgets[id] = config.WidgetPlacement{Enabled: false}
	}

	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		LoadConfig:           func() (config.Config, error) { return allDisabled, nil },
		SaveConfig:           func(config.Config) error { return nil },
		DisableSampler:       true,
		DetectSystemLanguage: func() model.Language { return model.LangEN },
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = coord.Shutdown() })

	if coord.Widgets().OpenCount() != 0 {
		t.Fatalf("OpenCount() = %d, want 0", coord.Widgets().OpenCount())
	}
	if coord.Panel().Open() {
		t.Fatal("Panel should start closed")
	}

	// Publish 5 rapid snapshots before UI drains the keeper wake: must coalesce
	// into a single keeper Wake(inv) carrying the newest snapshot and 0 Post calls.
	for i := range 5 {
		snap := sampleSnapshot(float32(10+i*10), 40, float64(1000*(i+1)), float64(500*(i+1)))
		coord.PublishSnapshot(&snap)
	}
	if got := rt.wakeCount.Load(); got != 1 {
		t.Fatalf("coalesced Wake count = %d, want 1", got)
	}
	if got := rt.postCount.Load(); got != 0 {
		t.Fatalf("1 Hz wake unexpectedly called Application.Post %d times", got)
	}

	// Drain keeper OnWake on UI thread.
	rt.drainWakes()

	if coord.Store().SampleCount() != 1 {
		t.Fatalf("Store.SampleCount() = %d, want 1 coalesced sample", coord.Store().SampleCount())
	}
	latest, ok := coord.Store().Latest()
	if !ok || latest.CPU.TotalPercent != 50 {
		t.Fatalf("latest CPU = %v (ok=%v), want 50", latest, ok)
	}
	// Widget card must NOT have been hydrated while OpenCount() == 0.
	if got := coord.Widgets().SummaryCard().CPUPercentText(); got != "0%" {
		t.Errorf("closed SummaryCard CPUPercentText = %q, want unchanged \"0%%\"", got)
	}

	// Opening the panel via tray click hydrates it immediately with latest data.
	item := rt.statusItems[0]
	item.cfg.OnClick(vivaapp.StatusClick{})
	if !coord.Panel().Open() {
		t.Fatal("Panel did not open on status item click")
	}
	panelWin := rt.findWindow("Murmur", vivaapp.WindowPanel)
	if panelWin == nil || panelWin.Closed() {
		t.Fatal("Panel window not found")
	}

	// StatusClick with PanelDismissed == true must NOT re-open a dismissed panel.
	panelWin.Close()
	if coord.Panel().Open() {
		t.Fatal("Panel should be closed after window close")
	}
	item.cfg.OnClick(vivaapp.StatusClick{PanelDismissed: true})
	if coord.Panel().Open() {
		t.Fatal("PanelDismissed click erroneously re-opened Panel")
	}

	// Enabling CPU widget via Settings defers window open out of paint and
	// hydrates it immediately with latest snapshot once posted ops drain.
	nextCfg := coord.Config()
	nextCfg.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: true}
	coord.onSettingsChange(nextCfg)
	rt.drainPosts()
	if coord.Widgets().OpenCount() != 1 {
		t.Fatalf("OpenCount() after enabling CPU = %d, want 1", coord.Widgets().OpenCount())
	}
	if got := coord.Widgets().SummaryCard().CPUPercentText(); got != "50%" {
		t.Errorf("newly opened SummaryCard CPUPercentText = %q, want \"50%%\"", got)
	}
}

func TestCoordinatorCrossSurfaceConfigSyncAndAutoStart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	initial := config.Default()
	initial.AutoStart = false
	if err := config.Save(dir, initial); err != nil {
		t.Fatalf("seed config.Save: %v", err)
	}

	autoStart := &fakeAutoStart{supported: true, enabled: true}
	desktop := newFakeDesktopPlatform()
	rt := &fakeRuntime{}

	coord := NewCoordinator(Options{
		ConfigDir:            dir,
		Platform:             desktop,
		AutoStart:            autoStart,
		PositionDebounce:     -1, // immediate position commit for deterministic testing
		DetectSystemLanguage: func() model.Language { return model.LangEN },
		SamplerConfig: collector.SamplerConfig{
			Host: staticHostProvider{},
		},
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = coord.Shutdown() })

	// Startup reconciled OS AutoStart (enabled=true) into Config & Settings.
	if !coord.Config().AutoStart {
		t.Error("startup did not reconcile Config.AutoStart from supported OS AutoStartManager")
	}
	if !coord.Settings().Config().AutoStart {
		t.Error("startup did not reconcile Settings.AutoStart from OS AutoStartManager")
	}

	// Simulate first wake on open Summary widget to bind platform handle.
	summaryWin := rt.findWindowByTitle(widget.TitleSummary)
	if summaryWin == nil {
		t.Fatal("Summary widget did not open on startup")
	}
	summaryWin.triggerWake()

	// 1. Tray menu style change syncs to Coordinator & Settings.
	menu := rt.statusItems[0].cfg.Menu()
	var selectRing, selectLock, selectPrefs func()
	for _, entry := range menu {
		switch entry.ID {
		case "style.ring":
			selectRing = entry.OnSelect
		case "widgets.lock":
			selectLock = entry.OnSelect
		case "settings.open":
			selectPrefs = entry.OnSelect
		}
	}
	if selectRing == nil || selectLock == nil || selectPrefs == nil {
		t.Fatal("expected tray menu entries missing")
	}

	selectRing()
	if coord.Config().TrayStyle != model.StyleRing {
		t.Errorf("TrayStyle = %v, want StyleRing", coord.Config().TrayStyle)
	}
	if coord.Settings().Config().TrayStyle != model.StyleRing {
		t.Errorf("Settings TrayStyle = %v, want StyleRing", coord.Settings().Config().TrayStyle)
	}

	// 2. Tray menu lock toggle syncs to Widgets, Platform, and Settings.
	selectLock()
	if !coord.Config().WidgetsLocked || !coord.Widgets().Locked() || !coord.Settings().Config().WidgetsLocked {
		t.Error("lock toggle did not propagate across Config, Widgets, and Settings")
	}
	if h, ok := coord.Widgets().PlatformHandle(); !ok || !desktop.clickThrough[h] {
		t.Errorf("platform click-through was not enabled on summary widget (ok=%v)", ok)
	}

	// 3. Single Preferences window open + focus + external OS AutoStart reconciliation.
	autoStart.mu.Lock()
	autoStart.enabled = false
	autoStart.mu.Unlock()

	selectPrefs()
	settingsWin := rt.findWindowByTitle(settings.WindowTitle)
	if settingsWin == nil {
		t.Fatal("Preferences window did not open")
	}
	if coord.Settings().Config().AutoStart {
		t.Error("OpenSettings did not reconcile external OS AutoStart=false")
	}

	// Calling OpenSettings again must raise existing window instead of opening a second one.
	selectPrefs()
	if got := rt.countWindowsByTitle(settings.WindowTitle); got != 1 {
		t.Fatalf("Preferences window count = %d, want 1", got)
	}
	if settingsWin.shows != 1 {
		t.Errorf("existing Preferences window Show() count = %d, want 1", settingsWin.shows)
	}

	// 4. Settings OnChange updates Tray style, live Sampler interval, and defers widget sync.
	edited := coord.Config()
	edited.TrayStyle = model.StyleTextNet
	edited.SampleIntervalMS = 2000
	edited.WidgetsLocked = false
	coord.onSettingsChange(edited)
	rt.drainPosts()

	if coord.Tray().Style() != model.StyleTextNet {
		t.Errorf("Tray style after Settings change = %v, want StyleTextNet", coord.Tray().Style())
	}
	if got := coord.Sampler().Interval(); got != 2*time.Second {
		t.Errorf("Sampler.Interval() = %v, want 2s", got)
	}
	if coord.Widgets().Locked() || coord.Tray().WidgetsLocked() {
		t.Error("unlock from Settings did not sync to Widgets and Tray")
	}

	// 5. Widget drag updates Config & Settings, then Settings Reset Positions reopens once.
	summaryWin.triggerFrameChange(gfx.Rect{X: 320, Y: 180, Width: theme.SummaryCardWidth, Height: 142})
	if p := coord.Config().WidgetPosition; !p.HasPosition || p.X != 320 || p.Y != 180 {
		t.Fatalf("dragged summary WidgetPosition = %+v, want (320,180,true)", p)
	}
	if p := coord.Settings().Config().WidgetPosition; !p.HasPosition || p.X != 320 || p.Y != 180 {
		t.Fatalf("Settings summary WidgetPosition after drag = %+v, want (320,180,true)", p)
	}

	beforeResetCount := rt.countWindowsByTitle(widget.TitleSummary)
	cleared := coord.Config()
	cleared.WidgetPosition = config.WidgetPosition{}
	coord.onSettingsChange(cleared)
	coord.onSettingsResetWidgetPositions()
	rt.drainPosts()
	afterResetCount := rt.countWindowsByTitle(widget.TitleSummary)
	if afterResetCount != beforeResetCount+1 {
		t.Fatalf("summary widget reopen count on reset = %d, want +1 (no double reopen)", afterResetCount-beforeResetCount)
	}

	// Direct ResetWidgetPositions clears dragged positions and reopens once.
	summaryWin = rt.findWindowByTitle(widget.TitleSummary)
	summaryWin.triggerFrameChange(gfx.Rect{X: 500, Y: 220, Width: theme.SummaryCardWidth, Height: 142})
	if err := coord.ResetWidgetPositions(); err != nil {
		t.Fatalf("ResetWidgetPositions() error = %v", err)
	}
	if p := coord.Config().WidgetPosition; p.HasPosition || p.X != 0 || p.Y != 0 {
		t.Fatalf("summary WidgetPosition after direct ResetWidgetPositions = %+v, want cleared", p)
	}

	// 6. AutoStart toggle error propagation.
	autoStart.mu.Lock()
	autoStart.setErr = errors.New("registry denied")
	autoStart.mu.Unlock()
	if err := coord.onSettingsToggleAutoStart(true); err == nil {
		t.Fatal("expected AutoStart toggle error, got nil")
	}

	// 7. ReattachShellOwners propagates to platform manager.
	beforeAttach := desktop.shellAttaches
	if err := coord.ReattachShellOwners(); err != nil {
		t.Fatalf("ReattachShellOwners() error = %v", err)
	}
	if desktop.shellAttaches <= beforeAttach {
		t.Error("ReattachShellOwners did not invoke platform AttachShellOwner")
	}

	// 8. FlushConfig persists latest changes asynchronously to disk.
	if err := coord.FlushConfig(t.Context()); err != nil {
		t.Fatalf("FlushConfig() error = %v", err)
	}
	persisted, err := config.Load(dir)
	if err != nil {
		t.Fatalf("config.Load() error = %v", err)
	}
	if persisted.TrayStyle != model.StyleTextNet || persisted.SampleIntervalMS != 2000 {
		t.Fatalf("persisted config mismatch: %+v", persisted)
	}
}

func TestCoordinatorNoopConfigMutationsSkipRedundantSaves(t *testing.T) {
	t.Parallel()

	var saveCalls atomic.Int32
	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		LoadConfig: func() (config.Config, error) { return config.Default(), nil },
		SaveConfig: func(config.Config) error {
			saveCalls.Add(1)
			return nil
		},
		DisableSampler: true,
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = coord.Shutdown() })

	// No-op lock toggle and no-op Settings OnChange must not persist.
	coord.onTrayToggleLock(false)
	coord.onSettingsChange(coord.Config())
	if err := coord.FlushConfig(t.Context()); err != nil {
		t.Fatalf("FlushConfig() error = %v", err)
	}
	if got := saveCalls.Load(); got != 0 {
		t.Fatalf("saveCalls after no-op updates = %d, want 0", got)
	}
}

func TestCoordinatorSecondInstanceWakeup(t *testing.T) {
	t.Parallel()

	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		LoadConfig:           func() (config.Config, error) { return config.Default(), nil },
		SaveConfig:           func(config.Config) error { return nil },
		DisableSampler:       true,
		DetectSystemLanguage: func() model.Language { return model.LangEN },
	})

	// Second launch arriving BEFORE Start completes must be deferred and processed.
	coord.HandleSecondLaunch([]string{"--show"})

	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = coord.Shutdown() })

	if rt.drainPosts() == 0 {
		t.Fatal("deferred second-launch wakeup was not posted on Start")
	}
	if !coord.Panel().Open() {
		t.Fatal("second launch did not open Details Panel")
	}
	panelWin := rt.findWindow("Murmur", vivaapp.WindowPanel)
	if panelWin == nil {
		t.Fatal("Panel window missing after second launch")
	}

	// Another second launch while Panel is open raises Panel instead of reopening.
	coord.HandleSecondLaunch(nil)
	rt.drainPosts()
	if panelWin.shows != 1 {
		t.Errorf("Panel Show() count = %d, want 1", panelWin.shows)
	}

	// When Preferences is open, second launch focuses Preferences.
	coord.OpenSettings()
	settingsWin := rt.findWindowByTitle(settings.WindowTitle)
	if settingsWin == nil {
		t.Fatal("Preferences window missing")
	}
	coord.HandleSecondLaunch(nil)
	rt.drainPosts()
	if settingsWin.shows != 1 {
		t.Errorf("Preferences Show() count = %d, want 1", settingsWin.shows)
	}
}

func TestCoordinatorShutdownFlushesPendingWidgetPositionAndClosesAll(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		ConfigDir:        dir,
		PositionDebounce: 10 * time.Second, // long debounce so position is still pending at shutdown
		SamplerConfig: collector.SamplerConfig{
			Host: staticHostProvider{},
		},
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	// Open Panel and Settings too so Shutdown closes every surface.
	coord.TogglePanel(vivaapp.StatusAnchor{})
	coord.OpenSettings()

	// Drag summary widget without waiting for the 10s debounce timer.
	summaryWin := rt.findWindowByTitle(widget.TitleSummary)
	if summaryWin == nil {
		t.Fatal("summary widget missing")
	}
	summaryWin.triggerFrameChange(gfx.Rect{X: 412, Y: 256, Width: theme.SummaryCardWidth, Height: 142})

	// Shutdown via RequestQuit (tray Quit menu path) and verify idempotency.
	coord.RequestQuit()
	if err := coord.Shutdown(); err != nil {
		t.Fatalf("second Shutdown() error = %v", err)
	}
	if err := coord.ShutdownBackground(); err != nil {
		t.Fatalf("ShutdownBackground after Shutdown error = %v", err)
	}

	if rt.quitCalled.Load() != 1 {
		t.Errorf("Runtime.Quit() count = %d, want 1", rt.quitCalled.Load())
	}
	if !rt.statusItems[0].removed {
		t.Error("status item was not removed on Shutdown")
	}
	if coord.Widgets().OpenCount() != 0 {
		t.Errorf("OpenCount() after Shutdown = %d, want 0", coord.Widgets().OpenCount())
	}
	if coord.Panel().Open() {
		t.Error("Panel still marked open after Shutdown")
	}
	for _, w := range rt.windows {
		if !w.Closed() {
			t.Errorf("window %q was not closed on Shutdown", w.cfg.Title)
		}
	}

	// Pending dragged widget position must have been flushed to config.json on disk.
	persisted, err := config.Load(dir)
	if err != nil {
		t.Fatalf("config.Load() after Shutdown error = %v", err)
	}
	gotPos := persisted.WidgetPosition
	if !gotPos.HasPosition || gotPos.X != 412 || gotPos.Y != 256 {
		t.Fatalf("persisted summary WidgetPosition = %+v, want (412, 256, HasPosition=true)", gotPos)
	}
}

func TestCoordinatorShutdownBackgroundStopsSamplerAndFlushesWithoutUI(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		ConfigDir: dir,
		SamplerConfig: collector.SamplerConfig{
			Host: staticHostProvider{},
		},
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	// Queue a config change, then run ShutdownBackground (simulating post-loop teardown).
	coord.onTrayStyleChange(model.StyleRing)
	if err := coord.ShutdownBackground(); err != nil {
		t.Fatalf("ShutdownBackground() error = %v", err)
	}

	// Post-loop teardown must NOT call UI-thread Quit or Remove on dead loop.
	if rt.quitCalled.Load() != 0 {
		t.Errorf("ShutdownBackground called Runtime.Quit() %d times, want 0", rt.quitCalled.Load())
	}
	if rt.statusItems[0].removed {
		t.Error("ShutdownBackground unexpectedly called StatusItem.Remove() after loop exit")
	}

	// Config change must still have been flushed to disk.
	persisted, err := config.Load(dir)
	if err != nil {
		t.Fatalf("config.Load() error = %v", err)
	}
	if persisted.TrayStyle != model.StyleRing {
		t.Fatalf("persisted TrayStyle = %v, want StyleRing", persisted.TrayStyle)
	}
}

func TestCoordinatorPreviewAutoStartPreservesConfig(t *testing.T) {
	t.Parallel()

	initial := config.Default()
	initial.AutoStart = true

	preview := &fakeAutoStart{supported: false, enabled: false}
	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		LoadConfig:     func() (config.Config, error) { return initial, nil },
		SaveConfig:     func(config.Config) error { return nil },
		AutoStart:      preview,
		DisableSampler: true,
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = coord.Shutdown() })

	if !coord.Config().AutoStart {
		t.Fatal("preview adapter clobbered Config.AutoStart=true")
	}
	if enabled, _ := preview.Enabled(); !enabled {
		t.Fatal("preview adapter was not seeded with Config.AutoStart=true")
	}
}

func TestCoordinatorPanelSettingsActionAndNoStatusAreaQuitOnClose(t *testing.T) {
	t.Parallel()

	allDisabled := config.Default()
	for _, id := range model.AllWidgetIDs() {
		allDisabled.Widgets[id] = config.WidgetPlacement{Enabled: false}
	}

	// When OS status area is unavailable and 0 widgets are enabled, Start opens
	// Preferences so the user has a visible interactive window.
	rt := &fakeRuntime{statusErr: vivaapp.ErrNoStatusArea}
	coord := NewCoordinator(Options{
		LoadConfig:           func() (config.Config, error) { return allDisabled, nil },
		SaveConfig:           func(config.Config) error { return nil },
		DisableSampler:       true,
		DetectSystemLanguage: func() model.Language { return model.LangEN },
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() with ErrNoStatusArea error = %v", err)
	}

	settingsWin := rt.findWindowByTitle(settings.WindowTitle)
	if settingsWin == nil {
		t.Fatal("expected Preferences window fallback when status area unavailable and 0 widgets open")
	}

	// Panel header action: deferred open settings.
	coord.postOpenSettings()
	if rt.drainPosts() != 1 {
		t.Error("postOpenSettings did not defer OpenSettings via Runtime.Post")
	}

	// Closing Preferences when !hasStatusItem and 0 widgets are open MUST quit
	// cleanly instead of leaving an unreachable hidden keeper process alive.
	settingsWin.Close()
	if rt.quitCalled.Load() != 1 {
		t.Fatalf("closing last visible window without status area quit count = %d, want 1", rt.quitCalled.Load())
	}
}

func TestCoordinatorNoStatusAreaKeepsRunningWhenWidgetsOpen(t *testing.T) {
	t.Parallel()

	rt := &fakeRuntime{statusErr: vivaapp.ErrNoStatusArea}
	coord := NewCoordinator(Options{
		LoadConfig:           func() (config.Config, error) { return config.Default(), nil },
		SaveConfig:           func(config.Config) error { return nil },
		DisableSampler:       true,
		DetectSystemLanguage: func() model.Language { return model.LangEN },
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = coord.Shutdown() })

	// Default config has CPU + Memory widgets open, so opening and closing
	// Settings without a status item must NOT quit the application.
	coord.OpenSettings()
	settingsWin := rt.findWindowByTitle(settings.WindowTitle)
	if settingsWin == nil {
		t.Fatal("Preferences window did not open")
	}
	settingsWin.Close()
	if rt.quitCalled.Load() != 0 {
		t.Fatalf("closing Settings with open desktop widgets unexpectedly quit (%d)", rt.quitCalled.Load())
	}
}

func TestCoordinatorConcurrentPublishSnapshotRaceFree(t *testing.T) {
	t.Parallel()

	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		LoadConfig:     func() (config.Config, error) { return config.Default(), nil },
		SaveConfig:     func(config.Config) error { return nil },
		DisableSampler: true,
	})

	// Publish concurrently before Start, across Start, and into Shutdown.
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 3 {
		wg.Go(func() {
			snap := sampleSnapshot(25, 50, 1024, 512)
			for {
				select {
				case <-stop:
					return
				default:
					coord.PublishSnapshot(&snap)
				}
			}
		})
	}

	if err := coord.Start(rt); err != nil {
		close(stop)
		wg.Wait()
		t.Fatalf("Start() error = %v", err)
	}
	rt.drainWakes()
	if err := coord.Shutdown(); err != nil {
		close(stop)
		wg.Wait()
		t.Fatalf("Shutdown() error = %v", err)
	}
	close(stop)
	wg.Wait()
}

// Non-parallel zero-allocation regression gate for the steady-state 1 Hz
// mailbox drain and hidden-keeper Invalidator.Invalidate() + OnWake handoff.
func TestCoordinatorDrainMailboxZeroAllocs(t *testing.T) {
	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		LoadConfig:     func() (config.Config, error) { return config.Default(), nil },
		SaveConfig:     func(config.Config) error { return nil },
		DisableSampler: true,
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = coord.Shutdown() })

	// Open Panel too so we test the hottest full-surface path (Store + Tray +
	// Panel + open CPU/Memory Widgets).
	coord.TogglePanel(vivaapp.StatusAnchor{})

	snap := sampleSnapshot(38, 62, 512_000, 128_000)
	snap.Network.AvailableAdapters[0] = "en0"
	snap.Network.AvailableAdapters[1] = "en5"
	snap.Network.AdapterCount = 2
	snap.Disk.PrimaryMount = "/"
	snap.Disk.VolumeCount = 2
	snap.Disk.Volumes[0] = collector.DiskVolume{Mount: "/", TotalBytes: 500 << 30, UsedBytes: 250 << 30, FreeBytes: 250 << 30, UsedPercent: 50}
	snap.Disk.Volumes[1] = collector.DiskVolume{Mount: "/Volumes/Work", Label: "Work", TotalBytes: 1000 << 30, UsedBytes: 400 << 30, FreeBytes: 600 << 30, UsedPercent: 40}
	// Warm up cached strings, ring buffers, topology lists, and quantized tray icon/tooltip.
	coord.PublishSnapshot(&snap)
	rt.drainWakes()
	coord.PublishSnapshot(&snap)
	rt.drainWakes()

	// Verify steady-state drainMailbox does 0 allocs/op.
	allocsDrain := testing.AllocsPerRun(200, func() {
		coord.mailbox.Publish(&snap)
		coord.drainMailbox()
	})
	if allocsDrain != 0 {
		t.Fatalf("steady-state drainMailbox allocated %.2f allocs/op, want 0", allocsDrain)
	}

	// Verify full coalesced PublishSnapshot -> Wake(keeperInv) -> keeper OnWake
	// (drainMailbox) allocates 0 allocs/op end-to-end without touching Application.Post.
	allocsEndToEnd := testing.AllocsPerRun(200, func() {
		coord.PublishSnapshot(&snap)
		rt.drainWakes()
	})
	if allocsEndToEnd != 0 {
		t.Fatalf("steady-state PublishSnapshot+Wake+OnWake allocated %.2f allocs/op, want 0", allocsEndToEnd)
	}
}

type fakeProcessProvider struct {
	calls atomic.Int32
	ch    chan struct{}
}

func (f *fakeProcessProvider) SampleTopProcesses(ctx context.Context) (platform.TopProcessesSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return platform.TopProcessesSnapshot{}, err
	}
	n := f.calls.Add(1)
	if f.ch != nil {
		select {
		case f.ch <- struct{}{}:
		default:
		}
	}
	return platform.TopProcessesSnapshot{
		Timestamp:   time.Now(),
		CPUReady:    true,
		TopCPUCount: 1,
		TopCPU: [platform.MaxTopProcesses]platform.ProcessInfo{
			{PID: n, Name: "chrome", CPUPercent: 18.4, MemBytes: 2 << 30},
		},
		TopMemCount: 1,
		TopMem: [platform.MaxTopProcesses]platform.ProcessInfo{
			{PID: n, Name: "chrome", CPUPercent: 18.4, MemBytes: 2 << 30},
		},
	}, nil
}

func TestCoordinatorDemandGatedProcessSampling(t *testing.T) {
	t.Parallel()

	proc := &fakeProcessProvider{ch: make(chan struct{}, 8)}
	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		LoadConfig: func() (config.Config, error) { return config.Default(), nil },
		SaveConfig: func(config.Config) error { return nil },
		SamplerConfig: collector.SamplerConfig{
			Host:            staticHostProvider{},
			Process:         proc,
			ProcessInterval: 2 * time.Second,
		},
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = coord.Shutdown() })

	// 1. Panel closed -> ZERO process samples.
	time.Sleep(50 * time.Millisecond)
	if got := proc.calls.Load(); got != 0 {
		t.Fatalf("process calls while panel closed = %d, want 0", got)
	}

	// 2. Open panel on default TabAll -> still ZERO process samples.
	coord.TogglePanel(vivaapp.StatusAnchor{})
	if !coord.Panel().Open() || coord.Panel().Tab() != panel.TabAll {
		t.Fatalf("panel = (open=%v, tab=%v), want (true, All)", coord.Panel().Open(), coord.Panel().Tab())
	}
	time.Sleep(50 * time.Millisecond)
	if got := proc.calls.Load(); got != 0 {
		t.Fatalf("process calls on TabAll = %d, want 0", got)
	}

	// 3. Switch to TabCPU -> immediately triggers process sampling and wakes UI.
	coord.Panel().SetTab(panel.TabCPU)
	select {
	case <-proc.ch:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for immediate process sample on TabCPU")
	}
	// Drain mailbox on UI thread to verify ProcessMailbox -> Panel.ApplyProcesses.
	deadline := time.Now().Add(time.Second)
	for coord.procScratch.Timestamp.IsZero() && time.Now().Before(deadline) {
		rt.drainWakes()
		time.Sleep(5 * time.Millisecond)
	}
	if coord.procScratch.TopCPUCount != 1 || coord.procScratch.TopCPU[0].Name != "chrome" {
		t.Fatalf("drained procScratch = %+v, want chrome entry", coord.procScratch)
	}

	// 4. Switch to TabNet -> disables process sampling and clears stale cached rows.
	coord.Panel().SetTab(panel.TabNet)
	if !coord.procScratch.Timestamp.IsZero() || coord.procScratch.TopCPUCount != 0 {
		t.Fatalf("leaving process tab did not clear stale procScratch: %+v", coord.procScratch)
	}
	afterNetCalls := proc.calls.Load()
	time.Sleep(50 * time.Millisecond)
	if got := proc.calls.Load(); got != afterNetCalls {
		t.Fatalf("process calls increased on TabNet: %d -> %d", afterNetCalls, got)
	}

	// 5. Switch to TabMem -> re-enables and triggers immediately.
	coord.Panel().SetTab(panel.TabMem)
	select {
	case <-proc.ch:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for immediate process sample on TabMem")
	}
	deadline = time.Now().Add(time.Second)
	for coord.procScratch.Timestamp.IsZero() && time.Now().Before(deadline) {
		rt.drainWakes()
		time.Sleep(5 * time.Millisecond)
	}

	// 6. Close panel -> disables process sampling and clears stale rows so reopen never flashes them.
	coord.TogglePanel(vivaapp.StatusAnchor{})
	if coord.Panel().Open() {
		t.Fatal("panel still open after TogglePanel close")
	}
	if !coord.procScratch.Timestamp.IsZero() || coord.procScratch.TopMemCount != 0 {
		t.Fatalf("closing panel did not clear stale procScratch: %+v", coord.procScratch)
	}
	afterCloseCalls := proc.calls.Load()
	time.Sleep(50 * time.Millisecond)
	if got := proc.calls.Load(); got != afterCloseCalls {
		t.Fatalf("process calls increased after closing panel: %d -> %d", afterCloseCalls, got)
	}
}

func TestCoordinatorAppearanceWatchRefreshesOpenWidgets(t *testing.T) {
	t.Parallel()

	preferOpaque := false
	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		LoadConfig:           func() (config.Config, error) { return config.Default(), nil },
		SaveConfig:           func(config.Config) error { return nil },
		DisableSampler:       true,
		PreferOpaqueSurfaces: func() bool { return preferOpaque },
	})

	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if coord.Widgets().SummaryCard().OpaqueFallback() {
		t.Fatal("open summary widget started in OpaqueFallback unexpectedly")
	}

	// Live OS appearance / High Contrast change updates open summary widget in
	// place while preserving corner radius on transparent composited windows.
	preferOpaque = true
	rt.triggerAppearanceChange()
	if !coord.Widgets().SummaryCard().OpaqueFallback() || coord.Widgets().SummaryCard().CornerRadius() != theme.SummaryCardRadius {
		t.Errorf("SummaryCard after appearance change = (OpaqueFallback=%v, CornerRadius=%v), want (true, %v)",
			coord.Widgets().SummaryCard().OpaqueFallback(), coord.Widgets().SummaryCard().CornerRadius(), theme.SummaryCardRadius)
	}

	if err := coord.Shutdown(); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	if got := rt.appearanceWatchStopped.Load(); got != 1 {
		t.Errorf("appearanceWatchStopped = %d, want 1", got)
	}

	// Post-shutdown appearance events are safely ignored.
	preferOpaque = false
	rt.triggerAppearanceChange()
}

func TestCoordinatorLocaleResolutionAndLiveHotSwitching(t *testing.T) {
	t.Parallel()

	t.Run("startup auto-detects ZH across all four surfaces", func(t *testing.T) {
		t.Parallel()

		rt := &fakeRuntime{}
		coord := NewCoordinator(Options{
			LoadConfig:           func() (config.Config, error) { return config.Default(), nil },
			SaveConfig:           func(config.Config) error { return nil },
			DisableSampler:       true,
			DetectSystemLanguage: func() model.Language { return model.LangZH },
		})
		if err := coord.Start(rt); err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		t.Cleanup(func() { _ = coord.Shutdown() })

		if coord.Catalog() != i18n.ZH {
			t.Fatalf("Coordinator.Catalog() = %v, want ZH", coord.Catalog().Code)
		}
		if coord.Tray().Catalog() != i18n.ZH {
			t.Errorf("Tray.Catalog() = %v, want ZH", coord.Tray().Catalog().Code)
		}
		if coord.Panel().Catalog() != i18n.ZH {
			t.Errorf("Panel.Catalog() = %v, want ZH", coord.Panel().Catalog().Code)
		}
		if coord.Widgets().Catalog() != i18n.ZH {
			t.Errorf("Widgets.Catalog() = %v, want ZH", coord.Widgets().Catalog().Code)
		}
		if coord.Settings().Catalog() != i18n.ZH {
			t.Errorf("Settings.Catalog() = %v, want ZH", coord.Settings().Catalog().Code)
		}

		// Initial tray menu and tooltip already reflect ZH at startup.
		menu := rt.statusItems[0].cfg.Menu()
		if len(menu) == 0 || menu[0].Title != i18n.ZH.MenuShowPanel {
			t.Errorf("initial tray menu[0].Title = %q, want %q", menu[0].Title, i18n.ZH.MenuShowPanel)
		}
		if rt.statusItems[0].cfg.Tooltip != coord.Tray().Tooltip() {
			t.Errorf("initial tray tooltip mismatch: %q vs %q", coord.Tray().Tooltip(), rt.statusItems[0].cfg.Tooltip)
		}
		if coord.Widgets().SummaryCard().Catalog() != i18n.ZH {
			t.Errorf("initial SummaryCard.Catalog() = %v, want ZH", coord.Widgets().SummaryCard().Catalog().Code)
		}
	})

	t.Run("live hot-switch EN <-> ZH <-> Auto propagates synchronously and persists", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		initial := config.Default()
		initial.Language = model.LangEN
		if err := config.Save(dir, initial); err != nil {
			t.Fatalf("seed config.Save: %v", err)
		}

		rt := &fakeRuntime{}
		coord := NewCoordinator(Options{
			ConfigDir:            dir,
			DisableSampler:       true,
			DetectSystemLanguage: func() model.Language { return model.LangZH },
		})
		if err := coord.Start(rt); err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		t.Cleanup(func() { _ = coord.Shutdown() })

		// Explicit LangEN overrides ZH system locale at startup.
		if coord.Catalog() != i18n.EN {
			t.Fatalf("startup Catalog() = %v, want EN", coord.Catalog().Code)
		}

		// Open Panel and publish a snapshot so all surfaces have live data.
		coord.TogglePanel(vivaapp.StatusAnchor{})
		snap := collector.Snapshot{
			CPU:    collector.CPUMetrics{TotalPercent: 35},
			Memory: collector.MemoryMetrics{UsedPercent: 52},
		}
		coord.PublishSnapshot(&snap)
		rt.drainWakes()

		statusItem := rt.statusItems[0]
		menuRefreshesBefore := statusItem.menuRefreshes
		tooltipCallsBefore := statusItem.tooltipCalls

		// Hot-switch to ZH via Settings change without restarting.
		edited := coord.Config()
		edited.Language = model.LangZH
		coord.onSettingsChange(edited)

		if coord.Catalog() != i18n.ZH ||
			coord.Tray().Catalog() != i18n.ZH ||
			coord.Panel().Catalog() != i18n.ZH ||
			coord.Widgets().Catalog() != i18n.ZH ||
			coord.Settings().Catalog() != i18n.ZH {
			t.Fatal("hot-switch to ZH did not propagate across all 4 surfaces")
		}
		if statusItem.menuRefreshes <= menuRefreshesBefore {
			t.Errorf("tray RefreshMenu not called on language hot-switch (before=%d after=%d)", menuRefreshesBefore, statusItem.menuRefreshes)
		}
		if statusItem.tooltipCalls <= tooltipCallsBefore {
			t.Errorf("tray SetTooltip not called on language hot-switch (before=%d after=%d)", tooltipCallsBefore, statusItem.tooltipCalls)
		}
		if got := coord.Widgets().SummaryCard().Catalog(); got != i18n.ZH {
			t.Errorf("SummaryCard.Catalog() after ZH switch = %v, want ZH", got.Code)
		}

		// Verify persisted config.json contains "zh-CN".
		if err := coord.FlushConfig(t.Context()); err != nil {
			t.Fatalf("FlushConfig() error = %v", err)
		}
		persisted, err := config.Load(dir)
		if err != nil {
			t.Fatalf("config.Load() error = %v", err)
		}
		if persisted.Language != model.LangZH {
			t.Fatalf("persisted.Language = %v, want LangZH", persisted.Language)
		}

		// Hot-switch back to EN, then to Auto (resolves to ZH via injected detector).
		edited = coord.Config()
		edited.Language = model.LangEN
		coord.onSettingsChange(edited)
		if coord.Catalog() != i18n.EN || coord.Tray().Catalog() != i18n.EN || coord.Panel().Catalog() != i18n.EN {
			t.Fatal("hot-switch back to EN did not propagate")
		}

		edited = coord.Config()
		edited.Language = model.LangAuto
		coord.onSettingsChange(edited)
		if coord.Catalog() != i18n.ZH || coord.Settings().Catalog() != i18n.ZH || coord.Widgets().Catalog() != i18n.ZH {
			t.Fatal("hot-switch to LangAuto did not resolve to detected ZH system language")
		}
	})
}

func TestCoordinatorNetUnitNICLockAndPrimaryVolumeLiveWiring(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	initial := config.Default()
	initial.TrayStyle = model.StyleTextNet
	initial.NetUnit = model.NetUnitBits
	initial.PinnedNIC = "en5"
	initial.PrimaryVolume = "/Volumes/Work"
	initial.Widgets[model.WidgetNetwork] = config.WidgetPlacement{Enabled: true}
	initial.Widgets[model.WidgetDisk] = config.WidgetPlacement{Enabled: true}
	if err := config.Save(dir, initial); err != nil {
		t.Fatalf("seed config.Save: %v", err)
	}

	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		ConfigDir:            dir,
		DisableSampler:       true,
		DetectSystemLanguage: func() model.Language { return model.LangEN },
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = coord.Shutdown() })

	// 1. Startup applies initial NetUnit and PinnedNIC across Tray, Panel, and Widgets.
	if coord.Tray().NetUnit() != model.NetUnitBits {
		t.Errorf("startup Tray.NetUnit() = %v, want NetUnitBits", coord.Tray().NetUnit())
	}
	if coord.Panel().NetUnit() != model.NetUnitBits || coord.Panel().PinnedNIC() != "en5" {
		t.Errorf("startup Panel = (unit=%v, nic=%q), want (bits, en5)", coord.Panel().NetUnit(), coord.Panel().PinnedNIC())
	}
	if coord.Widgets().NetUnit() != model.NetUnitBits {
		t.Errorf("startup Widgets.NetUnit() = %v, want NetUnitBits", coord.Widgets().NetUnit())
	}

	// Publish snapshot with multi-volume disk & multi-adapter network.
	coord.TogglePanel(vivaapp.StatusAnchor{})
	snap := sampleSnapshot(32, 55, 12_500_000, 1_500_000)
	snap.Network.UploadBytesPerSec = 1_500_000
	snap.Network.DownloadBytesPerSec = 12_500_000
	snap.Network.AvailableAdapters[0] = "en0"
	snap.Network.AvailableAdapters[1] = "en5"
	snap.Network.AdapterCount = 2
	snap.Disk.PrimaryMount = "/Volumes/Work"
	snap.Disk.VolumeCount = 2
	snap.Disk.Volumes[0] = collector.DiskVolume{Mount: "/", TotalBytes: 500 << 30}
	snap.Disk.Volumes[1] = collector.DiskVolume{Mount: "/Volumes/Work", Label: "Work", TotalBytes: 1000 << 30}
	coord.PublishSnapshot(&snap)
	rt.drainWakes()

	if coord.Widgets().SummaryCard().NetDownText() != "↓ 100Mbps" {
		t.Errorf("SummaryCard.NetDownText() = %q, want ↓ 100Mbps", coord.Widgets().SummaryCard().NetDownText())
	}

	// 2. Live switch bps -> B/s from Panel inline control propagates everywhere and persists.
	coord.onPanelSelectNetUnit(model.NetUnitBytes)
	if coord.Config().NetUnit != model.NetUnitBytes ||
		coord.Tray().NetUnit() != model.NetUnitBytes ||
		coord.Panel().NetUnit() != model.NetUnitBytes ||
		coord.Widgets().NetUnit() != model.NetUnitBytes ||
		coord.Settings().Config().NetUnit != model.NetUnitBytes {
		t.Fatal("onPanelSelectNetUnit(bytes) did not synchronize all surfaces")
	}

	// 3. Switch NIC back to Auto ("") and pin "/" from Panel inline controls.
	coord.onPanelSelectNIC("")
	coord.onPanelSelectPrimaryVolume("/")
	if coord.Config().PinnedNIC != "" || coord.Panel().PinnedNIC() != "" || coord.Settings().Config().PinnedNIC != "" {
		t.Fatalf("onPanelSelectNIC(\"\") did not clear pinned NIC: cfg=%q panel=%q settings=%q",
			coord.Config().PinnedNIC, coord.Panel().PinnedNIC(), coord.Settings().Config().PinnedNIC)
	}
	if coord.Config().PrimaryVolume != "/" || coord.Settings().Config().PrimaryVolume != "/" {
		t.Fatalf("onPanelSelectPrimaryVolume(\"/\") did not update volume: cfg=%q settings=%q",
			coord.Config().PrimaryVolume, coord.Settings().Config().PrimaryVolume)
	}

	// 4. Settings change back to bps + pinned NIC "en0" + "/Volumes/Work" propagates everywhere.
	edited := coord.Config()
	edited.NetUnit = model.NetUnitBits
	edited.PinnedNIC = "en0"
	edited.PrimaryVolume = "/Volumes/Work"
	coord.onSettingsChange(edited)
	if coord.Tray().NetUnit() != model.NetUnitBits ||
		coord.Panel().NetUnit() != model.NetUnitBits ||
		coord.Widgets().NetUnit() != model.NetUnitBits ||
		coord.Panel().PinnedNIC() != "en0" {
		t.Fatal("onSettingsChange did not propagate NetUnit/PinnedNIC")
	}

	if err := coord.FlushConfig(t.Context()); err != nil {
		t.Fatalf("FlushConfig() error = %v", err)
	}
	persisted, err := config.Load(dir)
	if err != nil {
		t.Fatalf("config.Load() error = %v", err)
	}
	if persisted.NetUnit != model.NetUnitBits || persisted.PinnedNIC != "en0" || persisted.PrimaryVolume != "/Volumes/Work" {
		t.Fatalf("persisted config = (%v, %q, %q), want (bits, en0, /Volumes/Work)",
			persisted.NetUnit, persisted.PinnedNIC, persisted.PrimaryVolume)
	}
}

type fakeCoordinatorGPUReader struct {
	mu       sync.Mutex
	adapters []platform.GPUAdapterStatus
	closes   atomic.Int32
}

func (f *fakeCoordinatorGPUReader) Sample(ctx context.Context) ([]platform.GPUAdapterStatus, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.adapters, nil
}

func (f *fakeCoordinatorGPUReader) Close() error {
	f.closes.Add(1)
	return nil
}

func TestCoordinatorGPUWidgetAdapterLockDemandGatingAndClose(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	initial := config.Default()
	initial.PinnedGPU = "0x000000000000beef"
	initial.Widgets[model.WidgetGPU] = config.WidgetPlacement{Enabled: false}
	if err := config.Save(dir, initial); err != nil {
		t.Fatalf("seed config.Save: %v", err)
	}

	gpuReader := &fakeCoordinatorGPUReader{
		adapters: []platform.GPUAdapterStatus{
			{ID: "0x0000000000012345", Name: "NVIDIA GeForce RTX 4070", UtilPercent: 52, VRAMUsedBytes: 4 << 30, VRAMTotalBytes: 12 << 30, IsDiscrete: true, Valid: true},
			{ID: "0x000000000000beef", Name: "Intel UHD Graphics 770", UtilPercent: 11, VRAMUsedBytes: 64 << 20, VRAMTotalBytes: 128 << 20, IsDiscrete: false, Valid: true},
		},
	}
	gpuProbe := collector.NewGPUProbeWithDemandGating(gpuReader, true)

	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		ConfigDir:            dir,
		DisableSampler:       false,
		DetectSystemLanguage: func() model.Language { return model.LangEN },
		SamplerConfig: collector.SamplerConfig{
			Interval: 10 * time.Second,
			GPU:      gpuProbe,
		},
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	// Seeded config has WidgetGPU disabled and panel/settings closed -> demand-gated inactive.
	if coord.Widgets().IsGPUVisible() {
		t.Fatal("IsGPUVisible() should be false when WidgetGPU is disabled")
	}
	if gpuProbe.Active() {
		t.Fatal("GPUProbe.Active() = true on startup with panel/settings/WidgetGPU closed, want false")
	}
	if coord.Panel().PinnedGPU() != "0x000000000000beef" || gpuProbe.PinnedGPU() != "0x000000000000beef" {
		t.Fatalf("startup PinnedGPU = (panel=%q, probe=%q), want 0x000000000000beef", coord.Panel().PinnedGPU(), gpuProbe.PinnedGPU())
	}

	// Opening panel activates GPU sampling; closing panel deactivates it.
	coord.TogglePanel(vivaapp.StatusAnchor{})
	if !gpuProbe.Active() {
		t.Fatal("GPUProbe.Active() = false while panel is open, want true")
	}
	coord.Panel().SetTab(panel.TabGPU)
	if coord.Panel().Tab() != panel.TabGPU {
		t.Fatalf("Panel.Tab() = %v, want TabGPU", coord.Panel().Tab())
	}

	// Publish GPU snapshot and verify MetricsStore.GPUHistory & Panel/Widget sync.
	snap := sampleSnapshot(25, 45, 500_000, 100_000)
	snap.GPU = collector.GPUMetrics{
		Adapters: [collector.MaxGPUs]collector.GPUAdapterMetrics{
			{ID: "0x0000000000012345", Name: "NVIDIA GeForce RTX 4070", UtilPercent: 52, VRAMUsedBytes: 4 << 30, VRAMTotalBytes: 12 << 30, IsDiscrete: true, Valid: true},
			{ID: "0x000000000000beef", Name: "Intel UHD Graphics 770", UtilPercent: 11, VRAMUsedBytes: 64 << 20, VRAMTotalBytes: 128 << 20, IsDiscrete: false, Valid: true},
		},
		Count:       2,
		ActiveIndex: 0,
		Available:   true,
	}
	coord.PublishSnapshot(&snap)
	rt.drainWakes()
	if v, ok := coord.Store().GPUHistory().Latest(); !ok || v != 52 {
		t.Fatalf("Store.GPUHistory().Latest() = (%v, %v), want (52, true)", v, ok)
	}

	// Select GPU from Panel -> updates Config, Panel, Probe, Settings, and persists.
	coord.onPanelSelectGPU("0x0000000000012345")
	if coord.Config().PinnedGPU != "0x0000000000012345" ||
		coord.Panel().PinnedGPU() != "0x0000000000012345" ||
		gpuProbe.PinnedGPU() != "0x0000000000012345" ||
		coord.Settings().Config().PinnedGPU != "0x0000000000012345" {
		t.Fatal("onPanelSelectGPU did not synchronize Config, Panel, Probe, and Settings")
	}

	// Close panel -> GPU sampling returns to inactive (WidgetGPU still disabled).
	coord.TogglePanel(vivaapp.StatusAnchor{})
	if gpuProbe.Active() {
		t.Fatal("GPUProbe.Active() = true after closing panel with WidgetGPU disabled, want false")
	}

	// Enable WidgetGPU and reset PinnedGPU to Auto via Settings.
	edited := coord.Config()
	edited.PinnedGPU = ""
	edited.Widgets[model.WidgetGPU] = config.WidgetPlacement{Enabled: true}
	coord.onSettingsChange(edited)
	rt.drainPosts()
	if !coord.Widgets().IsGPUVisible() {
		t.Fatal("IsGPUVisible() = false after enabling WidgetGPU in Settings")
	}
	if !gpuProbe.Active() {
		t.Fatal("GPUProbe.Active() = false while GPU metric is visible in summary widget, want true")
	}
	if coord.Panel().PinnedGPU() != "" || gpuProbe.PinnedGPU() != "" {
		t.Fatal("PinnedGPU reset to Auto did not propagate to Panel and Probe")
	}
	if coord.Widgets().SummaryCard().GPUPercentText() != "52%" {
		t.Errorf("hydrated SummaryCard.GPUPercentText() = %q, want 52%%", coord.Widgets().SummaryCard().GPUPercentText())
	}

	if err := coord.FlushConfig(t.Context()); err != nil {
		t.Fatalf("FlushConfig() error = %v", err)
	}
	persisted, err := config.Load(dir)
	if err != nil {
		t.Fatalf("config.Load() error = %v", err)
	}
	if persisted.PinnedGPU != "" || !persisted.Widgets[model.WidgetGPU].Enabled {
		t.Fatalf("persisted GPU config = (pinned=%q, widget=%v), want (\"\", true)",
			persisted.PinnedGPU, persisted.Widgets[model.WidgetGPU].Enabled)
	}

	// Master WidgetVisible=false while WidgetGPU remains Enabled=true (with
	// panel and settings closed) must turn IsGPUVisible() and gpuProbe.Active() false.
	hideWidget := coord.Config()
	hideWidget.WidgetVisible = false
	coord.onSettingsChange(hideWidget)
	rt.drainPosts()
	if coord.Widgets().IsOpen() || coord.Widgets().IsGPUVisible() {
		t.Fatalf("after WidgetVisible=false: open=%v gpuVisible=%v, want false/false",
			coord.Widgets().IsOpen(), coord.Widgets().IsGPUVisible())
	}
	if gpuProbe.Active() {
		t.Fatal("GPUProbe.Active() = true when WidgetVisible=false (with WidgetGPU enabled and panel/settings closed), want false")
	}

	// Re-showing the summary widget with fresh snapshot in store must prime frame 1
	// and re-enable GPU sampling.
	freshSnap := snap
	freshSnap.CPU.TotalPercent = 87
	coord.PublishSnapshot(&freshSnap)
	rt.drainWakes()

	showWidget := coord.Config()
	showWidget.WidgetVisible = true
	coord.onSettingsChange(showWidget)
	rt.drainPosts()
	if !coord.Widgets().IsOpen() || !coord.Widgets().IsGPUVisible() {
		t.Fatalf("after WidgetVisible=true: open=%v gpuVisible=%v, want true/true",
			coord.Widgets().IsOpen(), coord.Widgets().IsGPUVisible())
	}
	if !gpuProbe.Active() {
		t.Fatal("GPUProbe.Active() = false after WidgetVisible=true with WidgetGPU enabled, want true")
	}
	if got := coord.Widgets().SummaryCard().CPUPercentText(); got != "87%" {
		t.Errorf("reopened SummaryCard.CPUPercentText() = %q, want 87%% primed before open", got)
	}

	// Shutdown must cleanly close Sampler and release GPUReader exactly once.
	if err := coord.Shutdown(); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}
	if got := gpuReader.closes.Load(); got != 1 {
		t.Fatalf("GPUReader.Close() count after Shutdown = %d, want 1", got)
	}
}

type gpuFilterFakeProcessProvider struct {
	mu        sync.Mutex
	filterIDs []string
	samples   atomic.Int32
	sampledCh chan struct{}
}

func (f *gpuFilterFakeProcessProvider) SampleTopProcesses(ctx context.Context) (platform.TopProcessesSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return platform.TopProcessesSnapshot{}, err
	}
	f.samples.Add(1)
	select {
	case f.sampledCh <- struct{}{}:
	default:
	}
	return platform.TopProcessesSnapshot{
		Timestamp:    time.Now(),
		CPUReady:     true,
		GPUSupported: true,
		TopGPUCount:  1,
		TopGPU: [platform.MaxTopProcesses]platform.ProcessInfo{
			{PID: 42, Name: "game.exe", VRAMBytes: 2 << 30},
		},
	}, nil
}

func (f *gpuFilterFakeProcessProvider) SetGPUAdapterID(id string) {
	f.mu.Lock()
	f.filterIDs = append(f.filterIDs, id)
	f.mu.Unlock()
}

func TestCoordinator_OnSelectGPUTriggersProcessSampleOnTabGPU(t *testing.T) {
	t.Parallel()

	gpuReader := &fakeCoordinatorGPUReader{
		adapters: []platform.GPUAdapterStatus{
			{ID: "0x0000000000012345", Name: "RTX 4070", UtilPercent: 40, VRAMTotalBytes: 12 << 30, IsDiscrete: true, Valid: true},
			{ID: "0x000000000000beef", Name: "Intel UHD", UtilPercent: 5, VRAMTotalBytes: 128 << 20, IsDiscrete: false, Valid: true},
		},
	}
	proc := &gpuFilterFakeProcessProvider{sampledCh: make(chan struct{}, 8)}

	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		LoadConfig:           func() (config.Config, error) { return config.Default(), nil },
		SaveConfig:           func(config.Config) error { return nil },
		DisableSampler:       false,
		DetectSystemLanguage: func() model.Language { return model.LangEN },
		SamplerConfig: collector.SamplerConfig{
			Interval:        10 * time.Second,
			ProcessInterval: 10 * time.Second,
			GPU:             collector.NewGPUProbeWithDemandGating(gpuReader, false),
			Process:         proc,
		},
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	defer func() { _ = coord.Shutdown() }()

	coord.TogglePanel(vivaapp.StatusAnchor{})
	coord.Panel().SetTab(panel.TabGPU)
	// Enable process sampling directly (on macOS TabGPU.NeedsProcesses() is false,
	// whereas on Windows it is true) to verify onPanelSelectGPU triggers a fresh
	// VRAM process scan promptly when process sampling is active on TabGPU.
	coord.Sampler().SetProcessSampling(true)
	before := proc.samples.Load()

	coord.onPanelSelectGPU("0x000000000000beef")

	deadline := time.After(2 * time.Second)
	for proc.samples.Load() <= before {
		select {
		case <-proc.sampledCh:
		case <-deadline:
			t.Fatalf("onPanelSelectGPU did not trigger immediate process sample (samples stayed at %d)", before)
		}
	}

	proc.mu.Lock()
	lastFilter := ""
	if len(proc.filterIDs) > 0 {
		lastFilter = proc.filterIDs[len(proc.filterIDs)-1]
	}
	proc.mu.Unlock()
	if lastFilter != "0x000000000000beef" {
		t.Fatalf("last GPU process filter ID = %q, want 0x000000000000beef", lastFilter)
	}
}

func TestCoordinator_SettingsCallbacksDeferWidgetWindowOpsOutOfPaint(t *testing.T) {
	t.Parallel()

	initial := config.Default()
	initial.Widgets[model.WidgetNetwork] = config.WidgetPlacement{Enabled: false}
	initial.Widgets[model.WidgetDisk] = config.WidgetPlacement{Enabled: false}
	initial.Widgets[model.WidgetGPU] = config.WidgetPlacement{Enabled: false}

	desktop := newFakeDesktopPlatform()
	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		LoadConfig:           func() (config.Config, error) { return initial.Clone(), nil },
		SaveConfig:           func(config.Config) error { return nil },
		Platform:             desktop,
		PositionDebounce:     -1,
		DisableSampler:       true,
		DetectSystemLanguage: func() model.Language { return model.LangEN },
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = coord.Shutdown() })

	// Bind platform handle on initial startup summary widget.
	summaryWin := rt.findWindowByTitle(widget.TitleSummary)
	if summaryWin == nil {
		t.Fatal("startup summary widget missing")
	}
	summaryWin.triggerWake()

	// Open a real headless Viva session bound to coord.Settings().WindowConfig(...)
	// so every ClickLabel runs inside Viva's real Page.View paint/click pass.
	var (
		inClickPass      bool
		violations       []string
		deactivateCalls  int
		openPageCalls    int
		closeWindowCalls int
		clickThroughOps  int
	)

	recordViolation := func(msg string) {
		violations = append(violations, msg)
		t.Error(msg)
	}

	inv := new(vivaapp.Invalidator)
	settingsCfg := coord.Settings().WindowConfig(inv, nil, nil)
	prevDeactivate := settingsCfg.OnDeactivate
	settingsCfg.OnDeactivate = func() gfx.EventResult {
		deactivateCalls++
		if prevDeactivate != nil {
			return prevDeactivate()
		}
		return gfx.EventResult{Repaint: true}
	}
	session, err := headless.Open(settingsCfg, nil, headless.Options{Strict: true})
	if err != nil {
		t.Fatalf("headless.Open(settings): %v", err)
	}
	t.Cleanup(session.Close)

	fireDeactivate := func() {
		if err := session.Driver().DeactivateWindow(); err != nil {
			t.Errorf("DeactivateWindow failed: %v", err)
		}
	}

	rt.mu.Lock()
	rt.onOpenPageWindow = func(cfg vivaapp.Config) {
		if inClickPass {
			recordViolation("OpenPageWindow invoked synchronously during Page.View click pass for " + cfg.Title)
			return
		}
		openPageCalls++
		fireDeactivate()
	}
	rt.onCloseWindow = func(cfg vivaapp.Config) {
		if inClickPass {
			recordViolation("Window.Close invoked synchronously during Page.View click pass for " + cfg.Title)
			return
		}
		closeWindowCalls++
		fireDeactivate()
	}
	rt.mu.Unlock()

	desktop.mu.Lock()
	desktop.onSetClickThrough = func(_ platform.WindowHandle, _ bool) {
		if inClickPass {
			recordViolation("Platform.SetClickThrough invoked synchronously during Page.View click pass")
			return
		}
		clickThroughOps++
		fireDeactivate()
	}
	desktop.mu.Unlock()

	clickAndDrain := func(label string) int {
		t.Helper()
		inClickPass = true
		clickErr := session.ClickLabel(label)
		inClickPass = false
		if clickErr != nil {
			t.Fatalf("ClickLabel(%q) failed: %v", label, clickErr)
		}
		return rt.drainPosts()
	}

	// 1. Toggle Network, Disk, and GPU ON from Settings.
	for _, label := range []string{"Network", "Disk", "GPU"} {
		posts := clickAndDrain(label)
		if posts != 1 {
			t.Fatalf("ClickLabel(%q) drained %d posts, want 1", label, posts)
		}
		if !coord.Widgets().IsOpen() {
			t.Fatalf("summary widget closed unexpectedly after enabling %s", label)
		}
		if w := rt.findWindowByTitle(widget.TitleSummary); w != nil {
			w.triggerWake()
		}
	}
	if !coord.Widgets().IsGPUVisible() {
		t.Fatal("IsGPUVisible() = false after enabling GPU in Settings")
	}

	// 2. Toggle CPU OFF and back ON.
	if posts := clickAndDrain("CPU"); posts != 1 {
		t.Fatalf("ClickLabel(CPU off) drained %d posts, want 1", posts)
	}
	if coord.Widgets().SummaryCard().Metrics().CPU {
		t.Fatal("CPU metric still enabled after toggling OFF in Settings")
	}
	if posts := clickAndDrain("CPU"); posts != 1 {
		t.Fatalf("ClickLabel(CPU on) drained %d posts, want 1", posts)
	}
	if !coord.Widgets().SummaryCard().Metrics().CPU {
		t.Fatal("CPU metric did not re-enable in Settings")
	}
	summaryWin = rt.findWindowByTitle(widget.TitleSummary)
	if summaryWin == nil {
		t.Fatal("reopened summary window not found")
	}
	summaryWin.triggerWake()

	// 3. Toggle Lock Desktop Widget (Click-Through) ON via Settings.
	if posts := clickAndDrain("Lock Desktop Widget (Click-Through)"); posts != 1 {
		t.Fatalf("ClickLabel(Lock) drained %d posts, want 1", posts)
	}
	if !coord.Widgets().Locked() {
		t.Fatal("Widgets().Locked() = false after deferred Settings lock toggle")
	}
	if clickThroughOps == 0 {
		t.Fatal("expected deferred Platform.SetClickThrough calls after lock toggle")
	}

	// 4. Drag summary widget to create a saved position, then click Reset Position.
	summaryWin.triggerFrameChange(gfx.Rect{X: 380, Y: 210, Width: theme.SummaryCardWidth, Height: 174})
	if err := session.Frame(); err != nil {
		t.Fatalf("session.Frame() before reset: %v", err)
	}
	opensBeforeReset := rt.countWindowsByTitle(widget.TitleSummary)
	if posts := clickAndDrain("Reset Position"); posts != 1 {
		t.Fatalf("ClickLabel(Reset Position) drained %d posts, want 1", posts)
	}
	if got := rt.countWindowsByTitle(widget.TitleSummary); got != opensBeforeReset+1 {
		t.Fatalf("summary reopen count after Reset Position = %d, want +1", got-opensBeforeReset)
	}
	if p := coord.Config().WidgetPosition; p.HasPosition || p.X != 0 || p.Y != 0 {
		t.Fatalf("summary saved position after Reset Position = %+v, want cleared", p)
	}

	if len(violations) != 0 {
		t.Fatalf("recorded %d synchronous widget ops during click pass: %v", len(violations), violations)
	}
	if openPageCalls == 0 || closeWindowCalls == 0 || deactivateCalls == 0 {
		t.Fatalf("expected exercised ops (open=%d close=%d deactivate=%d), all > 0",
			openPageCalls, closeWindowCalls, deactivateCalls)
	}
}

func TestCoordinator_CoalescedSyncAndResetExecutesBoth(t *testing.T) {
	t.Parallel()

	initial := config.Default()
	// Both CPU and Memory open at default placement (hasExplicitPos == false)
	// so SyncConfig alone would NOT reopen Memory, whereas ResetPositions MUST.
	initial.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: true, HasPosition: false}
	initial.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: true, HasPosition: false}
	initial.Widgets[model.WidgetNetwork] = config.WidgetPlacement{Enabled: false}

	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		LoadConfig:           func() (config.Config, error) { return initial, nil },
		SaveConfig:           func(config.Config) error { return nil },
		DisableSampler:       true,
		DetectSystemLanguage: func() model.Language { return model.LangEN },
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = coord.Shutdown() })

	firstSummary := rt.findWindowByTitle(widget.TitleSummary)
	if firstSummary == nil {
		t.Fatal("startup summary widget missing")
	}
	opensBefore := rt.countWindowsByTitle(widget.TitleSummary)

	// Coalesce a SyncConfig (lock only, no geometry change -> SyncConfig alone
	// does NOT reopen) AND ResetPositions (which MUST reopen) in the same UI turn.
	edited := coord.Config()
	edited.WidgetsLocked = true
	coord.onSettingsChange(edited)
	coord.onSettingsResetWidgetPositions()

	if posts := rt.drainPosts(); posts != 1 {
		t.Fatalf("coalesced sync+reset drained %d posts, want 1", posts)
	}

	// SyncConfig must have applied (lock) AND ResetPositions must NOT have been dropped.
	if !coord.Widgets().Locked() {
		t.Fatal("SyncConfig did not apply WidgetsLocked=true")
	}
	if !firstSummary.Closed() {
		t.Fatal("ResetPositions was dropped: summary widget was not closed and reopened")
	}
	if got := rt.countWindowsByTitle(widget.TitleSummary); got != opensBefore+1 {
		t.Fatalf("summary widget open count = %d, want %d (+1 from ResetPositions)", got, opensBefore+1)
	}
}

func TestResolveDarkModeAndNativeAppearanceFor(t *testing.T) {
	t.Parallel()

	darkCases := []struct {
		mode model.ThemeMode
		sys  vivaapp.Appearance
		want bool
	}{
		{model.ThemeAuto, vivaapp.AppearanceUnknown, true},
		{model.ThemeAuto, vivaapp.AppearanceDark, true},
		{model.ThemeAuto, vivaapp.AppearanceLight, false},
		{model.ThemeDark, vivaapp.AppearanceLight, true},
		{model.ThemeDark, vivaapp.AppearanceDark, true},
		{model.ThemeLight, vivaapp.AppearanceDark, false},
		{model.ThemeLight, vivaapp.AppearanceUnknown, false},
	}
	for _, tc := range darkCases {
		if got := resolveDarkMode(tc.mode, tc.sys); got != tc.want {
			t.Errorf("resolveDarkMode(%v, %v) = %v, want %v", tc.mode, tc.sys, got, tc.want)
		}
	}

	nativeCases := []struct {
		mode model.ThemeMode
		want vivaapp.Appearance
	}{
		{model.ThemeAuto, vivaapp.AppearanceUnknown},
		{model.ThemeDark, vivaapp.AppearanceDark},
		{model.ThemeLight, vivaapp.AppearanceLight},
		{0, vivaapp.AppearanceUnknown},
	}
	for _, tc := range nativeCases {
		if got := nativeAppearanceFor(tc.mode); got != tc.want {
			t.Errorf("nativeAppearanceFor(%v) = %v, want %v", tc.mode, got, tc.want)
		}
	}
}

func TestCoordinator_ThemeStartupLiveAppearanceAndSettingsDeferral(t *testing.T) {
	t.Parallel()

	t.Run("startup Auto follows Light system before widgets open and updates live", func(t *testing.T) {
		t.Parallel()

		initial := config.Default()
		initial.Theme = model.ThemeAuto
		rt := &fakeRuntime{systemAppearance: vivaapp.AppearanceLight}
		var cpuDarkAtOpen bool

		coord := NewCoordinator(Options{
			LoadConfig:           func() (config.Config, error) { return initial, nil },
			SaveConfig:           func(config.Config) error { return nil },
			DisableSampler:       true,
			DetectSystemLanguage: func() model.Language { return model.LangEN },
		})
		rt.onOpenPageWindow = func(cfg vivaapp.Config) {
			if cfg.Title == widget.TitleSummary {
				// Summary widget must already have light palette before initial window opens.
				cpuDarkAtOpen = coord.Widgets().Dark()
			}
		}

		if err := coord.Start(rt); err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		t.Cleanup(func() { _ = coord.Shutdown() })

		if cpuDarkAtOpen {
			t.Fatal("CPU widget opened in dark mode when startup Auto + Light system should open light")
		}
		if coord.Panel().Dark() || coord.Settings().Dark() || coord.Widgets().Dark() {
			t.Fatalf("surfaces dark = (panel=%v settings=%v widgets=%v), want all false",
				coord.Panel().Dark(), coord.Settings().Dark(), coord.Widgets().Dark())
		}
		if got := rt.recordedNativeAppearances(); !slices.Equal(got, []vivaapp.Appearance{vivaapp.AppearanceUnknown}) {
			t.Fatalf("startup Auto native appearances = %v, want [AppearanceUnknown]", got)
		}
		if events := rt.recordedAppearanceEvents(); !slices.Equal(events, []string{"set_native", "watch"}) {
			t.Fatalf("startup appearance call order = %v, want [set_native watch] (pin before KVO watch)", events)
		}

		// Open panel and flip OS appearance to Dark -> all surfaces switch to dark live
		// WITHOUT making a redundant SetNativeAppearance call inside the observer.
		coord.TogglePanel(vivaapp.StatusAnchor{})
		rt.setSystemAppearance(vivaapp.AppearanceDark)
		rt.triggerAppearanceChange()
		if !coord.Panel().Dark() || !coord.Settings().Dark() || !coord.Widgets().Dark() {
			t.Fatalf("after OS switch to Dark: surfaces dark = (panel=%v settings=%v widgets=%v), want all true",
				coord.Panel().Dark(), coord.Settings().Dark(), coord.Widgets().Dark())
		}
		if got := rt.recordedNativeAppearances(); !slices.Equal(got, []vivaapp.Appearance{vivaapp.AppearanceUnknown}) {
			t.Fatalf("WatchSystemAppearance in ThemeAuto made redundant SetNativeAppearance call: %v", got)
		}

		// Flip OS appearance back to Light -> all surfaces follow back to light, still no extra SetNativeAppearance.
		rt.setSystemAppearance(vivaapp.AppearanceLight)
		rt.triggerAppearanceChange()
		if coord.Panel().Dark() || coord.Settings().Dark() || coord.Widgets().Dark() {
			t.Fatalf("after OS switch to Light: surfaces dark = (panel=%v settings=%v widgets=%v), want all false",
				coord.Panel().Dark(), coord.Settings().Dark(), coord.Widgets().Dark())
		}
		if got := rt.recordedNativeAppearances(); !slices.Equal(got, []vivaapp.Appearance{vivaapp.AppearanceUnknown}) {
			t.Fatalf("second WatchSystemAppearance in ThemeAuto made redundant SetNativeAppearance call: %v", got)
		}
	})

	t.Run("startup pinned Dark and Light ignore live system appearance transitions", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name       string
			mode       model.ThemeMode
			initSys    vivaapp.Appearance
			flipSys    vivaapp.Appearance
			wantDark   bool
			wantNative vivaapp.Appearance
		}{
			{
				name:       "pinned Dark ignores Light system",
				mode:       model.ThemeDark,
				initSys:    vivaapp.AppearanceLight,
				flipSys:    vivaapp.AppearanceDark,
				wantDark:   true,
				wantNative: vivaapp.AppearanceDark,
			},
			{
				name:       "pinned Light ignores Dark system",
				mode:       model.ThemeLight,
				initSys:    vivaapp.AppearanceDark,
				flipSys:    vivaapp.AppearanceLight,
				wantDark:   false,
				wantNative: vivaapp.AppearanceLight,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				initial := config.Default()
				initial.Theme = tc.mode
				rt := &fakeRuntime{systemAppearance: tc.initSys}
				coord := NewCoordinator(Options{
					LoadConfig:           func() (config.Config, error) { return initial, nil },
					SaveConfig:           func(config.Config) error { return nil },
					DisableSampler:       true,
					DetectSystemLanguage: func() model.Language { return model.LangEN },
				})
				if err := coord.Start(rt); err != nil {
					t.Fatalf("Start() error = %v", err)
				}
				t.Cleanup(func() { _ = coord.Shutdown() })

				if coord.Panel().Dark() != tc.wantDark || coord.Settings().Dark() != tc.wantDark || coord.Widgets().Dark() != tc.wantDark {
					t.Fatalf("startup surfaces dark = (%v,%v,%v), want %v",
						coord.Panel().Dark(), coord.Settings().Dark(), coord.Widgets().Dark(), tc.wantDark)
				}
				if got := rt.recordedNativeAppearances(); !slices.Equal(got, []vivaapp.Appearance{tc.wantNative}) {
					t.Fatalf("startup native appearances = %v, want [%v]", got, tc.wantNative)
				}

				rt.setSystemAppearance(tc.flipSys)
				rt.triggerAppearanceChange()
				if coord.Panel().Dark() != tc.wantDark || coord.Settings().Dark() != tc.wantDark || coord.Widgets().Dark() != tc.wantDark {
					t.Fatalf("after OS flip: surfaces dark = (%v,%v,%v), want pinned %v",
						coord.Panel().Dark(), coord.Settings().Dark(), coord.Widgets().Dark(), tc.wantDark)
				}
				if got := rt.recordedNativeAppearances(); len(got) != 1 {
					t.Fatalf("pinned mode should not re-call SetNativeAppearance on OS flip: got %v", got)
				}
			})
		}
	})

	t.Run("Settings OnChange updates surfaces immediately and defers SetNativeAppearance via Post", func(t *testing.T) {
		t.Parallel()

		initial := config.Default()
		initial.Theme = model.ThemeDark
		rt := &fakeRuntime{systemAppearance: vivaapp.AppearanceLight}
		coord := NewCoordinator(Options{
			LoadConfig:           func() (config.Config, error) { return initial, nil },
			SaveConfig:           func(config.Config) error { return nil },
			DisableSampler:       true,
			DetectSystemLanguage: func() model.Language { return model.LangEN },
		})
		if err := coord.Start(rt); err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		t.Cleanup(func() { _ = coord.Shutdown() })

		// Startup recorded AppearanceDark synchronously.
		if got := rt.recordedNativeAppearances(); !slices.Equal(got, []vivaapp.Appearance{vivaapp.AppearanceDark}) {
			t.Fatalf("startup native appearances = %v, want [AppearanceDark]", got)
		}

		// Rapid settings theme edits: Light then Auto before Post drains.
		edit1 := coord.Config()
		edit1.Theme = model.ThemeLight
		coord.onSettingsChange(edit1)

		// Surfaces switch immediately to light, while SetNativeAppearance is deferred.
		if coord.Panel().Dark() || coord.Settings().Dark() || coord.Widgets().Dark() {
			t.Fatal("expected immediate light palette update on Settings change")
		}
		if got := rt.recordedNativeAppearances(); len(got) != 1 {
			t.Fatalf("SetNativeAppearance ran synchronously inside onSettingsChange: %v", got)
		}

		// Second edit before Post drains coalesces and reads latest c.cfg.Theme at execution.
		edit2 := coord.Config()
		edit2.Theme = model.ThemeAuto
		coord.onSettingsChange(edit2)

		if posts := rt.drainPosts(); posts != 1 {
			t.Fatalf("coalesced native appearance posts drained = %d, want 1", posts)
		}
		if got := rt.recordedNativeAppearances(); !slices.Equal(got, []vivaapp.Appearance{vivaapp.AppearanceDark, vivaapp.AppearanceUnknown}) {
			t.Fatalf("deferred native appearances = %v, want [AppearanceDark AppearanceUnknown]", got)
		}

		// Deferred post after quitting is a safe no-op.
		edit3 := coord.Config()
		edit3.Theme = model.ThemeDark
		coord.onSettingsChange(edit3)
		if err := coord.Shutdown(); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
		rt.drainPosts()
		if got := rt.recordedNativeAppearances(); len(got) != 2 {
			t.Fatalf("deferred SetNativeAppearance executed after Shutdown: %v", got)
		}
	})
}

func TestCoordinator_DragPreservesPositionAndAutoStartErrorBanner(t *testing.T) {
	t.Parallel()

	autoStart := &fakeAutoStart{
		supported: true,
		enabled:   false,
		setErr:    errors.New("registry access denied"),
	}
	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		LoadConfig:           func() (config.Config, error) { return config.Default(), nil },
		SaveConfig:           func(config.Config) error { return nil },
		AutoStart:            autoStart,
		PositionDebounce:     -1,
		DisableSampler:       true,
		DetectSystemLanguage: func() model.Language { return model.LangEN },
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = coord.Shutdown() })

	// Open a real headless Settings session wired to coord.Settings().
	inv := new(vivaapp.Invalidator)
	settingsCfg := coord.Settings().WindowConfig(inv, nil, nil)
	session, err := headless.Open(settingsCfg, nil, headless.Options{Strict: true})
	if err != nil {
		t.Fatalf("headless.Open(settings): %v", err)
	}
	t.Cleanup(session.Close)

	// 1. Trigger an active AutoStart error banner in Settings.
	if err := session.ClickLabel("Launch at Login"); err != nil {
		t.Fatalf("ClickLabel(Launch at Login) failed: %v", err)
	}
	wantErr := "registry access denied"
	if got := coord.Settings().AutoStartError(); got != wantErr {
		t.Fatalf("AutoStartError() = %q, want %q", got, wantErr)
	}

	// 2. Drag the open summary widget while the AutoStart error banner is active.
	summaryWin := rt.findWindowByTitle(widget.TitleSummary)
	if summaryWin == nil {
		t.Fatal("summary widget window missing")
	}
	summaryWin.triggerFrameChange(gfx.Rect{X: 432, Y: 198, Width: theme.SummaryCardWidth, Height: 142})
	wantPos := config.WidgetPosition{X: 432, Y: 198, HasPosition: true}
	if got := coord.Config().WidgetPosition; got != wantPos {
		t.Fatalf("coord.Config().WidgetPosition after drag = %+v, want %+v", got, wantPos)
	}
	if got := coord.Settings().Config().WidgetPosition; got != wantPos {
		t.Fatalf("Settings().Config().WidgetPosition after drag = %+v, want %+v", got, wantPos)
	}
	if got := coord.Settings().AutoStartError(); got != wantErr {
		t.Fatalf("AutoStartError() cleared by widget drag: got %q, want %q", got, wantErr)
	}

	// 3. Perform an unrelated Settings edit (switch tray style to Concentric Rings).
	// Because Settings received the dragged WidgetPosition via SetWidgetPosition,
	// its emitted config must preserve WidgetPosition AND keep AutoStartError active.
	if err := session.ClickLabel("Concentric Rings"); err != nil {
		t.Fatalf("ClickLabel(Concentric Rings) failed: %v", err)
	}
	rt.drainPosts()

	if coord.Config().TrayStyle != model.StyleRing {
		t.Fatalf("TrayStyle = %v, want StyleRing", coord.Config().TrayStyle)
	}
	if got := coord.Config().WidgetPosition; got != wantPos {
		t.Fatalf("unrelated Settings edit clobbered WidgetPosition: got %+v, want %+v", got, wantPos)
	}
	if got := coord.Settings().AutoStartError(); got != wantErr {
		t.Fatalf("AutoStartError() after unrelated Settings edit = %q, want %q", got, wantErr)
	}
}

func TestCoordinatorPanelEscapeClosesAsyncAndRespectsNoTray(t *testing.T) {
	t.Parallel()

	t.Run("with_tray_escape_defers_close_via_post", func(t *testing.T) {
		t.Parallel()

		rt := &fakeRuntime{}
		coord := NewCoordinator(Options{
			LoadConfig:           func() (config.Config, error) { return config.Default(), nil },
			SaveConfig:           func(config.Config) error { return nil },
			DisableSampler:       true,
			DetectSystemLanguage: func() model.Language { return model.LangEN },
		})
		if err := coord.Start(rt); err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		t.Cleanup(func() { _ = coord.Shutdown() })

		coord.TogglePanel(vivaapp.StatusAnchor{})
		if !coord.Panel().Open() {
			t.Fatal("Panel should be open after TogglePanel")
		}
		panelWin := coord.panelWin
		if panelWin == nil || panelWin.Closed() {
			t.Fatal("panelWin should be open")
		}

		// Drive Escape through a headless session bound to coord.Panel().
		inv := new(vivaapp.Invalidator)
		panelCfg := coord.Panel().WindowConfig(vivaapp.StatusAnchor{}, inv, nil, nil)
		session, err := headless.Open(panelCfg, nil, headless.Options{Strict: true})
		if err != nil {
			t.Fatalf("headless.Open(panel): %v", err)
		}
		t.Cleanup(session.Close)
		coord.Panel().SetOpen(true)

		if err := session.Keys("escape"); err != nil {
			t.Fatalf("Keys(escape): %v", err)
		}
		// Must NOT close synchronously inside Page.View.
		if panelWin.Closed() || !coord.Panel().Open() {
			t.Fatal("Escape closed panel synchronously instead of deferring via Runtime.Post")
		}
		if got := rt.drainPosts(); got != 1 {
			t.Fatalf("drainPosts() after Escape = %d, want 1", got)
		}
		if !panelWin.Closed() || coord.Panel().Open() {
			t.Fatalf("after draining posted close: closed=%v open=%v, want true/false", panelWin.Closed(), coord.Panel().Open())
		}
		if rt.quitCalled.Load() != 0 {
			t.Fatalf("closing panel with active tray unexpectedly quit (%d)", rt.quitCalled.Load())
		}
	})

	t.Run("without_tray_escape_closing_last_surface_quits", func(t *testing.T) {
		t.Parallel()

		allDisabled := config.Default()
		allDisabled.WidgetVisible = false
		for _, id := range model.AllWidgetIDs() {
			allDisabled.Widgets[id] = config.WidgetPlacement{Enabled: false}
		}

		rt := &fakeRuntime{statusErr: vivaapp.ErrNoStatusArea}
		coord := NewCoordinator(Options{
			LoadConfig:           func() (config.Config, error) { return allDisabled, nil },
			SaveConfig:           func(config.Config) error { return nil },
			DisableSampler:       true,
			DetectSystemLanguage: func() model.Language { return model.LangEN },
		})
		if err := coord.Start(rt); err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		t.Cleanup(func() { _ = coord.Shutdown() })

		// Open Panel, close the fallback Settings window so Panel is the sole visible surface.
		coord.TogglePanel(vivaapp.StatusAnchor{})
		if !coord.Panel().Open() {
			t.Fatal("Panel should be open")
		}
		settingsWin := rt.findWindowByTitle(settings.WindowTitle)
		if settingsWin != nil {
			settingsWin.Close()
		}
		if rt.quitCalled.Load() != 0 {
			t.Fatal("closing Settings while Panel is open must not quit")
		}

		// Trigger deferred Escape close -> closes Panel and quits cleanly.
		coord.postClosePanel()
		if got := rt.drainPosts(); got != 1 {
			t.Fatalf("drainPosts() = %d, want 1", got)
		}
		if coord.Panel().Open() {
			t.Fatal("Panel still open after deferred close")
		}
		if rt.quitCalled.Load() != 1 {
			t.Fatalf("Escape-closing last visible surface without tray quit count = %d, want 1", rt.quitCalled.Load())
		}
	})
}

func TestCoordinator_SnapWidgetCornerDefersOutOfPaintAndPreservesAutoStartError(t *testing.T) {
	t.Parallel()

	autoStart := &fakeAutoStart{
		supported: true,
		enabled:   false,
		setErr:    errors.New("registry access denied"),
	}
	var savedConfigs []config.Config
	var saveMu sync.Mutex

	initial := config.Default()
	// Include a legacy per-widget position to verify corner snap normalizes/clears it.
	initial.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: true, X: 99, Y: 88, HasPosition: true}

	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		LoadConfig: func() (config.Config, error) { return initial, nil },
		SaveConfig: func(cfg config.Config) error {
			saveMu.Lock()
			savedConfigs = append(savedConfigs, cfg.Clone())
			saveMu.Unlock()
			return nil
		},
		AutoStart:            autoStart,
		PositionDebounce:     -1,
		DisableSampler:       true,
		DetectSystemLanguage: func() model.Language { return model.LangEN },
	})
	if err := coord.Start(rt); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() { _ = coord.Shutdown() })

	// Open headless Settings session wired to coord.Settings().
	inv := new(vivaapp.Invalidator)
	settingsCfg := coord.Settings().WindowConfig(inv, nil, nil)
	session, err := headless.Open(settingsCfg, nil, headless.Options{Strict: true})
	if err != nil {
		t.Fatalf("headless.Open(settings): %v", err)
	}
	t.Cleanup(session.Close)

	// Trigger AutoStart error banner so we verify corner snap preserves it.
	if err := session.ClickLabel("Launch at Login"); err != nil {
		t.Fatalf("ClickLabel(Launch at Login): %v", err)
	}
	if got := coord.Settings().AutoStartError(); got != "registry access denied" {
		t.Fatalf("AutoStartError() = %q, want %q", got, "registry access denied")
	}

	summaryBefore := rt.findWindowByTitle(widget.TitleSummary)
	if summaryBefore == nil {
		t.Fatal("summary widget window missing")
	}

	// Select "Bottom-Right" from Position dropdown inside Settings Page.View.
	if err := session.ClickLabel(i18n.EN.SettingsWidgetPositionLabel); err != nil {
		t.Fatalf("ClickLabel(Position): %v", err)
	}
	if err := session.ClickLabel(i18n.EN.WidgetCornerBottomRight); err != nil {
		t.Fatalf("ClickLabel(Bottom-Right): %v", err)
	}

	// Strict Viva discipline: widget window must NOT be closed/reopened synchronously inside Page.View.
	if summaryBefore.Closed() {
		t.Fatal("Position corner snap mutated/closed widget window synchronously inside Page.View")
	}

	// Drain posted widget op -> widget closes & reopens at corner, config updates & persists,
	// legacy per-widget coords cleared, Settings keeps corner label AND preserves AutoStartError.
	if got := rt.drainPosts(); got == 0 {
		t.Fatal("expected corner snap to schedule deferred widget op via Runtime.Post")
	}
	if !summaryBefore.Closed() {
		t.Fatal("deferred corner snap did not close previous summary widget window")
	}
	summaryAfter := rt.findWindowByTitle(widget.TitleSummary)
	if summaryAfter == nil || summaryAfter == summaryBefore || summaryAfter.Closed() {
		t.Fatal("deferred corner snap did not reopen summary widget window")
	}
	gotCfg := coord.Config()
	if !gotCfg.WidgetPosition.HasPosition {
		t.Fatalf("coord.Config().WidgetPosition = %+v, want HasPosition=true", gotCfg.WidgetPosition)
	}
	if legacy := gotCfg.Widgets[model.WidgetCPU]; legacy.HasPosition || legacy.X != 0 || legacy.Y != 0 {
		t.Fatalf("legacy per-widget position not cleared after corner snap: %+v", legacy)
	}
	if got := coord.Settings().AutoStartError(); got != "registry access denied" {
		t.Fatalf("AutoStartError() cleared by corner snap: got %q", got)
	}
	if err := session.Frame(); err != nil {
		t.Fatalf("session.Frame() after corner snap: %v", err)
	}
	if err := session.Expect("text", i18n.EN.WidgetCornerBottomRight); err != nil {
		t.Fatalf("Settings Position select did not retain Bottom-Right label: %v", err)
	}

	// Flush async saver and verify persisted config contains the snapped position.
	if err := coord.FlushConfig(context.Background()); err != nil {
		t.Fatalf("FlushConfig: %v", err)
	}
	saveMu.Lock()
	lastSaved := savedConfigs[len(savedConfigs)-1]
	saveMu.Unlock()
	if lastSaved.WidgetPosition != gotCfg.WidgetPosition {
		t.Fatalf("persisted WidgetPosition = %+v, want %+v", lastSaved.WidgetPosition, gotCfg.WidgetPosition)
	}
}
