package widget

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"murmur/internal/collector"
	"murmur/internal/config"
	"murmur/internal/i18n"
	"murmur/internal/model"
	"murmur/internal/platform"
)

const (
	// DefaultPositionDebounce is the default settle window after a desktop
	// widget drag before [Options.OnPositionChanged] is invoked.
	DefaultPositionDebounce = 300 * time.Millisecond

	maxPlatformBindAttempts = 3
)

var (
	// ErrNilWindowOpener indicates that [Manager] attempted to open the desktop
	// widget window without a configured [WindowOpener].
	ErrNilWindowOpener = errors.New("widget: window opener is nil")

	// ErrNilWindowHandle indicates that a [WindowOpener] returned a nil
	// [WindowHandle] with a nil error.
	ErrNilWindowHandle = errors.New("widget: window opener returned nil window handle")
)

// WindowHandle abstracts an open Viva window owned by [Manager] so lifecycle
// tests can run deterministically without creating native OS windows.
// Viva's [*app.Window] satisfies WindowHandle directly.
type WindowHandle interface {
	Close()
	Closed() bool
	Frame() (gfx.Rect, bool)
}

var _ WindowHandle = (*app.Window)(nil)

// WindowOpener creates and shows a frameless Viva window for the desktop
// summary widget.
type WindowOpener interface {
	OpenWindow(cfg app.Config, page ui.PageConfig) (WindowHandle, error)
}

// AppWindowOpener adapts a Viva [*app.Application] to [WindowOpener] via
// [ui.OpenWindow].
type AppWindowOpener struct {
	App *app.Application
}

var _ WindowOpener = AppWindowOpener{}

// OpenWindow opens a retained Viva window backed by page on o.App.
func (o AppWindowOpener) OpenWindow(cfg app.Config, page ui.PageConfig) (WindowHandle, error) {
	if o.App == nil {
		return nil, errors.New("widget: Viva application is nil")
	}
	return ui.OpenWindow(o.App, cfg, page)
}

// Options configures a desktop summary widget [Manager].
type Options struct {
	// Opener opens the Viva window for the summary widget.
	Opener WindowOpener

	// Platform patches the opened frameless widget window with OS-specific shell
	// hints (hide taskbar, shell owner, click-through, bottom Z-order). Nil
	// skips native patching (useful in pure-Go previews or headless tests).
	Platform platform.WidgetWindowManager

	// PositionDebounce delays [Options.OnPositionChanged] after the last
	// OnFrameChange event so dragging does not spam disk writes every pixel.
	// Zero defaults to [DefaultPositionDebounce]; negative disables debouncing
	// and reports moves immediately.
	PositionDebounce time.Duration

	// OnPositionChanged is invoked synchronously on the Viva UI event-loop
	// thread once the dragged widget's origin settles (or synchronously before
	// closing/recreating the widget with an unsaved drag). Coordinates are
	// rounded to whole logical pixels and clamped to
	// [config.MinWidgetCoord, config.MaxWidgetCoord].
	//
	// Because OnPositionChanged runs on the UI thread, it MUST NOT block or
	// perform synchronous disk I/O (such as config.Save / fsync). Callers should
	// update in-memory configuration, call Config.Clone on the UI thread, and
	// hand off persistence to a background saver goroutine.
	OnPositionChanged func(x, y int)

	// OnError receives non-fatal window-opening or platform-patching errors
	// (such as AttachShellOwner returning ErrShellOwnerUnavailable while
	// Explorer is restarting).
	OnError func(err error)

	// PreferOpaqueSurfaces reports whether OS accessibility or personalization
	// preferences (such as Windows High Contrast or disabled transparency) ask
	// the widget to paint opaque solid fills over translucent surfaces. Nil
	// defaults to [platform.PreferOpaqueSurfaces].
	PreferOpaqueSurfaces func() bool

	// WorkArea queries the primary display's usable work area and DPI scale
	// factor for computing the default widget origin when no saved coordinates
	// exist. Nil defaults to [platform.PrimaryWorkArea].
	WorkArea func() (platform.WorkArea, bool)
}

type widgetSlot struct {
	open        bool
	opening     bool
	openSeq     uint64
	window      WindowHandle
	invalidator *app.Invalidator

	platformHandle      platform.WindowHandle
	bindAttempts        int
	bindExhausted       bool
	hintAttempts        int
	frameHintsApplied   bool
	shellOwnerAttempted bool
	shellOwnerApplied   bool
	clickThroughSync    bool
	clickThroughVal     bool
	bottomApplied       bool

	hasPos         bool
	hasExplicitPos bool
	lastX          int
	lastY          int
	pendingMove    bool
	pendingX       int
	pendingY       int
	pendingDue     time.Time
	moveGen        uint64
	moveTimer      *time.Timer
}

// Manager coordinates the UI-thread lifecycle of Murmur's unified desktop
// summary widget, synchronizing window creation/recreation, first-wake platform
// shell hints, click-through locking, debounced position persistence, and
// visibility-aware 1 Hz metric updates.
//
// Manager is NOT safe for concurrent use; invoke all methods exclusively on
// the Viva UI main thread.
type Manager struct {
	opener            WindowOpener
	platform          platform.WidgetWindowManager
	preferOpaqueFn    func() bool
	workAreaFn        func() (platform.WorkArea, bool)
	debounce          time.Duration
	onPositionChanged func(x, y int)
	onError           func(err error)

	summary *SummaryCard
	slot    widgetSlot

	cat     *i18n.Catalog
	netUnit model.NetUnit
	locked  bool
	dark    bool

	hasLastSnap bool
	lastSnap    collector.Snapshot
}

// NewManager creates a UI-thread desktop widget [Manager] owning a single
// [SummaryCard] in closed initial state.
func NewManager(opts Options) *Manager {
	debounce := opts.PositionDebounce
	if debounce == 0 {
		debounce = DefaultPositionDebounce
	} else if debounce < 0 {
		debounce = 0
	}

	preferOpaqueFn := opts.PreferOpaqueSurfaces
	if preferOpaqueFn == nil {
		preferOpaqueFn = platform.PreferOpaqueSurfaces
	}
	workAreaFn := opts.WorkArea
	if workAreaFn == nil {
		workAreaFn = platform.PrimaryWorkArea
	}

	return &Manager{
		opener:            opts.Opener,
		platform:          opts.Platform,
		preferOpaqueFn:    preferOpaqueFn,
		workAreaFn:        workAreaFn,
		debounce:          debounce,
		onPositionChanged: opts.OnPositionChanged,
		onError:           opts.OnError,
		summary:           NewSummaryCard(),
		cat:               i18n.EN,
		netUnit:           model.NetUnitBytes,
		dark:              true,
	}
}

// SummaryCard returns the managed [SummaryCard] instance.
func (m *Manager) SummaryCard() *SummaryCard {
	return m.summary
}

// Dark reports whether the summary widget is currently using Murmur's dark
// appearance palette.
func (m *Manager) Dark() bool {
	return m.dark
}

// SetDark switches the managed [SummaryCard] between Murmur's dark and light
// palettes and invalidates the open widget window immediately. It reports
// whether polarity changed.
func (m *Manager) SetDark(dark bool) bool {
	changed := m.dark != dark
	m.dark = dark
	if m.summary.SetDark(dark) {
		changed = true
		if m.slot.open && m.slot.invalidator != nil {
			m.slot.invalidator.Invalidate()
		}
	}
	return changed
}

// Catalog returns the active localization catalog, defaulting to [i18n.EN].
func (m *Manager) Catalog() *i18n.Catalog {
	if m.cat == nil {
		return i18n.EN
	}
	return m.cat
}

// SetCatalog updates the localization catalog on the managed [SummaryCard] and
// invalidates the widget window immediately when open. A nil cat falls back to
// [i18n.EN].
func (m *Manager) SetCatalog(cat *i18n.Catalog) {
	if cat == nil {
		cat = i18n.EN
	}
	m.cat = cat
	if m.summary.SetCatalog(cat) && m.slot.open && m.slot.invalidator != nil {
		m.slot.invalidator.Invalidate()
	}
}

// NetUnit returns the active network throughput unit, defaulting to
// [model.NetUnitBytes].
func (m *Manager) NetUnit() model.NetUnit {
	if m.netUnit.Valid() {
		return m.netUnit
	}
	return model.NetUnitBytes
}

// SetNetUnit updates the network throughput display unit on [SummaryCard] and
// invalidates the widget window immediately when open and changed. An invalid
// unit falls back to [model.NetUnitBytes].
func (m *Manager) SetNetUnit(unit model.NetUnit) {
	if !unit.Valid() {
		unit = model.NetUnitBytes
	}
	m.netUnit = unit
	if m.summary.SetNetUnit(unit) && m.slot.open && m.slot.invalidator != nil {
		m.slot.invalidator.Invalidate()
	}
}

// Locked reports whether click-through lock mode is currently active.
func (m *Manager) Locked() bool {
	return m.locked
}

// OpenCount returns 1 when the summary desktop widget window is currently open,
// or 0 when closed.
func (m *Manager) OpenCount() int {
	if m.slot.open {
		return 1
	}
	return 0
}

// IsOpen reports whether the summary desktop widget window is currently open.
func (m *Manager) IsOpen() bool {
	return m.slot.open
}

// IsGPUVisible reports whether the summary desktop widget is currently open AND
// displaying GPU telemetry (used for demand-gated GPU sampling).
func (m *Manager) IsGPUVisible() bool {
	return m.slot.open && m.summary.Metrics().GPU
}

// PlatformHandle returns the cached OS-native [platform.WindowHandle] for the
// open, bound summary widget, or (0, false) if closed or not yet bound.
func (m *Manager) PlatformHandle() (platform.WindowHandle, bool) {
	if !m.slot.open || !m.slot.platformHandle.Valid() {
		return 0, false
	}
	return m.slot.platformHandle, true
}

// SyncConfig reconciles open/closed state, layout, enabled metrics, lock state,
// and position resets against cfg:
//   - When !cfg.SummaryWidgetShouldOpen(), flushes any pending dragged
//     coordinates and closes the widget window.
//   - When open and layout or enabled metrics changed, flushes any pending drag
//     first to preserve the user's current dragged position, closes the window,
//     applies the new layout/metrics, and reopens at the preserved position (or
//     [DefaultSummaryOrigin] if never explicitly positioned).
//   - When open and position was explicitly cleared (HasPosition == false while
//     slot.hasExplicitPos is true with unchanged geometry), discards pending
//     drags and reopens at [DefaultSummaryOrigin].
func (m *Manager) SyncConfig(cfg config.Config) error {
	normalized := cfg.Clone()
	normalized.Normalize()

	nextLayout := normalized.WidgetLayout
	nextMetrics := SummaryMetricsFromConfig(normalized)
	shouldOpen := normalized.SummaryWidgetShouldOpen()

	var errs []error

	if !shouldOpen {
		if m.slot.open {
			m.closeSlot(true)
		}
		m.summary.SetLayout(nextLayout)
		m.summary.SetMetrics(nextMetrics)
		if err := m.SetLocked(normalized.WidgetsLocked); err != nil {
			errs = append(errs, err)
		}
		m.RefreshAppearance()
		return errors.Join(errs...)
	}

	geometryChanged := m.summary.Layout() != nextLayout || m.summary.Metrics() != nextMetrics

	if m.slot.open {
		switch {
		case geometryChanged:
			preservedPos := normalized.WidgetPosition
			if m.slot.pendingMove {
				preservedPos = config.WidgetPosition{
					X:           m.slot.pendingX,
					Y:           m.slot.pendingY,
					HasPosition: true,
				}
			}
			m.closeSlot(true)
			m.summary.SetLayout(nextLayout)
			m.summary.SetMetrics(nextMetrics)
			if err := m.SetLocked(normalized.WidgetsLocked); err != nil {
				errs = append(errs, err)
			}
			m.RefreshAppearance()
			if err := m.openSlot(preservedPos); err != nil {
				errs = append(errs, err)
			}
			return errors.Join(errs...)

		case !normalized.WidgetPosition.HasPosition && m.slot.hasExplicitPos && !m.slot.pendingMove:
			// Position was explicitly cleared after any drag settled; reopen at
			// DefaultSummaryOrigin. If a drag is still pending within the
			// debounce window, do not discard the in-flight drag on an
			// unrelated Settings edit.
			m.closeSlot(false)
			if err := m.SetLocked(normalized.WidgetsLocked); err != nil {
				errs = append(errs, err)
			}
			m.RefreshAppearance()
			if err := m.openSlot(config.WidgetPosition{}); err != nil {
				errs = append(errs, err)
			}
			return errors.Join(errs...)

		default:
			if err := m.SetLocked(normalized.WidgetsLocked); err != nil {
				errs = append(errs, err)
			}
			m.RefreshAppearance()
			return errors.Join(errs...)
		}
	}

	m.summary.SetLayout(nextLayout)
	m.summary.SetMetrics(nextMetrics)
	if err := m.SetLocked(normalized.WidgetsLocked); err != nil {
		errs = append(errs, err)
	}
	m.RefreshAppearance()
	if err := m.openSlot(normalized.WidgetPosition); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// ResetPositions discards pending unsaved drag coordinates and reopens the
// summary widget at [DefaultSummaryOrigin] if currently open. If closed, it is
// a no-op.
func (m *Manager) ResetPositions() error {
	if !m.slot.open {
		return nil
	}
	m.closeSlot(false)
	return m.openSlot(config.WidgetPosition{})
}

// SnapToCorner computes the sanitized screen origin for corner using the
// summary widget's current dimensions and primary work area. When the widget is
// open, it discards any pending unsaved drag and reopens at the target corner;
// when closed, it returns the computed position without opening the window.
func (m *Manager) SnapToCorner(corner model.WidgetCorner) (config.WidgetPosition, error) {
	if !corner.Valid() {
		return config.WidgetPosition{}, nil
	}
	winCfg := m.summary.WindowConfig(config.WidgetPosition{})
	area, hasArea := m.workArea()
	pt := SummaryOriginForCorner(corner, m.summary.Layout(), winCfg.Width, winCfg.Height, area, hasArea)
	x, y, ok := sanitizeFrameOrigin(gfx.Rect{X: pt.X, Y: pt.Y})
	if !ok {
		return config.WidgetPosition{}, nil
	}
	pos := config.WidgetPosition{
		X:           x,
		Y:           y,
		HasPosition: true,
	}
	if !m.slot.open {
		return pos, nil
	}
	m.closeSlot(false)
	if err := m.openSlot(pos); err != nil {
		return pos, err
	}
	return pos, nil
}

// SetLocked updates click-through lock state on the summary widget. When open
// and bound, it updates [platform.WidgetWindowManager.SetClickThrough]
// (re-applying SendToBottom when unlocking) and invalidates the page so drag
// regions and borders reflect the new lock state immediately.
//
// Even when locked matches the manager's current state, SetLocked retries
// [platform.WidgetWindowManager.SetClickThrough] if the previous platform sync
// failed.
func (m *Manager) SetLocked(locked bool) error {
	lockChanged := m.locked != locked
	needsSync := lockChanged
	if !needsSync && m.platform != nil && m.slot.open && m.slot.platformHandle.Valid() &&
		(!m.slot.clickThroughSync || m.slot.clickThroughVal != locked) {
		needsSync = true
	}
	if !needsSync {
		return nil
	}
	m.locked = locked
	if lockChanged {
		m.summary.SetLocked(locked)
	}
	if !m.slot.open {
		return nil
	}

	var errs []error
	if m.platform != nil && m.slot.platformHandle.Valid() && (lockChanged || !m.slot.clickThroughSync || m.slot.clickThroughVal != locked) {
		if err := m.platform.SetClickThrough(m.slot.platformHandle, locked); err != nil {
			m.slot.clickThroughSync = false
			m.reportError(err)
			errs = append(errs, err)
		} else {
			m.slot.clickThroughSync = true
			m.slot.clickThroughVal = locked
		}
		if !locked {
			if err := m.platform.SendToBottom(m.slot.platformHandle); err != nil {
				m.slot.bottomApplied = false
				m.reportError(err)
				errs = append(errs, err)
			} else {
				m.slot.bottomApplied = true
			}
		}
	}
	if lockChanged && m.slot.invalidator != nil {
		m.slot.invalidator.Invalidate()
	}
	return errors.Join(errs...)
}

// RefreshAppearance re-queries OS opaque-surface preferences (such as Windows
// High Contrast or disabled transparency), updates [SummaryCard], and
// invalidates the open window if its surface fill state changed. It reports
// whether a repaint was requested.
func (m *Manager) RefreshAppearance() bool {
	preferOpaque := m.preferOpaqueSurfaces()
	if m.summary.SetPreferOpaqueFill(preferOpaque) && m.slot.open {
		if m.slot.invalidator != nil {
			m.slot.invalidator.Invalidate()
		}
		return true
	}
	return false
}

// ReattachShellOwners re-applies [platform.WidgetWindowManager.AttachShellOwner]
// and [platform.WidgetWindowManager.SendToBottom] on the open summary widget
// (for example after Explorer restarts and broadcasts TaskbarCreated). When
// handle lookup or frame/click-through binding previously failed, it resets
// retry budgets and heals the full platform binding.
func (m *Manager) ReattachShellOwners() error {
	if m.platform == nil || !m.slot.open {
		return nil
	}
	m.slot.bindAttempts = 0
	m.slot.bindExhausted = false
	m.slot.hintAttempts = 0
	m.slot.shellOwnerAttempted = false
	m.slot.shellOwnerApplied = false
	m.slot.bottomApplied = false
	return m.syncPlatformWindow()
}

// PrimeSnapshot updates the manager's cached latest snapshot without formatting
// or invalidating a closed widget so reopening hydrates fresh telemetry on
// frame 1 instead of flashing stale data.
func (m *Manager) PrimeSnapshot(snap collector.Snapshot) {
	m.lastSnap = snap
	m.hasLastSnap = true
}

// Apply pushes snap to the summary widget ONLY when open, short-circuiting with
// zero card formatting work and zero GPU invalidations while closed. It
// invalidates the window and returns true only when visible state changed.
func (m *Manager) Apply(snap *collector.Snapshot) bool {
	if snap != nil {
		m.lastSnap = *snap
		m.hasLastSnap = true
	}
	if !m.slot.open {
		return false
	}
	if m.summary.Apply(snap) {
		if m.slot.invalidator != nil {
			m.slot.invalidator.Invalidate()
		}
		return true
	}
	return false
}

// FlushPendingPositions commits any pending debounced drag position on the open
// summary widget immediately.
func (m *Manager) FlushPendingPositions() {
	if m.slot.open && m.slot.pendingMove {
		m.commitPendingPosition(true)
	}
}

// CloseAll flushes any pending dragged position, cancels active debounce
// timers, and closes the summary widget window if open.
func (m *Manager) CloseAll() {
	if m.slot.open {
		m.closeSlot(true)
	}
}

func (m *Manager) openSlot(pos config.WidgetPosition) error {
	if m.opener == nil {
		err := fmt.Errorf("%w: cannot open summary widget", ErrNilWindowOpener)
		m.reportError(err)
		return err
	}

	m.summary.SetDark(m.dark)
	m.summary.SetCatalog(m.Catalog())
	m.summary.SetNetUnit(m.NetUnit())
	m.summary.SetLocked(m.locked)
	m.summary.SetTransparent(true)
	m.summary.SetPreferOpaqueFill(m.preferOpaqueSurfaces())
	if m.hasLastSnap {
		m.summary.Apply(&m.lastSnap)
	}

	seq := m.slot.openSeq + 1
	inv := new(app.Invalidator)

	winCfg := m.summary.WindowConfig(pos)
	hasPos := pos.HasPosition
	lastX := pos.X
	lastY := pos.Y
	if !pos.HasPosition && winCfg.Origin == nil {
		area, hasArea := m.workArea()
		pt := DefaultSummaryOrigin(m.summary.Layout(), winCfg.Width, winCfg.Height, area, hasArea)
		winCfg.Origin = &pt
		hasPos = true
		lastX = int(math.Round(float64(pt.X)))
		lastY = int(math.Round(float64(pt.Y)))
	}
	winCfg.Invalidator = inv
	m.summary.bindSurfaceCallbacks(&winCfg, inv, func() bool {
		return m.slot.openSeq == seq && m.slot.open
	})
	winCfg.OnFrameChange = func(frame gfx.Rect) {
		m.handleFrameChange(seq, frame)
	}
	winCfg.OnWake = func() {
		m.handleWake(seq)
	}
	winCfg.OnClosed = func() {
		m.handleClosed(seq)
	}

	// Publish slot metadata before invoking OpenWindow so synchronous callbacks
	// fired during window creation observe the active slot sequence.
	m.slot.openSeq = seq
	m.slot.open = true
	m.slot.opening = true
	m.slot.invalidator = inv
	m.slot.resetPlatformState()
	m.slot.pendingMove = false
	m.slot.hasPos = hasPos
	m.slot.hasExplicitPos = pos.HasPosition
	m.slot.lastX = lastX
	m.slot.lastY = lastY

	win, err := m.opener.OpenWindow(winCfg, m.summary.PageConfig())
	m.slot.opening = false
	if err != nil {
		m.rollbackOpen(seq)
		wrapped := fmt.Errorf("widget: open summary window: %w", err)
		m.reportError(wrapped)
		return wrapped
	}
	if win == nil {
		m.rollbackOpen(seq)
		wrapped := fmt.Errorf("%w: summary", ErrNilWindowHandle)
		m.reportError(wrapped)
		return wrapped
	}

	// Guard against synchronous OnClosed inside OpenWindow so the handle cannot leak.
	if m.slot.openSeq != seq || !m.slot.open {
		if !win.Closed() {
			win.Close()
		}
		return nil
	}

	m.slot.window = win
	// Refresh baseline origin from the actual initial frame for default-placed
	// widgets so OS/WM clamping of DefaultSummaryOrigin does not trigger a
	// spurious user-drag save on a later OnFrameChange.
	if !m.slot.hasExplicitPos {
		if frame, ok := win.Frame(); ok {
			if x, y, valid := sanitizeFrameOrigin(frame); valid {
				m.slot.hasPos = true
				m.slot.lastX = x
				m.slot.lastY = y
			}
		}
	}
	if m.platform != nil && inv != nil {
		inv.Invalidate()
	}
	return nil
}

func (m *Manager) rollbackOpen(seq uint64) {
	if m.slot.openSeq != seq || !m.slot.open {
		return
	}
	m.slot.stopMoveTimer()
	m.slot.openSeq++
	m.slot.open = false
	m.slot.opening = false
	m.slot.window = nil
	m.slot.invalidator = nil
	m.slot.resetPlatformState()
	m.slot.pendingMove = false
	m.slot.hasExplicitPos = false
}

func (m *Manager) closeSlot(flushPending bool) {
	if !m.slot.open {
		return
	}
	m.slot.stopMoveTimer()
	if flushPending && m.slot.pendingMove {
		m.commitPendingPosition(false)
	} else {
		m.slot.pendingMove = false
	}

	win := m.slot.window
	m.slot.openSeq++
	m.slot.open = false
	m.slot.opening = false
	m.slot.window = nil
	m.slot.invalidator = nil
	m.slot.resetPlatformState()
	m.slot.hasExplicitPos = false

	if win != nil && !win.Closed() {
		win.Close()
	}
}

func (m *Manager) handleWake(seq uint64) {
	if m.slot.openSeq != seq || !m.slot.open {
		return
	}
	if m.platform != nil && m.slot.needsPlatformSync(m.locked) {
		_ = m.syncPlatformWindow()
	}
	if m.slot.pendingMove && !time.Now().Before(m.slot.pendingDue) {
		m.commitPendingPosition(true)
	}
}

func (m *Manager) syncPlatformWindow() error {
	if m.platform == nil {
		return nil
	}
	if !m.slot.platformHandle.Valid() {
		if m.slot.bindExhausted {
			return nil
		}
		m.slot.bindAttempts++
		h, err := m.platform.FindWidgetWindow(m.summary.Title())
		if err != nil {
			m.reportError(err)
			if !errors.Is(err, platform.ErrWindowNotFound) || m.slot.bindAttempts >= maxPlatformBindAttempts {
				m.slot.bindExhausted = true
			}
			return err
		}
		if !h.Valid() {
			m.reportError(platform.ErrInvalidWindowHandle)
			m.slot.bindExhausted = true
			return platform.ErrInvalidWindowHandle
		}
		m.slot.platformHandle = h
		m.slot.bindExhausted = false
	}

	h := m.slot.platformHandle
	var errs []error
	hadHintErr := false

	if !m.slot.frameHintsApplied {
		if err := m.platform.ApplyWidgetFrameHints(h); err != nil {
			hadHintErr = true
			m.reportError(err)
			errs = append(errs, err)
		} else {
			m.slot.frameHintsApplied = true
		}
	}
	if !m.slot.shellOwnerAttempted {
		m.slot.shellOwnerAttempted = true
		if err := m.platform.AttachShellOwner(h); err != nil {
			m.reportError(err)
			errs = append(errs, err)
		} else {
			m.slot.shellOwnerApplied = true
		}
	}
	if !m.slot.clickThroughSync || m.slot.clickThroughVal != m.locked {
		if err := m.platform.SetClickThrough(h, m.locked); err != nil {
			hadHintErr = true
			m.slot.clickThroughSync = false
			m.reportError(err)
			errs = append(errs, err)
		} else {
			m.slot.clickThroughSync = true
			m.slot.clickThroughVal = m.locked
		}
	}
	if !m.slot.bottomApplied {
		if err := m.platform.SendToBottom(h); err != nil {
			hadHintErr = true
			m.reportError(err)
			errs = append(errs, err)
		} else {
			m.slot.bottomApplied = true
		}
	}

	if hadHintErr {
		m.slot.hintAttempts++
	} else {
		m.slot.hintAttempts = 0
	}
	return errors.Join(errs...)
}

func (m *Manager) handleFrameChange(seq uint64, frame gfx.Rect) {
	if m.slot.openSeq != seq || !m.slot.open {
		return
	}
	x, y, ok := sanitizeFrameOrigin(frame)
	if !ok {
		return
	}
	if m.slot.opening {
		m.slot.hasPos = true
		m.slot.lastX = x
		m.slot.lastY = y
		return
	}
	if m.slot.hasPos && m.slot.lastX == x && m.slot.lastY == y {
		return
	}

	m.slot.hasPos = true
	m.slot.hasExplicitPos = true
	m.slot.lastX = x
	m.slot.lastY = y
	m.slot.pendingMove = true
	m.slot.pendingX = x
	m.slot.pendingY = y
	m.slot.moveGen++
	m.slot.stopMoveTimer()

	if m.debounce <= 0 {
		m.commitPendingPosition(true)
		return
	}

	m.slot.pendingDue = time.Now().Add(m.debounce)
	gen := m.slot.moveGen
	inv := m.slot.invalidator
	m.slot.moveTimer = time.AfterFunc(m.debounce, func() {
		if inv == nil {
			return
		}
		if !inv.Post(func() { m.flushWidgetPosition(seq, gen) }) {
			inv.Invalidate()
		}
	})
}

func (m *Manager) flushWidgetPosition(seq, gen uint64) {
	if !m.slot.open || m.slot.openSeq != seq || !m.slot.pendingMove || m.slot.moveGen != gen {
		return
	}
	m.commitPendingPosition(true)
}

func (m *Manager) commitPendingPosition(sendToBottom bool) {
	m.slot.stopMoveTimer()
	x, y := m.slot.pendingX, m.slot.pendingY
	m.slot.pendingMove = false

	if m.onPositionChanged != nil {
		m.onPositionChanged(x, y)
	}
	if sendToBottom && m.slot.open && m.platform != nil && m.slot.platformHandle.Valid() {
		if err := m.platform.SendToBottom(m.slot.platformHandle); err != nil {
			m.slot.bottomApplied = false
			m.reportError(err)
		} else {
			m.slot.bottomApplied = true
		}
	}
}

func (m *Manager) handleClosed(seq uint64) {
	if m.slot.openSeq != seq || !m.slot.open {
		return
	}
	m.slot.stopMoveTimer()
	if m.slot.pendingMove {
		m.commitPendingPosition(false)
	}
	m.slot.openSeq++
	m.slot.open = false
	m.slot.opening = false
	m.slot.window = nil
	m.slot.invalidator = nil
	m.slot.resetPlatformState()
	m.slot.hasExplicitPos = false
}

func (m *Manager) preferOpaqueSurfaces() bool {
	if m.preferOpaqueFn == nil {
		return false
	}
	return m.preferOpaqueFn()
}

func (m *Manager) workArea() (platform.WorkArea, bool) {
	if m.workAreaFn == nil {
		return platform.WorkArea{}, false
	}
	return m.workAreaFn()
}

func (m *Manager) reportError(err error) {
	if m.onError != nil && err != nil {
		m.onError(err)
	}
}

func (s *widgetSlot) resetPlatformState() {
	s.platformHandle = 0
	s.bindAttempts = 0
	s.bindExhausted = false
	s.hintAttempts = 0
	s.frameHintsApplied = false
	s.shellOwnerAttempted = false
	s.shellOwnerApplied = false
	s.clickThroughSync = false
	s.clickThroughVal = false
	s.bottomApplied = false
}

func (s *widgetSlot) needsPlatformSync(locked bool) bool {
	if !s.platformHandle.Valid() {
		return !s.bindExhausted
	}
	if !s.shellOwnerAttempted {
		return true
	}
	if s.frameHintsApplied && s.clickThroughSync && s.clickThroughVal == locked && s.bottomApplied {
		return false
	}
	return s.hintAttempts < maxPlatformBindAttempts
}

func (s *widgetSlot) stopMoveTimer() {
	if s.moveTimer != nil {
		s.moveTimer.Stop()
		s.moveTimer = nil
	}
}

func sanitizeFrameOrigin(frame gfx.Rect) (x, y int, ok bool) {
	fx := float64(frame.X)
	fy := float64(frame.Y)
	if math.IsNaN(fx) || math.IsInf(fx, 0) || math.IsNaN(fy) || math.IsInf(fy, 0) {
		return 0, 0, false
	}
	x = min(max(int(math.Round(fx)), config.MinWidgetCoord), config.MaxWidgetCoord)
	y = min(max(int(math.Round(fy)), config.MinWidgetCoord), config.MaxWidgetCoord)
	return x, y, true
}
