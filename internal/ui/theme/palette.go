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
)

// Shared window dimensions in logical pixels. Declared as untyped integer
// constants so callers can pass them directly to both int fields (app.Config)
// and float32 layout methods (ui.Box / gfx.Rect) without casts.
const (
	PanelWidth     = 340
	PanelHeight    = 480
	WidgetWidth    = 220
	WidgetHeight   = 124
	SettingsWidth  = 460
	SettingsHeight = 520
)

// Shared layout geometry, control sizing, and spacing tokens in logical pixels.
const (
	PanelPadding        float32 = 12
	CardRadius          float32 = 10
	ControlHeight       float32 = 28
	ControlRadius       float32 = 6
	ControlPaddingX     float32 = 10
	CardPadding         float32 = 12
	SectionGap          float32 = 8
	ItemGap             float32 = 6
	BorderWidth         float32 = 1
	ProgressTrackHeight float32 = 6
	PanelChartHeight    float32 = 64
	WidgetChartHeight   float32 = 44
)

// Shared typography scale tokens in logical pixels.
const (
	MetricFontSize  float32 = 22
	TitleFontSize   float32 = 14
	BodyFontSize    float32 = 13
	CaptionFontSize float32 = 11
)

// Dark translucent glass surface, border, typography, load-severity, and stream
// accent color tokens. Treat all exported gfx.Color variables as read-only
// constants.
var (
	// PanelBackground is the translucent dark-slate glass backdrop for the
	// tray-anchored WindowPanel.
	PanelBackground = gfx.RGBA(16, 18, 24, 0.88)

	// PanelBackgroundSolid is the opaque dark-slate surface used for standard
	// windows or when OS window transparency/backdrop materials are unavailable.
	PanelBackgroundSolid = gfx.RGB(16, 18, 24)

	// WidgetBackground is the frosted translucent dark fill for frameless
	// desktop floating widgets composited over Mica, Acrylic, or the desktop.
	WidgetBackground = gfx.RGBA(18, 21, 28, 0.76)

	// CardBackground is the elevated inner card surface inside panels and
	// settings views.
	CardBackground = gfx.RGBA(28, 32, 42, 0.72)

	// CardBackgroundSolid is the opaque inner card surface for non-translucent
	// windows.
	CardBackgroundSolid = gfx.RGB(24, 28, 37)

	// CardHoverBackground is the subtle interactive hover fill for clickable
	// cards and rows.
	CardHoverBackground = gfx.RGBA(38, 43, 56, 0.82)

	// BorderSubtle is the 1px specular glass border for cards, widgets, and
	// section dividers.
	BorderSubtle = gfx.RGBA(255, 255, 255, 0.09)

	// BorderStrong is the emphasized border for focused or active surfaces.
	BorderStrong = gfx.RGBA(255, 255, 255, 0.16)

	// TrackBackground is the unfilled trough background for progress bars,
	// per-core mini bars, and ring gauges.
	TrackBackground = gfx.RGBA(255, 255, 255, 0.10)

	// TextPrimary is the high-contrast off-white ink for primary metrics and
	// headings.
	TextPrimary = gfx.RGB(244, 246, 250)

	// TextSecondary is the medium-emphasis ink for secondary values and device
	// metadata (such as active interface or LAN IP).
	TextSecondary = gfx.RGB(176, 184, 198)

	// TextMuted is the low-emphasis ink for captions, axis hints, and unit
	// labels.
	TextMuted = gfx.RGB(130, 139, 156)

	// LoadNormalColor is the calm cyan-blue accent for utilization below 70%.
	LoadNormalColor = gfx.RGB(56, 189, 248)

	// LoadWarningColor is the warm amber accent for utilization in [70%, 85%).
	LoadWarningColor = gfx.RGB(245, 158, 11)

	// LoadCriticalColor is the coral-red accent for utilization at or above 85%.
	LoadCriticalColor = gfx.RGB(255, 99, 102)

	// AccentUpload is the soft violet-indigo accent for outbound network
	// throughput (↑), chosen to remain distinct from warning/critical hues.
	AccentUpload = gfx.RGB(168, 139, 250)

	// AccentDownload is the crisp mint-emerald accent for inbound network
	// throughput (↓).
	AccentDownload = gfx.RGB(52, 211, 153)

	// AccentDiskRead is the cyan-blue accent for physical disk read throughput.
	AccentDiskRead = gfx.RGB(56, 189, 248)

	// AccentDiskWrite is the periwinkle-indigo accent for physical disk write
	// throughput.
	AccentDiskWrite = gfx.RGB(129, 140, 248)

	// ChartSeriesTeal is a neutral aqua-teal accent used as the fifth multi-series
	// chart color so ordinary series never borrow warning or critical hues.
	ChartSeriesTeal = gfx.RGB(45, 212, 191)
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
	t.Input = BorderStrong
	t.Primary = LoadNormalColor
	t.PrimaryForeground = PanelBackgroundSolid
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
		AccentUpload,
		AccentDiskWrite,
		ChartSeriesTeal,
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
