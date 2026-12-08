// Package theme defines Murmur's shared dark-glass visual palette, three-tier
// load severity colors, layout and typography tokens, and zero-allocation
// metric formatters used across the tray panel, desktop widgets, and settings
// UI.
//
// Package theme imports only pure-Go [github.com/vivaui/viva/gfx] types (which
// [github.com/vivaui/viva/ui] re-exports via type aliases) and
// [murmur/internal/collector] clamping contracts, so all theme helpers remain
// testable and buildable with CGO_ENABLED=0 on every host platform.
package theme

import (
	"github.com/vivaui/viva/gfx"

	"murmur/internal/collector"
)

// Load severity percentage thresholds in [0, 100].
const (
	// LoadWarningThreshold is the inclusive lower bound (70%) where a metric
	// transitions from [LoadNormal] to [LoadWarning].
	LoadWarningThreshold float32 = 70

	// LoadCriticalThreshold is the inclusive lower bound (85%) where a metric
	// transitions from [LoadWarning] to [LoadCritical].
	LoadCriticalThreshold float32 = 85

	// BatteryCriticalThreshold is the exclusive upper bound (< 20%) where a
	// non-charging battery enters [LoadCritical] (red).
	BatteryCriticalThreshold float32 = 20

	// BatteryWarningThreshold is the exclusive upper bound (< 35%) where a
	// non-charging battery enters [LoadWarning] (orange).
	BatteryWarningThreshold float32 = 35
)

// Shared window dimensions in logical pixels. Declared as untyped integer
// constants so callers can pass them directly to both int fields (app.Config)
// and float32 layout methods (ui.Box / gfx.Rect) without casts.
const (
	PanelWidth             = 384
	PanelHeight            = 580
	WidgetWidth            = 232
	WidgetHeight           = 130
	SettingsWidth          = 480
	SettingsHeight         = 740
	SettingsMinHeight      = 480
	SettingsTitlebarHeight = 38
)

// Shared layout geometry, control sizing, and spacing tokens in logical pixels.
const (
	PanelPadding        float32 = 12
	CardRadius          float32 = 13
	WidgetRadius        float32 = 20
	SettingsGroupRadius float32 = 11
	ControlHeight       float32 = 28
	ControlRadius       float32 = 7
	ControlPaddingX     float32 = 10
	CardPadding         float32 = 12
	SectionGap          float32 = 9
	ItemGap             float32 = 6
	BorderWidth         float32 = 1
	ProgressTrackHeight float32 = 6
	PanelChartHeight    float32 = 64
	WidgetChartHeight   float32 = 44
)

// Shared typography scale tokens in logical pixels.
const (
	MetricFontSize  float32 = 24
	TitleFontSize   float32 = 14
	BodyFontSize    float32 = 13
	CaptionFontSize float32 = 11
)

// Apple macOS neutral graphite/charcoal glass surface, border, typography,
// load-severity, and Apple System Color accent tokens. Treat all exported
// gfx.Color variables as read-only constants.
var (
	// PanelBackground is the translucent neutral-graphite backdrop for the
	// tray-anchored WindowPanel (Apple Control Center aesthetic).
	PanelBackground = gfx.RGBA(34, 34, 36, 0.90)

	// PanelBackgroundSolid is the opaque neutral-graphite surface used for
	// standard windows (macOS System Settings) or non-translucent fallbacks.
	PanelBackgroundSolid = gfx.RGB(30, 30, 32)

	// TitlebarBackgroundSolid is the opaque darker graphite fill for the custom
	// dark titlebar strip of the Preferences window.
	TitlebarBackgroundSolid = gfx.RGB(24, 24, 26)

	// WindowBorderSolid matches the opaque window edge color so the Windows 11
	// custom-titlebar DWM border is continuous without a bright seam.
	WindowBorderSolid = PanelBackgroundSolid

	// WidgetBackground is the frosted neutral-charcoal fill for frameless
	// desktop floating widgets composited over Mica, Acrylic, or the desktop.
	WidgetBackground = gfx.RGBA(36, 36, 38, 0.80)

	// CardBackground is the translucent inner module tile fill inside Control
	// Center panels.
	CardBackground = gfx.RGBA(255, 255, 255, 0.068)

	// CardBackgroundSolid is the opaque grouped-list card surface for standard
	// non-translucent windows such as macOS System Settings.
	CardBackgroundSolid = gfx.RGB(40, 40, 43)

	// CardHoverBackground is the subtle interactive hover fill for clickable
	// tiles and rows.
	CardHoverBackground = gfx.RGBA(255, 255, 255, 0.11)

	// BorderSubtle is the whisper-thin specular border for Control Center
	// tiles, locked Sonoma desktop widgets, and inset group dividers.
	BorderSubtle = gfx.RGBA(255, 255, 255, 0.10)

	// BorderStrong is the emphasized border for focused or active controls.
	BorderStrong = gfx.RGBA(255, 255, 255, 0.16)

	// ControlTrackInput is the high-contrast track and border ink for unchecked
	// switches, radios, and input controls on opaque dark settings surfaces.
	ControlTrackInput = gfx.RGBA(255, 255, 255, 0.24)

	// WidgetUnlockedBorder is the Apple System Blue halo border displayed on
	// unlocked desktop widgets while dragging or repositioning is enabled.
	WidgetUnlockedBorder = gfx.RGBA(10, 132, 255, 0.58)

	// TrackBackground is the unfilled trough background for progress bars,
	// per-core mini bars, and ring gauges.
	TrackBackground = gfx.RGBA(255, 255, 255, 0.10)

	// TextPrimary is the crisp off-white ink for hero metrics and headings.
	TextPrimary = gfx.RGBA(255, 255, 255, 0.94)

	// TextSecondary is the Apple secondary label ink for supporting values and
	// device metadata.
	TextSecondary = gfx.RGBA(235, 235, 245, 0.68)

	// TextMuted is the Apple tertiary label ink for captions, axis hints, and
	// section headers.
	TextMuted = gfx.RGBA(235, 235, 245, 0.50)

	// LoadNormalColor is Apple System Blue (#0A84FF) for normal load (< 70%).
	LoadNormalColor = gfx.RGB(10, 132, 255)

	// LoadWarningColor is Apple System Orange (#FF9F0A) for warning load [70%, 85%).
	LoadWarningColor = gfx.RGB(255, 159, 10)

	// LoadCriticalColor is Apple System Red (#FF453A) for critical load >= 85%.
	LoadCriticalColor = gfx.RGB(255, 69, 58)

	// AccentMemory is Apple System Green (#30D158) for memory utilization bars
	// and memory history charts under normal load.
	AccentMemory = gfx.RGB(48, 209, 88)

	// AccentDownload is Apple System Green (#30D158) for inbound network
	// throughput (↓).
	AccentDownload = gfx.RGB(48, 209, 88)

	// AccentUpload is Apple System Cyan (#64D2FF) for outbound network
	// throughput (↑).
	AccentUpload = gfx.RGB(100, 210, 255)

	// AccentDisk is Apple System Indigo (#5E5CE6) for storage capacity bars.
	AccentDisk = gfx.RGB(94, 92, 230)

	// AccentDiskRead is Apple System Cyan (#64D2FF) for physical disk read
	// throughput.
	AccentDiskRead = gfx.RGB(100, 210, 255)

	// AccentDiskWrite is Apple System Indigo (#5E5CE6) for physical disk write
	// throughput.
	AccentDiskWrite = gfx.RGB(94, 92, 230)

	// AccentGPU is Apple System Purple (#BF5AF2) for GPU utilization charts
	// under normal load.
	AccentGPU = gfx.RGB(191, 90, 242)

	// ChartSeriesTeal is Apple System Cyan (#64D2FF) for secondary telemetry
	// series.
	ChartSeriesTeal = gfx.RGB(100, 210, 255)

	// AccentVRAM is Apple System Cyan (#64D2FF) for dedicated GPU VRAM usage
	// bars, badges, and per-process VRAM attribution rows.
	AccentVRAM = ChartSeriesTeal
)

// LoadLevel classifies a percentage utilization metric into one of three
// visual severity tiers.
//
// The zero value is [LoadNormal], matching 0% utilization on startup before the
// first sample arrives.
type LoadLevel uint8

const (
	// LoadNormal represents utilization strictly below [LoadWarningThreshold] (< 70%).
	LoadNormal LoadLevel = iota

	// LoadWarning represents elevated utilization in [70%, 85%).
	LoadWarning

	// LoadCritical represents saturated utilization at or above [LoadCriticalThreshold] (>= 85%).
	LoadCritical
)

// Valid reports whether l is a defined [LoadLevel] tier.
func (l LoadLevel) Valid() bool {
	return l <= LoadCritical
}

// String returns the lowercase canonical name of l ("normal", "warning",
// "critical"), or "unknown" for out-of-range values.
func (l LoadLevel) String() string {
	switch l {
	case LoadNormal:
		return "normal"
	case LoadWarning:
		return "warning"
	case LoadCritical:
		return "critical"
	default:
		return "unknown"
	}
}

// Color returns the semantic accent color associated with l, falling back to
// [LoadNormalColor] for out-of-range values.
func (l LoadLevel) Color() gfx.Color {
	switch l {
	case LoadWarning:
		return LoadWarningColor
	case LoadCritical:
		return LoadCriticalColor
	case LoadNormal:
		return LoadNormalColor
	default:
		return LoadNormalColor
	}
}

// LevelForPercent classifies raw unrounded pct into [LoadNormal],
// [LoadWarning], or [LoadCritical] after sanitizing NaN, ±Inf, and
// out-of-range inputs into [0, 100] via [collector.ClampPercent].
//
// Use LevelForPercent for continuous geometry (such as area charts or progress
// bars). When coloring a text readout formatted via [AppendPercent] or
// [FormatPercent], prefer [LevelForDisplayed] so rounded text and severity
// color agree at tier boundaries.
func LevelForPercent(pct float32) LoadLevel {
	clamped := collector.ClampPercent(pct)
	switch {
	case clamped >= LoadCriticalThreshold:
		return LoadCritical
	case clamped >= LoadWarningThreshold:
		return LoadWarning
	default:
		return LoadNormal
	}
}

// ColorForPercent returns the semantic load-tier [gfx.Color] for raw unrounded
// pct after sanitizing NaN, ±Inf, and out-of-range inputs via
// [collector.ClampPercent].
func ColorForPercent(pct float32) gfx.Color {
	return LevelForPercent(pct).Color()
}

// LevelForDisplayed classifies pct after applying the exact same clamping and
// half-away decimal rounding performed by [AppendPercent] at decimals
// fractional digits, ensuring displayed text (for example 69.6% formatted as
// "70%" at 0 decimals) and its severity tier never disagree.
func LevelForDisplayed(pct float32, decimals int) LoadLevel {
	scaled, prec := quantizePercent(pct, decimals)
	scale := float64(pow10Table[prec])
	val := float64(scaled)
	switch {
	case val >= float64(LoadCriticalThreshold)*scale:
		return LoadCritical
	case val >= float64(LoadWarningThreshold)*scale:
		return LoadWarning
	default:
		return LoadNormal
	}
}

// ColorForDisplayed returns the semantic load-tier [gfx.Color] matching pct
// rounded half-away at decimals fractional digits (identical to
// [AppendPercent]).
func ColorForDisplayed(pct float32, decimals int) gfx.Color {
	return LevelForDisplayed(pct, decimals).Color()
}

// HeroColorForDisplayed returns crisp [TextPrimary] under normal load and
// transitions to [LoadWarningColor] or [LoadCriticalColor] only when the
// rounded displayed percentage enters warning or critical tiers.
func HeroColorForDisplayed(pct float32, decimals int) gfx.Color {
	switch LevelForDisplayed(pct, decimals) {
	case LoadWarning:
		return LoadWarningColor
	case LoadCritical:
		return LoadCriticalColor
	default:
		return TextPrimary
	}
}

// AccentColorForPercent returns normalAccent under normal load and escalates
// to [LoadWarningColor] or [LoadCriticalColor] at warning/critical thresholds.
func AccentColorForPercent(pct float32, normalAccent gfx.Color) gfx.Color {
	switch LevelForPercent(pct) {
	case LoadWarning:
		return LoadWarningColor
	case LoadCritical:
		return LoadCriticalColor
	default:
		return normalAccent
	}
}

// BatteryLevel classifies a battery charge percentage (quantized identically to
// whole-percent [AppendPercent] display) into severity tiers:
//   - Charging always returns [LoadNormal] (healthy green).
//   - Non-charging < 20% returns [LoadCritical] (red).
//   - Non-charging < 35% returns [LoadWarning] (orange).
//   - Otherwise returns [LoadNormal] (green).
func BatteryLevel(pct float32, charging bool) LoadLevel {
	if charging {
		return LoadNormal
	}
	scaled, _ := quantizePercent(pct, 0)
	switch {
	case scaled < uint64(BatteryCriticalThreshold):
		return LoadCritical
	case scaled < uint64(BatteryWarningThreshold):
		return LoadWarning
	default:
		return LoadNormal
	}
}

// BatteryColor returns the semantic accent [gfx.Color] for a battery reading:
// [LoadCriticalColor] (< 20% non-charging), [LoadWarningColor] (< 35%
// non-charging), or [AccentMemory] (Apple System Green) when charging or healthy.
func BatteryColor(pct float32, charging bool) gfx.Color {
	switch BatteryLevel(pct, charging) {
	case LoadCritical:
		return LoadCriticalColor
	case LoadWarning:
		return LoadWarningColor
	default:
		return AccentMemory
	}
}

// DarkTheme returns a Viva [gfx.Theme] tailored for Murmur's translucent dark
// glass panel and floating widgets, binding Murmur's surface colors, three-tier
// semantic status colors, chart series palette, and compact desktop metrics.
//
// Construct DarkTheme once per window or model initialization (storing it on
// the model for ui.PageConfig{Theme: &m.theme}) rather than calling it per
// paint frame.
func DarkTheme() gfx.Theme {
	t := gfx.DarkTheme()
	t.Background = PanelBackground
	t.Foreground = TextPrimary
	t.Card = CardBackground
	t.CardForeground = TextPrimary
	t.CardElevated = CardHoverBackground
	t.Popover = PanelBackgroundSolid
	t.PopoverForeground = TextPrimary
	t.Muted = TrackBackground
	t.MutedForeground = TextMuted
	t.Border = BorderSubtle
	t.Hover = CardHoverBackground
	t.Input = ControlTrackInput
	t.Primary = LoadNormalColor
	t.PrimaryForeground = gfx.RGB(255, 255, 255)
	t.Selection = LoadNormalColor.WithAlpha(0.28)
	t.SelectionForeground = TextPrimary
	t.Secondary = CardBackgroundSolid
	t.SecondaryForeground = TextSecondary
	t.Accent = CardHoverBackground
	t.AccentForeground = TextPrimary
	t.Ring = LoadNormalColor.WithAlpha(0.60)
	t.Success = AccentDownload
	t.Warning = LoadWarningColor
	t.Danger = LoadCriticalColor
	t.DangerForeground = TextPrimary
	t.Chart = [5]gfx.Color{
		LoadNormalColor,
		AccentDownload,
		ChartSeriesTeal,
		AccentDiskWrite,
		AccentGPU,
	}
	t.Metrics.ControlHeight = ControlHeight
	t.Metrics.RadiusControl = ControlRadius
	t.Metrics.RadiusSurface = CardRadius
	t.Metrics.FontSizeS = CaptionFontSize
	t.Metrics.FontSizeM = BodyFontSize
	t.Metrics.FontSizeL = MetricFontSize
	t.Metrics.PadControlX = ControlPaddingX
	t.Metrics.PadSurface = CardPadding
	t.Metrics.GapItem = ItemGap
	return t
}

// OpaqueDarkTheme returns a Viva [gfx.Theme] matching [DarkTheme] with opaque
// background and card surfaces for standard non-translucent windows (such as
// Preferences/Settings or fallback rendering when window transparency is
// unsupported).
//
// Construct OpaqueDarkTheme once per window or model initialization rather than
// calling it on every paint frame.
func OpaqueDarkTheme() gfx.Theme {
	t := DarkTheme()
	t.Background = PanelBackgroundSolid
	t.Card = CardBackgroundSolid
	return t
}
