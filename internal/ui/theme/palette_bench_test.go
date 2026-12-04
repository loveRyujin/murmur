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
