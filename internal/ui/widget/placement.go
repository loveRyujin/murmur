package widget

import (
	"math"

	"github.com/vivaui/viva/gfx"

	"murmur/internal/platform"
)

// DefaultOrigin computes a deterministic, non-overlapping default screen origin
// for an unpositioned desktop widget at slotIndex.
//
// When hasArea is true with positive work-area dimensions, cards stack downward
// in a right-aligned column inside area (wrapping leftward into additional
// columns when a single column would exceed the usable height), scaling card
// dimensions, margins, and gaps by area.Scale to match physical pixel work
// areas reported on Windows.
//
// When hasArea is false (or area has non-positive dimensions), DefaultOrigin
// falls back to a top-left staggered column below the menu bar in logical
// coordinates.
func DefaultOrigin(slotIndex, cardWidth, cardHeight int, area platform.WorkArea, hasArea bool) gfx.Point {
	slotIndex = max(slotIndex, 0)

	if hasArea && area.Width > 0 && area.Height > 0 {
		scale := float64(area.Scale)
		if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
			scale = 1
		}
		w := max(int(math.Round(float64(cardWidth)*scale)), 1)
		h := max(int(math.Round(float64(cardHeight)*scale)), 1)
		margin := int(math.Round(20 * scale))
		gap := int(math.Round(12 * scale))

		usableH := area.Height - 2*margin
		rowsPerCol := 1
		if usableH > h {
			rowsPerCol = max(1, (usableH+gap)/(h+gap))
		}
		col := slotIndex / rowsPerCol
		row := slotIndex % rowsPerCol

		x := max(area.X, area.X+area.Width-margin-w-col*(w+gap))
		y := min(max(area.Y, area.Y+margin+row*(h+gap)), max(area.Y, area.Y+area.Height-h))
		return gfx.Point{X: float32(x), Y: float32(y)}
	}

	const (
		marginX    = 24
		marginY    = 48
		gap        = 12
		rowsPerCol = 4
	)
	col := slotIndex / rowsPerCol
	row := slotIndex % rowsPerCol
	return gfx.Point{
		X: float32(marginX + col*(max(cardWidth, 1)+gap)),
		Y: float32(marginY + row*(max(cardHeight, 1)+gap)),
	}
}
