package tray

import (
	"bytes"
	"fmt"
	"strconv"
	"unicode/utf8"

	"github.com/vivaui/viva/app"

	"murmur/internal/collector"
	"murmur/internal/i18n"
	"murmur/internal/model"
	"murmur/internal/ui/theme"
)

const (
	tooltipBufCap = 128

	menuIDShowPanel   = "panel.toggle"
	menuIDLockWidgets = "widgets.lock"
	menuIDPreferences = "settings.open"
	menuIDQuit        = "app.quit"
)

type styleMenuEntry struct {
	style model.TrayStyle
	id    string
}

var styleMenuEntries = [...]styleMenuEntry{
	{style: model.StyleBars, id: "style.bars"},
	{style: model.StyleRing, id: "style.ring"},
	{style: model.StyleTextLoad, id: "style.text_load"},
	{style: model.StyleTextNet, id: "style.text_net"},
}

// StyleLabel returns the default English menu label for style, or an empty
// string if style is not a supported [model.TrayStyle].
func StyleLabel(style model.TrayStyle) string {
	return i18n.EN.TrayStyleLabel(style)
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

// Controller manages the lifecycle, dirty-gated icon pushes, independent
// zero-allocation hover tooltip updates, click handling, and dynamic native
// context menu for Murmur's Viva [app.StatusItem].
//
// Platform interaction semantics (Viva v0.6.10):
//   - Windows & Linux: primary activation invokes [app.StatusItemConfig.OnClick]
//     with a populated [app.StatusClick.Anchor] for positioning the anchored
//     details panel, while secondary clicks open [app.StatusItemConfig.Menu].
//   - macOS: whenever [app.StatusItemConfig.Menu] is non-nil, Viva routes both
//     primary and secondary clicks to the native menu and does not invoke
//     OnClick. "Show Details Panel" in the menu invokes
//     [Callbacks.OnTogglePanel] with a zero [app.StatusAnchor] for macOS
//     preview positioning since [app.MenuItem.OnSelect] carries no click anchor.
//
// UI thread discipline: Controller is NOT safe for concurrent use. Every method
// MUST be called exclusively on the Viva UI main thread (startup callback,
// OnWake, OnClick, or menu OnSelect). Do not copy a Controller after creation.
type Controller struct {
	noCopy           noCopy
	painter          *Painter
	sink             StatusItemSink
	cat              *i18n.Catalog
	style            model.TrayStyle
	netUnit          model.NetUnit
	widgetsLocked    bool
	callbacks        Callbacks
	lastSnap         collector.Snapshot
	hasSnap          bool
	lastTooltip      string
	lastTooltipBytes [tooltipBufCap]byte
	lastTooltipLen   int
	tooltipBuf       [tooltipBufCap]byte
	pendingIcon      bool
	pendingTooltip   bool
	pendingMenu      bool
	closed           bool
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
		cat:           i18n.EN,
		style:         style,
		netUnit:       painter.NetUnit(),
		widgetsLocked: widgetsLocked,
		callbacks:     callbacks,
	}
}

// Attach binds the live [*app.StatusItem] (or test [StatusItemSink]) returned
// by [app.Application.AddStatusItem] to c. If any [Controller.Update],
// [Controller.SetStyle], or [Controller.SetWidgetsLocked] changes arrived after
// [Controller.StatusItemConfig] (or before Attach), Attach immediately flushes
// the latest icon, tooltip, and menu refresh to sink. Calling Attach after
// [Controller.Close] is a no-op.
func (c *Controller) Attach(sink StatusItemSink) {
	if c.closed {
		return
	}
	c.sink = sink
	if c.sink == nil {
		return
	}

	if c.pendingIcon {
		rgba, _, err := c.ensurePainter().RenderStraightRGBA(c.effectiveStyle(), c.lastSnap)
		if err == nil {
			if setErr := c.sink.SetIcon(app.StatusIcon{Size: IconSize, RGBA: rgba}); setErr != nil {
				c.painter.Reset()
			} else {
				c.pendingIcon = false
			}
		}
	}

	if c.pendingTooltip {
		c.sink.SetTooltip(c.lastTooltip)
		c.pendingTooltip = false
	}

	if c.pendingMenu {
		c.sink.RefreshMenu()
		c.pendingMenu = false
	}
}

// StatusItemConfig builds the initial [app.StatusItemConfig] for
// [app.Application.AddStatusItem] by rendering initialSnap with initialStyle
// into a 32x32 straight-RGBA [app.StatusIcon] and wiring click and dynamic
// native context menu handlers.
//
// On Windows and Linux, Viva invokes OnClick on primary activation with a
// populated [app.StatusClick.Anchor] and opens Menu on secondary activation.
// On macOS (Viva v0.6.10), setting Menu causes both mouse buttons to open the
// native menu instead of calling OnClick, so users open the details panel via
// the top "Show Details Panel" menu entry (which passes a zero
// [app.StatusAnchor]).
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
	c.setCachedTooltip(c.formatTooltipBuf(initialSnap))
	c.pendingIcon = false
	c.pendingTooltip = false
	c.pendingMenu = false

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

// Update renders snap using the active [model.TrayStyle] and independently
// dirty-gates the taskbar icon and hover tooltip:
//   - [StatusItemSink.SetIcon] is called ONLY when [Painter.RenderStraightRGBA]
//     reports a changed quantized icon signature.
//   - [StatusItemSink.SetTooltip] is called ONLY when the formatted tooltip
//     bytes differ from the previously published tooltip, so styles that hide
//     some metrics (such as [model.StyleTextNet] or [model.StyleBars]) keep
//     hover tooltips fresh without forcing redundant icon redraws.
//
// Steady-state unchanged ticks short-circuit in 0 heap allocations with zero
// status-item IPC calls. Update reports updated == true if either the icon or
// tooltip changed. Calling Update after [Controller.Close] is a no-op
// returning (false, nil).
func (c *Controller) Update(snap collector.Snapshot) (updated bool, err error) {
	if c.closed {
		return false, nil
	}

	c.lastSnap = snap
	c.hasSnap = true

	style := c.effectiveStyle()
	rgba, iconChanged, err := c.ensurePainter().RenderStraightRGBA(style, snap)
	if err != nil {
		return false, err
	}

	if iconChanged {
		if c.sink != nil {
			if err := c.sink.SetIcon(app.StatusIcon{Size: IconSize, RGBA: rgba}); err != nil {
				// Invalidate cached signature so the next tick retries pushing the icon.
				c.painter.Reset()
				return false, fmt.Errorf("tray: set status icon: %w", err)
			}
			c.pendingIcon = false
		} else {
			c.pendingIcon = true
		}
	}

	tooltipChanged := c.syncTooltip(snap)
	return iconChanged || tooltipChanged, nil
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

	if c.closed {
		return nil
	}
	if c.sink == nil {
		c.pendingIcon = true
		c.pendingMenu = true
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
	c.pendingMenu = false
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
	if c.closed {
		return
	}
	if c.sink != nil {
		c.sink.RefreshMenu()
		c.pendingMenu = false
		return
	}
	c.pendingMenu = true
}

// Catalog returns the active localization catalog, defaulting to [i18n.EN].
func (c *Controller) Catalog() *i18n.Catalog {
	return c.catalog()
}

// SetCatalog switches the active localization catalog for the tray context
// menu and hover tooltip. A nil cat falls back to [i18n.EN]. When the catalog
// changes, SetCatalog refreshes the formatted hover tooltip and triggers
// [StatusItemSink.RefreshMenu] (or marks them pending until [Controller.Attach]).
func (c *Controller) SetCatalog(cat *i18n.Catalog) {
	if cat == nil {
		cat = i18n.EN
	}
	if c.catalog() == cat {
		return
	}
	c.cat = cat
	if c.closed {
		return
	}
	if c.hasSnap {
		c.syncTooltip(c.lastSnap)
	} else {
		c.lastTooltipLen = 0
		c.lastTooltip = ""
	}
	if c.sink != nil {
		c.sink.RefreshMenu()
		c.pendingMenu = false
		return
	}
	c.pendingMenu = true
}

// NetUnit returns the active network throughput unit, defaulting to
// [model.NetUnitBytes].
func (c *Controller) NetUnit() model.NetUnit {
	return c.effectiveNetUnit()
}

// SetNetUnit switches the active network throughput unit ([model.NetUnitBytes]
// or [model.NetUnitBits]) for both the [model.StyleTextNet] icon and hover
// tooltip. An invalid unit falls back to [model.NetUnitBytes]. When the unit
// changes, SetNetUnit immediately re-renders the icon (if changed) and
// refreshes the hover tooltip without invoking external callbacks.
func (c *Controller) SetNetUnit(unit model.NetUnit) {
	if !unit.Valid() {
		unit = model.NetUnitBytes
	}
	if c.effectiveNetUnit() == unit {
		return
	}
	c.netUnit = unit
	c.ensurePainter().SetNetUnit(unit)

	if c.closed {
		return
	}
	if !c.hasSnap {
		c.lastTooltipLen = 0
		c.lastTooltip = ""
		return
	}

	rgba, iconChanged, err := c.ensurePainter().RenderStraightRGBA(c.effectiveStyle(), c.lastSnap)
	if err == nil && iconChanged {
		if c.sink != nil {
			if setErr := c.sink.SetIcon(app.StatusIcon{Size: IconSize, RGBA: rgba}); setErr != nil {
				c.painter.Reset()
			} else {
				c.pendingIcon = false
			}
		} else {
			c.pendingIcon = true
		}
	}
	c.syncTooltip(c.lastSnap)
}

// BuildMenu constructs the dynamic native context menu snapshot for the
// current controller state. Viva invokes this callback on the UI event-loop
// thread each time the tray menu opens.
//
// The top "Show Details Panel" item is always included because on macOS
// (Viva v0.6.10), setting Menu routes both primary and secondary mouse clicks
// to the menu instead of OnClick. Selecting it passes a zero [app.StatusAnchor]
// (used for macOS preview fallback positioning), whereas primary clicks on
// Windows/Linux deliver a live tray anchor via OnClick.
func (c *Controller) BuildMenu() []app.MenuItem {
	activeStyle := c.effectiveStyle()
	cat := c.catalog()

	items := make([]app.MenuItem, 0, len(styleMenuEntries)+7)
	items = append(items,
		app.MenuItem{
			ID:       menuIDShowPanel,
			Title:    cat.MenuShowPanel,
			OnSelect: c.selectShowPanel,
		},
		app.MenuItem{Separator: true},
	)

	for _, entry := range styleMenuEntries {
		style := entry.style
		items = append(items, app.MenuItem{
			ID:      entry.id,
			Title:   cat.TrayStyleLabel(style),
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
			Title:    cat.MenuLockWidgets,
			Checked:  c.widgetsLocked,
			OnSelect: c.selectToggleLock,
		},
		app.MenuItem{
			ID:       menuIDPreferences,
			Title:    cat.MenuPreferences,
			OnSelect: c.selectOpenSettings,
		},
		app.MenuItem{Separator: true},
		app.MenuItem{
			ID:       menuIDQuit,
			Title:    cat.MenuQuit,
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
		// MenuItem.OnSelect has no StatusClick anchor; pass zero StatusAnchor
		// (required for macOS preview where Menu handles both click buttons).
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
		c.pendingIcon = false
	} else {
		c.pendingIcon = true
	}
	_ = c.syncTooltip(snap)
	return nil
}

func (c *Controller) setCachedTooltip(b []byte) {
	b = truncateUTF8(b, len(c.lastTooltipBytes))
	c.lastTooltipLen = copy(c.lastTooltipBytes[:], b)
	c.lastTooltip = string(c.lastTooltipBytes[:c.lastTooltipLen])
}

func (c *Controller) syncTooltip(snap collector.Snapshot) bool {
	next := truncateUTF8(c.formatTooltipBuf(snap), len(c.lastTooltipBytes))
	if bytes.Equal(c.lastTooltipBytes[:c.lastTooltipLen], next) {
		return false
	}
	c.setCachedTooltip(next)
	if c.sink != nil {
		c.sink.SetTooltip(c.lastTooltip)
		c.pendingTooltip = false
	} else {
		c.pendingTooltip = true
	}
	return true
}

// truncateUTF8 returns the longest valid UTF-8 prefix of b whose byte length
// does not exceed maxBytes without allocating.
func truncateUTF8(b []byte, maxBytes int) []byte {
	if maxBytes <= 0 {
		return b[:0]
	}
	if len(b) > maxBytes {
		b = b[:maxBytes]
	}
	i := len(b)
	for i > 0 && !utf8.RuneStart(b[i-1]) {
		i--
	}
	if i == 0 {
		return b[:0]
	}
	start := i - 1
	r, size := utf8.DecodeRune(b[start:])
	if r == utf8.RuneError && size == 1 && !utf8.FullRune(b[start:]) {
		return b[:start]
	}
	return b
}

func appendBoundedString(dst []byte, s string, limit int) []byte {
	rem := limit - len(dst)
	if rem <= 0 {
		return dst
	}
	if len(s) > rem {
		s = s[:rem]
	}
	return append(dst, s...)
}

func appendBoundedInt(dst []byte, v int64, limit int) []byte {
	var scratch [24]byte
	num := strconv.AppendInt(scratch[:0], v, 10)
	rem := limit - len(dst)
	if rem <= 0 {
		return dst
	}
	if len(num) > rem {
		num = num[:rem]
	}
	return append(dst, num...)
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

func (c *Controller) effectiveNetUnit() model.NetUnit {
	if c.netUnit.Valid() {
		return c.netUnit
	}
	c.netUnit = model.NetUnitBytes
	return c.netUnit
}

func (c *Controller) catalog() *i18n.Catalog {
	if c.cat == nil {
		return i18n.EN
	}
	return c.cat
}

func (c *Controller) formatTooltipBuf(snap collector.Snapshot) []byte {
	cat := c.catalog()
	buf := c.tooltipBuf[:0]
	buf = appendBoundedString(buf, cat.AppName, tooltipBufCap)
	buf = appendBoundedString(buf, " — ", tooltipBufCap)
	buf = appendBoundedString(buf, cat.TooltipCPULabel, tooltipBufCap)
	buf = appendBoundedString(buf, " ", tooltipBufCap)
	buf = appendBoundedInt(buf, int64(quantizePercent(snap.CPU.TotalPercent)), tooltipBufCap)
	buf = appendBoundedString(buf, "% · ", tooltipBufCap)
	buf = appendBoundedString(buf, cat.TooltipMemoryLabel, tooltipBufCap)
	buf = appendBoundedString(buf, " ", tooltipBufCap)
	buf = appendBoundedInt(buf, int64(quantizePercent(snap.Memory.UsedPercent)), tooltipBufCap)
	buf = appendBoundedString(buf, "% · ", tooltipBufCap)
	var rateScratch [theme.ScratchSize + 4]byte
	unit := c.effectiveNetUnit()
	up := appendTooltipRate(rateScratch[:0], '↑', snap.Network.UploadBytesPerSec, unit)
	buf = appendBoundedBytes(buf, up, tooltipBufCap)
	buf = appendBoundedString(buf, " ", tooltipBufCap)
	down := appendTooltipRate(rateScratch[:0], '↓', snap.Network.DownloadBytesPerSec, unit)
	buf = appendBoundedBytes(buf, down, tooltipBufCap)
	return truncateUTF8(buf, tooltipBufCap)
}

func appendBoundedBytes(dst, src []byte, limit int) []byte {
	rem := limit - len(dst)
	if rem <= 0 {
		return dst
	}
	if len(src) > rem {
		src = src[:rem]
	}
	return append(dst, src...)
}

func appendTooltipRate(dst []byte, arrow rune, bytesPerSec float64, unit model.NetUnit) []byte {
	if unit == model.NetUnitBits {
		dst = utf8.AppendRune(dst, arrow)
		return theme.AppendRateWithUnit(dst, bytesPerSec, unit)
	}
	return appendCompactRateTrimmed(dst, arrow, bytesPerSec)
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
