package theme_test

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"

	"murmur/internal/ui/theme"
)

func TestLayoutAndTypographyTokens(t *testing.T) {
	t.Parallel()

	// Verify untyped window dimensions bind cleanly to both int and float32.
	panelWInt := theme.PanelWidth
	panelHInt := theme.PanelHeight
	summaryW := theme.SummaryCardWidth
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
	if summaryW != 244 || theme.SummaryBarHeight != 34 {
		t.Fatalf("summary widget size = (cardW=%d barH=%d), want (244, 34)", summaryW, theme.SummaryBarHeight)
	}
	if theme.SettingsWidth != 480 || theme.SettingsHeight != 740 || theme.SettingsMinHeight != 480 || theme.SettingsTitlebarHeight != 38 {
		t.Fatalf("settings size = %dx%d (minH=%d titlebarH=%d), want 480x740 (minH=480 titlebarH=38)",
			theme.SettingsWidth, theme.SettingsHeight, theme.SettingsMinHeight, theme.SettingsTitlebarHeight)
	}
	if theme.CardRadius != 13 || theme.SummaryCardRadius != 16 || theme.SummaryBarRadius != 17 || theme.SettingsGroupRadius != 11 {
		t.Fatalf("radii = (card=%v summaryCard=%v summaryBar=%v settings=%v), want (13, 16, 17, 11)",
			theme.CardRadius, theme.SummaryCardRadius, theme.SummaryBarRadius, theme.SettingsGroupRadius)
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
	if glass.Ring != theme.LoadNormalColor {
		t.Fatalf("DarkTheme().Ring = %+v, want opaque LoadNormalColor %+v", glass.Ring, theme.LoadNormalColor)
	}
	wantTransition := gfx.Motion{Duration: 150 * time.Millisecond, Easing: gfx.EaseOut}
	if glass.Transition != wantTransition {
		t.Fatalf("DarkTheme().Transition = %+v, want %+v", glass.Transition, wantTransition)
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

func TestPalettesAllColorFieldsNonZero(t *testing.T) {
	t.Parallel()

	dark := theme.DarkPalette()
	light := theme.LightPalette()

	if !dark.IsDark {
		t.Fatal("DarkPalette().IsDark = false, want true")
	}
	if light.IsDark {
		t.Fatal("LightPalette().IsDark = true, want false")
	}
	if theme.PaletteFor(true) != dark {
		t.Fatal("PaletteFor(true) != DarkPalette()")
	}
	if theme.PaletteFor(false) != light {
		t.Fatal("PaletteFor(false) != LightPalette()")
	}

	zeroColor := gfx.Color{}
	colorType := reflect.TypeFor[gfx.Color]()
	for _, tc := range []struct {
		name string
		pal  theme.Palette
	}{
		{name: "DarkPalette", pal: dark},
		{name: "LightPalette", pal: light},
	} {
		val := reflect.ValueOf(tc.pal)
		typ := val.Type()
		colorCount := 0
		for i := range val.NumField() {
			field := typ.Field(i)
			if field.Type != colorType {
				continue
			}
			colorCount++
			col := val.Field(i).Interface().(gfx.Color)
			if col == zeroColor {
				t.Errorf("%s.%s is zero", tc.name, field.Name)
			}
		}
		if colorCount == 0 {
			t.Fatalf("expected gfx.Color fields on Palette")
		}
	}

	if dark.PanelBackgroundSolid == light.PanelBackgroundSolid {
		t.Fatal("DarkPalette and LightPalette share identical PanelBackgroundSolid")
	}
	if dark.TextPrimary == light.TextPrimary {
		t.Fatal("DarkPalette and LightPalette share identical TextPrimary")
	}
	if light.PanelBackgroundSolid != gfx.RGB(243, 243, 246) {
		t.Fatalf("LightPalette().PanelBackgroundSolid = %+v, want RGB(243,243,246)", light.PanelBackgroundSolid)
	}
	if light.WindowBorderSolid != gfx.RGB(214, 214, 220) {
		t.Fatalf("LightPalette().WindowBorderSolid = %+v, want RGB(214,214,220)", light.WindowBorderSolid)
	}
}

func TestLightThemeAndOpaqueLightTheme(t *testing.T) {
	t.Parallel()

	light := theme.LightPalette()
	glass := theme.LightTheme()
	if glass != theme.ThemeFor(light) {
		t.Fatal("LightTheme() != ThemeFor(LightPalette())")
	}
	if glass.Background != light.PanelBackground || glass.Background.Alpha <= 0 || glass.Background.Alpha >= 1 {
		t.Fatalf("LightTheme().Background = %+v, want translucent %+v", glass.Background, light.PanelBackground)
	}
	if glass.Card != light.CardBackground || glass.Card.Alpha <= 0 || glass.Card.Alpha >= 1 {
		t.Fatalf("LightTheme().Card = %+v, want translucent %+v", glass.Card, light.CardBackground)
	}
	if glass.Foreground != light.TextPrimary {
		t.Fatalf("LightTheme().Foreground = %+v, want %+v", glass.Foreground, light.TextPrimary)
	}
	if glass.SelectionForeground != light.TextPrimary {
		t.Fatalf("LightTheme().SelectionForeground = %+v, want %+v", glass.SelectionForeground, light.TextPrimary)
	}
	if glass.DangerForeground != gfx.RGB(255, 255, 255) {
		t.Fatalf("LightTheme().DangerForeground = %+v, want white", glass.DangerForeground)
	}
	if glass.PrimaryForeground != gfx.RGB(255, 255, 255) {
		t.Fatalf("LightTheme().PrimaryForeground = %+v, want white", glass.PrimaryForeground)
	}
	if glass.WarningColor() != light.LoadWarning {
		t.Fatalf("LightTheme().WarningColor() = %+v, want %+v", glass.WarningColor(), light.LoadWarning)
	}
	if glass.Danger != light.LoadCritical {
		t.Fatalf("LightTheme().Danger = %+v, want %+v", glass.Danger, light.LoadCritical)
	}
	if glass.Ring != light.LoadNormal {
		t.Fatalf("LightTheme().Ring = %+v, want opaque LoadNormal %+v", glass.Ring, light.LoadNormal)
	}
	wantTransition := gfx.Motion{Duration: 150 * time.Millisecond, Easing: gfx.EaseOut}
	if glass.Transition != wantTransition {
		t.Fatalf("LightTheme().Transition = %+v, want %+v", glass.Transition, wantTransition)
	}
	for i, c := range glass.Chart {
		if c == (gfx.Color{}) {
			t.Fatalf("LightTheme().Chart[%d] is zero", i)
		}
		if c == light.LoadWarning || c == light.LoadCritical {
			t.Fatalf("LightTheme().Chart[%d] = %+v reuses severity alert color", i, c)
		}
		for j := i + 1; j < len(glass.Chart); j++ {
			if c == glass.Chart[j] {
				t.Fatalf("LightTheme().Chart[%d] duplicates Chart[%d]", i, j)
			}
		}
	}

	opaque := theme.OpaqueLightTheme()
	if opaque != theme.OpaqueThemeFor(light) {
		t.Fatal("OpaqueLightTheme() != OpaqueThemeFor(LightPalette())")
	}
	if opaque.Background != light.PanelBackgroundSolid || opaque.Background.Alpha != 1 {
		t.Fatalf("OpaqueLightTheme().Background = %+v, want opaque %+v", opaque.Background, light.PanelBackgroundSolid)
	}
	if opaque.Card != light.CardBackgroundSolid || opaque.Card.Alpha != 1 {
		t.Fatalf("OpaqueLightTheme().Card = %+v, want opaque %+v", opaque.Card, light.CardBackgroundSolid)
	}
}

func TestPaletteMethods_DarkAndLight(t *testing.T) {
	t.Parallel()

	for _, pal := range []theme.Palette{theme.DarkPalette(), theme.LightPalette()} {
		if pal.ColorForLevel(theme.LoadNormal) != pal.LoadNormal ||
			pal.ColorForLevel(theme.LoadWarning) != pal.LoadWarning ||
			pal.ColorForLevel(theme.LoadCritical) != pal.LoadCritical ||
			pal.ColorForLevel(theme.LoadLevel(99)) != pal.LoadNormal {
			t.Errorf("ColorForLevel mismatch for IsDark=%v", pal.IsDark)
		}
		if pal.ColorForPercent(30) != pal.LoadNormal ||
			pal.ColorForPercent(75) != pal.LoadWarning ||
			pal.ColorForPercent(90) != pal.LoadCritical {
			t.Errorf("ColorForPercent mismatch for IsDark=%v", pal.IsDark)
		}
		if pal.ColorForDisplayed(69.6, 0) != pal.LoadWarning ||
			pal.ColorForDisplayed(69.6, 1) != pal.LoadNormal ||
			pal.ColorForDisplayed(84.6, 0) != pal.LoadCritical {
			t.Errorf("ColorForDisplayed mismatch for IsDark=%v", pal.IsDark)
		}
		if pal.HeroColorForLevel(theme.LoadNormal) != pal.TextPrimary ||
			pal.HeroColorForLevel(theme.LoadWarning) != pal.LoadWarning ||
			pal.HeroColorForLevel(theme.LoadCritical) != pal.LoadCritical {
			t.Errorf("HeroColorForLevel mismatch for IsDark=%v", pal.IsDark)
		}
		if pal.HeroColorForDisplayed(40, 0) != pal.TextPrimary ||
			pal.HeroColorForDisplayed(75, 0) != pal.LoadWarning ||
			pal.HeroColorForDisplayed(90, 0) != pal.LoadCritical {
			t.Errorf("HeroColorForDisplayed mismatch for IsDark=%v", pal.IsDark)
		}
		if pal.AccentColorForPercent(40, pal.AccentGPU) != pal.AccentGPU ||
			pal.AccentColorForPercent(75, pal.AccentGPU) != pal.LoadWarning ||
			pal.AccentColorForPercent(90, pal.AccentGPU) != pal.LoadCritical {
			t.Errorf("AccentColorForPercent mismatch for IsDark=%v", pal.IsDark)
		}
		if pal.BatteryColor(12, false) != pal.LoadCritical ||
			pal.BatteryColor(28, false) != pal.LoadWarning ||
			pal.BatteryColor(60, false) != pal.AccentMemory ||
			pal.BatteryColor(10, true) != pal.AccentMemory {
			t.Errorf("BatteryColor mismatch for IsDark=%v", pal.IsDark)
		}
		if pal.VRAMBarColor(theme.LoadNormal) != pal.AccentVRAM ||
			pal.VRAMBarColor(theme.LoadWarning) != pal.LoadWarning ||
			pal.VRAMBarColor(theme.LoadCritical) != pal.LoadCritical {
			t.Errorf("VRAMBarColor mismatch for IsDark=%v", pal.IsDark)
		}
		if pal.VRAMBadgeBg(theme.LoadNormal) != pal.VRAMBadgeNormal ||
			pal.VRAMBadgeBg(theme.LoadWarning) != pal.VRAMBadgeWarning ||
			pal.VRAMBadgeBg(theme.LoadCritical) != pal.VRAMBadgeDanger {
			t.Errorf("VRAMBadgeBg mismatch for IsDark=%v", pal.IsDark)
		}
	}
}

func TestPaletteMethods_ZeroAllocs(t *testing.T) {
	pals := [...]theme.Palette{theme.DarkPalette(), theme.LightPalette()}
	var sink gfx.Color
	allocs := testing.AllocsPerRun(1000, func() {
		for _, pal := range pals {
			sink = pal.ColorForLevel(theme.LoadWarning)
			sink = pal.ColorForPercent(75)
			sink = pal.ColorForDisplayed(69.6, 0)
			sink = pal.HeroColorForLevel(theme.LoadNormal)
			sink = pal.HeroColorForDisplayed(85, 0)
			sink = pal.AccentColorForPercent(42, pal.AccentGPU)
			sink = pal.BatteryColor(25, false)
			sink = pal.VRAMBarColor(theme.LoadNormal)
			sink = pal.VRAMBadgeBg(theme.LoadCritical)
			sink = pal.IconBadgeBg(pal.LoadNormal)
		}
	})
	_ = sink
	if allocs != 0 {
		t.Fatalf("Palette methods allocated %.2f allocs/op, want 0", allocs)
	}
}

func TestLightAndDarkPalettes_AllColorFieldsDistinct(t *testing.T) {
	t.Parallel()

	darkVal := reflect.ValueOf(theme.DarkPalette())
	lightVal := reflect.ValueOf(theme.LightPalette())
	typ := darkVal.Type()
	colorType := reflect.TypeFor[gfx.Color]()

	checked := 0
	for i := range darkVal.NumField() {
		field := typ.Field(i)
		if field.Type != colorType {
			continue
		}
		checked++
		darkCol := darkVal.Field(i).Interface().(gfx.Color)
		lightCol := lightVal.Field(i).Interface().(gfx.Color)
		if darkCol == lightCol {
			t.Errorf("Palette.%s is identical in DarkPalette and LightPalette: %+v", field.Name, darkCol)
		}
	}
	if checked == 0 {
		t.Fatal("expected gfx.Color fields on Palette")
	}
}

func wcagLinearChannel(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func wcagRelativeLuminance(r, g, b float64) float64 {
	return 0.2126*wcagLinearChannel(r) + 0.7152*wcagLinearChannel(g) + 0.0722*wcagLinearChannel(b)
}

func compositeOverOpaque(fg, bg gfx.Color) gfx.Color {
	a := float64(fg.Alpha)
	return gfx.Color{
		Red:   float32(float64(fg.Red)*a + float64(bg.Red)*(1-a)),
		Green: float32(float64(fg.Green)*a + float64(bg.Green)*(1-a)),
		Blue:  float32(float64(fg.Blue)*a + float64(bg.Blue)*(1-a)),
		Alpha: 1,
	}
}

func wcagContrastOverOpaque(fg, bg gfx.Color) float64 {
	comp := compositeOverOpaque(fg, bg)

	l1 := wcagRelativeLuminance(float64(comp.Red), float64(comp.Green), float64(comp.Blue))
	l2 := wcagRelativeLuminance(float64(bg.Red), float64(bg.Green), float64(bg.Blue))
	hi := max(l1, l2)
	lo := min(l1, l2)
	return (hi + 0.05) / (lo + 0.05)
}

func TestPalettes_WCAGContrastAA(t *testing.T) {
	t.Parallel()

	const minRatio = 4.5
	for _, tc := range []struct {
		name string
		pal  theme.Palette
	}{
		{name: "DarkPalette", pal: theme.DarkPalette()},
		{name: "LightPalette", pal: theme.LightPalette()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			solidBgs := []struct {
				name string
				col  gfx.Color
			}{
				{name: "PanelBackgroundSolid", col: tc.pal.PanelBackgroundSolid},
				{name: "CardBackgroundSolid", col: tc.pal.CardBackgroundSolid},
			}
			cardSheenTop := compositeOverOpaque(tc.pal.CardSheenTop, tc.pal.PanelBackgroundSolid)
			cardSheenBot := compositeOverOpaque(tc.pal.CardSheenBottom, tc.pal.PanelBackgroundSolid)
			widgetSheenTop := compositeOverOpaque(tc.pal.WidgetSheenTop, tc.pal.PanelBackgroundSolid)
			widgetSheenBot := compositeOverOpaque(tc.pal.WidgetSheenBottom, tc.pal.PanelBackgroundSolid)
			allSurfaces := []struct {
				name string
				col  gfx.Color
			}{
				{name: "PanelBackgroundSolid", col: tc.pal.PanelBackgroundSolid},
				{name: "CardBackgroundSolid", col: tc.pal.CardBackgroundSolid},
				{name: "CardSheenTop", col: cardSheenTop},
				{name: "CardSheenBottom", col: cardSheenBot},
				{name: "WidgetSheenTop", col: widgetSheenTop},
				{name: "WidgetSheenBottom", col: widgetSheenBot},
			}
			fgs := []struct {
				name string
				col  gfx.Color
			}{
				{name: "TextPrimary", col: tc.pal.TextPrimary},
				{name: "TextSecondary", col: tc.pal.TextSecondary},
				{name: "TextMuted", col: tc.pal.TextMuted},
				{name: "LoadNormal", col: tc.pal.LoadNormal},
				{name: "LoadWarning", col: tc.pal.LoadWarning},
				{name: "LoadCritical", col: tc.pal.LoadCritical},
				{name: "AccentMemory", col: tc.pal.AccentMemory},
				{name: "AccentDownload", col: tc.pal.AccentDownload},
				{name: "AccentUpload", col: tc.pal.AccentUpload},
				{name: "AccentVRAM", col: tc.pal.AccentVRAM},
			}
			for _, bg := range allSurfaces {
				for _, fg := range fgs {
					ratio := wcagContrastOverOpaque(fg.col, bg.col)
					if ratio < minRatio {
						t.Errorf("%s.%s on %s contrast = %.2f:1, want >= %.1f:1",
							tc.name, fg.name, bg.name, ratio, minRatio)
					}
				}
			}

			// Verify VRAM badge text over VRAMBadgeNormal composited on WidgetBackground
			// (backed by PanelBackgroundSolid and CardBackgroundSolid) meets WCAG AA >= 4.5:1.
			for _, base := range solidBgs {
				widgetSurf := compositeOverOpaque(tc.pal.WidgetBackground, base.col)
				vramBadgeSurf := compositeOverOpaque(tc.pal.VRAMBadgeNormal, widgetSurf)
				ratio := wcagContrastOverOpaque(tc.pal.AccentVRAM, vramBadgeSurf)
				if ratio < minRatio {
					t.Errorf("%s.AccentVRAM on VRAMBadgeNormal/WidgetBackground(%s) contrast = %.2f:1, want >= %.1f:1",
						tc.name, base.name, ratio, minRatio)
				}
			}

			cardGlass := compositeOverOpaque(tc.pal.CardBackground, tc.pal.PanelBackgroundSolid)

			// Verify LoadCritical passes >= 4.5:1 on CardGlass as well as solid surfaces.
			if ratio := wcagContrastOverOpaque(tc.pal.LoadCritical, cardGlass); ratio < minRatio {
				t.Errorf("%s.LoadCritical on CardGlass contrast = %.2f:1, want >= %.1f:1",
					tc.name, ratio, minRatio)
			}

			// Verify LoadWarning over WarnBannerBg on CardGlass meets WCAG AA >= 4.5:1.
			warnBannerSurf := compositeOverOpaque(tc.pal.WarnBannerBg, cardGlass)
			if ratio := wcagContrastOverOpaque(tc.pal.LoadWarning, warnBannerSurf); ratio < minRatio {
				t.Errorf("%s.LoadWarning on WarnBannerBg/CardGlass contrast = %.2f:1, want >= %.1f:1",
					tc.name, ratio, minRatio)
			}

			// Verify LoadWarning over VRAMBadgeWarning and LoadCritical over VRAMBadgeDanger
			// on CardGlass and WidgetBackground meet WCAG AA >= 4.5:1.
			badgeBases := []struct {
				name string
				col  gfx.Color
			}{
				{name: "CardGlass", col: cardGlass},
				{name: "WidgetBackground(PanelBackgroundSolid)", col: compositeOverOpaque(tc.pal.WidgetBackground, tc.pal.PanelBackgroundSolid)},
				{name: "WidgetBackground(CardBackgroundSolid)", col: compositeOverOpaque(tc.pal.WidgetBackground, tc.pal.CardBackgroundSolid)},
			}
			for _, base := range badgeBases {
				warnSurf := compositeOverOpaque(tc.pal.VRAMBadgeWarning, base.col)
				if ratio := wcagContrastOverOpaque(tc.pal.LoadWarning, warnSurf); ratio < minRatio {
					t.Errorf("%s.LoadWarning on VRAMBadgeWarning/%s contrast = %.2f:1, want >= %.1f:1",
						tc.name, base.name, ratio, minRatio)
				}
				dangerSurf := compositeOverOpaque(tc.pal.VRAMBadgeDanger, base.col)
				if ratio := wcagContrastOverOpaque(tc.pal.LoadCritical, dangerSurf); ratio < minRatio {
					t.Errorf("%s.LoadCritical on VRAMBadgeDanger/%s contrast = %.2f:1, want >= %.1f:1",
						tc.name, base.name, ratio, minRatio)
				}
			}

			// Verify white glyph over CloseHoverBg meets WCAG AA >= 4.5:1.
			if ratio := wcagContrastOverOpaque(gfx.RGB(255, 255, 255), tc.pal.CloseHoverBg); ratio < minRatio {
				t.Errorf("%s white on CloseHoverBg contrast = %.2f:1, want >= %.1f:1",
					tc.name, ratio, minRatio)
			}

			// Verify non-text chart/bar accents meet WCAG AA >= 3.0:1 on CardGlass and CardBackgroundSolid.
			const minNonTextRatio = 3.0
			nonTextAccents := []struct {
				name string
				col  gfx.Color
			}{
				{name: "AccentDisk", col: tc.pal.AccentDisk},
				{name: "AccentDiskWrite", col: tc.pal.AccentDiskWrite},
				{name: "AccentGPU", col: tc.pal.AccentGPU},
				{name: "AccentDownload", col: tc.pal.AccentDownload},
				{name: "AccentUpload", col: tc.pal.AccentUpload},
			}
			for _, surf := range []struct {
				name string
				col  gfx.Color
			}{
				{name: "CardGlass", col: cardGlass},
				{name: "CardBackgroundSolid", col: tc.pal.CardBackgroundSolid},
			} {
				for _, acc := range nonTextAccents {
					if ratio := wcagContrastOverOpaque(acc.col, surf.col); ratio < minNonTextRatio {
						t.Errorf("%s.%s on %s non-text contrast = %.2f:1, want >= %.1f:1",
							tc.name, acc.name, surf.name, ratio, minNonTextRatio)
					}
				}
			}

			// Verify WCAG 1.4.11 non-text contrast (>= 3.0:1) for focus ring and unchecked control tracks.
			ring := theme.ThemeFor(tc.pal).Ring
			ringSurfaces := []struct {
				name string
				col  gfx.Color
			}{
				{name: "PanelBackgroundSolid", col: tc.pal.PanelBackgroundSolid},
				{name: "CardBackgroundSolid", col: tc.pal.CardBackgroundSolid},
				{name: "CardGlass", col: cardGlass},
				{name: "SegTrackBg/CardBackgroundSolid", col: compositeOverOpaque(tc.pal.SegTrackBg, tc.pal.CardBackgroundSolid)},
				{name: "SegTrackBg/PanelBackgroundSolid", col: compositeOverOpaque(tc.pal.SegTrackBg, tc.pal.PanelBackgroundSolid)},
			}
			for _, surf := range ringSurfaces {
				if ratio := wcagContrastOverOpaque(ring, surf.col); ratio < minNonTextRatio {
					t.Errorf("%s ThemeFor.Ring on %s non-text contrast = %.2f:1, want >= %.1f:1",
						tc.name, surf.name, ratio, minNonTextRatio)
				}
			}

			for _, surf := range []struct {
				name string
				col  gfx.Color
			}{
				{name: "CardBackgroundSolid", col: tc.pal.CardBackgroundSolid},
				{name: "PanelBackgroundSolid", col: tc.pal.PanelBackgroundSolid},
			} {
				if ratio := wcagContrastOverOpaque(tc.pal.ControlTrackInput, surf.col); ratio < minNonTextRatio {
					t.Errorf("%s.ControlTrackInput on %s non-text contrast = %.2f:1, want >= %.1f:1",
						tc.name, surf.name, ratio, minNonTextRatio)
				}
				if tc.pal.IsDark {
					// Viva's switchRecipe scales dark unchecked track alpha by 0.80.
					switchTrack := tc.pal.ControlTrackInput.WithAlpha(tc.pal.ControlTrackInput.Alpha * 0.80)
					if ratio := wcagContrastOverOpaque(switchTrack, surf.col); ratio < minNonTextRatio {
						t.Errorf("%s.ControlTrackInput(0.80x) on %s non-text contrast = %.2f:1, want >= %.1f:1",
							tc.name, surf.name, ratio, minNonTextRatio)
					}
				}
			}

			// Verify AccentDownload over PillDownloadBg and AccentUpload over PillUploadBg
			// pass WCAG AA >= 4.5:1 on both translucent glass cards and opaque solid cards.
			for _, surf := range []struct {
				name string
				col  gfx.Color
			}{
				{name: "CardGlass", col: cardGlass},
				{name: "CardBackgroundSolid", col: tc.pal.CardBackgroundSolid},
				{name: "CardSheenTop", col: cardSheenTop},
				{name: "CardSheenBottom", col: cardSheenBot},
			} {
				downSurf := compositeOverOpaque(tc.pal.PillDownloadBg, surf.col)
				if ratio := wcagContrastOverOpaque(tc.pal.AccentDownload, downSurf); ratio < minRatio {
					t.Errorf("%s.AccentDownload on PillDownloadBg/%s contrast = %.2f:1, want >= %.1f:1",
						tc.name, surf.name, ratio, minRatio)
				}
				upSurf := compositeOverOpaque(tc.pal.PillUploadBg, surf.col)
				if ratio := wcagContrastOverOpaque(tc.pal.AccentUpload, upSurf); ratio < minRatio {
					t.Errorf("%s.AccentUpload on PillUploadBg/%s contrast = %.2f:1, want >= %.1f:1",
						tc.name, surf.name, ratio, minRatio)
				}
			}

			// Verify every metric badge icon accent passes WCAG 1.4.11 non-text >= 3.0:1
			// over IconBadgeBg(accent) composited across all 6 panel/card/widget surfaces.
			badgeAccents := []struct {
				name string
				col  gfx.Color
			}{
				{name: "LoadNormal", col: tc.pal.LoadNormal},
				{name: "AccentMemory", col: tc.pal.AccentMemory},
				{name: "AccentGPU", col: tc.pal.AccentGPU},
				{name: "AccentDownload", col: tc.pal.AccentDownload},
				{name: "AccentUpload", col: tc.pal.AccentUpload},
				{name: "AccentDisk", col: tc.pal.AccentDisk},
				{name: "AccentVRAM", col: tc.pal.AccentVRAM},
				{name: "LoadWarning", col: tc.pal.LoadWarning},
				{name: "LoadCritical", col: tc.pal.LoadCritical},
			}
			for _, surf := range allSurfaces {
				for _, acc := range badgeAccents {
					badgeSurf := compositeOverOpaque(tc.pal.IconBadgeBg(acc.col), surf.col)
					if ratio := wcagContrastOverOpaque(acc.col, badgeSurf); ratio < minNonTextRatio {
						t.Errorf("%s.%s on IconBadgeBg/%s non-text contrast = %.2f:1, want >= %.1f:1",
							tc.name, acc.name, surf.name, ratio, minNonTextRatio)
					}
				}
			}

			// Verify OnlineDot passes WCAG 1.4.11 non-text >= 3.0:1 on panel header surfaces.
			if ratio := wcagContrastOverOpaque(tc.pal.OnlineDot, tc.pal.PanelBackgroundSolid); ratio < minNonTextRatio {
				t.Errorf("%s.OnlineDot on PanelBackgroundSolid non-text contrast = %.2f:1, want >= %.1f:1",
					tc.name, ratio, minNonTextRatio)
			}
		})
	}
}

func TestPalette_IconBadgeBg(t *testing.T) {
	t.Parallel()

	dark := theme.DarkPalette()
	light := theme.LightPalette()

	darkBg := dark.IconBadgeBg(dark.LoadNormal)
	if darkBg.Red != dark.LoadNormal.Red || darkBg.Green != dark.LoadNormal.Green || darkBg.Blue != dark.LoadNormal.Blue {
		t.Fatalf("DarkPalette.IconBadgeBg RGB = %+v, want %+v", darkBg, dark.LoadNormal)
	}
	if math.Abs(float64(darkBg.Alpha)-0.16) > 1e-4 {
		t.Fatalf("DarkPalette.IconBadgeBg alpha = %v, want 0.16", darkBg.Alpha)
	}

	lightBg := light.IconBadgeBg(light.LoadNormal)
	if lightBg.Red != light.LoadNormal.Red || lightBg.Green != light.LoadNormal.Green || lightBg.Blue != light.LoadNormal.Blue {
		t.Fatalf("LightPalette.IconBadgeBg RGB = %+v, want %+v", lightBg, light.LoadNormal)
	}
	if math.Abs(float64(lightBg.Alpha)-0.12) > 1e-4 {
		t.Fatalf("LightPalette.IconBadgeBg alpha = %v, want 0.12", lightBg.Alpha)
	}
}

func TestIcons_GeometryAndTessellation(t *testing.T) {
	t.Parallel()

	icons := []struct {
		name string
		icon gfx.Icon
	}{
		{name: "IconCPU", icon: theme.IconCPU},
		{name: "IconGPU", icon: theme.IconGPU},
		{name: "IconMemory", icon: theme.IconMemory},
		{name: "IconNetwork", icon: theme.IconNetwork},
		{name: "IconDisk", icon: theme.IconDisk},
		{name: "IconBattery", icon: theme.IconBattery},
		{name: "IconSettings", icon: theme.IconSettings},
		{name: "IconTray", icon: theme.IconTray},
		{name: "IconPulse", icon: theme.IconPulse},
		{name: "IconWidget", icon: theme.IconWidget},
		{name: "IconSliders", icon: theme.IconSliders},
		{name: "IconMonitor", icon: theme.IconMonitor},
		{name: "IconMoon", icon: theme.IconMoon},
		{name: "IconSun", icon: theme.IconSun},
		{name: "IconChevronRight", icon: theme.IconChevronRight},
	}

	var canvas gfx.Canvas
	tint := theme.DarkPalette().TextPrimary
	bounds := gfx.Rect{X: 4, Y: 4, Width: 16, Height: 16}

	for _, tc := range icons {
		if tc.icon.ViewBox != 24 {
			t.Errorf("%s.ViewBox = %v, want 24", tc.name, tc.icon.ViewBox)
		}
		if tc.icon.Stroke <= 0 {
			t.Errorf("%s.Stroke = %v, want > 0", tc.name, tc.icon.Stroke)
		}
		if tc.icon.Cap != gfx.CapRound || tc.icon.Join != gfx.JoinRound {
			t.Errorf("%s Cap/Join = (%v, %v), want (CapRound, JoinRound)", tc.name, tc.icon.Cap, tc.icon.Join)
		}
		if len(tc.icon.Commands) == 0 {
			t.Errorf("%s.Commands is empty", tc.name)
			continue
		}
		canvas.Reset()
		canvas.DrawIcon(tc.icon, bounds, tint)
		if len(canvas.Triangles()) == 0 {
			t.Errorf("%s produced 0 triangles when tessellated via DrawIcon", tc.name)
		}
	}
}

func TestPaintRingGauge_EdgeCases(t *testing.T) {
	t.Parallel()

	pal := theme.DarkPalette()
	bounds := gfx.Rect{X: 10, Y: 12, Width: 36, Height: 36}

	// Nil canvas must not panic.
	theme.PaintRingGauge(nil, bounds, 0.5, pal.TrackBackground, pal.AccentMemory, 3.5)

	var canvas gfx.Canvas
	// Degenerate bounds or stroke widths produce no geometry and never panic.
	for _, tc := range []struct {
		name   string
		rect   gfx.Rect
		stroke float32
	}{
		{name: "zero width", rect: gfx.Rect{Width: 0, Height: 36}, stroke: 3},
		{name: "zero height", rect: gfx.Rect{Width: 36, Height: 0}, stroke: 3},
		{name: "zero stroke", rect: bounds, stroke: 0},
		{name: "negative stroke", rect: bounds, stroke: -2},
		{name: "stroke exceeds bounds", rect: gfx.Rect{Width: 6, Height: 6}, stroke: 8},
	} {
		canvas.Reset()
		theme.PaintRingGauge(&canvas, tc.rect, 0.5, pal.TrackBackground, pal.AccentMemory, tc.stroke)
		if got := len(canvas.Triangles()); got != 0 {
			t.Errorf("%s produced %d triangles, want 0", tc.name, got)
		}
	}

	// Non-positive and NaN/-Inf fractions draw track only; positive fractions add fill arc.
	canvas.Reset()
	theme.PaintRingGauge(&canvas, bounds, 0, pal.TrackBackground, pal.AccentMemory, 3.5)
	trackOnly := len(canvas.Triangles())
	if trackOnly == 0 {
		t.Fatal("0% ring gauge produced 0 triangles, want non-empty track")
	}

	for _, frac := range []float32{float32(math.NaN()), float32(math.Inf(-1)), -0.25} {
		canvas.Reset()
		theme.PaintRingGauge(&canvas, bounds, frac, pal.TrackBackground, pal.AccentMemory, 3.5)
		if got := len(canvas.Triangles()); got != trackOnly {
			t.Errorf("fraction=%v produced %d triangles, want track-only %d", frac, got, trackOnly)
		}
	}

	for _, frac := range []float32{0.001, 0.25, 0.65, 1.0, 1.5, float32(math.Inf(1))} {
		canvas.Reset()
		theme.PaintRingGauge(&canvas, bounds, frac, pal.TrackBackground, pal.AccentMemory, 3.5)
		if got := len(canvas.Triangles()); got <= trackOnly {
			t.Errorf("fraction=%v produced %d triangles, want > track-only %d", frac, got, trackOnly)
		}
	}
}

func TestPaintRingGauge_ZeroAllocs(t *testing.T) {
	pal := theme.DarkPalette()
	var canvas gfx.Canvas
	bounds := gfx.Rect{X: 8, Y: 8, Width: 36, Height: 36}

	// Warm up canvas retained path and triangle buffers across full-arc capacity.
	for _, f := range [...]float32{0, 0.01, 0.42, 0.85, 1.0} {
		canvas.Reset()
		theme.PaintRingGauge(&canvas, bounds, f, pal.TrackBackground, pal.AccentMemory, 3.5)
	}

	allocs := testing.AllocsPerRun(500, func() {
		canvas.Reset()
		theme.PaintRingGauge(&canvas, bounds, 0.64, pal.TrackBackground, pal.AccentMemory, 3.5)
	})
	if allocs != 0 {
		t.Fatalf("PaintRingGauge allocated %.2f allocs/op, want 0", allocs)
	}
}

func TestRGBAToPremultipliedBGRA(t *testing.T) {
	t.Parallel()

	if got := theme.RGBAToPremultipliedBGRA(nil); got != nil {
		t.Fatalf("RGBAToPremultipliedBGRA(nil) = %v, want nil", got)
	}
	if got := theme.RGBAToPremultipliedBGRA([]byte{1, 2, 3}); got != nil {
		t.Fatalf("RGBAToPremultipliedBGRA(short) = %v, want nil", got)
	}

	in := []byte{
		// Opaque pixel: R=255, G=128, B=64, A=255 -> B=64, G=128, R=255, A=255
		255, 128, 64, 255,
		// Fully transparent pixel: R=255, G=128, B=64, A=0 -> B=0, G=0, R=0, A=0
		255, 128, 64, 0,
		// Semi-transparent pixel: R=200, G=100, B=50, A=128
		// B=(50*128+127)/255=25, G=(100*128+127)/255=50, R=(200*128+127)/255=100, A=128
		200, 100, 50, 128,
		// Trailing incomplete pixel bytes should be ignored safely.
		99, 88,
	}
	want := []byte{
		64, 128, 255, 255,
		0, 0, 0, 0,
		25, 50, 100, 128,
	}

	got := theme.RGBAToPremultipliedBGRA(in)
	if len(got) != len(want) {
		t.Fatalf("len(got) = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("RGBAToPremultipliedBGRA byte[%d] = %d, want %d (full=%v)", i, got[i], want[i], got)
		}
	}
}
