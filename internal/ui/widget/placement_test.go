package widget_test

import (
	"math"
	"testing"

	"github.com/vivaui/viva/gfx"

	"murmur/internal/platform"
	"murmur/internal/ui/theme"
	"murmur/internal/ui/widget"
)

func TestDefaultOrigin_WorkAreaAndDPI(t *testing.T) {
	t.Parallel()

	t.Run("100% DPI 1920x1040 right-aligned non-overlapping stack", func(t *testing.T) {
		t.Parallel()
		area := platform.WorkArea{X: 0, Y: 0, Width: 1920, Height: 1040, Scale: 1.0}
		// margin=20, gap=12, w=232, h=130
		// x = 1920 - 20 - 232 = 1668
		// y[i] = 20 + i*(130+12) = 20, 162, 304, 446, 588
		want := []gfx.Point{
			{X: 1668, Y: 20},
			{X: 1668, Y: 162},
			{X: 1668, Y: 304},
			{X: 1668, Y: 446},
			{X: 1668, Y: 588},
		}
		for i, w := range want {
			got := widget.DefaultOrigin(i, theme.WidgetWidth, theme.WidgetHeight, area, true)
			if got != w {
				t.Errorf("slot %d: got %+v, want %+v", i, got, w)
			}
		}
	})

	t.Run("150% DPI 2560x1368 scales card dimensions margin and gap", func(t *testing.T) {
		t.Parallel()
		area := platform.WorkArea{X: 0, Y: 0, Width: 2560, Height: 1368, Scale: 1.5}
		// w=348, h=195, margin=30, gap=18
		// x = 2560 - 30 - 348 = 2182
		// usableH = 1308, rowsPerCol = (1308+18)/(195+18) = 1326/213 = 6
		p0 := widget.DefaultOrigin(0, theme.WidgetWidth, theme.WidgetHeight, area, true)
		p1 := widget.DefaultOrigin(1, theme.WidgetWidth, theme.WidgetHeight, area, true)
		if p0 != (gfx.Point{X: 2182, Y: 30}) {
			t.Errorf("slot 0 = %+v, want {2182, 30}", p0)
		}
		if p1 != (gfx.Point{X: 2182, Y: 243}) {
			t.Errorf("slot 1 = %+v, want {2182, 243}", p1)
		}
	})

	t.Run("200% DPI 3840x2080 wraps cleanly when short work area forces second column", func(t *testing.T) {
		t.Parallel()
		// 200% DPI: w=464, h=260, margin=40, gap=24.
		// Choose height=960 so usableH=880, rowsPerCol = (880+24)/(260+24) = 904/284 = 3.
		area := platform.WorkArea{X: 0, Y: 0, Width: 3840, Height: 960, Scale: 2.0}
		p0 := widget.DefaultOrigin(0, theme.WidgetWidth, theme.WidgetHeight, area, true)
		p2 := widget.DefaultOrigin(2, theme.WidgetWidth, theme.WidgetHeight, area, true)
		p3 := widget.DefaultOrigin(3, theme.WidgetWidth, theme.WidgetHeight, area, true)
		p4 := widget.DefaultOrigin(4, theme.WidgetWidth, theme.WidgetHeight, area, true)

		const col0X = 3840 - 40 - 464    // 3336
		const col1X = col0X - (464 + 24) // 2848
		if p0 != (gfx.Point{X: col0X, Y: 40}) {
			t.Errorf("slot 0 = %+v, want {%d, 40}", p0, col0X)
		}
		if p2 != (gfx.Point{X: col0X, Y: 608}) {
			t.Errorf("slot 2 = %+v, want {%d, 608}", p2, col0X)
		}
		if p3 != (gfx.Point{X: col1X, Y: 40}) {
			t.Errorf("slot 3 = %+v, want {%d, 40}", p3, col1X)
		}
		if p4 != (gfx.Point{X: col1X, Y: 324}) {
			t.Errorf("slot 4 = %+v, want {%d, 324}", p4, col1X)
		}
	})

	t.Run("left and top taskbar offsets preserve area.X and area.Y", func(t *testing.T) {
		t.Parallel()
		area := platform.WorkArea{X: 72, Y: 48, Width: 1848, Height: 1032, Scale: 1.0}
		// x = 72 + 1848 - 20 - 232 = 1668; y0 = 48 + 20 = 68; y1 = 68 + 142 = 210
		p0 := widget.DefaultOrigin(0, theme.WidgetWidth, theme.WidgetHeight, area, true)
		p1 := widget.DefaultOrigin(1, theme.WidgetWidth, theme.WidgetHeight, area, true)
		if p0 != (gfx.Point{X: 1668, Y: 68}) {
			t.Errorf("slot 0 = %+v, want {1668, 68}", p0)
		}
		if p1 != (gfx.Point{X: 1668, Y: 210}) {
			t.Errorf("slot 1 = %+v, want {1668, 210}", p1)
		}

		// Narrow work area clamps x >= area.X and y >= area.Y.
		tiny := platform.WorkArea{X: 80, Y: 60, Width: 100, Height: 80, Scale: 1.0}
		pt := widget.DefaultOrigin(5, theme.WidgetWidth, theme.WidgetHeight, tiny, true)
		if pt.X < float32(tiny.X) || pt.Y < float32(tiny.Y) {
			t.Errorf("tiny area origin = %+v, want >= (%d, %d)", pt, tiny.X, tiny.Y)
		}
	})

	t.Run("negative slotIndex and invalid scales are sanitized", func(t *testing.T) {
		t.Parallel()
		base := platform.WorkArea{X: 0, Y: 0, Width: 1920, Height: 1040, Scale: 1.0}
		want0 := widget.DefaultOrigin(0, theme.WidgetWidth, theme.WidgetHeight, base, true)
		if got := widget.DefaultOrigin(-3, theme.WidgetWidth, theme.WidgetHeight, base, true); got != want0 {
			t.Errorf("negative slotIndex got %+v, want %+v", got, want0)
		}
		for _, badScale := range []float32{0, -1, float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1))} {
			area := base
			area.Scale = badScale
			if got := widget.DefaultOrigin(0, theme.WidgetWidth, theme.WidgetHeight, area, true); got != want0 {
				t.Errorf("scale=%v got %+v, want %+v", badScale, got, want0)
			}
		}
	})

	t.Run("no work area fallback uses top-left staggered columns", func(t *testing.T) {
		t.Parallel()
		// marginX=24, marginY=48, gap=12, rowsPerCol=4
		// col 0: x=24, y = 48, 190, 332, 474
		// col 1: x=24+244=268, y = 48
		want := []gfx.Point{
			{X: 24, Y: 48},
			{X: 24, Y: 190},
			{X: 24, Y: 332},
			{X: 24, Y: 474},
			{X: 268, Y: 48},
		}
		for i, w := range want {
			got := widget.DefaultOrigin(i, theme.WidgetWidth, theme.WidgetHeight, platform.WorkArea{}, false)
			if got != w {
				t.Errorf("fallback slot %d: got %+v, want %+v", i, got, w)
			}
		}
	})
}

func TestDefaultOrigin_ZeroAlloc(t *testing.T) {
	area := platform.WorkArea{X: 0, Y: 0, Width: 1920, Height: 1040, Scale: 1.5}
	allocs := testing.AllocsPerRun(1000, func() {
		_ = widget.DefaultOrigin(2, theme.WidgetWidth, theme.WidgetHeight, area, true)
		_ = widget.DefaultOrigin(4, theme.WidgetWidth, theme.WidgetHeight, platform.WorkArea{}, false)
	})
	if allocs != 0 {
		t.Fatalf("DefaultOrigin allocs/op = %v, want 0", allocs)
	}
}
