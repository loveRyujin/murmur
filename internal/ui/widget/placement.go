package widget

import (
	"math"

	"github.com/vivaui/viva/gfx"

	"murmur/internal/model"
	"murmur/internal/platform"
)

// DefaultSummaryOrigin computes a deterministic default screen origin for an
// unpositioned unified summary desktop widget in layout.
//
// When hasArea is true with positive work-area dimensions, cardWidth,
// cardHeight, and the 20px edge margin are scaled by area.Scale to match
// physical pixel work areas reported on Windows:
//   - [model.WidgetLayoutBar] centers horizontally near the top of area.
//   - [model.WidgetLayoutCard] (or any invalid layout) anchors near the
//     top-right corner of area.
//
// When hasArea is false (or area has non-positive dimensions),
// DefaultSummaryOrigin falls back to a safe top-left logical coordinate below
// the menu bar.
func DefaultSummaryOrigin(layout model.WidgetLayout, cardWidth, cardHeight int, area platform.WorkArea, hasArea bool) gfx.Point {
	if hasArea && area.Width > 0 && area.Height > 0 {
		scale := float64(area.Scale)
		if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
			scale = 1
		}
		w := max(int(math.Round(float64(cardWidth)*scale)), 1)
		h := max(int(math.Round(float64(cardHeight)*scale)), 1)
		margin := int(math.Round(20 * scale))

		var x int
		if layout == model.WidgetLayoutBar {
			x = max(area.X, area.X+(area.Width-w)/2)
		} else {
			x = max(area.X, area.X+area.Width-margin-w)
		}
		y := min(max(area.Y, area.Y+margin), max(area.Y, area.Y+area.Height-h))
		return gfx.Point{X: float32(x), Y: float32(y)}
	}

	const (
		marginX = 24
		marginY = 48
	)
	return gfx.Point{
		X: float32(marginX),
		Y: float32(marginY),
	}
}
