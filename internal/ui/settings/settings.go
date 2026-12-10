// Package settings implements Murmur's native Preferences window using Viva.
//
// Threading & ownership: [Settings] and all of its methods belong strictly to
// the Viva UI main thread (matching [github.com/vivaui/viva/ui]'s threading
// model). All user interactions live-apply immediately by invoking
// [Callbacks.OnChange] with an isolated [config.Config.Clone] rather than
// requiring an explicit Save button.
package settings

import (
	"runtime"
	"slices"
	"strconv"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"murmur/internal/config"
	"murmur/internal/i18n"
	"murmur/internal/model"
	"murmur/internal/platform"
	"murmur/internal/ui/theme"
)

const (
	// WindowTitle is the default English title of Murmur's Preferences window.
	WindowTitle = "Murmur Preferences"

	// AutoStartPreviewNotice is the default English notice shown inline under
	// the Startup section on non-Windows hosts where OS login registration runs
	// in preview mode.
	AutoStartPreviewNotice = "Preview mode: saved to config; Windows HKCU startup applies on Windows."

	// AutoStartSupportedNotice is the default English notice shown inline under
	// the Startup section on Windows when no error is active.
	AutoStartSupportedNotice = "User-mode Windows startup (HKCU Run, no admin rights required)."
)

var (
	trayStyleChoices      = [4]model.TrayStyle{model.StyleBars, model.StyleRing, model.StyleTextLoad, model.StyleTextNet}
	sampleIntervalChoices = [4]int{500, 1000, 2000, 5000}
	netUnitChoices        = []model.NetUnit{model.NetUnitBytes, model.NetUnitBits}
	widgetLayoutChoices   = []model.WidgetLayout{model.WidgetLayoutCard, model.WidgetLayoutBar}
	widgetPositionChoices = []string{"default", "top_left", "top_right", "bottom_left", "bottom_right"}
	widgetChoices         = [5]model.WidgetID{model.WidgetCPU, model.WidgetGPU, model.WidgetMemory, model.WidgetNetwork, model.WidgetDisk}
	themeChoices          = []model.ThemeMode{model.ThemeAuto, model.ThemeDark, model.ThemeLight}
	themeChoiceIcons      = []gfx.Icon{theme.IconMonitor, theme.IconMoon, theme.IconSun}
	languageChoices       = []model.Language{model.LangAuto, model.LangZH, model.LangEN}
)

// GPUOption identifies a selectable hardware GPU adapter in Preferences.
type GPUOption struct {
	ID   string
	Name string
}

// Callbacks wires user preference edits from [Settings] back to the
// application coordinator. Any nil callback is safely ignored.
//
// Non-blocking & Viva re-entrancy contract: every callback in Callbacks runs
// synchronously inside Viva's Page.View frame declaration on the UI/paint
// thread. Implementations MUST NOT block (dispatch slow or synchronous I/O such
// as [config.Save] to a background goroutine) and MUST NOT open, close, or
// mutate native windows synchronously (which can trigger nested WM_ACTIVATE /
// OnDeactivate re-entry inside Paint); defer window operations via
// [app.Application.Post].
type Callbacks struct {
	// OnChange runs synchronously inside Viva's Page.View pass immediately after
	// any preference mutation with a normalized deep copy of the updated
	// configuration. It MUST NOT block or synchronously open/close/mutate native
	// windows (defer window updates via app.Application.Post and hand config
	// persistence to a background saver goroutine).
	OnChange func(config.Config)

	// OnResetWidgetPositions runs synchronously inside Viva's Page.View pass
	// after the user clicks "Reset Widget Positions", at least one widget had a
	// saved position to clear, and [Settings] has emitted the updated
	// configuration through OnChange. It MUST NOT block or synchronously
	// close/reopen native windows (defer via app.Application.Post).
	OnResetWidgetPositions func()

	// OnSnapWidgetCorner runs synchronously inside Viva's Page.View pass when
	// the user selects a screen corner preset from the desktop widget Position
	// selector. Implementations MUST NOT block or synchronously close/reopen
	// native widget windows (defer via app.Application.Post).
	OnSnapWidgetCorner func(model.WidgetCorner)

	// OnToggleAutoStart runs synchronously inside Viva's Page.View pass when the
	// user toggles "Launch at Login". Implementations MUST remain fast,
	// non-blocking, and free of native window mutations (for example local
	// user-mode HKCU registry updates). If it returns a non-nil error,
	// [Settings] rolls back Config.AutoStart to its previous value, displays the
	// error inline in the Startup section, and suppresses OnChange.
	OnToggleAutoStart func(bool) error
}

// Settings holds the UI-thread-owned state and Viva page declaration for
// Murmur's Preferences window.
//
// Construct with [New] and use exclusively on the Viva UI main thread.
type Settings struct {
	cfg                    config.Config
	widgetEnabled          [len(widgetChoices)]bool
	callbacks              Callbacks
	pal                    theme.Palette
	theme                  gfx.Theme
	cat                    *i18n.Catalog
	inv                    *app.Invalidator
	iconsLoaded            bool
	windowIcon             app.WindowIcon
	iconBitmap             gfx.Bitmap
	trayPreviews           [len(trayStyleChoices)]gfx.Bitmap
	trayNetBitsPreview     gfx.Bitmap
	borderColorFn          func() app.Color
	windowControlsFn       func() app.WindowControlsStyle
	intervalCaption        string
	intervalCaptionMS      int
	langAutoHitLabel       string
	trayStyleFocusIdx      int
	sampleIntervalFocusIdx int
	netUnitFocusIdx        int
	widgetLayoutFocusIdx   int
	themeFocusIdx          int
	langFocusIdx           int
	sampleIntervalIDs      [len(sampleIntervalChoices)]gfx.ID
	availableAdapters      []string
	adapterChoices         []string
	availableVolumes       []string
	volumeChoices          []string
	availableGPUs          []GPUOption
	gpuChoices             []string
	selectionLabelFn       func(string) string
	gpuLabelFn             func(string) string
	widgetPosLabelFn       func(string) string
	widgetPosPreset        string
	languageHitLabelFn     func(model.Language) string
	autoStartSupported     bool
	autoStartStatus        string
	autoStartErrorSummary  string
	autoStartAlertText     string
	autoStartIsError       bool
}

// New initializes a [Settings] model with a normalized clone of initial and
// constructs Murmur's opaque dark Viva theme once for the lifetime of the
// model.
func New(initial config.Config, cb Callbacks) *Settings {
	cfg := initial.Clone()
	cfg.Normalize()

	pal := theme.DarkPalette()
	s := &Settings{
		cfg:                    cfg,
		callbacks:              cb,
		pal:                    pal,
		theme:                  theme.OpaqueThemeFor(pal),
		cat:                    i18n.EN,
		trayStyleFocusIdx:      -1,
		sampleIntervalFocusIdx: -1,
		netUnitFocusIdx:        -1,
		widgetLayoutFocusIdx:   -1,
		themeFocusIdx:          -1,
		langFocusIdx:           -1,
		autoStartSupported:     platform.AutoStartSupported(),
	}
	s.borderColorFn = s.windowBorderColor
	s.windowControlsFn = s.windowControlsStyle
	s.selectionLabelFn = s.formatSelectionLabel
	s.gpuLabelFn = s.formatGPULabel
	s.widgetPosLabelFn = s.formatWidgetPositionLabel
	s.languageHitLabelFn = s.languageHitLabel
	s.syncWidgetEnabledFromConfig()
	s.syncWidgetPosPresetFromConfig(true)
	s.rebuildAdapterChoices()
	s.rebuildVolumeChoices()
	s.rebuildGPUChoices()
	s.refreshIntervalCaption()
	s.refreshCatalogLabels()
	return s
}

// Dark reports whether the Preferences window is currently using Murmur's dark
// appearance palette.
func (s *Settings) Dark() bool {
	return s.pal.IsDark
}

// SetDark switches the Preferences window between Murmur's dark and light
// palettes, rebuilding the cached opaque Viva theme and requesting an immediate
// repaint when open. It reports whether the polarity changed.
func (s *Settings) SetDark(dark bool) bool {
	if s.pal.IsDark == dark {
		return false
	}
	s.pal = theme.PaletteFor(dark)
	s.theme = theme.OpaqueThemeFor(s.pal)
	s.invalidate()
	return true
}

// Catalog returns the active localization catalog, defaulting to [i18n.EN].
func (s *Settings) Catalog() *i18n.Catalog {
	return s.catalog()
}

// SetCatalog updates the active localization catalog and requests an immediate
// repaint when the Preferences window is open. A nil cat falls back to
// [i18n.EN].
func (s *Settings) SetCatalog(cat *i18n.Catalog) {
	if cat == nil {
		cat = i18n.EN
	}
	if s.catalog() == cat {
		return
	}
	s.cat = cat
	s.refreshIntervalCaption()
	s.refreshCatalogLabels()
	s.invalidate()
}

func (s *Settings) catalog() *i18n.Catalog {
	if s.cat == nil {
		return i18n.EN
	}
	return s.cat
}

// Config returns a deep copy of the current working configuration.
func (s *Settings) Config() config.Config {
	return s.cfg.Clone()
}

// SetConfig replaces the working configuration with a normalized deep copy of
// cfg (for example when a tray menu action changes settings externally), clears
// any stale auto-start error banner, and requests a repaint if the Preferences
// window is currently open.
func (s *Settings) SetConfig(cfg config.Config) {
	next := cfg.Clone()
	next.Normalize()
	posChanged := s.cfg.WidgetPosition != next.WidgetPosition
	s.cfg = next
	s.syncWidgetEnabledFromConfig()
	s.syncWidgetPosPresetFromConfig(posChanged)
	s.rebuildAdapterChoices()
	s.rebuildVolumeChoices()
	s.rebuildGPUChoices()
	s.refreshIntervalCaption()
	s.trayStyleFocusIdx = -1
	s.sampleIntervalFocusIdx = -1
	s.netUnitFocusIdx = -1
	s.widgetLayoutFocusIdx = -1
	s.themeFocusIdx = -1
	s.langFocusIdx = -1
	s.clearAutoStartError()
	s.invalidate()
}

// SetWidgetPosition updates the working configuration's saved summary widget
// position (clamped to [config.MinWidgetCoord, config.MaxWidgetCoord]) without
// clearing an active auto-start error banner or overwriting other working
// settings.
func (s *Settings) SetWidgetPosition(pos config.WidgetPosition) {
	pos.X = min(max(pos.X, config.MinWidgetCoord), config.MaxWidgetCoord)
	pos.Y = min(max(pos.Y, config.MinWidgetCoord), config.MaxWidgetCoord)
	nextPreset := ""
	if !pos.HasPosition && !s.hasLegacyWidgetPosition() {
		nextPreset = "default"
	}
	if s.cfg.WidgetPosition == pos && s.widgetPosPreset == nextPreset {
		return
	}
	s.cfg.WidgetPosition = pos
	s.widgetPosPreset = nextPreset
	s.invalidate()
}

// SetWidgetPositionForCorner updates the working configuration's saved summary
// widget position after snapping to corner without clearing an active
// auto-start error banner, keeping the selected corner label reflected in the
// Position selector.
func (s *Settings) SetWidgetPositionForCorner(pos config.WidgetPosition, corner model.WidgetCorner) {
	pos.X = min(max(pos.X, config.MinWidgetCoord), config.MaxWidgetCoord)
	pos.Y = min(max(pos.Y, config.MinWidgetCoord), config.MaxWidgetCoord)
	for _, id := range widgetChoices {
		placement := s.cfg.Widgets[id]
		if placement.HasPosition || placement.X != 0 || placement.Y != 0 {
			placement.X = 0
			placement.Y = 0
			placement.HasPosition = false
			s.cfg.Widgets[id] = placement
		}
	}
	s.cfg.WidgetPosition = pos
	switch {
	case corner.Valid() && pos.HasPosition:
		s.widgetPosPreset = corner.String()
	case !s.hasSavedWidgetPosition():
		s.widgetPosPreset = "default"
	default:
		s.widgetPosPreset = ""
	}
	s.invalidate()
}

// SetAvailableAdapters updates the detected selectable network adapters shown
// alongside "Auto" in the Network & Disk section and requests a repaint only
// when the choice list changed.
func (s *Settings) SetAvailableAdapters(adapters []string) {
	cleaned := dedupeNonEmpty(adapters)
	if slices.Equal(s.availableAdapters, cleaned) {
		return
	}
	s.availableAdapters = cleaned
	if s.rebuildAdapterChoices() {
		s.invalidate()
	}
}

// SetAvailableVolumes updates the detected mounted local disk volumes shown
// alongside "Auto" in the Network & Disk section and requests a repaint only
// when the choice list changed.
func (s *Settings) SetAvailableVolumes(volumes []string) {
	cleaned := dedupeNonEmpty(volumes)
	if slices.Equal(s.availableVolumes, cleaned) {
		return
	}
	s.availableVolumes = cleaned
	if s.rebuildVolumeChoices() {
		s.invalidate()
	}
}

// SetAvailableGPUs updates the detected selectable GPU adapters shown alongside
// "Auto" in Preferences and requests a repaint only when the option list
// changed.
func (s *Settings) SetAvailableGPUs(gpus []GPUOption) {
	cleaned := dedupeGPUOptions(gpus)
	if slices.Equal(s.availableGPUs, cleaned) {
		return
	}
	s.availableGPUs = cleaned
	if s.rebuildGPUChoices() {
		s.invalidate()
	}
}

func (s *Settings) formatSelectionLabel(val string) string {
	if val == "" {
		return s.catalog().SelectionAuto
	}
	return val
}

func (s *Settings) formatGPULabel(id string) string {
	if id == "" {
		return s.catalog().GPUAuto
	}
	for _, opt := range s.availableGPUs {
		if opt.ID == id && opt.Name != "" {
			return opt.Name
		}
	}
	return id
}

func (s *Settings) rebuildAdapterChoices() bool {
	next := buildSelectionChoices(s.availableAdapters, s.cfg.PinnedNIC)
	if slices.Equal(s.adapterChoices, next) {
		return false
	}
	s.adapterChoices = next
	return true
}

func (s *Settings) rebuildVolumeChoices() bool {
	next := buildSelectionChoices(s.availableVolumes, s.cfg.PrimaryVolume)
	if slices.Equal(s.volumeChoices, next) {
		return false
	}
	s.volumeChoices = next
	return true
}

func (s *Settings) rebuildGPUChoices() bool {
	ids := make([]string, 0, len(s.availableGPUs))
	for _, opt := range s.availableGPUs {
		if opt.ID != "" {
			ids = append(ids, opt.ID)
		}
	}
	next := buildSelectionChoices(ids, s.cfg.PinnedGPU)
	if slices.Equal(s.gpuChoices, next) {
		return false
	}
	s.gpuChoices = next
	return true
}

func dedupeGPUOptions(items []GPUOption) []GPUOption {
	if len(items) == 0 {
		return nil
	}
	out := make([]GPUOption, 0, len(items))
	for _, item := range items {
		if item.ID == "" {
			continue
		}
		dup := false
		for _, existing := range out {
			if existing.ID == item.ID {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		if item.Name == "" {
			item.Name = item.ID
		}
		out = append(out, item)
	}
	return out
}

func dedupeNonEmpty(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item == "" || slices.Contains(out, item) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func buildSelectionChoices(available []string, current string) []string {
	out := make([]string, 0, len(available)+2)
	out = append(out, "")
	for _, item := range available {
		if item != "" && !slices.Contains(out, item) {
			out = append(out, item)
		}
	}
	if current != "" && !slices.Contains(out, current) {
		out = append(out, current)
	}
	return out
}

// SetAutoStart reconciles Config.AutoStart with external OS state (for example
// on startup or window activation) without overwriting other configuration
// fields, clears any stale auto-start error banner, and requests a repaint if
// the Preferences window is currently open.
func (s *Settings) SetAutoStart(enabled bool) {
	s.cfg.AutoStart = enabled
	s.clearAutoStartError()
	s.invalidate()
}

// SetAutoStartSupported overrides whether the Startup section reports native
// OS auto-start support or preview-only status, and requests a repaint if the
// Preferences window is currently open. By default [New] initializes this from
// [platform.AutoStartSupported].
func (s *Settings) SetAutoStartSupported(supported bool) {
	s.autoStartSupported = supported
	s.invalidate()
}

// AutoStartError returns the active inline auto-start error message, or ""
// when no error is currently displayed.
func (s *Settings) AutoStartError() string {
	if !s.autoStartIsError {
		return ""
	}
	return s.autoStartStatus
}

func (s *Settings) ensureIconsLoaded() {
	if s.iconsLoaded {
		return
	}
	s.windowIcon, s.iconBitmap = loadSettingsIcons()
	s.trayPreviews, s.trayNetBitsPreview = loadTrayPreviewBitmaps()
	s.iconsLoaded = true
}

// WindowConfig builds an [app.Config] wired to a fresh Viva [ui.Page] that
// renders s using the pre-built opaque dark theme. Calling WindowConfig again
// after a previous Preferences window closed is safe and produces a fresh page
// lifecycle without recreating the theme.
func (s *Settings) WindowConfig(inv *app.Invalidator, onWake, onClosed func()) app.Config {
	s.ensureIconsLoaded()
	clear(s.sampleIntervalIDs[:])

	page := ui.NewPage(ui.PageConfig{
		View:             s.view,
		Root:             "settings",
		Theme:            &s.theme,
		Background:       &s.theme.Background,
		EllipsisTooltips: true,
		Invalidator:      inv,
	})

	baseCfg := app.Config{
		Title:             s.catalog().SettingsWindowTitle,
		Width:             theme.SettingsWidth,
		Height:            theme.SettingsHeight,
		MinWidth:          theme.SettingsWidth,
		MinHeight:         theme.SettingsMinHeight,
		WindowMode:        app.WindowCustomTitlebar,
		TitlebarHeight:    theme.SettingsTitlebarHeight,
		WindowBorderColor: s.borderColorFn,
		WindowControls:    s.windowControlsFn,
		ClearColor:        appColor(s.pal.PanelBackgroundSolid),
		Invalidator:       inv,
		OnWake:            onWake,
		OnClosed:          onClosed,
	}
	// On macOS, Config.Icon updates [NSApp setApplicationIconImage:] for the
	// Dock; keep Config.Icon for non-darwin hosts (Windows taskbar & Alt+Tab)
	// while still painting the 18x18 titlebar bitmap on every platform.
	if runtime.GOOS != "darwin" {
		baseCfg.Icon = s.windowIcon
	}
	configured := ui.Configure(page, baseCfg)
	windowInv := configured.Invalidator
	s.inv = windowInv

	prevClosed := configured.OnClosed
	configured.OnClosed = func() {
		if s.inv == windowInv {
			s.inv = nil
		}
		if prevClosed != nil {
			prevClosed()
		}
	}
	return configured
}

func (s *Settings) windowBorderColor() app.Color {
	return appColor(s.pal.WindowBorderSolid)
}

func (s *Settings) windowControlsStyle() app.WindowControlsStyle {
	cat := s.catalog()
	return app.WindowControlsStyle{
		Foreground:      s.pal.TextSecondary,
		Hover:           s.pal.CardHoverBackground,
		Pressed:         s.pal.PressedBg,
		Close:           s.pal.CloseHoverBg,
		CloseForeground: gfx.RGB(255, 255, 255),
		Minimize:        cat.WindowMinimize,
		Maximize:        cat.WindowMaximize,
		Restore:         cat.WindowRestore,
		CloseName:       cat.WindowClose,
	}
}

func (s *Settings) invalidate() {
	if s.inv != nil {
		s.inv.Invalidate()
	}
}

func (s *Settings) syncWidgetEnabledFromConfig() {
	for i, id := range widgetChoices {
		s.widgetEnabled[i] = s.cfg.Widgets[id].Enabled
	}
}

func (s *Settings) refreshIntervalCaption() {
	s.intervalCaptionMS = s.cfg.SampleIntervalMS
	s.intervalCaption = formatSampleIntervalCaption(s.catalog(), s.cfg.SampleIntervalMS)
}

func (s *Settings) refreshCatalogLabels() {
	cat := s.catalog()
	s.langAutoHitLabel = cat.SettingsLanguageAutoHit
	s.refreshAutoStartAlertText()
}

func (s *Settings) clearAutoStartError() {
	s.autoStartStatus = ""
	s.autoStartErrorSummary = ""
	s.autoStartAlertText = ""
	s.autoStartIsError = false
}

func (s *Settings) refreshAutoStartAlertText() {
	if !s.autoStartIsError {
		s.autoStartErrorSummary = ""
		s.autoStartAlertText = ""
		return
	}
	cat := s.catalog()
	if cat.Lang == model.LangZH {
		s.autoStartErrorSummary = cat.SettingsAutoStartErrorPrefix + "，" + cat.SettingsAutoStartErrorRecovery
		if s.autoStartStatus == "" {
			s.autoStartAlertText = s.autoStartErrorSummary
			return
		}
		s.autoStartAlertText = s.autoStartErrorSummary + "（" + s.autoStartStatus + "）"
		return
	}
	s.autoStartErrorSummary = cat.SettingsAutoStartErrorPrefix + ". " + cat.SettingsAutoStartErrorRecovery
	if s.autoStartStatus == "" {
		s.autoStartAlertText = s.autoStartErrorSummary
		return
	}
	s.autoStartAlertText = s.autoStartErrorSummary + " (" + s.autoStartStatus + ")"
}

func (s *Settings) formatWidgetPositionLabel(preset string) string {
	cat := s.catalog()
	switch preset {
	case "default":
		return cat.WidgetPositionDefault
	case "top_left":
		return cat.WidgetCornerTopLeft
	case "top_right":
		return cat.WidgetCornerTopRight
	case "bottom_left":
		return cat.WidgetCornerBottomLeft
	case "bottom_right":
		return cat.WidgetCornerBottomRight
	default:
		return cat.WidgetPositionCustom
	}
}

func widgetCornerForPreset(preset string) (model.WidgetCorner, bool) {
	switch preset {
	case "top_left":
		return model.WidgetCornerTopLeft, true
	case "top_right":
		return model.WidgetCornerTopRight, true
	case "bottom_left":
		return model.WidgetCornerBottomLeft, true
	case "bottom_right":
		return model.WidgetCornerBottomRight, true
	default:
		return 0, false
	}
}

func (s *Settings) clearCornerPresetIfSaved() {
	if s.hasSavedWidgetPosition() {
		s.widgetPosPreset = ""
	}
}

func (s *Settings) syncWidgetPosPresetFromConfig(posChanged bool) {
	if !s.hasSavedWidgetPosition() {
		s.widgetPosPreset = "default"
		return
	}
	if posChanged || s.widgetPosPreset == "default" {
		s.widgetPosPreset = ""
	}
}

func (s *Settings) hasLegacyWidgetPosition() bool {
	for _, id := range widgetChoices {
		placement := s.cfg.Widgets[id]
		if placement.HasPosition || placement.X != 0 || placement.Y != 0 {
			return true
		}
	}
	return false
}

func (s *Settings) languageHitLabel(lang model.Language) string {
	if lang == model.LangAuto {
		return s.langAutoHitLabel
	}
	return s.catalog().LanguageLabel(lang)
}

func (s *Settings) sampleIntervalCaptionText() string {
	if s.intervalCaptionMS != s.cfg.SampleIntervalMS || s.intervalCaption == "" {
		s.refreshIntervalCaption()
	}
	return s.intervalCaption
}

func (s *Settings) notifyChange() {
	if s.callbacks.OnChange != nil {
		s.callbacks.OnChange(s.cfg.Clone())
	}
}

func (s *Settings) handleAutoStartToggle(prev bool) {
	desired := s.cfg.AutoStart
	if s.callbacks.OnToggleAutoStart != nil {
		if err := s.callbacks.OnToggleAutoStart(desired); err != nil {
			s.cfg.AutoStart = prev
			s.autoStartStatus = err.Error()
			s.autoStartIsError = true
			s.refreshAutoStartAlertText()
			return
		}
	}
	s.clearAutoStartError()
	s.notifyChange()
}

func (s *Settings) hasSavedWidgetPosition() bool {
	if s.cfg.WidgetPosition.HasPosition || s.cfg.WidgetPosition.X != 0 || s.cfg.WidgetPosition.Y != 0 {
		return true
	}
	return s.hasLegacyWidgetPosition()
}

func (s *Settings) resetWidgetPositions() {
	s.widgetPosPreset = "default"
	changed := false
	if s.cfg.WidgetPosition.HasPosition || s.cfg.WidgetPosition.X != 0 || s.cfg.WidgetPosition.Y != 0 {
		s.cfg.WidgetPosition = config.WidgetPosition{}
		changed = true
	}
	for _, id := range widgetChoices {
		placement := s.cfg.Widgets[id]
		if placement.HasPosition || placement.X != 0 || placement.Y != 0 {
			placement.X = 0
			placement.Y = 0
			placement.HasPosition = false
			s.cfg.Widgets[id] = placement
			changed = true
		}
	}
	if !changed {
		return
	}
	s.notifyChange()
	if s.callbacks.OnResetWidgetPositions != nil {
		s.callbacks.OnResetWidgetPositions()
	}
}

const (
	settingsPadX             float32 = 18
	settingsPadY             float32 = 4
	settingsSectionGap       float32 = 8
	settingsLabelGap         float32 = 3
	settingsGroupPadX        float32 = 14
	settingsGroupPadY        float32 = 2
	trayPreviewPadY          float32 = 7
	sampleCardPadY           float32 = 7
	trayPreviewLabelFontSize float32 = 10.5
	settingsRowPadY          float32 = 0
	sectionLabelSize         float32 = 12
)

func (s *Settings) view(c ui.C) {
	ui.Column(c).Fill().Children(func() {
		s.renderTitlebar(c)
		s.renderHairline(c)
		ui.Scroll(c).FillWidth().Basis(0).Grow(1).Scrollbars().Children(func() {
			ui.Column(c).FillWidth().PadX(settingsPadX).PadY(settingsPadY).Gap(settingsSectionGap).Children(func() {
				s.renderTrayStyleSection(c)
				s.renderSampleIntervalSection(c)
				s.renderNetworkDiskSection(c)
				s.renderWidgetsSection(c)
				s.renderGeneralSection(c)
			})
		})
	})
}

func (s *Settings) renderTitlebar(c ui.C) {
	cat := s.catalog()
	leading, trailing := c.TitlebarInsets()
	ui.Row(c).
		FillWidth().
		Height(theme.SettingsTitlebarHeight).
		Shrink(0).
		Background(s.pal.TitlebarBackgroundSolid).
		PadLeft(max(leading, settingsPadX)).
		PadRight(max(trailing, settingsPadX)).
		Items(ui.Center).
		Gap(8).
		MovesWindow().
		Children(func() {
			if s.iconBitmap.Width > 0 && len(s.iconBitmap.Pix) > 0 {
				ui.Image(c, s.iconBitmap).
					Size(18, 18).
					Radius(4).
					Shrink(0)
			}
			ui.Text(c, cat.SettingsWindowTitle).
				FontSize(theme.BodyFontSize).
				Bold().
				Color(s.pal.TextPrimary).
				Ellipsis()
		})
}

func (s *Settings) renderNetworkDiskSection(c ui.C) {
	cat := s.catalog()
	ui.Column(c).FillWidth().Gap(settingsLabelGap).Children(func() {
		s.renderSectionHeader(c, theme.IconNetwork, s.pal.AccentDownload, cat.SettingsSectionNetworkDisk, nil)

		s.renderGroup(c, settingsGroupPadY, func() {
			ui.Row(c).FillWidth().PadY(settingsRowPadY).Items(ui.Center).Justify(ui.Between).Gap(theme.SectionGap).Children(func() {
				ui.Text(c, cat.SettingsNetUnitLabel).
					FontSize(theme.BodyFontSize).
					Color(s.pal.TextPrimary).
					Shrink(0)

				prevUnit := s.cfg.NetUnit
				renderSegmentedChoice(c.Key("net_unit"), s.pal, &s.cfg.NetUnit, netUnitChoices, nil, cat.NetUnitLabel, cat.NetUnitLabel, &s.netUnitFocusIdx, false, nil)
				if s.cfg.NetUnit != prevUnit {
					s.notifyChange()
				}
			})
			s.renderHairline(c)
			ui.Row(c).FillWidth().PadY(settingsRowPadY).Items(ui.Center).Justify(ui.Between).Gap(theme.SectionGap).Children(func() {
				ui.Text(c, cat.SettingsNetAdapterLabel).
					FontSize(theme.BodyFontSize).
					Color(s.pal.TextPrimary).
					Shrink(0)

				prevNIC := s.cfg.PinnedNIC
				changed := ui.Select(c.Key("pinned_nic"), &s.cfg.PinnedNIC, s.adapterChoices, s.selectionLabelFn).
					Width(210).
					Label(cat.SettingsNetAdapterLabel).
					Changed()
				if changed || s.cfg.PinnedNIC != prevNIC {
					s.rebuildAdapterChoices()
					s.notifyChange()
				}
			})
			s.renderHairline(c)
			ui.Row(c).FillWidth().PadY(settingsRowPadY).Items(ui.Center).Justify(ui.Between).Gap(theme.SectionGap).Children(func() {
				ui.Text(c, cat.SettingsPrimaryVolumeLabel).
					FontSize(theme.BodyFontSize).
					Color(s.pal.TextPrimary).
					Shrink(0)

				prevVol := s.cfg.PrimaryVolume
				changed := ui.Select(c.Key("primary_volume"), &s.cfg.PrimaryVolume, s.volumeChoices, s.selectionLabelFn).
					Width(210).
					Label(cat.SettingsPrimaryVolumeLabel).
					Changed()
				if changed || s.cfg.PrimaryVolume != prevVol {
					s.rebuildVolumeChoices()
					s.notifyChange()
				}
			})
			s.renderHairline(c)
			ui.Row(c).FillWidth().PadY(settingsRowPadY).Items(ui.Center).Justify(ui.Between).Gap(theme.SectionGap).Children(func() {
				ui.Text(c, cat.SettingsGPUAdapterLabel).
					FontSize(theme.BodyFontSize).
					Color(s.pal.TextPrimary).
					Shrink(0)

				prevGPU := s.cfg.PinnedGPU
				changed := ui.Select(c.Key("pinned_gpu"), &s.cfg.PinnedGPU, s.gpuChoices, s.gpuLabelFn).
					Width(210).
					Label(cat.SettingsGPUAdapterLabel).
					Changed()
				if changed || s.cfg.PinnedGPU != prevGPU {
					s.rebuildGPUChoices()
					s.notifyChange()
				}
			})
		})
	})
}

func (s *Settings) renderSectionHeader(c ui.C, icon gfx.Icon, accent gfx.Color, title string, trailing func()) {
	ui.Row(c).FillWidth().PadX(6).Justify(ui.Between).Items(ui.Center).Gap(theme.ItemGap).Children(func() {
		ui.Row(c).Items(ui.Center).Gap(6).Children(func() {
			ui.Row(c).
				Size(18, 18).
				Radius(5).
				Background(s.pal.IconBadgeBg(accent)).
				Items(ui.Center).
				Justify(ui.Center).
				Shrink(0).
				Children(func() {
					ui.Icon(c, icon).
						Size(11, 11).
						Color(accent)
				})
			ui.Text(c, title).
				FontSize(sectionLabelSize).
				Bold().
				Color(s.pal.TextSecondary)
		})
		if trailing != nil {
			trailing()
		}
	})
}

func (s *Settings) renderTrayStyleSection(c ui.C) {
	cat := s.catalog()
	ui.Column(c).FillWidth().Gap(settingsLabelGap).Children(func() {
		s.renderSectionHeader(c, theme.IconTray, s.pal.LoadNormal, cat.SettingsSectionTray, func() {
			ui.Text(c, cat.SettingsLiveApplyHint).
				FontSize(theme.CaptionFontSize).
				Color(s.pal.TextMuted)
		})

		prevStyle := s.cfg.TrayStyle
		focusedIdx := -1
		ui.Row(c).
			FillWidth().
			Gap(8).
			FocusGroup(ui.FocusHorizontal).
			Children(func() {
				var boxes [len(trayStyleChoices)]ui.Box
				var ids [len(trayStyleChoices)]gfx.ID
				hasSelected := false
				for i, style := range trayStyleChoices {
					id := ui.ID(c.Key(style.String()))
					ids[i] = id
					label := cat.TrayStyleLabel(style)
					active := s.cfg.TrayStyle == style
					btn := ui.Row(c).
						Basis(0).
						Grow(1).
						PadX(4).
						PadY(trayPreviewPadY).
						Radius(theme.SettingsGroupRadius).
						Items(ui.Center).
						Justify(ui.Center).
						HitWith(id, label, gfx.HitOptions{
							Role:     gfx.RoleRadio,
							Value:    label,
							Checked:  active,
							Selected: active,
						}).
						Focus(ui.Look{}.Ring(2, s.pal.LoadNormal)).
						Transition()
					boxes[i] = btn
					if btn.Clicked() {
						s.cfg.TrayStyle = style
					}
					if st := btn.State(); st.Focused {
						focusedIdx = i
						if st.FocusVisible && s.trayStyleFocusIdx >= 0 && s.trayStyleFocusIdx != i {
							s.cfg.TrayStyle = style
							if canvas := c.Canvas(); canvas != nil {
								canvas.RequestFrame()
							}
						}
						s.trayStyleFocusIdx = i
					}
					active = s.cfg.TrayStyle == style
					if active {
						hasSelected = true
						btn = btn.
							Border(1.5, s.pal.LoadNormal).
							Background(s.pal.IconBadgeBg(s.pal.LoadNormal)).
							Shadow(gfx.ShadowXS)
					} else {
						btn = btn.
							Border(theme.BorderWidth, s.pal.BorderSubtle).
							Background(s.pal.CardBackgroundSolid).
							Shadow(gfx.ShadowXS).
							Hover(ui.Look{}.Background(s.pal.CardHoverBackground).Border(s.pal.BorderStrong)).
							Pressed(ui.Look{}.Background(s.pal.PressedBg).Border(s.pal.BorderStrong))
					}
					preview := s.trayPreviews[i]
					if style == model.StyleTextNet && s.cfg.NetUnit == model.NetUnitBits {
						preview = s.trayNetBitsPreview
					}
					btn.Children(func() {
						ui.Column(c).FillWidth().Items(ui.Center).Justify(ui.Center).Gap(4).Children(func() {
							if preview.Width > 0 && len(preview.Pix) > 0 {
								ui.Image(c, preview).
									Size(24, 24).
									Radius(5).
									Shrink(0)
							}
							txt := ui.Text(c, label).
								FillWidth().
								FontSize(trayPreviewLabelFontSize).
								TextCenter().
								Ellipsis()
							if active {
								txt.Bold().Color(s.pal.TextPrimary)
							} else {
								txt.Color(s.pal.TextSecondary)
							}
						})
					})
				}
				for i, style := range trayStyleChoices {
					active := s.cfg.TrayStyle == style
					label := cat.TrayStyleLabel(style)
					boxes[i].HitWith(ids[i], label, gfx.HitOptions{
						Role:     gfx.RoleRadio,
						Value:    label,
						Checked:  active,
						Selected: active,
						SkipTab:  focusedIdx < 0 && hasSelected && !active,
					})
				}
			})
		if focusedIdx < 0 {
			s.trayStyleFocusIdx = -1
		}
		if s.cfg.TrayStyle != prevStyle {
			s.notifyChange()
		}
	})
}

func (s *Settings) syncSampleIntervalFromCanvas(c ui.C) {
	canvas := c.Canvas()
	if canvas == nil {
		return
	}
	prevInterval := s.cfg.SampleIntervalMS
	focusedIdx := -1
	for i, id := range s.sampleIntervalIDs {
		if id.IsZero() {
			continue
		}
		if canvas.Clicked(id) {
			s.cfg.SampleIntervalMS = sampleIntervalChoices[i]
		}
		if st := canvas.StateOf(id); st.Focused {
			focusedIdx = i
			if st.FocusVisible && s.sampleIntervalFocusIdx >= 0 && s.sampleIntervalFocusIdx != i {
				s.cfg.SampleIntervalMS = sampleIntervalChoices[i]
			}
			s.sampleIntervalFocusIdx = i
		}
	}
	if focusedIdx < 0 {
		s.sampleIntervalFocusIdx = -1
	}
	if s.cfg.SampleIntervalMS != prevInterval {
		s.refreshIntervalCaption()
		s.notifyChange()
	}
}

func (s *Settings) renderSampleIntervalSection(c ui.C) {
	cat := s.catalog()
	s.syncSampleIntervalFromCanvas(c)
	s.renderGroup(c, sampleCardPadY, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Justify(ui.Between).Gap(theme.SectionGap).Children(func() {
			ui.Row(c).Items(ui.Center).Gap(8).Basis(0).Grow(1).Children(func() {
				ui.Row(c).
					Size(22, 22).
					Radius(6).
					Background(s.pal.IconBadgeBg(s.pal.AccentMemory)).
					Items(ui.Center).
					Justify(ui.Center).
					Shrink(0).
					Children(func() {
						ui.Icon(c, theme.IconPulse).
							Size(12, 12).
							Color(s.pal.AccentMemory)
					})
				ui.Column(c).Gap(1).Basis(0).Grow(1).Children(func() {
					ui.Text(c, cat.SettingsSectionSampling).
						FontSize(theme.BodyFontSize).
						Weight(gfx.WeightMedium).
						Color(s.pal.TextPrimary).
						Ellipsis()
					ui.Text(c, s.sampleIntervalCaptionText()).
						FontSize(theme.CaptionFontSize).
						Mono().
						Color(s.pal.TextMuted).
						Ellipsis()
				})
			})

			prevInterval := s.cfg.SampleIntervalMS
			renderSegmentedChoice(c.Key("sample_interval"), s.pal, &s.cfg.SampleIntervalMS, sampleIntervalChoices[:], nil, sampleIntervalLabel, sampleIntervalLabel, &s.sampleIntervalFocusIdx, false, s.sampleIntervalIDs[:])
			if s.cfg.SampleIntervalMS != prevInterval {
				s.refreshIntervalCaption()
				s.notifyChange()
			}
		})
	})
}

func (s *Settings) renderWidgetsSection(c ui.C) {
	cat := s.catalog()
	widgetSubDisabled := !s.cfg.WidgetVisible
	ui.Column(c).FillWidth().Gap(settingsLabelGap).Children(func() {
		s.renderSectionHeader(c, theme.IconWidget, s.pal.AccentGPU, cat.SettingsSectionWidgets, func() {
			if ui.Button(c, cat.SettingsResetPositions).Small().Outline().Disabled(!s.hasSavedWidgetPosition()).Clicked() {
				s.resetWidgetPositions()
			}
		})

		s.renderGroup(c, settingsGroupPadY, func() {
			ui.Row(c).FillWidth().PadY(settingsRowPadY).Items(ui.Center).Justify(ui.Between).Gap(theme.SectionGap).Children(func() {
				if ui.Switch(c.Key("widget_visible"), &s.cfg.WidgetVisible, cat.SettingsShowWidget).Changed() {
					s.notifyChange()
				}
				prevPreset := s.widgetPosPreset
				changed := ui.Select(c.Key("widget_position"), &s.widgetPosPreset, widgetPositionChoices, s.widgetPosLabelFn).
					Small().
					Width(148).
					Placeholder(cat.WidgetPositionCustom).
					Label(cat.SettingsWidgetPositionLabel).
					Disabled(widgetSubDisabled).
					Changed()
				if !widgetSubDisabled && (changed || s.widgetPosPreset != prevPreset) {
					if s.widgetPosPreset == "default" {
						s.resetWidgetPositions()
					} else if corner, ok := widgetCornerForPreset(s.widgetPosPreset); ok {
						if s.callbacks.OnSnapWidgetCorner != nil {
							s.callbacks.OnSnapWidgetCorner(corner)
						}
					}
				}
			})
			s.renderHairline(c)
			ui.Row(c).FillWidth().PadY(settingsRowPadY).Items(ui.Center).Justify(ui.Between).Gap(theme.SectionGap).Children(func() {
				layoutLabelColor := s.pal.TextPrimary
				if widgetSubDisabled {
					layoutLabelColor = s.pal.TextMuted
				}
				ui.Text(c, cat.SettingsWidgetLayoutLabel).
					FontSize(theme.BodyFontSize).
					Color(layoutLabelColor).
					Shrink(0)

				prevLayout := s.cfg.WidgetLayout
				renderSegmentedChoice(c.Key("widget_layout"), s.pal, &s.cfg.WidgetLayout, widgetLayoutChoices, nil, cat.WidgetLayoutLabel, cat.WidgetLayoutLabel, &s.widgetLayoutFocusIdx, widgetSubDisabled, nil)
				if !widgetSubDisabled && s.cfg.WidgetLayout != prevLayout {
					s.clearCornerPresetIfSaved()
					s.notifyChange()
				}
			})
			s.renderHairline(c)
			ui.Column(c).FillWidth().PadY(settingsRowPadY).Gap(1).Children(func() {
				metricsLabelColor := s.pal.TextSecondary
				if widgetSubDisabled {
					metricsLabelColor = s.pal.TextMuted
				}
				ui.Text(c, cat.SettingsWidgetMetricsLabel).
					FontSize(theme.CaptionFontSize).
					Color(metricsLabelColor)

				ui.Row(c).FillWidth().Gap(theme.SectionGap).Children(func() {
					s.renderWidgetToggle(c, 0)
					s.renderWidgetToggle(c, 1)
					s.renderWidgetToggle(c, 2)
				})
				ui.Row(c).FillWidth().Gap(theme.SectionGap).Children(func() {
					s.renderWidgetToggle(c, 3)
					s.renderWidgetToggle(c, 4)
					ui.Row(c).Basis(0).Grow(1)
				})
			})
			s.renderHairline(c)
			ui.Row(c).FillWidth().PadY(settingsRowPadY).Children(func() {
				if ui.Switch(c, &s.cfg.WidgetsLocked, cat.SettingsLockWidgets).Disabled(widgetSubDisabled).Changed() {
					s.notifyChange()
				}
			})
		})
	})
}

func (s *Settings) renderWidgetToggle(c ui.C, idx int) {
	id := widgetChoices[idx]
	ui.Row(c).Basis(0).Grow(1).Children(func() {
		if ui.Switch(c.Key(id.String()), &s.widgetEnabled[idx], s.catalog().WidgetLabel(id)).Disabled(!s.cfg.WidgetVisible).Changed() {
			placement := s.cfg.Widgets[id]
			placement.Enabled = s.widgetEnabled[idx]
			s.cfg.Widgets[id] = placement
			s.clearCornerPresetIfSaved()
			s.notifyChange()
		}
	})
}

func (s *Settings) renderGeneralSection(c ui.C) {
	cat := s.catalog()
	ui.Column(c).FillWidth().Gap(settingsLabelGap).Children(func() {
		s.renderSectionHeader(c, theme.IconSliders, s.pal.AccentDisk, cat.SettingsSectionGeneral, nil)

		s.renderGroup(c, settingsGroupPadY, func() {
			ui.Row(c).FillWidth().PadY(settingsRowPadY).Items(ui.Center).Justify(ui.Between).Gap(theme.SectionGap).Children(func() {
				ui.Text(c, cat.SettingsThemeLabel).
					FontSize(theme.BodyFontSize).
					Color(s.pal.TextPrimary).
					Shrink(0)

				prevTheme := s.cfg.Theme
				renderSegmentedChoice(c.Key("theme"), s.pal, &s.cfg.Theme, themeChoices, themeChoiceIcons, cat.ThemeModeLabel, cat.ThemeModeLabel, &s.themeFocusIdx, false, nil)
				if s.cfg.Theme != prevTheme {
					s.notifyChange()
				}
			})
			s.renderHairline(c)
			ui.Row(c).FillWidth().PadY(settingsRowPadY).Items(ui.Center).Justify(ui.Between).Gap(theme.SectionGap).Children(func() {
				ui.Text(c, cat.SettingsLanguageLabel).
					FontSize(theme.BodyFontSize).
					Color(s.pal.TextPrimary).
					Shrink(0)

				prevLang := s.cfg.Language
				renderSegmentedChoice(c.Key("language"), s.pal, &s.cfg.Language, languageChoices, nil, cat.LanguageLabel, s.languageHitLabelFn, &s.langFocusIdx, false, nil)
				if s.cfg.Language != prevLang {
					s.notifyChange()
				}
			})
			s.renderHairline(c)
			ui.Column(c).FillWidth().PadY(settingsRowPadY).Gap(2).Children(func() {
				prevAutoStart := s.cfg.AutoStart
				if ui.Switch(c, &s.cfg.AutoStart, cat.SettingsLaunchAtLogin).Invalid(s.autoStartIsError).Changed() {
					s.handleAutoStartToggle(prevAutoStart)
				}

				alertVal := ""
				if s.autoStartIsError && s.autoStartAlertText != "" {
					alertVal = s.autoStartAlertText
				}
				ui.Column(c.Key("autostart-status")).
					FillWidth().
					Height(36).
					HitWith(ui.ID(c.Key("autostart-alert")), cat.SettingsAutoStartStatusLabel, gfx.HitOptions{
						Role:      gfx.RoleStatus,
						Value:     alertVal,
						Live:      gfx.LiveAssertive,
						SkipFocus: true,
					}).
					Children(func() {
						switch {
						case s.autoStartIsError && s.autoStartErrorSummary != "":
							ui.Text(c, s.autoStartErrorSummary).
								FillWidth().
								FontSize(theme.CaptionFontSize).
								Color(s.pal.LoadCritical).
								Ellipsis()
							if s.autoStartStatus != "" {
								ui.Text(c, s.autoStartStatus).
									FillWidth().
									FontSize(theme.CaptionFontSize).
									Color(s.pal.LoadCritical).
									Ellipsis()
							}
						case !s.autoStartSupported:
							ui.Paragraph(c, cat.SettingsAutoStartPreview, 2).
								FillWidth().
								FontSize(theme.CaptionFontSize).
								Color(s.pal.TextSecondary)
						default:
							ui.Paragraph(c, cat.SettingsAutoStartSupported, 2).
								FillWidth().
								FontSize(theme.CaptionFontSize).
								Color(s.pal.TextMuted)
						}
					})
			})
		})
	})
}

func (s *Settings) renderGroup(c ui.C, padY float32, body func()) {
	ui.Column(c).
		FillWidth().
		Background(s.pal.CardBackgroundSolid).
		Radius(theme.SettingsGroupRadius).
		Border(theme.BorderWidth, s.pal.BorderSubtle).
		Shadow(gfx.ShadowXS).
		PadX(settingsGroupPadX).
		PadY(padY).
		Children(body)
}

func (s *Settings) renderHairline(c ui.C) {
	ui.Container(c).FillWidth().Height(1).Background(s.pal.HairlineDivider)
}

func renderSegmentedChoice[T comparable](c ui.C, pal theme.Palette, value *T, choices []T, icons []gfx.Icon, textLabel, hitLabel func(T) string, lastFocusedIdx *int, disabled bool, outIDs []gfx.ID) {
	focusedIdx := -1
	focusRing := pal.LoadNormal
	track := ui.Row(c).
		Height(theme.ControlHeight).
		Pad(2).
		Gap(2).
		Radius(theme.ControlRadius).
		Background(pal.SegTrackBg).
		Border(theme.BorderWidth, pal.BorderSubtle).
		FocusGroup(ui.FocusHorizontal)
	if disabled {
		track = track.Opacity(0.5)
	}
	track.Children(func() {
		var boxes [8]ui.Box
		var ids [8]gfx.ID
		hasSelected := false
		for i, opt := range choices {
			id := ui.ID(c.KeyInt(i))
			if len(outIDs) > i {
				outIDs[i] = id
			}
			label := hitLabel(opt)
			active := *value == opt
			btn := ui.Row(c).
				FillHeight().
				PadX(theme.ControlPaddingX).
				Radius(theme.ControlRadius-3).
				Justify(ui.Center).
				Items(ui.Center).
				HitWith(id, label, gfx.HitOptions{
					Role:     gfx.RoleRadio,
					Value:    label,
					Checked:  active,
					Selected: active,
					Disabled: disabled,
				})
			if i < len(boxes) {
				boxes[i] = btn
				ids[i] = id
			}
			if !disabled {
				btn = btn.
					Focus(ui.Look{}.Ring(2, focusRing)).
					Transition()
				if btn.Clicked() {
					*value = opt
				}
				if st := btn.State(); st.Focused {
					focusedIdx = i
					if lastFocusedIdx != nil {
						if st.FocusVisible && *lastFocusedIdx >= 0 && *lastFocusedIdx != i {
							*value = opt
							if canvas := c.Canvas(); canvas != nil {
								canvas.RequestFrame()
							}
						}
						*lastFocusedIdx = i
					}
				}
				active = *value == opt
			}
			if active {
				hasSelected = true
				btn = btn.
					Gradient(ui.ToBottom, pal.SegActiveSheenTop, pal.SegActiveSheenBottom).
					Shadow(gfx.ShadowXS)
			} else if !disabled {
				btn = btn.Hover(ui.Look{}.Background(pal.SegHoverBg)).
					Pressed(ui.Look{}.Background(pal.PressedBg))
			}
			textCol := pal.TextSecondary
			if active {
				textCol = pal.SegActiveText
			}
			hasIcon := i < len(icons) && icons[i].ViewBox > 0
			btn.Children(func() {
				if hasIcon {
					ui.Row(c).Items(ui.Center).Gap(5).Children(func() {
						ui.Icon(c, icons[i]).
							Size(12, 12).
							Color(textCol).
							Shrink(0)
						ui.Text(c, textLabel(opt)).
							FontSize(theme.BodyFontSize).
							Weight(gfx.WeightMedium).
							Color(textCol)
					})
					return
				}
				ui.Text(c, textLabel(opt)).
					FontSize(theme.BodyFontSize).
					Weight(gfx.WeightMedium).
					Color(textCol)
			})
		}
		if !disabled {
			for i, opt := range choices {
				if i >= len(boxes) {
					break
				}
				active := *value == opt
				label := hitLabel(opt)
				boxes[i].HitWith(ids[i], label, gfx.HitOptions{
					Role:     gfx.RoleRadio,
					Value:    label,
					Checked:  active,
					Selected: active,
					SkipTab:  focusedIdx < 0 && hasSelected && !active,
				})
			}
		}
	})
	if focusedIdx < 0 && lastFocusedIdx != nil {
		*lastFocusedIdx = -1
	}
}

func appColor(c gfx.Color) app.Color {
	return app.Color{
		Red:   float64(c.Red),
		Green: float64(c.Green),
		Blue:  float64(c.Blue),
		Alpha: float64(c.Alpha),
	}
}

func sampleIntervalLabel(ms int) string {
	switch ms {
	case 500:
		return "500ms"
	case 1000:
		return "1s"
	case 2000:
		return "2s"
	case 5000:
		return "5s"
	default:
		return strconv.Itoa(ms) + "ms"
	}
}

func formatSampleIntervalCaption(cat *i18n.Catalog, ms int) string {
	switch ms {
	case 500:
		return "500ms (2 Hz)"
	case 1000:
		return "1s (1 Hz)"
	case 2000:
		return "2s (0.5 Hz)"
	case 5000:
		return "5s (0.2 Hz)"
	default:
		if cat == nil {
			cat = i18n.EN
		}
		return cat.SettingsIntervalCustom + " (" + strconv.Itoa(ms) + "ms)"
	}
}
