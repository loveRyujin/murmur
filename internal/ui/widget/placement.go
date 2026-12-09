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

// SummaryOriginForCorner computes a deterministic zero-allocation screen origin
// anchoring the unified summary widget to corner inside area, scaling
// cardWidth, cardHeight, and the 20px edge margin by area.Scale.
//
// Invalid corners fall back to [DefaultSummaryOrigin]. On Windows, area comes
// from live SPI_GETWORKAREA + DPI scale; on platforms where PrimaryWorkArea is
// unavailable (non-Windows previews, hasArea == false or non-positive area),
// deterministic 1280x800 logical fallback coordinates are returned per corner.
func SummaryOriginForCorner(corner model.WidgetCorner, layout model.WidgetLayout, cardWidth, cardHeight int, area platform.WorkArea, hasArea bool) gfx.Point {
	if !corner.Valid() {
		return DefaultSummaryOrigin(layout, cardWidth, cardHeight, area, hasArea)
	}

	if hasArea && area.Width > 0 && area.Height > 0 {
		scale := float64(area.Scale)
		if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
			scale = 1
		}
		w := max(int(math.Round(float64(cardWidth)*scale)), 1)
		h := max(int(math.Round(float64(cardHeight)*scale)), 1)
		margin := int(math.Round(20 * scale))

		maxX := max(area.X, area.X+area.Width-w)
		maxY := max(area.Y, area.Y+area.Height-h)
		leftX := min(max(area.X, area.X+margin), maxX)
		rightX := max(area.X, area.X+area.Width-margin-w)
		topY := min(max(area.Y, area.Y+margin), maxY)
		bottomY := max(area.Y, area.Y+area.Height-margin-h)

		switch corner {
		case model.WidgetCornerTopLeft:
			return gfx.Point{X: float32(leftX), Y: float32(topY)}
		case model.WidgetCornerTopRight:
			return gfx.Point{X: float32(rightX), Y: float32(topY)}
		case model.WidgetCornerBottomLeft:
			return gfx.Point{X: float32(leftX), Y: float32(bottomY)}
		default: // model.WidgetCornerBottomRight
			return gfx.Point{X: float32(rightX), Y: float32(bottomY)}
		}
	}

	const (
		fallbackW = 1280
		fallbackH = 800
		marginX   = 24
		marginY   = 48
	)
	w := max(cardWidth, 1)
	h := max(cardHeight, 1)
	rightX := max(marginX, fallbackW-marginX-w)
	bottomY := max(marginY, fallbackH-marginY-h)

	switch corner {
	case model.WidgetCornerTopLeft:
		return gfx.Point{X: float32(marginX), Y: float32(marginY)}
	case model.WidgetCornerTopRight:
		return gfx.Point{X: float32(rightX), Y: float32(marginY)}
	case model.WidgetCornerBottomLeft:
		return gfx.Point{X: float32(marginX), Y: float32(bottomY)}
	default: // model.WidgetCornerBottomRight
		return gfx.Point{X: float32(rightX), Y: float32(bottomY)}
	}
}
