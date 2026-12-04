package tray_test

import (
	"testing"

	"murmur/internal/tray"
)

func BenchmarkLookupGlyph(b *testing.B) {
	runes := [...]rune{'0', '4', '8', '.', '%', 'K', 'M', 'G', 'C', '↑', '↓', ' '}
	b.ReportAllocs()

	for b.Loop() {
		for _, r := range runes {
			_, _ = tray.LookupGlyph(r)
		}
	}
}

func BenchmarkFormatCompactRate(b *testing.B) {
	cases := []struct {
		name string
		rate float64
	}{
		{name: "idle_0K", rate: 0},
		{name: "sub_MB_420K", rate: 420 * tray.BytesPerKB},
		{name: "decimal_2.4M", rate: 2.4 * tray.BytesPerMB},
		{name: "integer_125M", rate: 125 * tray.BytesPerMB},
		{name: "decimal_1.2G", rate: 1.2 * tray.BytesPerGB},
	}

	for _, bc := range cases {
		b.Run(bc.name, func(b *testing.B) {
			var dst [16]byte
			b.ReportAllocs()
			for b.Loop() {
				_ = tray.FormatCompactRate(dst[:0], '↑', bc.rate)
			}
		})
	}
}

func BenchmarkFormatCompactRateRunes(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		_ = tray.FormatCompactRateRunes('↓', 2.4*tray.BytesPerMB)
	}
}
