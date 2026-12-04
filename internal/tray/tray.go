package tray

import (
	"bytes"
	"fmt"
	"strconv"
	"unicode/utf8"

	"github.com/vivaui/viva/app"

	"murmur/internal/collector"
	"murmur/internal/model"
)

const (
	tooltipBufCap = 96

	menuTitleShowPanel   = "Show Details Panel"
	menuTitleLockWidgets = "Lock Desktop Widgets"
	menuTitlePreferences = "Preferences..."
	menuTitleQuit        = "Quit Murmur"

	menuIDShowPanel   = "panel.toggle"
	menuIDLockWidgets = "widgets.lock"
	menuIDPreferences = "settings.open"
	menuIDQuit        = "app.quit"
)

type styleMenuEntry struct {
	style model.TrayStyle
	title string
	id    string
}

var styleMenuEntries = [...]styleMenuEntry{
	{style: model.StyleBars, title: "Dual Bars", id: "style.bars"},
	{style: model.StyleRing, title: "Concentric Rings", id: "style.ring"},
	{style: model.StyleTextLoad, title: "CPU / Memory %", id: "style.text_load"},
	{style: model.StyleTextNet, title: "Network Speed", id: "style.text_net"},
}

// StyleLabel returns the human-readable menu label for style, or an empty
// string if style is not a supported [model.TrayStyle].
func StyleLabel(style model.TrayStyle) string {
	for _, entry := range styleMenuEntries {
		if entry.style == style {
			return entry.title
		}
	}
	return ""
}

// StatusItemSink is the minimal consumer-side contract natively satisfied by
// [*app.StatusItem]. Unit tests supply an in-memory fake so tray controller
// behavior and allocation budgets can be verified deterministically without
// creating an OS taskbar or menu-bar icon.
type StatusItemSink interface {
	SetIcon(icon app.StatusIcon) error
	SetTooltip(tooltip string)
	RefreshMenu()
	Remove()
}

var _ StatusItemSink = (*app.StatusItem)(nil)

// Callbacks holds UI-thread handlers invoked by [Controller] in response to
// user interactions with the taskbar status item and its native context menu.
// Any nil callback is safely ignored.
type Callbacks struct {
	OnTogglePanel  func(anchor app.StatusAnchor)
	OnStyleChange  func(style model.TrayStyle)
	OnToggleLock   func(locked bool)
	OnOpenSettings func()
	OnQuit         func()
}

// Controller manages the lifecycle, dirty-gated icon pushes, tooltip updates,
// and click handling for Murmur's Viva [app.StatusItem].
//
// UI thread discipline: Controller is NOT safe for concurrent use. Every method
// MUST be called exclusively on the Viva UI main thread (startup callback,
// OnWake, OnClick, or menu OnSelect). Do not copy a Controller after creation.
type Controller struct {
	noCopy        noCopy
	painter       *Painter
	sink          StatusItemSink
	style         model.TrayStyle
	widgetsLocked bool
	callbacks     Callbacks
	lastSnap      collector.Snapshot
	hasSnap       bool
	lastTooltip   string
	tooltipBuf    [tooltipBufCap]byte
	closed        bool
}

// NewController creates a main-thread status item [Controller] wrapping
// painter. A nil painter is lazily allocated via [NewPainter], and an invalid
// initial style falls back to [model.StyleBars].
func NewController(
	painter *Painter,
	style model.TrayStyle,
	widgetsLocked bool,
	callbacks Callbacks,
) *Controller {
	if painter == nil {
		painter = NewPainter()
	}
	if !style.Valid() {
		style = model.StyleBars
	}
	return &Controller{
		painter:       painter,
		style:         style,
		widgetsLocked: widgetsLocked,
		callbacks:     callbacks,
	}
}

// Attach binds the live [*app.StatusItem] (or test [StatusItemSink]) returned
// by [app.Application.AddStatusItem] to c. Calling Attach after [Controller.Close]
// is a no-op.
func (c *Controller) Attach(sink StatusItemSink) {
	if c.closed {
		return
	}
	c.sink = sink
}

// StatusItemConfig builds the initial [app.StatusItemConfig] for
// [app.Application.AddStatusItem] by rendering initialSnap with initialStyle
// into a 32x32 straight-RGBA [app.StatusIcon] and wiring click and dynamic
// native context menu handlers.
//
// If initialStyle is invalid, c retains its current valid style (or falls back
// to [model.StyleBars]). The returned Icon.RGBA holds an independent copy of
// the rendered pixels so subsequent renders on the underlying [Painter] cannot
// alias the startup config buffer.
func (c *Controller) StatusItemConfig(
	initialStyle model.TrayStyle,
	initialSnap collector.Snapshot,
) app.StatusItemConfig {
	if initialStyle.Valid() {
		c.style = initialStyle
	} else {
		c.style = c.effectiveStyle()
	}

	c.lastSnap = initialSnap
	c.hasSnap = true

	rgba, _, _ := c.ensurePainter().RenderStraightRGBA(c.style, initialSnap)
	c.lastTooltip = string(c.formatTooltipBuf(initialSnap))

	return app.StatusItemConfig{
		Tooltip: c.lastTooltip,
		Icon: app.StatusIcon{
			Size: IconSize,
			RGBA: bytes.Clone(rgba),
		},
		OnClick: c.handleClick,
		Menu:    c.BuildMenu,
	}
}

// Update renders snap using the active [model.TrayStyle] and pushes the new
// straight-RGBA icon and hover tooltip to the attached [StatusItemSink] only
// when the quantized visual signature changed.
//
// Steady-state unchanged ticks short-circuit in 0 heap allocations with zero
// status-item IPC calls. Calling Update after [Controller.Close] is a no-op
// returning (false, nil).
func (c *Controller) Update(snap collector.Snapshot) (updated bool, err error) {
	if c.closed {
		return false, nil
	}

	c.lastSnap = snap
	c.hasSnap = true

	style := c.effectiveStyle()
	rgba, changed, err := c.ensurePainter().RenderStraightRGBA(style, snap)
	if err != nil {
		return false, err
	}
	if !changed {
		return false, nil
	}

	if err := c.pushIconAndTooltip(rgba, snap); err != nil {
		return false, err
	}
	return true, nil
}

// Style returns the currently active [model.TrayStyle].
func (c *Controller) Style() model.TrayStyle {
	return c.effectiveStyle()
}

// SetStyle switches the active [model.TrayStyle], immediately re-renders and
// pushes the updated icon when a [StatusItemSink] is attached, and refreshes
// the native context menu checkmarks.
//
// SetStyle does not invoke Callbacks.OnStyleChange so external callers (such as
// the Preferences window) can synchronize tray state without feedback loops.
// Invalid styles return an error wrapping [ErrUnsupportedTrayStyle].
func (c *Controller) SetStyle(style model.TrayStyle) error {
	if !style.Valid() {
		return fmt.Errorf("%w: %d", ErrUnsupportedTrayStyle, uint8(style))
	}
	if style == c.style {
		return nil
	}
	c.style = style

	if c.closed || c.sink == nil {
		return nil
	}

	rgba, changed, err := c.ensurePainter().RenderStraightRGBA(style, c.lastSnap)
	if err != nil {
		return err
	}

	var pushErr error
	if changed {
		pushErr = c.pushIconAndTooltip(rgba, c.lastSnap)
	}
	c.sink.RefreshMenu()
	return pushErr
}

// WidgetsLocked reports whether desktop widgets are currently marked locked
// (click-through).
func (c *Controller) WidgetsLocked() bool {
	return c.widgetsLocked
}

// SetWidgetsLocked updates the desktop widget lock checkmark state and
// refreshes the native menu when the state changed.
//
// SetWidgetsLocked does not invoke Callbacks.OnToggleLock so external callers
// can synchronize tray state without feedback loops.
func (c *Controller) SetWidgetsLocked(locked bool) {
	if c.widgetsLocked == locked {
		return
	}
	c.widgetsLocked = locked
	if !c.closed && c.sink != nil {
		c.sink.RefreshMenu()
	}
}

// BuildMenu constructs the dynamic native context menu snapshot for the
// current controller state. Viva invokes this callback on the UI event-loop
// thread each time the tray menu opens.
//
// The top "Show Details Panel" item is always included so macOS users (where
// Viva routes both mouse buttons to Menu while Menu is set) and Windows/Linux
// context-menu users alike can toggle the anchored details panel directly.
func (c *Controller) BuildMenu() []app.MenuItem {
	activeStyle := c.effectiveStyle()

	items := make([]app.MenuItem, 0, len(styleMenuEntries)+7)
	items = append(items,
		app.MenuItem{
			ID:       menuIDShowPanel,
			Title:    menuTitleShowPanel,
			OnSelect: c.selectShowPanel,
		},
		app.MenuItem{Separator: true},
	)

	for _, entry := range styleMenuEntries {
		style := entry.style
		items = append(items, app.MenuItem{
			ID:      entry.id,
			Title:   entry.title,
			Checked: activeStyle == style,
			OnSelect: func() {
				c.selectStyleFromMenu(style)
			},
		})
	}

	items = append(items,
		app.MenuItem{Separator: true},
		app.MenuItem{
			ID:       menuIDLockWidgets,
			Title:    menuTitleLockWidgets,
			Checked:  c.widgetsLocked,
			OnSelect: c.selectToggleLock,
		},
		app.MenuItem{
			ID:       menuIDPreferences,
			Title:    menuTitlePreferences,
			OnSelect: c.selectOpenSettings,
		},
		app.MenuItem{Separator: true},
		app.MenuItem{
			ID:       menuIDQuit,
			Title:    menuTitleQuit,
			OnSelect: c.selectQuit,
		},
	)

	return items
}

// Tooltip returns the last formatted hover tooltip text.
func (c *Controller) Tooltip() string {
	return c.lastTooltip
}

// Close removes the attached status item from the OS status area. Close is
// idempotent; subsequent calls are no-ops.
func (c *Controller) Close() {
	if c.closed {
		return
	}
	c.closed = true
	if c.sink != nil {
		c.sink.Remove()
	}
}

func (c *Controller) handleClick(click app.StatusClick) {
	if c.closed {
		return
	}
	// Critical Viva WindowPanel guard: when the user clicks the tray icon while
	// the anchored panel is open, the OS/Viva dismisses the panel on focus loss
	// before delivering this click with PanelDismissed == true. Ignore it so
	// clicking to dismiss never immediately re-opens the panel.
	if click.PanelDismissed {
		return
	}
	if c.callbacks.OnTogglePanel != nil {
		c.callbacks.OnTogglePanel(click.Anchor)
	}
}

func (c *Controller) selectShowPanel() {
	if c.closed {
		return
	}
	if c.callbacks.OnTogglePanel != nil {
		c.callbacks.OnTogglePanel(app.StatusAnchor{})
	}
}

func (c *Controller) selectStyleFromMenu(style model.TrayStyle) {
	if c.closed || c.effectiveStyle() == style {
		return
	}
	_ = c.SetStyle(style)
	if c.callbacks.OnStyleChange != nil {
		c.callbacks.OnStyleChange(style)
	}
}

func (c *Controller) selectToggleLock() {
	if c.closed {
		return
	}
	next := !c.widgetsLocked
	c.SetWidgetsLocked(next)
	if c.callbacks.OnToggleLock != nil {
		c.callbacks.OnToggleLock(next)
	}
}

func (c *Controller) selectOpenSettings() {
	if c.closed {
		return
	}
	if c.callbacks.OnOpenSettings != nil {
		c.callbacks.OnOpenSettings()
	}
}

func (c *Controller) selectQuit() {
	if c.closed {
		return
	}
	if c.callbacks.OnQuit != nil {
		c.callbacks.OnQuit()
	}
}

func (c *Controller) pushIconAndTooltip(rgba []byte, snap collector.Snapshot) error {
	if c.sink != nil {
		if err := c.sink.SetIcon(app.StatusIcon{Size: IconSize, RGBA: rgba}); err != nil {
			// Invalidate cached signature so the next tick retries pushing the icon.
			c.painter.Reset()
			return fmt.Errorf("tray: set status icon: %w", err)
		}
	}
	c.syncTooltip(snap)
	return nil
}

func (c *Controller) syncTooltip(snap collector.Snapshot) {
	next := c.formatTooltipBuf(snap)
	if bytesEqualString(c.lastTooltip, next) {
		return
	}
	c.lastTooltip = string(next)
	if c.sink != nil {
		c.sink.SetTooltip(c.lastTooltip)
	}
}

func (c *Controller) ensurePainter() *Painter {
	if c.painter == nil {
		c.painter = NewPainter()
	}
	return c.painter
}

func (c *Controller) effectiveStyle() model.TrayStyle {
	if c.style.Valid() {
		return c.style
	}
	c.style = model.StyleBars
	return c.style
}

func (c *Controller) formatTooltipBuf(snap collector.Snapshot) []byte {
	buf := c.tooltipBuf[:0]
	buf = append(buf, "Murmur — CPU "...)
	buf = strconv.AppendInt(buf, int64(quantizePercent(snap.CPU.TotalPercent)), 10)
	buf = append(buf, "% · MEM "...)
	buf = strconv.AppendInt(buf, int64(quantizePercent(snap.Memory.UsedPercent)), 10)
	buf = append(buf, "% · "...)
	buf = appendCompactRateTrimmed(buf, '↑', snap.Network.UploadBytesPerSec)
	buf = append(buf, ' ')
	buf = appendCompactRateTrimmed(buf, '↓', snap.Network.DownloadBytesPerSec)
	return buf
}

func appendCompactRateTrimmed(dst []byte, arrow rune, bytesPerSec float64) []byte {
	cells := FormatCompactRateRunes(arrow, bytesPerSec)
	dst = utf8.AppendRune(dst, cells[0])
	for _, r := range cells[1:] {
		if r != ' ' {
			dst = append(dst, byte(r))
		}
	}
	return dst
}

// bytesEqualString compares s and b byte-for-byte without heap allocations
// regardless of compiler string-conversion optimizations.
func bytesEqualString(s string, b []byte) bool {
	if len(s) != len(b) {
		return false
	}
	for i, c := range b {
		if s[i] != c {
			return false
		}
	}
	return true
}
