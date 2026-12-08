package theme_test

import (
	"math"
	"testing"

	"github.com/vivaui/viva/gfx"

	"murmur/internal/ui/theme"
)

func TestLayoutAndTypographyTokens(t *testing.T) {
	t.Parallel()

	// Verify untyped window dimensions bind cleanly to both int and float32.
	panelWInt := theme.PanelWidth
	panelHInt := theme.PanelHeight
	widgetW := theme.WidgetWidth
	var (
		panelWFlt float32 = theme.PanelWidth
		panelHFlt float32 = theme.PanelHeight
	)
	if panelWInt != 384 || panelHInt != 580 {
		t.Fatalf("panel size = %dx%d, want 384x580", panelWInt, panelHInt)
	}
	if panelWFlt != 384 || panelHFlt != 580 {
		t.Fatalf("panel float size = %vx%v, want 384x580", panelWFlt, panelHFlt)
	}
	if widgetW != 232 || theme.WidgetHeight != 130 {
		t.Fatalf("widget size = %dx%d, want 232x130", widgetW, theme.WidgetHeight)
	}
	if theme.SettingsWidth != 480 || theme.SettingsHeight != 740 || theme.SettingsMinHeight != 480 || theme.SettingsTitlebarHeight != 38 {
		t.Fatalf("settings size = %dx%d (minH=%d titlebarH=%d), want 480x740 (minH=480 titlebarH=38)",
			theme.SettingsWidth, theme.SettingsHeight, theme.SettingsMinHeight, theme.SettingsTitlebarHeight)
	}
	if theme.CardRadius != 13 || theme.WidgetRadius != 20 || theme.SettingsGroupRadius != 11 {
		t.Fatalf("radii = (card=%v widget=%v settings=%v), want (13, 20, 11)",
			theme.CardRadius, theme.WidgetRadius, theme.SettingsGroupRadius)
	}
	if theme.CardPadding <= 0 || theme.SectionGap <= 0 {
		t.Fatalf("invalid geometry tokens: padding=%v gap=%v",
			theme.CardPadding, theme.SectionGap)
	}
	if theme.ControlHeight <= 0 || theme.ControlPaddingX <= 0 {
		t.Fatalf("invalid control tokens: height=%v padX=%v",
			theme.ControlHeight, theme.ControlPaddingX)
	}
	if !(theme.CaptionFontSize < theme.BodyFontSize &&
		theme.BodyFontSize < theme.TitleFontSize &&
		theme.TitleFontSize < theme.MetricFontSize) {
		t.Fatalf("unexpected typography hierarchy: caption=%v body=%v title=%v metric=%v",
			theme.CaptionFontSize, theme.BodyFontSize, theme.TitleFontSize, theme.MetricFontSize)
	}
}

func TestLoadLevel_ValidStringAndColor(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		level     theme.LoadLevel
		wantValid bool
		wantStr   string
		wantColor gfx.Color
	}{
		{
			name:      "zero value is normal",
			level:     theme.LoadNormal,
			wantValid: true,
			wantStr:   "normal",
			wantColor: theme.LoadNormalColor,
		},
		{
			name:      "warning tier",
			level:     theme.LoadWarning,
			wantValid: true,
			wantStr:   "warning",
			wantColor: theme.LoadWarningColor,
		},
		{
			name:      "critical tier",
			level:     theme.LoadCritical,
			wantValid: true,
			wantStr:   "critical",
			wantColor: theme.LoadCriticalColor,
		},
		{
			name:      "out of range falls back safely",
			level:     theme.LoadLevel(99),
			wantValid: false,
			wantStr:   "unknown",
			wantColor: theme.LoadNormalColor,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.level.Valid(); got != tc.wantValid {
				t.Fatalf("LoadLevel(%d).Valid() = %v, want %v", tc.level, got, tc.wantValid)
			}
			if got := tc.level.String(); got != tc.wantStr {
				t.Fatalf("LoadLevel(%d).String() = %q, want %q", tc.level, got, tc.wantStr)
			}
			if got := tc.level.Color(); got != tc.wantColor {
				t.Fatalf("LoadLevel(%d).Color() = %+v, want %+v", tc.level, got, tc.wantColor)
			}
		})
	}
}

func TestLevelAndColorForPercent(t *testing.T) {
	t.Parallel()

	negZero := float32(math.Copysign(0, -1))
	justBelowWarning := math.Nextafter32(theme.LoadWarningThreshold, 0)
	justBelowCritical := math.Nextafter32(theme.LoadCriticalThreshold, 0)

	tests := []struct {
		name      string
		pct       float32
		wantLevel theme.LoadLevel
		wantColor gfx.Color
	}{
		{name: "nan sanitized to normal", pct: float32(math.NaN()), wantLevel: theme.LoadNormal, wantColor: theme.LoadNormalColor},
		{name: "negative infinity sanitized to normal", pct: float32(math.Inf(-1)), wantLevel: theme.LoadNormal, wantColor: theme.LoadNormalColor},
		{name: "negative value sanitized to normal", pct: -15.5, wantLevel: theme.LoadNormal, wantColor: theme.LoadNormalColor},
		{name: "negative zero sanitized to normal", pct: negZero, wantLevel: theme.LoadNormal, wantColor: theme.LoadNormalColor},
		{name: "zero percent normal", pct: 0, wantLevel: theme.LoadNormal, wantColor: theme.LoadNormalColor},
		{name: "midrange normal", pct: 42.5, wantLevel: theme.LoadNormal, wantColor: theme.LoadNormalColor},
		{name: "just below warning threshold", pct: justBelowWarning, wantLevel: theme.LoadNormal, wantColor: theme.LoadNormalColor},
		{name: "exact warning threshold 70", pct: 70, wantLevel: theme.LoadWarning, wantColor: theme.LoadWarningColor},
		{name: "mid warning range", pct: 78.2, wantLevel: theme.LoadWarning, wantColor: theme.LoadWarningColor},
		{name: "just below critical threshold", pct: justBelowCritical, wantLevel: theme.LoadWarning, wantColor: theme.LoadWarningColor},
		{name: "exact critical threshold 85", pct: 85, wantLevel: theme.LoadCritical, wantColor: theme.LoadCriticalColor},
		{name: "high critical 99.9", pct: 99.9, wantLevel: theme.LoadCritical, wantColor: theme.LoadCriticalColor},
		{name: "hundred percent critical", pct: 100, wantLevel: theme.LoadCritical, wantColor: theme.LoadCriticalColor},
		{name: "above hundred clamped to critical", pct: 145.0, wantLevel: theme.LoadCritical, wantColor: theme.LoadCriticalColor},
		{name: "positive infinity clamped to critical", pct: float32(math.Inf(1)), wantLevel: theme.LoadCritical, wantColor: theme.LoadCriticalColor},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := theme.LevelForPercent(tc.pct); got != tc.wantLevel {
				t.Fatalf("LevelForPercent(%v) = %v, want %v", tc.pct, got, tc.wantLevel)
			}
			if got := theme.ColorForPercent(tc.pct); got != tc.wantColor {
				t.Fatalf("ColorForPercent(%v) = %+v, want %+v", tc.pct, got, tc.wantColor)
			}
		})
	}
}

func TestColorForPercent_ZeroAllocs(t *testing.T) {
	inputs := [...]float32{
		float32(math.NaN()),
		float32(math.Inf(-1)),
		-10,
		0,
		42.5,
		70,
		84.9,
		85,
		100,
		150,
		float32(math.Inf(1)),
	}
	var sink gfx.Color
	var lvlSink theme.LoadLevel
	allocs := testing.AllocsPerRun(1000, func() {
		for _, pct := range inputs {
			lvlSink = theme.LevelForPercent(pct)
			sink = theme.ColorForPercent(pct)
			lvlSink = theme.LevelForDisplayed(pct, 0)
			sink = theme.ColorForDisplayed(pct, 1)
			sink = theme.HeroColorForDisplayed(pct, 0)
			sink = theme.AccentColorForPercent(pct, theme.AccentMemory)
		}
	})
	_, _ = sink, lvlSink
	if allocs != 0 {
		t.Fatalf("Level/ColorForPercent/Displayed allocs = %v, want 0", allocs)
	}
}

func TestLevelAndColorForDisplayed_Boundaries(t *testing.T) {
	t.Parallel()

	// Note: IEEE-754 float32(84.95) is 84.94999694824219 (< 84.95), which
	// formats as "84.9%" at 1 decimal place, while Nextafter32(84.95, 100)
	// (84.950005) is the smallest float32 >= 84.95 and formats as "85.0%".
	atOrAbove8495 := math.Nextafter32(84.95, 100)

	tests := []struct {
		name      string
		pct       float32
		decimals  int
		wantText  string
		wantLevel theme.LoadLevel
		wantColor gfx.Color
	}{
		{name: "69.4 at 0dp stays normal", pct: 69.4, decimals: 0, wantText: "69%", wantLevel: theme.LoadNormal, wantColor: theme.LoadNormalColor},
		{name: "69.5 at 0dp half-away promotes to warning", pct: 69.5, decimals: 0, wantText: "70%", wantLevel: theme.LoadWarning, wantColor: theme.LoadWarningColor},
		{name: "69.6 at 0dp promotes to warning", pct: 69.6, decimals: 0, wantText: "70%", wantLevel: theme.LoadWarning, wantColor: theme.LoadWarningColor},
		{name: "69.6 at 1dp stays normal", pct: 69.6, decimals: 1, wantText: "69.6%", wantLevel: theme.LoadNormal, wantColor: theme.LoadNormalColor},
		{name: "69.96 at 1dp promotes to warning", pct: 69.96, decimals: 1, wantText: "70.0%", wantLevel: theme.LoadWarning, wantColor: theme.LoadWarningColor},
		{name: "84.5 at 0dp half-away promotes to critical", pct: 84.5, decimals: 0, wantText: "85%", wantLevel: theme.LoadCritical, wantColor: theme.LoadCriticalColor},
		{name: "84.6 at 0dp promotes to critical", pct: 84.6, decimals: 0, wantText: "85%", wantLevel: theme.LoadCritical, wantColor: theme.LoadCriticalColor},
		{name: "84.95 float32 literal at 1dp matches 84.9 warning", pct: 84.95, decimals: 1, wantText: "84.9%", wantLevel: theme.LoadWarning, wantColor: theme.LoadWarningColor},
		{name: "smallest float32 >= 84.95 at 1dp promotes to 85.0 critical", pct: atOrAbove8495, decimals: 1, wantText: "85.0%", wantLevel: theme.LoadCritical, wantColor: theme.LoadCriticalColor},
		{name: "84.96 at 1dp promotes to 85.0 critical", pct: 84.96, decimals: 1, wantText: "85.0%", wantLevel: theme.LoadCritical, wantColor: theme.LoadCriticalColor},
		{name: "99.96 at 0dp clamps to 100% critical", pct: 99.96, decimals: 0, wantText: "100%", wantLevel: theme.LoadCritical, wantColor: theme.LoadCriticalColor},
		{name: "99.96 at 1dp clamps to 100.0% critical", pct: 99.96, decimals: 1, wantText: "100.0%", wantLevel: theme.LoadCritical, wantColor: theme.LoadCriticalColor},
		{name: "nan at negative decimals sanitized to 0% normal", pct: float32(math.NaN()), decimals: -2, wantText: "0%", wantLevel: theme.LoadNormal, wantColor: theme.LoadNormalColor},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if gotText := theme.FormatPercent(tc.pct, tc.decimals); gotText != tc.wantText {
				t.Fatalf("FormatPercent(%v, %d) = %q, want %q", tc.pct, tc.decimals, gotText, tc.wantText)
			}
			if gotLvl := theme.LevelForDisplayed(tc.pct, tc.decimals); gotLvl != tc.wantLevel {
				t.Fatalf("LevelForDisplayed(%v, %d) = %v, want %v", tc.pct, tc.decimals, gotLvl, tc.wantLevel)
			}
			if gotCol := theme.ColorForDisplayed(tc.pct, tc.decimals); gotCol != tc.wantColor {
				t.Fatalf("ColorForDisplayed(%v, %d) = %+v, want %+v", tc.pct, tc.decimals, gotCol, tc.wantColor)
			}
		})
	}
}

func TestDarkThemeAndOpaqueDarkTheme(t *testing.T) {
	t.Parallel()

	glass := theme.DarkTheme()
	if glass.Background.Alpha <= 0 || glass.Background.Alpha >= 1 {
		t.Fatalf("DarkTheme().Background.Alpha = %v, want translucent (0, 1)", glass.Background.Alpha)
	}
	if glass.Card.Alpha <= 0 || glass.Card.Alpha >= 1 {
		t.Fatalf("DarkTheme().Card.Alpha = %v, want translucent (0, 1)", glass.Card.Alpha)
	}
	if got := glass.WarningColor(); got != theme.LoadWarningColor {
		t.Fatalf("DarkTheme().WarningColor() = %+v, want %+v", got, theme.LoadWarningColor)
	}
	if glass.Danger != theme.LoadCriticalColor {
		t.Fatalf("DarkTheme().Danger = %+v, want %+v", glass.Danger, theme.LoadCriticalColor)
	}
	if glass.Metrics.RadiusSurface != theme.CardRadius || glass.Metrics.PadSurface != theme.CardPadding {
		t.Fatalf("DarkTheme().Metrics surface tokens = (%v, %v), want (%v, %v)",
			glass.Metrics.RadiusSurface, glass.Metrics.PadSurface, theme.CardRadius, theme.CardPadding)
	}
	if glass.Metrics.ControlHeight != theme.ControlHeight || glass.Metrics.PadControlX != theme.ControlPaddingX {
		t.Fatalf("DarkTheme().Metrics control tokens = (%v, %v), want (%v, %v)",
			glass.Metrics.ControlHeight, glass.Metrics.PadControlX, theme.ControlHeight, theme.ControlPaddingX)
	}
	// Verify Viva Metrics type scale: FontSizeS < FontSizeM < FontSizeL and
	// MetricCard value size (FontSizeL - 2) stays strictly larger than body text
	// and preserves Typography H1 > H2 > H3 > H4 > Body > Caption ordering.
	m := glass.Metrics
	if !(m.FontSizeS < m.FontSizeM && m.FontSizeM < m.FontSizeL) {
		t.Fatalf("DarkTheme().Metrics font scale inverted: S=%v M=%v L=%v",
			m.FontSizeS, m.FontSizeM, m.FontSizeL)
	}
	if m.FontSizeL-2 <= m.FontSizeM {
		t.Fatalf("MetricCard value FontSizeL-2 (%v) <= FontSizeM (%v)",
			m.FontSizeL-2, m.FontSizeM)
	}
	if m.FontSizeL <= m.FontSizeM+7 {
		t.Fatalf("Typography H3 (%v) <= H4 (%v)", m.FontSizeL, m.FontSizeM+7)
	}

	// Verify cyan-harmonized focus ring, selection, input, and motion tokens.
	zeroColor := gfx.Color{}
	for name, col := range map[string]gfx.Color{
		"Primary":             glass.Primary,
		"Success":             glass.Success,
		"Input":               glass.Input,
		"Ring":                glass.Ring,
		"Selection":           glass.Selection,
		"SelectionForeground": glass.SelectionForeground,
		"DangerForeground":    glass.DangerForeground,
	} {
		if col == zeroColor {
			t.Fatalf("DarkTheme().%s must not be zero", name)
		}
	}
	if glass.Input != theme.ControlTrackInput {
		t.Fatalf("DarkTheme().Input = %+v, want ControlTrackInput %+v", glass.Input, theme.ControlTrackInput)
	}
	if glass.Transition == (gfx.Motion{}) {
		t.Fatal("DarkTheme().Transition must preserve non-zero default motion")
	}

	// Verify all 5 Chart series colors are distinct and never reuse warning/critical hues.
	for i, c := range glass.Chart {
		if c == zeroColor {
			t.Fatalf("DarkTheme().Chart[%d] is zero", i)
		}
		if c == theme.LoadWarningColor || c == theme.LoadCriticalColor {
			t.Fatalf("DarkTheme().Chart[%d] = %+v reuses severity alert color", i, c)
		}
		for j := i + 1; j < len(glass.Chart); j++ {
			if c == glass.Chart[j] {
				t.Fatalf("DarkTheme().Chart[%d] duplicates Chart[%d]", i, j)
			}
		}
	}

	opaque := theme.OpaqueDarkTheme()
	if opaque.Background.Alpha != 1 {
		t.Fatalf("OpaqueDarkTheme().Background.Alpha = %v, want 1", opaque.Background.Alpha)
	}
	if opaque.Card.Alpha != 1 {
		t.Fatalf("OpaqueDarkTheme().Card.Alpha = %v, want 1", opaque.Card.Alpha)
	}
	if theme.AccentUpload == theme.AccentDownload {
		t.Fatal("AccentUpload and AccentDownload must be distinct colors")
	}
	if theme.AccentVRAM != theme.ChartSeriesTeal || theme.AccentVRAM == theme.AccentGPU {
		t.Fatalf("AccentVRAM = %+v, want ChartSeriesTeal %+v distinct from AccentGPU", theme.AccentVRAM, theme.ChartSeriesTeal)
	}
	if theme.LoadNormalColor == theme.LoadWarningColor || theme.LoadWarningColor == theme.LoadCriticalColor {
		t.Fatal("load tier colors must be distinct")
	}
	if theme.HeroColorForDisplayed(38, 0) != theme.TextPrimary {
		t.Fatalf("HeroColorForDisplayed(38) = %+v, want TextPrimary", theme.HeroColorForDisplayed(38, 0))
	}
	if theme.HeroColorForDisplayed(75, 0) != theme.LoadWarningColor {
		t.Fatalf("HeroColorForDisplayed(75) = %+v, want LoadWarningColor", theme.HeroColorForDisplayed(75, 0))
	}
	if theme.HeroColorForDisplayed(90, 0) != theme.LoadCriticalColor {
		t.Fatalf("HeroColorForDisplayed(90) = %+v, want LoadCriticalColor", theme.HeroColorForDisplayed(90, 0))
	}
	if theme.AccentColorForPercent(40, theme.AccentMemory) != theme.AccentMemory {
		t.Fatalf("AccentColorForPercent(40, AccentMemory) != AccentMemory")
	}
	if theme.AccentColorForPercent(75, theme.AccentDisk) != theme.LoadWarningColor {
		t.Fatalf("AccentColorForPercent(75, AccentDisk) != LoadWarningColor")
	}
	if theme.TitlebarBackgroundSolid != gfx.RGB(24, 24, 26) {
		t.Fatalf("TitlebarBackgroundSolid = %+v, want RGB(24,24,26)", theme.TitlebarBackgroundSolid)
	}
	if theme.WindowBorderSolid != theme.PanelBackgroundSolid {
		t.Fatalf("WindowBorderSolid = %+v, want PanelBackgroundSolid %+v", theme.WindowBorderSolid, theme.PanelBackgroundSolid)
	}
	if theme.WidgetUnlockedBorder.Alpha <= 0 {
		t.Fatalf("WidgetUnlockedBorder alpha = %v, want > 0", theme.WidgetUnlockedBorder.Alpha)
	}
}

func TestBatteryLevelAndColor(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		pct       float32
		charging  bool
		wantLevel theme.LoadLevel
		wantColor gfx.Color
	}{
		{name: "critical below 20 discharging", pct: 12, charging: false, wantLevel: theme.LoadCritical, wantColor: theme.LoadCriticalColor},
		{name: "critical 19.4 rounds to 19", pct: 19.4, charging: false, wantLevel: theme.LoadCritical, wantColor: theme.LoadCriticalColor},
		{name: "19.6 rounds to 20 enters warning", pct: 19.6, charging: false, wantLevel: theme.LoadWarning, wantColor: theme.LoadWarningColor},
		{name: "warning 25 discharging", pct: 25, charging: false, wantLevel: theme.LoadWarning, wantColor: theme.LoadWarningColor},
		{name: "warning 34 discharging", pct: 34, charging: false, wantLevel: theme.LoadWarning, wantColor: theme.LoadWarningColor},
		{name: "healthy 35 discharging", pct: 35, charging: false, wantLevel: theme.LoadNormal, wantColor: theme.AccentMemory},
		{name: "healthy 80 discharging", pct: 80, charging: false, wantLevel: theme.LoadNormal, wantColor: theme.AccentMemory},
		{name: "low battery charging is green", pct: 8, charging: true, wantLevel: theme.LoadNormal, wantColor: theme.AccentMemory},
		{name: "nan discharging critical", pct: float32(math.NaN()), charging: false, wantLevel: theme.LoadCritical, wantColor: theme.LoadCriticalColor},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := theme.BatteryLevel(tc.pct, tc.charging); got != tc.wantLevel {
				t.Errorf("BatteryLevel(%v, %v) = %v, want %v", tc.pct, tc.charging, got, tc.wantLevel)
			}
			if got := theme.BatteryColor(tc.pct, tc.charging); got != tc.wantColor {
				t.Errorf("BatteryColor(%v, %v) = %+v, want %+v", tc.pct, tc.charging, got, tc.wantColor)
			}
		})
	}
}
