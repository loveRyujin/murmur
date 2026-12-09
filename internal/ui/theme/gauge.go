package theme

import "github.com/vivaui/viva/gfx"

// PaintRingGauge paints a circular progress ring centered inside bounds with a
// full 360-degree track and a clockwise round-capped fill arc starting from
// 12 o'clock (-90 degrees).
//
// It sanitizes NaN, ±Inf, and out-of-range fraction inputs into [0, 1] and
// reuses canvas's internal [gfx.PathBuilder] so steady-state repaints incur
// zero heap allocations after warmup.
func PaintRingGauge(canvas *gfx.Canvas, bounds gfx.Rect, fraction float32, trackColor, fillColor gfx.Color, strokeWidth float32) {
	if canvas == nil || bounds.Width <= 0 || bounds.Height <= 0 || strokeWidth <= 0 {
		return
	}

	r := min(bounds.Width, bounds.Height)*0.5 - strokeWidth*0.5 - 0.5
	if r <= 0 {
		return
	}

	// IEEE-754: !(fraction > 0) catches NaN, -Inf, negative values, and ±0.
	if !(fraction > 0) {
		fraction = 0
	} else if fraction > 1 {
		fraction = 1
	}

	cx := bounds.Width * 0.5
	cy := bounds.Height * 0.5

	if trackColor.Alpha > 0 {
		b := canvas.PathBuilder()
		b.Arc(cx, cy, r, -90, 360)
		b.Close()
		canvas.DrawPath(b.Path(bounds.Width, bounds.Height), bounds, gfx.PathStyle{
			Stroke:      trackColor,
			StrokeWidth: strokeWidth,
			Cap:         gfx.CapButt,
			Join:        gfx.JoinRound,
		})
	}

	if fraction > 0 && fillColor.Alpha > 0 {
		sweep := min(max(fraction*360, 6), 360)
		b := canvas.PathBuilder()
		b.Arc(cx, cy, r, -90, sweep)
		if sweep >= 360 {
			b.Close()
		}
		canvas.DrawPath(b.Path(bounds.Width, bounds.Height), bounds, gfx.PathStyle{
			Stroke:      fillColor,
			StrokeWidth: strokeWidth,
			Cap:         gfx.CapRound,
			Join:        gfx.JoinRound,
		})
	}
}
