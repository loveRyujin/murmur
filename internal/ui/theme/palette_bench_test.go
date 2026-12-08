package theme_test

import (
	"testing"

	"github.com/vivaui/viva/gfx"

	"murmur/internal/ui/theme"
)

func BenchmarkLevelForPercent(b *testing.B) {
	b.ReportAllocs()
	var sink theme.LoadLevel
	pcts := [...]float32{12.5, 72.0, 91.4, -1.0}
	i := 0
	for b.Loop() {
		sink = theme.LevelForPercent(pcts[i&3])
		i++
	}
	_ = sink
}

func BenchmarkColorForPercent(b *testing.B) {
	b.ReportAllocs()
	var sink gfx.Color
	pcts := [...]float32{12.5, 72.0, 91.4, 105.0}
	i := 0
	for b.Loop() {
		sink = theme.ColorForPercent(pcts[i&3])
		i++
	}
	_ = sink
}

func BenchmarkLevelForDisplayed(b *testing.B) {
	b.ReportAllocs()
	var sink theme.LoadLevel
	pcts := [...]float32{12.5, 69.6, 84.96, 99.96}
	i := 0
	for b.Loop() {
		sink = theme.LevelForDisplayed(pcts[i&3], 1)
		i++
	}
	_ = sink
}

func BenchmarkColorForDisplayed(b *testing.B) {
	b.ReportAllocs()
	var sink gfx.Color
	pcts := [...]float32{12.5, 69.6, 84.96, 99.96}
	i := 0
	for b.Loop() {
		sink = theme.ColorForDisplayed(pcts[i&3], 0)
		i++
	}
	_ = sink
}

func BenchmarkPaletteHelpers(b *testing.B) {
	b.ReportAllocs()
	var c0, c1, c2, c3, c4, c5 gfx.Color
	pal := theme.LightPalette()
	pcts := [...]float32{12.5, 69.6, 84.96, 99.96}
	levels := [...]theme.LoadLevel{theme.LoadNormal, theme.LoadWarning, theme.LoadCritical, theme.LoadNormal}
	i := 0
	for b.Loop() {
		idx := i & 3
		c0 = pal.ColorForPercent(pcts[idx])
		c1 = pal.HeroColorForDisplayed(pcts[idx], 0)
		c2 = pal.AccentColorForPercent(pcts[idx], pal.AccentGPU)
		c3 = pal.BatteryColor(pcts[idx], false)
		c4 = pal.VRAMBarColor(levels[idx])
		c5 = pal.VRAMBadgeBg(levels[idx])
		i++
	}
	_, _, _, _, _, _ = c0, c1, c2, c3, c4, c5
}

func BenchmarkPaletteThemeFor(b *testing.B) {
	b.ReportAllocs()
	var sink gfx.Theme
	dark := theme.DarkPalette()
	light := theme.LightPalette()
	i := 0
	for b.Loop() {
		if i&1 == 0 {
			sink = theme.ThemeFor(dark)
		} else {
			sink = theme.OpaqueThemeFor(light)
		}
		i++
	}
	_ = sink
}
