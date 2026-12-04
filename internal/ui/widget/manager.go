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
	"murmur/internal/model"
	"murmur/internal/platform"
)

const (
	// DefaultPositionDebounce is the default settle window after a desktop
	// widget drag before [Options.OnPositionChanged] is invoked.
	DefaultPositionDebounce = 300 * time.Millisecond

	widgetCount             = 4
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

	// OnPositionChanged is invoked on the UI thread once a dragged widget's
	// origin settles (or synchronously before closing a widget with an unsaved
	// drag). Coordinates are rounded to whole logical pixels and clamped to
	// [config.MinWidgetCoord, config.MaxWidgetCoord].
	OnPositionChanged func(id model.WidgetID, x, y int)

	// OnError receives non-fatal window-opening or platform-patching errors
	// (such as AttachShellOwner returning ErrShellOwnerUnavailable while
	// Explorer is restarting).
	OnError func(id model.WidgetID, err error)
}

type widgetCard interface {
	ID() model.WidgetID
	Title() string
	Locked() bool
	SetLocked(locked bool) bool
	SetTransparent(active bool) bool
	SetBackdropActive(active bool) bool
	OpaqueFallback() bool
	Apply(snap *collector.Snapshot, history HistoryViews) bool
	PageConfig() ui.PageConfig
	WindowConfig(placement config.WidgetPlacement) app.Config
}

type widgetSlot struct {
	id   model.WidgetID
	card widgetCard

	open        bool
	openSeq     uint64
	window      WindowHandle
	invalidator *app.Invalidator

	platformHandle platform.WindowHandle
	platformBound  bool
	bindAttempts   int

	hasPos      bool
	lastX       int
	lastY       int
	pendingMove bool
	pendingX    int
	pendingY    int
	pendingDue  time.Time
	moveGen     uint64
	moveTimer   *time.Timer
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
	debounce          time.Duration
	onPositionChanged func(id model.WidgetID, x, y int)
	onError           func(id model.WidgetID, err error)

	cpu  *CPUCard
	mem  *MemoryCard
	net  *NetworkCard
	disk *DiskCard

	slots     [widgetCount]widgetSlot
	openCount int
	locked    bool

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

	m := &Manager{
		opener:            opts.Opener,
		platform:          opts.Platform,
		debounce:          debounce,
		onPositionChanged: opts.OnPositionChanged,
		onError:           opts.OnError,
		cpu:               cpu,
		mem:               mem,
		net:               net,
		disk:              disk,
	}
	m.slots = [widgetCount]widgetSlot{
		{id: model.WidgetCPU, card: cpu},
		{id: model.WidgetMemory, card: mem},
		{id: model.WidgetNetwork, card: net},
		{id: model.WidgetDisk, card: disk},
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

// SyncConfig reconciles open/closed widget windows and lock state against cfg.
// Newly enabled widgets open at their saved [config.WidgetPlacement] (setting
// app.Config.Origin when HasPosition is true); newly disabled widgets flush
// any pending dragged coordinates and close.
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
			m.closeSlot(slot)
		}
	}

	if m.locked != normalized.WidgetsLocked {
		if err := m.SetLocked(normalized.WidgetsLocked); err != nil {
			errs = append(errs, err)
		}
	}

	for i := range m.slots {
		slot := &m.slots[i]
		placement := normalized.Widgets[slot.id]
		if placement.Enabled && !slot.open {
			if err := m.openSlot(slot, placement); err != nil {
				errs = append(errs, err)
			}
		}
	}

	return errors.Join(errs...)
}

// SetLocked updates click-through lock state across all widgets. For currently
// open widgets, it updates [platform.WidgetWindowManager.SetClickThrough]
// (re-applying SendToBottom when unlocking) and invalidates each open page so
// drag regions and borders reflect the new lock state immediately.
func (m *Manager) SetLocked(locked bool) error {
	if m.locked == locked {
		return nil
	}
	m.locked = locked

	var errs []error
	for i := range m.slots {
		slot := &m.slots[i]
		slot.card.SetLocked(locked)
		if !slot.open {
			continue
		}
		if m.platform != nil && slot.platformHandle.Valid() {
			if err := m.platform.SetClickThrough(slot.platformHandle, locked); err != nil {
				m.reportError(slot.id, err)
				errs = append(errs, err)
			}
			if !locked {
				if err := m.platform.SendToBottom(slot.platformHandle); err != nil {
					m.reportError(slot.id, err)
					errs = append(errs, err)
				}
			}
		}
		if slot.invalidator != nil {
			slot.invalidator.Invalidate()
		}
	}
	return errors.Join(errs...)
}

// ReattachShellOwners re-applies [platform.WidgetWindowManager.AttachShellOwner]
// and [platform.WidgetWindowManager.SendToBottom] across all open, bound
// widgets (for example after Explorer restarts and broadcasts TaskbarCreated).
func (m *Manager) ReattachShellOwners() error {
	if m.platform == nil {
		return nil
	}
	var errs []error
	for i := range m.slots {
		slot := &m.slots[i]
		if !slot.open || !slot.platformHandle.Valid() {
			continue
		}
		if err := m.platform.AttachShellOwner(slot.platformHandle); err != nil {
			m.reportError(slot.id, err)
			errs = append(errs, err)
		}
		if err := m.platform.SendToBottom(slot.platformHandle); err != nil {
			m.reportError(slot.id, err)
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

// FlushDuePositions commits any debounced widget position updates whose settle
// deadline has elapsed. It is also invoked automatically on each widget's
// OnWake callback.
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
			m.closeSlot(slot)
		}
	}
}

func (m *Manager) openSlot(slot *widgetSlot, placement config.WidgetPlacement) error {
	if m.opener == nil {
		err := fmt.Errorf("%w: cannot open %s widget", ErrNilWindowOpener, slot.id)
		m.reportError(slot.id, err)
		return err
	}

	slot.card.SetLocked(m.locked)
	slot.card.SetTransparent(true)
	slot.card.SetBackdropActive(true)
	if m.hasLastSnap {
		slot.card.Apply(&m.lastSnap, m.lastHistory)
	}

	seq := slot.openSeq + 1
	inv := new(app.Invalidator)

	winCfg := slot.card.WindowConfig(placement)
	winCfg.Invalidator = inv
	winCfg.OnTransparentChange = func(active bool) {
		if slot.openSeq != seq || !slot.open {
			return
		}
		if slot.card.SetTransparent(active) {
			inv.Invalidate()
		}
	}
	winCfg.OnBackdropChange = func(active bool) {
		if slot.openSeq != seq || !slot.open {
			return
		}
		if slot.card.SetBackdropActive(active) {
			inv.Invalidate()
		}
	}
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
	slot.invalidator = inv
	slot.platformHandle = 0
	slot.platformBound = false
	slot.bindAttempts = 0
	slot.pendingMove = false
	slot.hasPos = placement.HasPosition
	slot.lastX = placement.X
	slot.lastY = placement.Y
	m.openCount++

	win, err := m.opener.OpenWindow(winCfg, slot.card.PageConfig())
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
	// OpenWindow.
	if slot.openSeq == seq && slot.open {
		slot.window = win
		if !slot.hasPos {
			if frame, ok := win.Frame(); ok {
				if x, y, valid := sanitizeFrameOrigin(frame); valid {
					slot.hasPos = true
					slot.lastX = x
					slot.lastY = y
				}
			}
		}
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
	slot.window = nil
	slot.invalidator = nil
	slot.platformHandle = 0
	slot.platformBound = false
	slot.bindAttempts = 0
	slot.pendingMove = false
	m.openCount--
}

func (m *Manager) closeSlot(slot *widgetSlot) {
	if !slot.open {
		return
	}
	slot.stopMoveTimer()
	if slot.pendingMove {
		m.commitPendingPosition(slot, false)
	}

	win := slot.window
	slot.openSeq++
	slot.open = false
	slot.window = nil
	slot.invalidator = nil
	slot.platformHandle = 0
	slot.platformBound = false
	slot.bindAttempts = 0
	m.openCount--

	if win != nil && !win.Closed() {
		win.Close()
	}
}

func (m *Manager) handleWake(slot *widgetSlot, seq uint64) {
	if slot.openSeq != seq || !slot.open {
		return
	}
	if m.platform != nil && !slot.platformBound {
		m.bindPlatformWindow(slot)
	}
	if slot.pendingMove && !time.Now().Before(slot.pendingDue) {
		m.commitPendingPosition(slot, true)
	}
}

func (m *Manager) bindPlatformWindow(slot *widgetSlot) {
	slot.bindAttempts++
	h, err := m.platform.FindWidgetWindow(slot.card.Title())
	if err != nil {
		m.reportError(slot.id, err)
		if !errors.Is(err, platform.ErrWindowNotFound) || slot.bindAttempts >= maxPlatformBindAttempts {
			slot.platformBound = true
		}
		return
	}
	if !h.Valid() {
		m.reportError(slot.id, platform.ErrInvalidWindowHandle)
		slot.platformBound = true
		return
	}

	slot.platformHandle = h
	slot.platformBound = true

	if err := m.platform.ApplyWidgetFrameHints(h); err != nil {
		m.reportError(slot.id, err)
	}
	if err := m.platform.AttachShellOwner(h); err != nil {
		// Best-effort: Explorer may be restarting or absent in headless runs.
		m.reportError(slot.id, err)
	}
	if err := m.platform.SetClickThrough(h, m.locked); err != nil {
		m.reportError(slot.id, err)
	}
	if err := m.platform.SendToBottom(h); err != nil {
		m.reportError(slot.id, err)
	}
}

func (m *Manager) handleFrameChange(slot *widgetSlot, seq uint64, frame gfx.Rect) {
	if slot.openSeq != seq || !slot.open {
		return
	}
	x, y, ok := sanitizeFrameOrigin(frame)
	if !ok {
		return
	}
	if slot.hasPos && slot.lastX == x && slot.lastY == y {
		return
	}

	slot.hasPos = true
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
			m.reportError(slot.id, err)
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
	slot.window = nil
	slot.invalidator = nil
	slot.platformHandle = 0
	slot.platformBound = false
	slot.bindAttempts = 0
	m.openCount--
}

func (m *Manager) reportError(id model.WidgetID, err error) {
	if m.onError != nil && err != nil {
		m.onError(id, err)
	}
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
