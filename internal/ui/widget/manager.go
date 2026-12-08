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

	widgetCount             = 5
	maxPlatformBindAttempts = 3
)

var (
	// ErrNilWindowOpener indicates that [Manager] attempted to open a desktop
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

// WindowOpener creates and shows a frameless Viva window for a desktop widget.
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

// Options configures a desktop widget [Manager].
type Options struct {
	// Opener opens Viva windows for enabled widgets.
	Opener WindowOpener

	// Platform patches opened frameless widget windows with OS-specific shell
	// hints (hide taskbar, shell owner, click-through, bottom Z-order). Nil
	// skips native patching (useful in pure-Go previews or headless tests).
	Platform platform.WidgetWindowManager

	// PositionDebounce delays [Options.OnPositionChanged] after the last
	// OnFrameChange event so dragging does not spam disk writes every pixel.
	// Zero defaults to [DefaultPositionDebounce]; negative disables debouncing
	// and reports moves immediately.
	PositionDebounce time.Duration

	// OnPositionChanged is invoked synchronously on the Viva UI event-loop
	// thread once a dragged widget's origin settles (or synchronously before
	// closing a widget with an unsaved drag). Coordinates are rounded to whole
	// logical pixels and clamped to [config.MinWidgetCoord, config.MaxWidgetCoord].
	//
	// Because OnPositionChanged runs on the UI thread, it MUST NOT block or
	// perform synchronous disk I/O (such as config.Save / fsync). Callers should
	// update in-memory configuration, call Config.Clone on the UI thread, and
	// hand off persistence to a background saver goroutine.
	OnPositionChanged func(id model.WidgetID, x, y int)

	// OnError receives non-fatal window-opening or platform-patching errors
	// (such as AttachShellOwner returning ErrShellOwnerUnavailable while
	// Explorer is restarting).
	OnError func(id model.WidgetID, err error)

	// PreferOpaqueSurfaces reports whether OS accessibility or personalization
	// preferences (such as Windows High Contrast or disabled transparency) ask
	// widgets to paint opaque solid fills over translucent surfaces. Nil
	// defaults to [platform.PreferOpaqueSurfaces].
	PreferOpaqueSurfaces func() bool

	// WorkArea queries the primary display's usable work area and DPI scale
	// factor for computing staggered default widget origins when a widget has
	// no saved coordinates. Nil defaults to [platform.PrimaryWorkArea].
	WorkArea func() (platform.WorkArea, bool)
}

type widgetCard interface {
	Title() string
	SetCatalog(cat *i18n.Catalog) bool
	SetDark(dark bool) bool
	SetLocked(locked bool) bool
	SetTransparent(active bool) bool
	SetPreferOpaqueFill(prefer bool) bool
	Apply(snap *collector.Snapshot, history HistoryViews) bool
	PageConfig() ui.PageConfig
	WindowConfig(placement config.WidgetPlacement) app.Config
	bindSurfaceCallbacks(cfg *app.Config, inv *app.Invalidator, isActive func() bool)
}

type widgetSlot struct {
	id   model.WidgetID
	card widgetCard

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

// Manager coordinates the UI-thread lifecycle of Murmur's four independent
// desktop widgets (CPU, Memory, Network, Disk), synchronizing window creation,
// first-wake platform shell hints, click-through locking, debounced position
// persistence, and visibility-aware 1 Hz metric updates.
//
// Manager is NOT safe for concurrent use; invoke all methods exclusively on
// the Viva UI main thread.
type Manager struct {
	opener            WindowOpener
	platform          platform.WidgetWindowManager
	preferOpaqueFn    func() bool
	workAreaFn        func() (platform.WorkArea, bool)
	debounce          time.Duration
	onPositionChanged func(id model.WidgetID, x, y int)
	onError           func(id model.WidgetID, err error)

	cpu  *CPUCard
	mem  *MemoryCard
	net  *NetworkCard
	disk *DiskCard
	gpu  *GPUCard

	cat     *i18n.Catalog
	netUnit model.NetUnit

	slots     [widgetCount]widgetSlot
	openCount int
	locked    bool
	dark      bool

	hasLastSnap bool
	lastSnap    collector.Snapshot
	lastHistory HistoryViews
}

// NewManager creates a UI-thread desktop widget [Manager] owning all four
// widget cards in closed initial state.
func NewManager(opts Options) *Manager {
	debounce := opts.PositionDebounce
	if debounce == 0 {
		debounce = DefaultPositionDebounce
	} else if debounce < 0 {
		debounce = 0
	}

	cpu := NewCPUCard()
	mem := NewMemoryCard()
	net := NewNetworkCard()
	disk := NewDiskCard()
	gpu := NewGPUCard()

	preferOpaqueFn := opts.PreferOpaqueSurfaces
	if preferOpaqueFn == nil {
		preferOpaqueFn = platform.PreferOpaqueSurfaces
	}
	workAreaFn := opts.WorkArea
	if workAreaFn == nil {
		workAreaFn = platform.PrimaryWorkArea
	}

	m := &Manager{
		opener:            opts.Opener,
		platform:          opts.Platform,
		preferOpaqueFn:    preferOpaqueFn,
		workAreaFn:        workAreaFn,
		debounce:          debounce,
		onPositionChanged: opts.OnPositionChanged,
		onError:           opts.OnError,
		cpu:               cpu,
		mem:               mem,
		net:               net,
		disk:              disk,
		gpu:               gpu,
		cat:               i18n.EN,
		netUnit:           model.NetUnitBytes,
		dark:              true,
	}
	m.slots = [widgetCount]widgetSlot{
		{id: model.WidgetCPU, card: cpu},
		{id: model.WidgetMemory, card: mem},
		{id: model.WidgetNetwork, card: net},
		{id: model.WidgetDisk, card: disk},
		{id: model.WidgetGPU, card: gpu},
	}
	return m
}

func widgetIndex(id model.WidgetID) (int, bool) {
	switch id {
	case model.WidgetCPU:
		return 0, true
	case model.WidgetMemory:
		return 1, true
	case model.WidgetNetwork:
		return 2, true
	case model.WidgetDisk:
		return 3, true
	case model.WidgetGPU:
		return 4, true
	default:
		return -1, false
	}
}

// CPUCard returns the managed [CPUCard] instance.
func (m *Manager) CPUCard() *CPUCard { return m.cpu }

// MemoryCard returns the managed [MemoryCard] instance.
func (m *Manager) MemoryCard() *MemoryCard { return m.mem }

// NetworkCard returns the managed [NetworkCard] instance.
func (m *Manager) NetworkCard() *NetworkCard { return m.net }

// DiskCard returns the managed [DiskCard] instance.
func (m *Manager) DiskCard() *DiskCard { return m.disk }

// GPUCard returns the managed [GPUCard] instance.
func (m *Manager) GPUCard() *GPUCard { return m.gpu }

// Dark reports whether desktop widgets are currently using Murmur's dark
// appearance palette.
func (m *Manager) Dark() bool {
	return m.dark
}

// SetDark switches all five managed widget cards between Murmur's dark and
// light palettes and invalidates every currently open widget window so colors
// hot-switch immediately. It reports whether any widget polarity changed.
func (m *Manager) SetDark(dark bool) bool {
	changed := m.dark != dark
	m.dark = dark
	for i := range m.slots {
		slot := &m.slots[i]
		if slot.card.SetDark(dark) {
			changed = true
			if slot.open && slot.invalidator != nil {
				slot.invalidator.Invalidate()
			}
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

// SetCatalog updates the localization catalog across all four managed widget
// cards and invalidates every currently open widget window so titles and
// status strings hot-switch immediately. A nil cat falls back to [i18n.EN].
func (m *Manager) SetCatalog(cat *i18n.Catalog) {
	if cat == nil {
		cat = i18n.EN
	}
	m.cat = cat
	for i := range m.slots {
		slot := &m.slots[i]
		if slot.card.SetCatalog(cat) && slot.open && slot.invalidator != nil {
			slot.invalidator.Invalidate()
		}
	}
}

// NetUnit returns the active network throughput unit used by [NetworkCard],
// defaulting to [model.NetUnitBytes].
func (m *Manager) NetUnit() model.NetUnit {
	if m.netUnit.Valid() {
		return m.netUnit
	}
	return model.NetUnitBytes
}

// SetNetUnit updates the network throughput display unit on [NetworkCard] and
// invalidates the Network widget window immediately when open and changed.
// An invalid unit falls back to [model.NetUnitBytes].
func (m *Manager) SetNetUnit(unit model.NetUnit) {
	if !unit.Valid() {
		unit = model.NetUnitBytes
	}
	m.netUnit = unit
	if m.net != nil && m.net.SetNetUnit(unit) {
		if idx, ok := widgetIndex(model.WidgetNetwork); ok {
			slot := &m.slots[idx]
			if slot.open && slot.invalidator != nil {
				slot.invalidator.Invalidate()
			}
		}
	}
}

// Locked reports whether click-through lock mode is currently active.
func (m *Manager) Locked() bool {
	return m.locked
}

// OpenCount returns the number of currently open desktop widget windows.
func (m *Manager) OpenCount() int {
	return m.openCount
}

// IsOpen reports whether the desktop widget identified by id is currently open.
func (m *Manager) IsOpen(id model.WidgetID) bool {
	idx, ok := widgetIndex(id)
	if !ok {
		return false
	}
	return m.slots[idx].open
}

// PlatformHandle returns the cached OS-native [platform.WindowHandle] for an
// open, bound widget, or (0, false) if the widget is closed or not yet bound.
func (m *Manager) PlatformHandle(id model.WidgetID) (platform.WindowHandle, bool) {
	idx, ok := widgetIndex(id)
	if !ok {
		return 0, false
	}
	slot := &m.slots[idx]
	if !slot.open || !slot.platformHandle.Valid() {
		return 0, false
	}
	return slot.platformHandle, true
}

// SyncConfig reconciles open/closed widget windows, lock state, and position
// resets against cfg. Newly enabled widgets open at their saved
// [config.WidgetPlacement] (setting app.Config.Origin when HasPosition is
// true); newly disabled widgets flush any pending dragged coordinates and
// close.
//
// Because Viva v0.6.10's [app.Window] exposes no in-place move method, an open
// widget that previously had an explicit saved or dragged position and
// transitions to HasPosition == false (for example via Settings "Reset Widget
// Positions") is closed (discarding unsaved drags) and reopened at its
// staggered [DefaultOrigin].
func (m *Manager) SyncConfig(cfg config.Config) error {
	normalized := cfg.Clone()
	normalized.Normalize()

	var errs []error

	// Close newly disabled widgets first so lock updates do not touch windows
	// about to close.
	for i := range m.slots {
		slot := &m.slots[i]
		placement := normalized.Widgets[slot.id]
		if !placement.Enabled && slot.open {
			m.closeSlot(slot, true)
		}
	}

	if err := m.SetLocked(normalized.WidgetsLocked); err != nil {
		errs = append(errs, err)
	}
	m.RefreshAppearance()

	for i := range m.slots {
		slot := &m.slots[i]
		placement := normalized.Widgets[slot.id]
		if !placement.Enabled {
			continue
		}
		if slot.open && !placement.HasPosition && slot.hasExplicitPos {
			// Position was explicitly cleared; discard stale drags and reopen at
			// OS default placement.
			m.closeSlot(slot, false)
		}
		if !slot.open {
			if err := m.openSlot(slot, placement); err != nil {
				errs = append(errs, err)
			}
		}
	}

	return errors.Join(errs...)
}

// ResetPositions discards pending unsaved drag positions and reopens all
// currently open widgets at their staggered [DefaultOrigin] placement. Closed
// widgets remain closed.
func (m *Manager) ResetPositions() error {
	var errs []error
	for i := range m.slots {
		slot := &m.slots[i]
		if !slot.open {
			continue
		}
		m.closeSlot(slot, false)
		if err := m.openSlot(slot, config.WidgetPlacement{Enabled: true}); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// SetLocked updates click-through lock state across all widgets. For currently
// open widgets, it updates [platform.WidgetWindowManager.SetClickThrough]
// (re-applying SendToBottom when unlocking) and invalidates each open page so
// drag regions and borders reflect the new lock state immediately.
//
// Even when locked matches the manager's current state, SetLocked retries
// [platform.WidgetWindowManager.SetClickThrough] on any open bound widget whose
// previous click-through sync failed.
func (m *Manager) SetLocked(locked bool) error {
	lockChanged := m.locked != locked
	needsSync := lockChanged
	if !needsSync && m.platform != nil {
		for i := range m.slots {
			slot := &m.slots[i]
			if slot.open && slot.platformHandle.Valid() && (!slot.clickThroughSync || slot.clickThroughVal != locked) {
				needsSync = true
				break
			}
		}
	}
	if !needsSync {
		return nil
	}
	m.locked = locked

	var errs []error
	for i := range m.slots {
		slot := &m.slots[i]
		if lockChanged {
			slot.card.SetLocked(locked)
		}
		if !slot.open {
			continue
		}
		if m.platform != nil && slot.platformHandle.Valid() && (lockChanged || !slot.clickThroughSync || slot.clickThroughVal != locked) {
			if err := m.platform.SetClickThrough(slot.platformHandle, locked); err != nil {
				slot.clickThroughSync = false
				m.reportError(slot.id, err)
				errs = append(errs, err)
			} else {
				slot.clickThroughSync = true
				slot.clickThroughVal = locked
			}
			if !locked {
				if err := m.platform.SendToBottom(slot.platformHandle); err != nil {
					slot.bottomApplied = false
					m.reportError(slot.id, err)
					errs = append(errs, err)
				} else {
					slot.bottomApplied = true
				}
			}
		}
		if lockChanged && slot.invalidator != nil {
			slot.invalidator.Invalidate()
		}
	}
	return errors.Join(errs...)
}

// RefreshAppearance re-queries OS opaque-surface preferences (such as Windows
// High Contrast or disabled transparency), updates all four widget cards, and
// invalidates any open widgets whose surface fill state changed. It reports
// whether any open widget requested a repaint.
func (m *Manager) RefreshAppearance() bool {
	preferOpaque := m.preferOpaqueSurfaces()
	anyDirty := false
	for i := range m.slots {
		slot := &m.slots[i]
		if slot.card.SetPreferOpaqueFill(preferOpaque) && slot.open {
			if slot.invalidator != nil {
				slot.invalidator.Invalidate()
			}
			anyDirty = true
		}
	}
	return anyDirty
}

// ReattachShellOwners re-applies [platform.WidgetWindowManager.AttachShellOwner]
// and [platform.WidgetWindowManager.SendToBottom] across all open widgets (for
// example after Explorer restarts and broadcasts TaskbarCreated). For open
// widgets whose handle lookup or frame/click-through binding previously failed,
// ReattachShellOwners resets retry budgets and heals the full platform binding.
func (m *Manager) ReattachShellOwners() error {
	if m.platform == nil {
		return nil
	}
	var errs []error
	for i := range m.slots {
		slot := &m.slots[i]
		if !slot.open {
			continue
		}
		slot.bindAttempts = 0
		slot.bindExhausted = false
		slot.hintAttempts = 0
		slot.shellOwnerAttempted = false
		slot.shellOwnerApplied = false
		slot.bottomApplied = false
		if err := m.syncPlatformWindow(slot); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Apply pushes snap and history ONLY to currently open desktop widgets,
// short-circuiting with zero card work and zero GPU invalidations when all
// widgets are disabled. It invalidates each open widget whose visible state
// changed and reports whether any open widget requested a repaint.
func (m *Manager) Apply(snap *collector.Snapshot, history HistoryViews) bool {
	if snap != nil {
		m.lastSnap = *snap
		m.hasLastSnap = true
		m.lastHistory = history
	}
	if m.openCount == 0 {
		return false
	}

	anyDirty := false
	for i := range m.slots {
		slot := &m.slots[i]
		if !slot.open {
			continue
		}
		if slot.card.Apply(snap, history) {
			if slot.invalidator != nil {
				slot.invalidator.Invalidate()
			}
			anyDirty = true
		}
	}
	return anyDirty
}

// FlushDuePositions sweeps all open widgets and commits any debounced position
// updates whose settle deadline has elapsed. Each widget's OnWake callback also
// flushes that widget's own due position automatically.
func (m *Manager) FlushDuePositions() {
	now := time.Now()
	for i := range m.slots {
		slot := &m.slots[i]
		if slot.open && slot.pendingMove && !now.Before(slot.pendingDue) {
			m.commitPendingPosition(slot, true)
		}
	}
}

// CloseAll flushes any pending dragged positions, cancels active debounce
// timers, and closes all open desktop widget windows.
func (m *Manager) CloseAll() {
	for i := range m.slots {
		slot := &m.slots[i]
		if slot.open {
			m.closeSlot(slot, true)
		}
	}
}

func (m *Manager) openSlot(slot *widgetSlot, placement config.WidgetPlacement) error {
	if m.opener == nil {
		err := fmt.Errorf("%w: cannot open %s widget", ErrNilWindowOpener, slot.id)
		m.reportError(slot.id, err)
		return err
	}

	slot.card.SetDark(m.dark)
	slot.card.SetLocked(m.locked)
	slot.card.SetTransparent(true)
	slot.card.SetPreferOpaqueFill(m.preferOpaqueSurfaces())
	if m.hasLastSnap {
		slot.card.Apply(&m.lastSnap, m.lastHistory)
	}

	seq := slot.openSeq + 1
	inv := new(app.Invalidator)

	winCfg := slot.card.WindowConfig(placement)
	hasPos := placement.HasPosition
	lastX := placement.X
	lastY := placement.Y
	if !placement.HasPosition && winCfg.Origin == nil {
		// slot.id is always a canonical WidgetID seeded by NewManager, so
		// widgetIndex always resolves a valid slot index.
		slotIdx, _ := widgetIndex(slot.id)
		area, hasArea := m.workArea()
		pt := DefaultOrigin(slotIdx, winCfg.Width, winCfg.Height, area, hasArea)
		winCfg.Origin = &pt
		hasPos = true
		lastX = int(math.Round(float64(pt.X)))
		lastY = int(math.Round(float64(pt.Y)))
	}
	winCfg.Invalidator = inv
	slot.card.bindSurfaceCallbacks(&winCfg, inv, func() bool {
		return slot.openSeq == seq && slot.open
	})
	winCfg.OnFrameChange = func(frame gfx.Rect) {
		m.handleFrameChange(slot, seq, frame)
	}
	winCfg.OnWake = func() {
		m.handleWake(slot, seq)
	}
	winCfg.OnClosed = func() {
		m.handleClosed(slot, seq)
	}

	// Publish slot metadata before invoking OpenWindow so synchronous callbacks
	// fired during window creation observe the active slot sequence.
	slot.openSeq = seq
	slot.open = true
	slot.opening = true
	slot.invalidator = inv
	slot.resetPlatformState()
	slot.pendingMove = false
	slot.hasPos = hasPos
	slot.hasExplicitPos = placement.HasPosition
	slot.lastX = lastX
	slot.lastY = lastY
	m.openCount++

	win, err := m.opener.OpenWindow(winCfg, slot.card.PageConfig())
	slot.opening = false
	if err != nil {
		m.rollbackOpen(slot, seq)
		wrapped := fmt.Errorf("widget: open %s window: %w", slot.id, err)
		m.reportError(slot.id, wrapped)
		return wrapped
	}
	if win == nil {
		m.rollbackOpen(slot, seq)
		wrapped := fmt.Errorf("%w: %s", ErrNilWindowHandle, slot.id)
		m.reportError(slot.id, wrapped)
		return wrapped
	}

	// Guard against the unlikely case where OnClosed fired synchronously inside
	// OpenWindow: ensure the returned handle is closed so it cannot leak.
	if slot.openSeq != seq || !slot.open {
		if !win.Closed() {
			win.Close()
		}
		return nil
	}

	slot.window = win
	// Refresh the baseline origin from the window's actual initial frame for
	// default-placed widgets so any OS/WM clamping of DefaultOrigin does not
	// trigger a spurious user-drag save on a later OnFrameChange.
	if !slot.hasExplicitPos {
		if frame, ok := win.Frame(); ok {
			if x, y, valid := sanitizeFrameOrigin(frame); valid {
				slot.hasPos = true
				slot.lastX = x
				slot.lastY = y
			}
		}
	}
	// Eagerly schedule a wake when platform patching is configured so Viva runs
	// the widget's first OnWake -> syncPlatformWindow on the very next UI turn
	// instead of waiting up to 1s for the next sampler tick.
	if m.platform != nil && inv != nil {
		inv.Invalidate()
	}
	return nil
}

func (m *Manager) rollbackOpen(slot *widgetSlot, seq uint64) {
	if slot.openSeq != seq || !slot.open {
		return
	}
	slot.stopMoveTimer()
	slot.openSeq++
	slot.open = false
	slot.opening = false
	slot.window = nil
	slot.invalidator = nil
	slot.resetPlatformState()
	slot.pendingMove = false
	slot.hasExplicitPos = false
	m.openCount--
}

func (m *Manager) closeSlot(slot *widgetSlot, flushPending bool) {
	if !slot.open {
		return
	}
	slot.stopMoveTimer()
	if flushPending && slot.pendingMove {
		m.commitPendingPosition(slot, false)
	} else {
		slot.pendingMove = false
	}

	win := slot.window
	slot.openSeq++
	slot.open = false
	slot.opening = false
	slot.window = nil
	slot.invalidator = nil
	slot.resetPlatformState()
	slot.hasExplicitPos = false
	m.openCount--

	if win != nil && !win.Closed() {
		win.Close()
	}
}

func (m *Manager) handleWake(slot *widgetSlot, seq uint64) {
	if slot.openSeq != seq || !slot.open {
		return
	}
	if m.platform != nil && slot.needsPlatformSync(m.locked) {
		_ = m.syncPlatformWindow(slot)
	}
	if slot.pendingMove && !time.Now().Before(slot.pendingDue) {
		m.commitPendingPosition(slot, true)
	}
}

func (m *Manager) syncPlatformWindow(slot *widgetSlot) error {
	if m.platform == nil {
		return nil
	}
	if !slot.platformHandle.Valid() {
		if slot.bindExhausted {
			return nil
		}
		slot.bindAttempts++
		h, err := m.platform.FindWidgetWindow(slot.card.Title())
		if err != nil {
			m.reportError(slot.id, err)
			if !errors.Is(err, platform.ErrWindowNotFound) || slot.bindAttempts >= maxPlatformBindAttempts {
				slot.bindExhausted = true
			}
			return err
		}
		if !h.Valid() {
			m.reportError(slot.id, platform.ErrInvalidWindowHandle)
			slot.bindExhausted = true
			return platform.ErrInvalidWindowHandle
		}
		slot.platformHandle = h
		slot.bindExhausted = false
	}

	h := slot.platformHandle
	var errs []error
	hadHintErr := false

	if !slot.frameHintsApplied {
		if err := m.platform.ApplyWidgetFrameHints(h); err != nil {
			hadHintErr = true
			m.reportError(slot.id, err)
			errs = append(errs, err)
		} else {
			slot.frameHintsApplied = true
		}
	}
	if !slot.shellOwnerAttempted {
		slot.shellOwnerAttempted = true
		if err := m.platform.AttachShellOwner(h); err != nil {
			// Best-effort: Explorer may be restarting or absent in headless runs.
			m.reportError(slot.id, err)
			errs = append(errs, err)
		} else {
			slot.shellOwnerApplied = true
		}
	}
	if !slot.clickThroughSync || slot.clickThroughVal != m.locked {
		if err := m.platform.SetClickThrough(h, m.locked); err != nil {
			hadHintErr = true
			slot.clickThroughSync = false
			m.reportError(slot.id, err)
			errs = append(errs, err)
		} else {
			slot.clickThroughSync = true
			slot.clickThroughVal = m.locked
		}
	}
	if !slot.bottomApplied {
		if err := m.platform.SendToBottom(h); err != nil {
			hadHintErr = true
			m.reportError(slot.id, err)
			errs = append(errs, err)
		} else {
			slot.bottomApplied = true
		}
	}

	if hadHintErr {
		slot.hintAttempts++
	} else {
		slot.hintAttempts = 0
	}
	return errors.Join(errs...)
}

func (m *Manager) handleFrameChange(slot *widgetSlot, seq uint64, frame gfx.Rect) {
	if slot.openSeq != seq || !slot.open {
		return
	}
	x, y, ok := sanitizeFrameOrigin(frame)
	if !ok {
		return
	}
	if slot.opening {
		slot.hasPos = true
		slot.lastX = x
		slot.lastY = y
		return
	}
	if slot.hasPos && slot.lastX == x && slot.lastY == y {
		return
	}

	slot.hasPos = true
	slot.hasExplicitPos = true
	slot.lastX = x
	slot.lastY = y
	slot.pendingMove = true
	slot.pendingX = x
	slot.pendingY = y
	slot.moveGen++
	slot.stopMoveTimer()

	if m.debounce <= 0 {
		m.commitPendingPosition(slot, true)
		return
	}

	slot.pendingDue = time.Now().Add(m.debounce)
	id := slot.id
	gen := slot.moveGen
	inv := slot.invalidator
	slot.moveTimer = time.AfterFunc(m.debounce, func() {
		if inv == nil {
			return
		}
		if !inv.Post(func() { m.flushWidgetPosition(id, seq, gen) }) {
			inv.Invalidate()
		}
	})
}

func (m *Manager) flushWidgetPosition(id model.WidgetID, seq, gen uint64) {
	idx, ok := widgetIndex(id)
	if !ok {
		return
	}
	slot := &m.slots[idx]
	if !slot.open || slot.openSeq != seq || !slot.pendingMove || slot.moveGen != gen {
		return
	}
	m.commitPendingPosition(slot, true)
}

func (m *Manager) commitPendingPosition(slot *widgetSlot, sendToBottom bool) {
	slot.stopMoveTimer()
	x, y := slot.pendingX, slot.pendingY
	slot.pendingMove = false

	if m.onPositionChanged != nil {
		m.onPositionChanged(slot.id, x, y)
	}
	if sendToBottom && slot.open && m.platform != nil && slot.platformHandle.Valid() {
		if err := m.platform.SendToBottom(slot.platformHandle); err != nil {
			slot.bottomApplied = false
			m.reportError(slot.id, err)
		} else {
			slot.bottomApplied = true
		}
	}
}

func (m *Manager) handleClosed(slot *widgetSlot, seq uint64) {
	if slot.openSeq != seq || !slot.open {
		return
	}
	slot.stopMoveTimer()
	if slot.pendingMove {
		m.commitPendingPosition(slot, false)
	}
	slot.openSeq++
	slot.open = false
	slot.opening = false
	slot.window = nil
	slot.invalidator = nil
	slot.resetPlatformState()
	slot.hasExplicitPos = false
	m.openCount--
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

func (m *Manager) reportError(id model.WidgetID, err error) {
	if m.onError != nil && err != nil {
		m.onError(id, err)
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
