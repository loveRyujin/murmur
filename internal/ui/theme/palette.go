// Package theme defines Murmur's shared dark and light visual palettes,
// three-tier load severity colors, layout and typography tokens, and
// zero-allocation metric formatters used across the tray panel, desktop
// widgets, and settings UI.
//
// Package theme imports only pure-Go [github.com/vivaui/viva/gfx] types (which
// [github.com/vivaui/viva/ui] re-exports via type aliases) and
// [murmur/internal/collector] clamping contracts, so all theme helpers remain
// testable and buildable with CGO_ENABLED=0 on every host platform.
package theme

import (
	"time"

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
	SummaryCardWidth       = 244
	SummaryBarHeight       = 34
	SettingsWidth          = 480
	SettingsHeight         = 740
	SettingsMinHeight      = 480
	SettingsTitlebarHeight = 38
)

// Shared layout geometry, control sizing, and spacing tokens in logical pixels.
const (
	PanelPadding        float32 = 12
	CardRadius          float32 = 13
	SummaryCardRadius   float32 = 16
	SummaryBarRadius    float32 = 17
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
	// switches, radios, and input controls on opaque dark settings surfaces,
	// tuned to pass WCAG 1.4.11 (>= 3.0:1) even with Viva's 0.80 dark switch
	// track alpha factor.
	ControlTrackInput = gfx.RGBA(255, 255, 255, 0.45)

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
	// section headers, tuned to pass WCAG AA (>= 4.5:1) on dark cards and
	// glass sheen surfaces.
	TextMuted = gfx.RGBA(235, 235, 245, 0.60)

	// LoadNormalColor is Apple System Blue tuned for >= 4.5:1 contrast on dark
	// card and glass sheen surfaces under normal load (< 70%).
	LoadNormalColor = gfx.RGB(72, 166, 255)

	// LoadWarningColor is Apple System Orange (#FF9F0A) for warning load [70%, 85%).
	LoadWarningColor = gfx.RGB(255, 159, 10)

	// LoadCriticalColor is Apple System Red tuned for >= 4.5:1 contrast on dark
	// card and badge surfaces at critical load >= 85%.
	LoadCriticalColor = gfx.RGB(255, 122, 114)

	// AccentMemory is Apple System Green (#30D158) for memory utilization bars
	// and memory history charts under normal load.
	AccentMemory = gfx.RGB(48, 209, 88)

	// AccentDownload is Apple System Green (#30D158) for inbound network
	// throughput (↓).
	AccentDownload = gfx.RGB(48, 209, 88)

	// AccentUpload is Apple System Cyan (#64D2FF) for outbound network
	// throughput (↑).
	AccentUpload = gfx.RGB(100, 210, 255)

	// AccentDisk is Apple System Indigo tuned for >= 3.0:1 non-text contrast
	// over tinted icon badges on dark card and glass sheen surfaces.
	AccentDisk = gfx.RGB(142, 140, 255)

	// AccentDiskRead is Apple System Cyan (#64D2FF) for physical disk read
	// throughput.
	AccentDiskRead = gfx.RGB(100, 210, 255)

	// AccentDiskWrite is Apple System Indigo tuned for >= 3.0:1 non-text
	// contrast on dark card and glass sheen surfaces for physical disk writes.
	AccentDiskWrite = gfx.RGB(142, 140, 255)

	// AccentGPU is Apple System Purple tuned for >= 3.0:1 non-text contrast
	// over tinted icon badges on dark card and glass sheen surfaces.
	AccentGPU = gfx.RGB(204, 118, 250)

	// ChartSeriesTeal is Apple System Cyan (#64D2FF) for secondary telemetry
	// series.
	ChartSeriesTeal = gfx.RGB(100, 210, 255)

	// AccentVRAM is Apple System Cyan (#64D2FF) for dedicated GPU VRAM usage
	// bars, badges, and per-process VRAM attribution rows.
	AccentVRAM = ChartSeriesTeal
)

// Palette is an immutable pure-value color table for one appearance polarity
// (dark or light), covering translucent glass surfaces, opaque fallbacks,
// borders, text hierarchy, semantic load tiers, telemetry accents, and subtle
// badge/banner fills.
type Palette struct {
	IsDark bool

	PanelBackground         gfx.Color
	PanelBackgroundSolid    gfx.Color
	TitlebarBackgroundSolid gfx.Color
	WindowBorderSolid       gfx.Color
	WidgetBackground        gfx.Color
	CardBackground          gfx.Color
	CardBackgroundSolid     gfx.Color
	CardHoverBackground     gfx.Color
	CardSheenTop            gfx.Color
	CardSheenBottom         gfx.Color
	WidgetSheenTop          gfx.Color
	WidgetSheenBottom       gfx.Color

	BorderSubtle         gfx.Color
	BorderStrong         gfx.Color
	ControlTrackInput    gfx.Color
	WidgetUnlockedBorder gfx.Color
	TrackBackground      gfx.Color
	HairlineDivider      gfx.Color

	PillButtonBg         gfx.Color
	PressedBg            gfx.Color
	CloseHoverBg         gfx.Color
	SegTrackBg           gfx.Color
	SegTrackBorder       gfx.Color
	SegActiveBg          gfx.Color
	SegActiveSheenTop    gfx.Color
	SegActiveSheenBottom gfx.Color
	SegHoverBg           gfx.Color
	SegActiveText        gfx.Color
	RowHoverBg           gfx.Color
	ProcBarTrackBg       gfx.Color
	PillDownloadBg       gfx.Color
	PillUploadBg         gfx.Color
	OnlineDot            gfx.Color

	TextPrimary   gfx.Color
	TextSecondary gfx.Color
	TextMuted     gfx.Color

	LoadNormal   gfx.Color
	LoadWarning  gfx.Color
	LoadCritical gfx.Color

	AccentMemory    gfx.Color
	AccentDownload  gfx.Color
	AccentUpload    gfx.Color
	AccentDisk      gfx.Color
	AccentDiskRead  gfx.Color
	AccentDiskWrite gfx.Color
	AccentGPU       gfx.Color
	ChartSeriesTeal gfx.Color
	AccentVRAM      gfx.Color

	WarnBannerBg     gfx.Color
	WarnBannerBorder gfx.Color
	PrimaryRowBg     gfx.Color
	PrimaryRowBorder gfx.Color
	PrimaryBadgeBg   gfx.Color
	VRAMBadgeNormal  gfx.Color
	VRAMBadgeWarning gfx.Color
	VRAMBadgeDanger  gfx.Color
}

var darkPalette = Palette{
	IsDark: true,

	PanelBackground:         PanelBackground,
	PanelBackgroundSolid:    PanelBackgroundSolid,
	TitlebarBackgroundSolid: TitlebarBackgroundSolid,
	WindowBorderSolid:       WindowBorderSolid,
	WidgetBackground:        WidgetBackground,
	CardBackground:          CardBackground,
	CardBackgroundSolid:     CardBackgroundSolid,
	CardHoverBackground:     CardHoverBackground,
	CardSheenTop:            gfx.RGBA(255, 255, 255, 0.095),
	CardSheenBottom:         gfx.RGBA(255, 255, 255, 0.042),
	WidgetSheenTop:          gfx.RGBA(54, 54, 58, 0.86),
	WidgetSheenBottom:       gfx.RGBA(32, 32, 35, 0.80),

	BorderSubtle:         BorderSubtle,
	BorderStrong:         BorderStrong,
	ControlTrackInput:    ControlTrackInput,
	WidgetUnlockedBorder: WidgetUnlockedBorder,
	TrackBackground:      TrackBackground,
	HairlineDivider:      gfx.RGBA(255, 255, 255, 0.08),

	PillButtonBg:         gfx.RGBA(255, 255, 255, 0.08),
	PressedBg:            gfx.RGBA(255, 255, 255, 0.16),
	CloseHoverBg:         gfx.RGB(196, 43, 28),
	SegTrackBg:           gfx.RGBA(0, 0, 0, 0.24),
	SegTrackBorder:       gfx.RGBA(255, 255, 255, 0.06),
	SegActiveBg:          gfx.RGBA(255, 255, 255, 0.17),
	SegActiveSheenTop:    gfx.RGBA(255, 255, 255, 0.22),
	SegActiveSheenBottom: gfx.RGBA(255, 255, 255, 0.14),
	SegHoverBg:           gfx.RGBA(255, 255, 255, 0.06),
	SegActiveText:        gfx.RGB(255, 255, 255),
	RowHoverBg:           gfx.RGBA(255, 255, 255, 0.045),
	ProcBarTrackBg:       gfx.RGBA(255, 255, 255, 0.08),
	PillDownloadBg:       gfx.RGBA(48, 209, 88, 0.14),
	PillUploadBg:         gfx.RGBA(100, 210, 255, 0.14),
	OnlineDot:            gfx.RGB(48, 209, 88),

	TextPrimary:   TextPrimary,
	TextSecondary: TextSecondary,
	TextMuted:     TextMuted,

	LoadNormal:   LoadNormalColor,
	LoadWarning:  LoadWarningColor,
	LoadCritical: LoadCriticalColor,

	AccentMemory:    AccentMemory,
	AccentDownload:  AccentDownload,
	AccentUpload:    AccentUpload,
	AccentDisk:      AccentDisk,
	AccentDiskRead:  AccentDiskRead,
	AccentDiskWrite: AccentDiskWrite,
	AccentGPU:       AccentGPU,
	ChartSeriesTeal: ChartSeriesTeal,
	AccentVRAM:      AccentVRAM,

	WarnBannerBg:     gfx.RGBA(255, 159, 10, 0.14),
	WarnBannerBorder: gfx.RGBA(255, 159, 10, 0.36),
	PrimaryRowBg:     gfx.RGBA(94, 92, 230, 0.16),
	PrimaryRowBorder: gfx.RGBA(94, 92, 230, 0.42),
	PrimaryBadgeBg:   gfx.RGBA(94, 92, 230, 0.28),
	VRAMBadgeNormal:  gfx.RGBA(100, 210, 255, 0.16),
	VRAMBadgeWarning: gfx.RGBA(255, 159, 10, 0.18),
	VRAMBadgeDanger:  gfx.RGBA(255, 69, 58, 0.14),
}

var lightPalette = Palette{
	IsDark: false,

	PanelBackground:         gfx.RGBA(244, 244, 247, 0.90),
	PanelBackgroundSolid:    gfx.RGB(243, 243, 246),
	TitlebarBackgroundSolid: gfx.RGB(235, 235, 240),
	WindowBorderSolid:       gfx.RGB(214, 214, 220),
	WidgetBackground:        gfx.RGBA(248, 248, 250, 0.86),
	CardBackground:          gfx.RGBA(255, 255, 255, 0.72),
	CardBackgroundSolid:     gfx.RGB(255, 255, 255),
	CardHoverBackground:     gfx.RGBA(0, 0, 0, 0.075),
	CardSheenTop:            gfx.RGBA(255, 255, 255, 0.88),
	CardSheenBottom:         gfx.RGBA(255, 255, 255, 0.66),
	WidgetSheenTop:          gfx.RGBA(255, 255, 255, 0.92),
	WidgetSheenBottom:       gfx.RGBA(244, 244, 248, 0.84),

	BorderSubtle:         gfx.RGBA(0, 0, 0, 0.14),
	BorderStrong:         gfx.RGBA(0, 0, 0, 0.16),
	ControlTrackInput:    gfx.RGBA(0, 0, 0, 0.43),
	WidgetUnlockedBorder: gfx.RGBA(0, 122, 255, 0.65),
	TrackBackground:      gfx.RGBA(0, 0, 0, 0.09),
	HairlineDivider:      gfx.RGBA(0, 0, 0, 0.08),

	PillButtonBg:         gfx.RGBA(0, 0, 0, 0.04),
	PressedBg:            gfx.RGBA(0, 0, 0, 0.095),
	CloseHoverBg:         gfx.RGB(181, 0, 18),
	SegTrackBg:           gfx.RGBA(0, 0, 0, 0.075),
	SegTrackBorder:       gfx.RGBA(0, 0, 0, 0.06),
	SegActiveBg:          gfx.RGB(255, 255, 255),
	SegActiveSheenTop:    gfx.RGB(255, 255, 255),
	SegActiveSheenBottom: gfx.RGB(246, 246, 250),
	SegHoverBg:           gfx.RGBA(0, 0, 0, 0.045),
	SegActiveText:        gfx.RGBA(0, 0, 0, 0.90),
	RowHoverBg:           gfx.RGBA(0, 0, 0, 0.04),
	ProcBarTrackBg:       gfx.RGBA(0, 0, 0, 0.08),
	PillDownloadBg:       gfx.RGBA(16, 116, 54, 0.10),
	PillUploadBg:         gfx.RGBA(0, 113, 164, 0.10),
	OnlineDot:            gfx.RGB(21, 128, 61),

	TextPrimary:   gfx.RGBA(28, 28, 30, 0.96),
	TextSecondary: gfx.RGBA(60, 60, 67, 0.84),
	TextMuted:     gfx.RGBA(60, 60, 67, 0.74),

	LoadNormal:   gfx.RGB(0, 102, 204),
	LoadWarning:  gfx.RGB(154, 68, 7),
	LoadCritical: gfx.RGB(181, 0, 18),

	AccentMemory:    gfx.RGB(21, 128, 61),
	AccentDownload:  gfx.RGB(16, 116, 54),
	AccentUpload:    gfx.RGB(0, 113, 164),
	AccentDisk:      gfx.RGB(79, 70, 229),
	AccentDiskRead:  gfx.RGB(0, 113, 164),
	AccentDiskWrite: gfx.RGB(79, 70, 229),
	AccentGPU:       gfx.RGB(137, 68, 171),
	ChartSeriesTeal: gfx.RGB(0, 113, 164),
	AccentVRAM:      gfx.RGB(0, 95, 138),

	WarnBannerBg:     gfx.RGBA(154, 68, 7, 0.10),
	WarnBannerBorder: gfx.RGBA(154, 68, 7, 0.34),
	PrimaryRowBg:     gfx.RGBA(79, 70, 229, 0.10),
	PrimaryRowBorder: gfx.RGBA(79, 70, 229, 0.34),
	PrimaryBadgeBg:   gfx.RGBA(79, 70, 229, 0.16),
	VRAMBadgeNormal:  gfx.RGBA(0, 95, 138, 0.14),
	VRAMBadgeWarning: gfx.RGBA(154, 68, 7, 0.12),
	VRAMBadgeDanger:  gfx.RGBA(181, 0, 18, 0.12),
}

// DarkPalette returns Murmur's dark-mode [Palette] by value.
func DarkPalette() Palette {
	return darkPalette
}

// LightPalette returns Murmur's light-mode [Palette] by value.
func LightPalette() Palette {
	return lightPalette
}

// PaletteFor returns [DarkPalette] when dark is true and [LightPalette]
// otherwise.
func PaletteFor(dark bool) Palette {
	if dark {
		return darkPalette
	}
	return lightPalette
}

// ColorForLevel returns the semantic load-tier color for level in p, falling
// back to p.LoadNormal for out-of-range values.
func (p Palette) ColorForLevel(level LoadLevel) gfx.Color {
	switch level {
	case LoadWarning:
		return p.LoadWarning
	case LoadCritical:
		return p.LoadCritical
	default:
		return p.LoadNormal
	}
}

// ColorForPercent returns the semantic load-tier color for raw unrounded pct in
// p after sanitizing NaN, ±Inf, and out-of-range values.
func (p Palette) ColorForPercent(pct float32) gfx.Color {
	return p.ColorForLevel(LevelForPercent(pct))
}

// ColorForDisplayed returns the semantic load-tier color matching pct rounded
// half-away at decimals fractional digits (identical to [AppendPercent]).
func (p Palette) ColorForDisplayed(pct float32, decimals int) gfx.Color {
	return p.ColorForLevel(LevelForDisplayed(pct, decimals))
}

// HeroColorForLevel returns p.TextPrimary under normal load and escalates to
// p.LoadWarning or p.LoadCritical for elevated severity tiers.
func (p Palette) HeroColorForLevel(level LoadLevel) gfx.Color {
	switch level {
	case LoadWarning:
		return p.LoadWarning
	case LoadCritical:
		return p.LoadCritical
	default:
		return p.TextPrimary
	}
}

// HeroColorForDisplayed returns p.TextPrimary under normal load and transitions
// to p.LoadWarning or p.LoadCritical when the rounded displayed percentage
// enters warning or critical tiers.
func (p Palette) HeroColorForDisplayed(pct float32, decimals int) gfx.Color {
	return p.HeroColorForLevel(LevelForDisplayed(pct, decimals))
}

// AccentColorForPercent returns normalAccent under normal load and escalates to
// p.LoadWarning or p.LoadCritical at warning/critical thresholds.
func (p Palette) AccentColorForPercent(pct float32, normalAccent gfx.Color) gfx.Color {
	switch LevelForPercent(pct) {
	case LoadWarning:
		return p.LoadWarning
	case LoadCritical:
		return p.LoadCritical
	default:
		return normalAccent
	}
}

// BatteryColor returns the semantic accent color in p for a battery reading:
// p.LoadCritical (< 20% non-charging), p.LoadWarning (< 35% non-charging), or
// p.AccentMemory when charging or healthy.
func (p Palette) BatteryColor(pct float32, charging bool) gfx.Color {
	switch BatteryLevel(pct, charging) {
	case LoadCritical:
		return p.LoadCritical
	case LoadWarning:
		return p.LoadWarning
	default:
		return p.AccentMemory
	}
}

// VRAMBarColor returns the dedicated VRAM progress bar / badge ink color for
// level in p.
func (p Palette) VRAMBarColor(level LoadLevel) gfx.Color {
	switch level {
	case LoadWarning:
		return p.LoadWarning
	case LoadCritical:
		return p.LoadCritical
	default:
		return p.AccentVRAM
	}
}

// VRAMBadgeBg returns the subtle VRAM pill badge background color for level in
// p.
func (p Palette) VRAMBadgeBg(level LoadLevel) gfx.Color {
	switch level {
	case LoadWarning:
		return p.VRAMBadgeWarning
	case LoadCritical:
		return p.VRAMBadgeDanger
	default:
		return p.VRAMBadgeNormal
	}
}

// IconBadgeBg returns a translucent accent-tinted surface fill for metric and
// section icon badges (16% opacity in dark mode, 12% in light mode).
func (p Palette) IconBadgeBg(accent gfx.Color) gfx.Color {
	if p.IsDark {
		return accent.WithAlpha(0.16)
	}
	return accent.WithAlpha(0.12)
}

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

// Color returns the dark-palette semantic accent color associated with l,
// falling back to [LoadNormalColor] for out-of-range values. Theme-aware UI
// code should use [Palette.ColorForLevel] instead.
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

// ColorForPercent returns the dark-palette semantic load-tier [gfx.Color] for
// raw unrounded pct after sanitizing NaN, ±Inf, and out-of-range inputs via
// [collector.ClampPercent]. Theme-aware UI code should use
// [Palette.ColorForPercent] instead.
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

// ColorForDisplayed returns the dark-palette semantic load-tier [gfx.Color]
// matching pct rounded half-away at decimals fractional digits (identical to
// [AppendPercent]). Theme-aware UI code should use [Palette.ColorForDisplayed]
// instead.
func ColorForDisplayed(pct float32, decimals int) gfx.Color {
	return LevelForDisplayed(pct, decimals).Color()
}

// HeroColorForDisplayed returns dark-palette [TextPrimary] under normal load
// and transitions to [LoadWarningColor] or [LoadCriticalColor] only when the
// rounded displayed percentage enters warning or critical tiers. Theme-aware
// UI code should use [Palette.HeroColorForDisplayed] instead.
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
// to dark-palette [LoadWarningColor] or [LoadCriticalColor] at
// warning/critical thresholds. Theme-aware UI code should use
// [Palette.AccentColorForPercent] instead.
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

// BatteryColor returns the dark-palette semantic accent [gfx.Color] for a
// battery reading: [LoadCriticalColor] (< 20% non-charging),
// [LoadWarningColor] (< 35% non-charging), or [AccentMemory] (Apple System
// Green) when charging or healthy. Theme-aware UI code should use
// [Palette.BatteryColor] instead.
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

// ThemeFor returns a Viva [gfx.Theme] tailored for Murmur's translucent glass
// panel and floating widgets using pal's color tokens and compact desktop
// metrics.
//
// Construct ThemeFor once per window or on theme change rather than per paint
// frame.
func ThemeFor(pal Palette) gfx.Theme {
	var t gfx.Theme
	if pal.IsDark {
		t = gfx.DarkTheme()
	} else {
		t = gfx.LightTheme()
	}
	t.Background = pal.PanelBackground
	t.Foreground = pal.TextPrimary
	t.Card = pal.CardBackground
	t.CardForeground = pal.TextPrimary
	t.CardElevated = pal.CardHoverBackground
	t.Popover = pal.PanelBackgroundSolid
	t.PopoverForeground = pal.TextPrimary
	t.Muted = pal.TrackBackground
	t.MutedForeground = pal.TextMuted
	t.Border = pal.BorderSubtle
	t.Hover = pal.CardHoverBackground
	t.Input = pal.ControlTrackInput
	t.Primary = pal.LoadNormal
	t.PrimaryForeground = gfx.RGB(255, 255, 255)
	t.Selection = pal.LoadNormal.WithAlpha(0.28)
	t.SelectionForeground = pal.TextPrimary
	t.Secondary = pal.CardBackgroundSolid
	t.SecondaryForeground = pal.TextSecondary
	t.Accent = pal.CardHoverBackground
	t.AccentForeground = pal.TextPrimary
	t.Ring = pal.LoadNormal
	t.Transition = gfx.Motion{Duration: 150 * time.Millisecond, Easing: gfx.EaseOut}
	t.Success = pal.AccentDownload
	t.Warning = pal.LoadWarning
	t.Danger = pal.LoadCritical
	t.DangerForeground = gfx.RGB(255, 255, 255)
	t.Chart = [5]gfx.Color{
		pal.LoadNormal,
		pal.AccentDownload,
		pal.ChartSeriesTeal,
		pal.AccentDiskWrite,
		pal.AccentGPU,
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

// OpaqueThemeFor returns a Viva [gfx.Theme] matching [ThemeFor] with opaque
// background and card surfaces for standard non-translucent windows (such as
// Preferences/Settings or fallback rendering when window transparency is
// unsupported).
func OpaqueThemeFor(pal Palette) gfx.Theme {
	t := ThemeFor(pal)
	t.Background = pal.PanelBackgroundSolid
	t.Card = pal.CardBackgroundSolid
	return t
}

// DarkTheme returns a Viva [gfx.Theme] tailored for Murmur's translucent dark
// glass panel and floating widgets, binding Murmur's surface colors, three-tier
// semantic status colors, chart series palette, and compact desktop metrics.
//
// Construct DarkTheme once per window or model initialization (storing it on
// the model for ui.PageConfig{Theme: &m.theme}) rather than calling it per
// paint frame.
func DarkTheme() gfx.Theme {
	return ThemeFor(DarkPalette())
}

// OpaqueDarkTheme returns a Viva [gfx.Theme] matching [DarkTheme] with opaque
// background and card surfaces for standard non-translucent windows (such as
// Preferences/Settings or fallback rendering when window transparency is
// unsupported).
//
// Construct OpaqueDarkTheme once per window or model initialization rather than
// calling it on every paint frame.
func OpaqueDarkTheme() gfx.Theme {
	return OpaqueThemeFor(DarkPalette())
}

// LightTheme returns a Viva [gfx.Theme] tailored for Murmur's translucent light
// glass panel and floating widgets.
func LightTheme() gfx.Theme {
	return ThemeFor(LightPalette())
}

// OpaqueLightTheme returns a Viva [gfx.Theme] matching [LightTheme] with opaque
// background and card surfaces for standard non-translucent light windows.
func OpaqueLightTheme() gfx.Theme {
	return OpaqueThemeFor(LightPalette())
}
