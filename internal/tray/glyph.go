// Package tray renders Murmur's dynamic 32x32 taskbar status icon across four
// compact visualization modes without vector font blur or steady-state heap
// allocations.
package tray

import (
	"math"
	"unicode/utf8"

	"murmur/internal/collector"
)

const (
	// GlyphWidth is the horizontal width in pixels of every bitmap character.
	GlyphWidth = 4
	// GlyphHeight is the vertical height in pixels of every bitmap character.
	GlyphHeight = 7

	// RateCharCount is the fixed 5-character cell budget used by dual-line
	// tray text modes (for example, "↑420K", "↓1.2G", or "C 42%").
	RateCharCount = 5

	// Binary IEC-aligned throughput units (1 KB = 1024 B, 1 MB = 1024^2 B,
	// 1 GB = 1024^3 B), matching internal/ui/theme so tray and panel rates
	// never disagree. Values >= 999.5 units promote to 1.0 of the next unit so
	// the 5-character grid never overflows.
	BytesPerKB = 1024
	BytesPerMB = 1024 * 1024
	BytesPerGB = 1024 * 1024 * 1024
)

// Glyph stores a hand-aligned 4x7 integer pixel bitmap.
//
// Each entry represents one row from top (index 0) to bottom (index 6). Within
// a row byte, bit 3 (0b1000) is the leftmost pixel (col 0) and bit 0 (0b0001)
// is the rightmost pixel (col 3).
type Glyph [GlyphHeight]uint8

// Pixel reports whether the pixel at (col, row) within g is lit. Out-of-bounds
// coordinates return false.
func (g Glyph) Pixel(col, row int) bool {
	if uint(col) >= GlyphWidth || uint(row) >= GlyphHeight {
		return false
	}
	return (g[row] & (0b1000 >> uint(col))) != 0
}

// Canonical glyph indices used for compact uint64 dirty-signature bit-packing
// (20 supported glyphs + 1 unknown fallback = 21 states, fitting in 5 bits).
const (
	glyphIdx0 uint8 = iota
	glyphIdx1
	glyphIdx2
	glyphIdx3
	glyphIdx4
	glyphIdx5
	glyphIdx6
	glyphIdx7
	glyphIdx8
	glyphIdx9
	glyphIdxDot
	glyphIdxPercent
	glyphIdxK
	glyphIdxM
	glyphIdxG
	glyphIdxB
	glyphIdxC
	glyphIdxUp
	glyphIdxDown
	glyphIdxSpace
	glyphIdxUnknown
)

var glyphTable = [...]Glyph{
	glyphIdx0: {
		0b0110,
		0b1001,
		0b1001,
		0b1001,
		0b1001,
		0b1001,
		0b0110,
	},
	glyphIdx1: {
		0b0010,
		0b0110,
		0b0010,
		0b0010,
		0b0010,
		0b0010,
		0b0111,
	},
	glyphIdx2: {
		0b0110,
		0b1001,
		0b0001,
		0b0010,
		0b0100,
		0b1000,
		0b1111,
	},
	glyphIdx3: {
		0b1110,
		0b0001,
		0b0001,
		0b0110,
		0b0001,
		0b0001,
		0b1110,
	},
	glyphIdx4: {
		0b1001,
		0b1001,
		0b1001,
		0b1111,
		0b0001,
		0b0001,
		0b0001,
	},
	glyphIdx5: {
		0b1111,
		0b1000,
		0b1000,
		0b1110,
		0b0001,
		0b0001,
		0b1110,
	},
	glyphIdx6: {
		0b0110,
		0b1000,
		0b1000,
		0b1110,
		0b1001,
		0b1001,
		0b0110,
	},
	glyphIdx7: {
		0b1111,
		0b0001,
		0b0010,
		0b0010,
		0b0100,
		0b0100,
		0b0100,
	},
	glyphIdx8: {
		0b0110,
		0b1001,
		0b1001,
		0b0110,
		0b1001,
		0b1001,
		0b0110,
	},
	glyphIdx9: {
		0b0110,
		0b1001,
		0b1001,
		0b0111,
		0b0001,
		0b0001,
		0b0110,
	},
	glyphIdxDot: {
		0b0000,
		0b0000,
		0b0000,
		0b0000,
		0b0000,
		0b0110,
		0b0110,
	},
	glyphIdxPercent: {
		0b1001,
		0b1010,
		0b0010,
		0b0100,
		0b0100,
		0b0101,
		0b1001,
	},
	glyphIdxK: {
		0b1001,
		0b1010,
		0b1100,
		0b1100,
		0b1010,
		0b1001,
		0b1001,
	},
	glyphIdxM: {
		0b1001,
		0b1111,
		0b1111,
		0b1001,
		0b1001,
		0b1001,
		0b1001,
	},
	glyphIdxG: {
		0b0110,
		0b1001,
		0b1000,
		0b1011,
		0b1001,
		0b1001,
		0b0111,
	},
	glyphIdxB: {
		0b1110,
		0b1001,
		0b1001,
		0b1110,
		0b1001,
		0b1001,
		0b1110,
	},
	glyphIdxC: {
		0b0110,
		0b1001,
		0b1000,
		0b1000,
		0b1000,
		0b1001,
		0b0110,
	},
	glyphIdxUp: {
		0b0110,
		0b1111,
		0b0110,
		0b0110,
		0b0110,
		0b0110,
		0b0110,
	},
	glyphIdxDown: {
		0b0110,
		0b0110,
		0b0110,
		0b0110,
		0b0110,
		0b1111,
		0b0110,
	},
	glyphIdxSpace: {},
}

func glyphIndex(r rune) (uint8, bool) {
	if r >= '0' && r <= '9' {
		return uint8(r - '0'), true
	}
	switch r {
	case '.':
		return glyphIdxDot, true
	case '%':
		return glyphIdxPercent, true
	case 'K':
		return glyphIdxK, true
	case 'M':
		return glyphIdxM, true
	case 'G':
		return glyphIdxG, true
	case 'B':
		return glyphIdxB, true
	case 'C':
		return glyphIdxC, true
	case '↑':
		return glyphIdxUp, true
	case '↓':
		return glyphIdxDown, true
	case ' ':
		return glyphIdxSpace, true
	default:
		return glyphIdxUnknown, false
	}
}

// LookupGlyph returns the 4x7 pixel bitmap for r and true if r is supported by
// the tray bitmap font ('0'-'9', '.', '%', 'K', 'M', 'G', 'B', 'C', '↑', '↓',
// ' '), or a blank zero glyph and false otherwise.
func LookupGlyph(r rune) (Glyph, bool) {
	idx, ok := glyphIndex(r)
	if !ok {
		return Glyph{}, false
	}
	return glyphTable[idx], true
}

// FormatCompactRateRunes formats bytesPerSec into a fixed 5-character rune
// array prefixed by arrow (typically '↑' or '↓') without heap allocations.
//
// Throughput tiers use base-1024 units (1 KB = 1024 B, 1 MB = 1,048,576 B,
// 1 GB = 1,073,741,824 B) matching internal/ui/theme, and promote cleanly on
// rounding boundaries so the 5-character grid never overflows:
//   - < 999.5 KB/s: right-aligned integer KB ("↑  0K", "↓420K", "↑999K")
//   - 999.5 KB/s ~ 9.949 MB/s: 1-decimal MB ("↑1.0M", "↑2.4M", "↑9.9M")
//   - 9.95 MB/s ~ 999.499 MB/s: right-aligned integer MB ("↓ 10M", "↓125M", "↓999M")
//   - 999.5 MB/s ~ 9.949 GB/s: 1-decimal GB ("↓1.0G", "↓1.2G", "↓9.9G")
//   - >= 9.95 GB/s: right-aligned integer GB capped at 999 ("↓ 10G", "↓999G")
//
// Non-finite (NaN, ±Inf) and negative rates normalize to 0 ("<arrow>  0K").
func FormatCompactRateRunes(arrow rune, bytesPerSec float64) [RateCharCount]rune {
	r := collector.ClampRate(bytesPerSec)

	// Guard huge finite floats before int64 conversion so math.Round never overflows.
	if r >= 999*BytesPerGB {
		return [RateCharCount]rune{arrow, '9', '9', '9', 'G'}
	}

	if r < BytesPerMB {
		kb := int64(math.Round(r / BytesPerKB))
		if kb < 1000 {
			return formatRightAligned3(arrow, int(kb), 'K')
		}
	}

	if r < 10*BytesPerMB {
		mbTenths := max(int64(math.Round((r*10)/BytesPerMB)), 10)
		if mbTenths < 100 {
			return formatOneDecimal(arrow, int(mbTenths), 'M')
		}
	}

	if r < BytesPerGB {
		mb := max(int64(math.Round(r/BytesPerMB)), 10)
		if mb < 1000 {
			return formatRightAligned3(arrow, int(mb), 'M')
		}
	}

	if r < 10*BytesPerGB {
		gbTenths := max(int64(math.Round((r*10)/BytesPerGB)), 10)
		if gbTenths < 100 {
			return formatOneDecimal(arrow, int(gbTenths), 'G')
		}
	}

	gb := min(max(int64(math.Round(r/BytesPerGB)), 10), 999)
	return formatRightAligned3(arrow, int(gb), 'G')
}

// FormatCompactRate writes the UTF-8 encoding of [FormatCompactRateRunes] into
// dst (resetting dst[:0]) and returns the resulting slice.
//
// Passing a dst buffer with capacity >= 8 bytes (for example, a stack-allocated
// [8]byte slice) guarantees 0 heap allocations even for 3-byte UTF-8 arrows
// such as '↑' and '↓'.
func FormatCompactRate(dst []byte, arrow rune, bytesPerSec float64) []byte {
	cells := FormatCompactRateRunes(arrow, bytesPerSec)
	out := dst[:0]
	out = utf8.AppendRune(out, cells[0])
	// Cells 1..4 are guaranteed ASCII ('0'-'9', '.', ' ', 'K', 'M', 'G').
	return append(out, byte(cells[1]), byte(cells[2]), byte(cells[3]), byte(cells[4]))
}

func formatRightAligned3(prefix rune, val int, unit rune) [RateCharCount]rune {
	c1 := ' '
	c2 := ' '
	if val >= 100 {
		c1 = rune('0' + val/100)
		c2 = rune('0' + (val/10)%10)
	} else if val >= 10 {
		c2 = rune('0' + val/10)
	}
	c3 := rune('0' + val%10)
	return [RateCharCount]rune{prefix, c1, c2, c3, unit}
}

func formatOneDecimal(prefix rune, tenths int, unit rune) [RateCharCount]rune {
	return [RateCharCount]rune{
		prefix,
		rune('0' + tenths/10),
		'.',
		rune('0' + tenths%10),
		unit,
	}
}
