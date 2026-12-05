package tray_test

import (
	"math"
	"testing"
	"unicode/utf8"

	"murmur/internal/model"
	"murmur/internal/tray"
)

func TestLookupGlyph_SupportedAndUniqueness(t *testing.T) {
	t.Parallel()

	supported := []rune{
		'0', '1', '2', '3', '4', '5', '6', '7', '8', '9',
		'.', '%', 'K', 'M', 'G', 'k', 'm', 'g', 'B', 'C', '↑', '↓', ' ',
	}

	seen := make(map[tray.Glyph]rune, len(supported))
	for _, r := range supported {
		t.Run(string(r), func(t *testing.T) {
			g, ok := tray.LookupGlyph(r)
			if !ok {
				t.Fatalf("LookupGlyph(%q) reported unsupported", r)
			}

			var litPixels int
			for row := range tray.GlyphHeight {
				if g[row] > 0b1111 {
					t.Fatalf("LookupGlyph(%q) row %d = %#b exceeds 4-bit width", r, row, g[row])
				}
				for col := range tray.GlyphWidth {
					if g.Pixel(col, row) {
						litPixels++
					}
				}
			}

			if r == ' ' {
				if litPixels != 0 {
					t.Fatalf("space glyph has %d lit pixels, want 0", litPixels)
				}
			} else if litPixels == 0 {
				t.Fatalf("LookupGlyph(%q) has 0 lit pixels, want > 0", r)
			}

			if prev, dup := seen[g]; dup {
				t.Fatalf("LookupGlyph(%q) bitmap collides with %q", r, prev)
			}
			seen[g] = r
		})
	}

	t.Run("arrow vertical symmetry", func(t *testing.T) {
		t.Parallel()
		up, _ := tray.LookupGlyph('↑')
		down, _ := tray.LookupGlyph('↓')
		for row := range tray.GlyphHeight {
			if up[row] != down[tray.GlyphHeight-1-row] {
				t.Fatalf("arrow vertical symmetry mismatch at row %d: up=%04b down=%04b",
					row, up[row], down[tray.GlyphHeight-1-row])
			}
		}
	})

	t.Run("unsupported runes and out-of-bounds Pixel", func(t *testing.T) {
		t.Parallel()
		for _, r := range []rune{'x', '?', 'T', '↓' + 1, -1} {
			g, ok := tray.LookupGlyph(r)
			if ok {
				t.Fatalf("LookupGlyph(%q) = ok, want false", r)
			}
			if g != (tray.Glyph{}) {
				t.Fatalf("LookupGlyph(%q) = %v, want zero Glyph", r, g)
			}
		}

		eight, _ := tray.LookupGlyph('8')
		for _, coord := range [][2]int{{-1, 0}, {0, -1}, {tray.GlyphWidth, 0}, {0, tray.GlyphHeight}, {99, 99}} {
			if eight.Pixel(coord[0], coord[1]) {
				t.Fatalf("Pixel(%d, %d) = true, want false out of bounds", coord[0], coord[1])
			}
		}
	})
}

func TestFormatCompactRate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		arrow       rune
		bytesPerSec float64
		want        string
	}{
		{name: "zero", arrow: '↑', bytesPerSec: 0, want: "↑  0K"},
		{name: "negative zero", arrow: '↓', bytesPerSec: math.Copysign(0, -1), want: "↓  0K"},
		{name: "negative rate clamped", arrow: '↑', bytesPerSec: -4096, want: "↑  0K"},
		{name: "NaN normalized", arrow: '↓', bytesPerSec: math.NaN(), want: "↓  0K"},
		{name: "positive Inf normalized", arrow: '↑', bytesPerSec: math.Inf(1), want: "↑  0K"},
		{name: "negative Inf normalized", arrow: '↓', bytesPerSec: math.Inf(-1), want: "↓  0K"},
		{name: "500B below half-KiB rounds down to 0K", arrow: '↑', bytesPerSec: 500, want: "↑  0K"},
		{name: "511B rounds down to 0K", arrow: '↑', bytesPerSec: 511, want: "↑  0K"},
		{name: "512B half-KiB rounds to 1K", arrow: '↑', bytesPerSec: 512, want: "↑  1K"},
		{name: "1024B exact 1KB", arrow: '↓', bytesPerSec: 1024, want: "↓  1K"},
		{name: "9KB single digit", arrow: '↓', bytesPerSec: 9 * tray.BytesPerKB, want: "↓  9K"},
		{name: "42KB two digits", arrow: '↑', bytesPerSec: 42 * tray.BytesPerKB, want: "↑ 42K"},
		{name: "420KB three digits", arrow: '↓', bytesPerSec: 420 * tray.BytesPerKB, want: "↓420K"},
		{name: "999.4KB stays 999K", arrow: '↑', bytesPerSec: 999.4 * tray.BytesPerKB, want: "↑999K"},
		{name: "999.5KB exact promotion to 1.0M", arrow: '↑', bytesPerSec: 999.5 * tray.BytesPerKB, want: "↑1.0M"},
		{name: "999.6KB promotes to 1.0M", arrow: '↑', bytesPerSec: 999.6 * tray.BytesPerKB, want: "↑1.0M"},
		{name: "999.9KB promotes to 1.0M", arrow: '↓', bytesPerSec: 999.9 * tray.BytesPerKB, want: "↓1.0M"},
		{name: "1023KB promotes cleanly to 1.0M without 4-digit overflow", arrow: '↑', bytesPerSec: 1023 * tray.BytesPerKB, want: "↑1.0M"},
		{name: "1.0MB exact (1048576 B/s)", arrow: '↑', bytesPerSec: 1.0 * tray.BytesPerMB, want: "↑1.0M"},
		{name: "2.4MB one decimal", arrow: '↑', bytesPerSec: 2.4 * tray.BytesPerMB, want: "↑2.4M"},
		{name: "9.94MB stays 9.9M", arrow: '↓', bytesPerSec: 9.94 * tray.BytesPerMB, want: "↓9.9M"},
		{name: "9.95MB promotes to integer 10M", arrow: '↑', bytesPerSec: 9.95 * tray.BytesPerMB, want: "↑ 10M"},
		{name: "10MB exact", arrow: '↓', bytesPerSec: 10 * tray.BytesPerMB, want: "↓ 10M"},
		{name: "12MB two digits", arrow: '↓', bytesPerSec: 12 * tray.BytesPerMB, want: "↓ 12M"},
		{name: "125MB three digits", arrow: '↓', bytesPerSec: 125 * tray.BytesPerMB, want: "↓125M"},
		{name: "999.4MB stays 999M", arrow: '↑', bytesPerSec: 999.4 * tray.BytesPerMB, want: "↑999M"},
		{name: "999.5MB exact promotion to 1.0G", arrow: '↓', bytesPerSec: 999.5 * tray.BytesPerMB, want: "↓1.0G"},
		{name: "999.6MB promotes to 1.0G", arrow: '↓', bytesPerSec: 999.6 * tray.BytesPerMB, want: "↓1.0G"},
		{name: "999.9MB promotes to 1.0G", arrow: '↓', bytesPerSec: 999.9 * tray.BytesPerMB, want: "↓1.0G"},
		{name: "1023MB promotes cleanly to 1.0G without 4-digit overflow", arrow: '↓', bytesPerSec: 1023 * tray.BytesPerMB, want: "↓1.0G"},
		{name: "1.0GB exact (1073741824 B/s)", arrow: '↑', bytesPerSec: 1.0 * tray.BytesPerGB, want: "↑1.0G"},
		{name: "1.2GB one decimal", arrow: '↓', bytesPerSec: 1.2 * tray.BytesPerGB, want: "↓1.2G"},
		{name: "9.94GB stays 9.9G", arrow: '↓', bytesPerSec: 9.94 * tray.BytesPerGB, want: "↓9.9G"},
		{name: "9.95GB promotes to integer 10G", arrow: '↓', bytesPerSec: 9.95 * tray.BytesPerGB, want: "↓ 10G"},
		{name: "85GB two digits", arrow: '↑', bytesPerSec: 85 * tray.BytesPerGB, want: "↑ 85G"},
		{name: "999GB exact cap", arrow: '↓', bytesPerSec: 999 * tray.BytesPerGB, want: "↓999G"},
		{name: "9999GB saturates at 999G", arrow: '↓', bytesPerSec: 9999 * tray.BytesPerGB, want: "↓999G"},
		{name: "MaxFloat64 saturates without overflow", arrow: '↑', bytesPerSec: math.MaxFloat64, want: "↑999G"},
		{name: "ASCII prefix rune", arrow: ' ', bytesPerSec: 2.4 * tray.BytesPerMB, want: " 2.4M"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var buf [16]byte
			gotBytes := tray.FormatCompactRate(buf[:], tc.arrow, tc.bytesPerSec)
			got := string(gotBytes)
			if got != tc.want {
				t.Fatalf("FormatCompactRate(%q, %v) = %q, want %q", tc.arrow, tc.bytesPerSec, got, tc.want)
			}
			if n := utf8.RuneCount(gotBytes); n != tray.RateCharCount {
				t.Fatalf("FormatCompactRate(%q, %v) rune count = %d, want %d", tc.arrow, tc.bytesPerSec, n, tray.RateCharCount)
			}

			gotRunes := tray.FormatCompactRateRunes(tc.arrow, tc.bytesPerSec)
			if string(gotRunes[:]) != tc.want {
				t.Fatalf("FormatCompactRateRunes(%q, %v) = %q, want %q", tc.arrow, tc.bytesPerSec, string(gotRunes[:]), tc.want)
			}
			for i, r := range gotRunes {
				if _, ok := tray.LookupGlyph(r); !ok {
					t.Fatalf("cell %d rune %q in %q missing from bitmap font", i, r, got)
				}
			}
		})
	}

	t.Run("nil destination slice allocates cleanly without panic", func(t *testing.T) {
		t.Parallel()
		got := string(tray.FormatCompactRate(nil, '↑', 420*tray.BytesPerKB))
		if got != "↑420K" {
			t.Fatalf("FormatCompactRate(nil, ...) = %q, want %q", got, "↑420K")
		}
	})
}

func TestFormatCompactRate_ZeroAllocs(t *testing.T) {
	var buf [16]byte
	rates := [...]float64{
		0,
		500,
		999.9 * tray.BytesPerKB,
		2.4 * tray.BytesPerMB,
		9.95 * tray.BytesPerMB,
		125 * tray.BytesPerMB,
		999.9 * tray.BytesPerMB,
		1.2 * tray.BytesPerGB,
		9999 * tray.BytesPerGB,
		math.NaN(),
	}

	allocs := testing.AllocsPerRun(1000, func() {
		for _, r := range rates {
			_ = tray.FormatCompactRate(buf[:0], '↑', r)
			_ = tray.FormatCompactRateRunes('↓', r)
			_ = tray.FormatCompactRateWithUnit(buf[:0], '↑', r, model.NetUnitBits)
			_ = tray.FormatCompactRateRunesWithUnit('↓', r, model.NetUnitBits)
			_, _ = tray.LookupGlyph('8')
			_, _ = tray.LookupGlyph('m')
		}
	})
	if allocs != 0 {
		t.Fatalf("FormatCompactRate/LookupGlyph allocs = %v, want 0", allocs)
	}
}

func TestFormatCompactRateWithUnit_Bits(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		arrow       rune
		bytesPerSec float64
		want        string
	}{
		{name: "zero bps", arrow: '↑', bytesPerSec: 0, want: "↑  0k"},
		{name: "negative clamped", arrow: '↓', bytesPerSec: -500, want: "↓  0k"},
		{name: "NaN normalized", arrow: '↑', bytesPerSec: math.NaN(), want: "↑  0k"},
		{name: "100 B/s -> 800 bps -> 1k", arrow: '↑', bytesPerSec: 100, want: "↑  1k"},
		{name: "50 KB/s -> 400 kbps", arrow: '↓', bytesPerSec: 50_000, want: "↓400k"},
		{name: "125 KB/s -> 1.0 Mbps", arrow: '↑', bytesPerSec: 125_000, want: "↑1.0m"},
		{name: "300 KB/s -> 2.4 Mbps", arrow: '↑', bytesPerSec: 300_000, want: "↑2.4m"},
		{name: "2.4 MB/s decimal -> 19m", arrow: '↑', bytesPerSec: 2_375_000, want: "↑ 19m"},
		{name: "12 MB/s decimal -> 96m", arrow: '↓', bytesPerSec: 12_000_000, want: "↓ 96m"},
		{name: "150 MB/s decimal -> 1.2g", arrow: '↓', bytesPerSec: 150_000_000, want: "↓1.2g"},
		{name: "2 GB/s decimal -> 16g", arrow: '↓', bytesPerSec: 2_000_000_000, want: "↓ 16g"},
		{name: "MaxFloat64 saturates at 999g", arrow: '↑', bytesPerSec: math.MaxFloat64, want: "↑999g"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var buf [16]byte
			gotBytes := tray.FormatCompactRateWithUnit(buf[:0], tc.arrow, tc.bytesPerSec, model.NetUnitBits)
			if got := string(gotBytes); got != tc.want {
				t.Fatalf("FormatCompactRateWithUnit(%q, %v, bits) = %q, want %q", tc.arrow, tc.bytesPerSec, got, tc.want)
			}
			gotRunes := tray.FormatCompactRateRunesWithUnit(tc.arrow, tc.bytesPerSec, model.NetUnitBits)
			if string(gotRunes[:]) != tc.want {
				t.Fatalf("FormatCompactRateRunesWithUnit(%q, %v, bits) = %q, want %q", tc.arrow, tc.bytesPerSec, string(gotRunes[:]), tc.want)
			}
			for i, r := range gotRunes {
				if _, ok := tray.LookupGlyph(r); !ok {
					t.Fatalf("cell %d rune %q missing from bitmap font", i, r)
				}
			}
		})
	}
}
