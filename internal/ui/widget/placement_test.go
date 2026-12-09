package widget_test

import (
	"math"
	"testing"

	"github.com/vivaui/viva/gfx"

	"murmur/internal/model"
	"murmur/internal/platform"
	"murmur/internal/ui/theme"
	"murmur/internal/ui/widget"
)

func TestDefaultSummaryOrigin_WorkAreaAndDPI(t *testing.T) {
	t.Parallel()

	t.Run("Card anchors top-right at 100% DPI", func(t *testing.T) {
		t.Parallel()
		area := platform.WorkArea{X: 0, Y: 0, Width: 1920, Height: 1040, Scale: 1.0}
		// margin=20, w=244, h=142 -> x=1920-20-244=1656, y=20
		got := widget.DefaultSummaryOrigin(model.WidgetLayoutCard, theme.SummaryCardWidth, 142, area, true)
		want := gfx.Point{X: 1656, Y: 20}
		if got != want {
			t.Fatalf("Card 100%% DPI origin = %+v, want %+v", got, want)
		}
	})

	t.Run("Bar centers horizontally at top at 100% DPI", func(t *testing.T) {
		t.Parallel()
		area := platform.WorkArea{X: 0, Y: 0, Width: 1920, Height: 1040, Scale: 1.0}
		// w=560, h=34 -> x=(1920-560)/2=680, y=20
		got := widget.DefaultSummaryOrigin(model.WidgetLayoutBar, 560, theme.SummaryBarHeight, area, true)
		want := gfx.Point{X: 680, Y: 20}
		if got != want {
			t.Fatalf("Bar 100%% DPI origin = %+v, want %+v", got, want)
		}
	})

	t.Run("150% DPI scales card dimensions and margin", func(t *testing.T) {
		t.Parallel()
		area := platform.WorkArea{X: 0, Y: 0, Width: 2560, Height: 1368, Scale: 1.5}
		// Card: w=366, margin=30 -> x=2560-30-366=2164, y=30
		gotCard := widget.DefaultSummaryOrigin(model.WidgetLayoutCard, theme.SummaryCardWidth, 142, area, true)
		if gotCard != (gfx.Point{X: 2164, Y: 30}) {
			t.Fatalf("Card 150%% DPI origin = %+v, want {2164, 30}", gotCard)
		}
		// Bar: w=560*1.5=840, margin=30 -> x=(2560-840)/2=860, y=30
		gotBar := widget.DefaultSummaryOrigin(model.WidgetLayoutBar, 560, theme.SummaryBarHeight, area, true)
		if gotBar != (gfx.Point{X: 860, Y: 30}) {
			t.Fatalf("Bar 150%% DPI origin = %+v, want {860, 30}", gotBar)
		}
	})

	t.Run("left and top taskbar offsets preserve area.X and area.Y", func(t *testing.T) {
		t.Parallel()
		area := platform.WorkArea{X: 72, Y: 48, Width: 1848, Height: 1032, Scale: 1.0}
		// Card: x = 72 + 1848 - 20 - 244 = 1656; y = 48 + 20 = 68
		gotCard := widget.DefaultSummaryOrigin(model.WidgetLayoutCard, theme.SummaryCardWidth, 142, area, true)
		if gotCard != (gfx.Point{X: 1656, Y: 68}) {
			t.Fatalf("Card offset origin = %+v, want {1656, 68}", gotCard)
		}
		// Bar: w=500 -> x = 72 + (1848-500)/2 = 746; y = 68
		gotBar := widget.DefaultSummaryOrigin(model.WidgetLayoutBar, 500, theme.SummaryBarHeight, area, true)
		if gotBar != (gfx.Point{X: 746, Y: 68}) {
			t.Fatalf("Bar offset origin = %+v, want {746, 68}", gotBar)
		}

		// Tiny work area clamps x >= area.X and y >= area.Y.
		tiny := platform.WorkArea{X: 80, Y: 60, Width: 100, Height: 80, Scale: 1.0}
		for _, layout := range model.AllWidgetLayouts() {
			pt := widget.DefaultSummaryOrigin(layout, 600, 174, tiny, true)
			if pt.X < float32(tiny.X) || pt.Y < float32(tiny.Y) {
				t.Errorf("tiny area %v origin = %+v, want >= (%d, %d)", layout, pt, tiny.X, tiny.Y)
			}
		}
	})

	t.Run("invalid scales and invalid layouts fall back cleanly", func(t *testing.T) {
		t.Parallel()
		base := platform.WorkArea{X: 0, Y: 0, Width: 1920, Height: 1040, Scale: 1.0}
		wantCard := widget.DefaultSummaryOrigin(model.WidgetLayoutCard, theme.SummaryCardWidth, 142, base, true)
		if got := widget.DefaultSummaryOrigin(0, theme.SummaryCardWidth, 142, base, true); got != wantCard {
			t.Errorf("invalid layout got %+v, want %+v", got, wantCard)
		}
		for _, badScale := range []float32{0, -1, float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1))} {
			area := base
			area.Scale = badScale
			if got := widget.DefaultSummaryOrigin(model.WidgetLayoutCard, theme.SummaryCardWidth, 142, area, true); got != wantCard {
				t.Errorf("scale=%v got %+v, want %+v", badScale, got, wantCard)
			}
		}
	})

	t.Run("no work area fallback uses safe top-left logical coordinate", func(t *testing.T) {
		t.Parallel()
		want := gfx.Point{X: 24, Y: 48}
		for _, layout := range model.AllWidgetLayouts() {
			if got := widget.DefaultSummaryOrigin(layout, theme.SummaryCardWidth, 142, platform.WorkArea{}, false); got != want {
				t.Errorf("fallback %v origin = %+v, want %+v", layout, got, want)
			}
		}
	})
}

func TestDefaultSummaryOrigin_ZeroAlloc(t *testing.T) {
	area := platform.WorkArea{X: 0, Y: 0, Width: 1920, Height: 1040, Scale: 1.5}
	allocs := testing.AllocsPerRun(1000, func() {
		_ = widget.DefaultSummaryOrigin(model.WidgetLayoutCard, theme.SummaryCardWidth, 142, area, true)
		_ = widget.DefaultSummaryOrigin(model.WidgetLayoutBar, 560, theme.SummaryBarHeight, area, true)
		_ = widget.DefaultSummaryOrigin(model.WidgetLayoutCard, theme.SummaryCardWidth, 142, platform.WorkArea{}, false)
	})
	if allocs != 0 {
		t.Fatalf("DefaultSummaryOrigin allocs/op = %v, want 0", allocs)
	}
}

func TestSummaryOriginForCorner_WorkAreaDPIAndFallbacks(t *testing.T) {
	t.Parallel()

	t.Run("all 4 corners at 100% DPI with taskbar offsets", func(t *testing.T) {
		t.Parallel()
		area := platform.WorkArea{X: 72, Y: 48, Width: 1848, Height: 1032, Scale: 1.0}
		// w=244, h=142, margin=20
		// leftX = 72+20 = 92, rightX = 72+1848-20-244 = 1656
		// topY = 48+20 = 68, bottomY = 48+1032-20-142 = 918
		cases := []struct {
			corner model.WidgetCorner
			want   gfx.Point
		}{
			{model.WidgetCornerTopLeft, gfx.Point{X: 92, Y: 68}},
			{model.WidgetCornerTopRight, gfx.Point{X: 1656, Y: 68}},
			{model.WidgetCornerBottomLeft, gfx.Point{X: 92, Y: 918}},
			{model.WidgetCornerBottomRight, gfx.Point{X: 1656, Y: 918}},
		}
		for _, tc := range cases {
			got := widget.SummaryOriginForCorner(tc.corner, model.WidgetLayoutCard, theme.SummaryCardWidth, 142, area, true)
			if got != tc.want {
				t.Errorf("corner %v = %+v, want %+v", tc.corner, got, tc.want)
			}
		}
	})

	t.Run("150% DPI scales card dimensions and margin", func(t *testing.T) {
		t.Parallel()
		area := platform.WorkArea{X: 0, Y: 0, Width: 2560, Height: 1368, Scale: 1.5}
		// w=366, h=213, margin=30
		gotBL := widget.SummaryOriginForCorner(model.WidgetCornerBottomLeft, model.WidgetLayoutCard, theme.SummaryCardWidth, 142, area, true)
		if want := (gfx.Point{X: 30, Y: 1125}); gotBL != want {
			t.Fatalf("BottomLeft 150%% DPI = %+v, want %+v", gotBL, want)
		}
		gotBR := widget.SummaryOriginForCorner(model.WidgetCornerBottomRight, model.WidgetLayoutCard, theme.SummaryCardWidth, 142, area, true)
		if want := (gfx.Point{X: 2164, Y: 1125}); gotBR != want {
			t.Fatalf("BottomRight 150%% DPI = %+v, want %+v", gotBR, want)
		}
	})

	t.Run("tiny work area clamps all corners inside area", func(t *testing.T) {
		t.Parallel()
		tiny := platform.WorkArea{X: 80, Y: 60, Width: 100, Height: 80, Scale: 1.0}
		for _, corner := range []model.WidgetCorner{
			model.WidgetCornerTopLeft,
			model.WidgetCornerTopRight,
			model.WidgetCornerBottomLeft,
			model.WidgetCornerBottomRight,
		} {
			pt := widget.SummaryOriginForCorner(corner, model.WidgetLayoutBar, 600, 174, tiny, true)
			if pt.X < float32(tiny.X) || pt.Y < float32(tiny.Y) {
				t.Errorf("tiny area corner %v = %+v, want >= (%d, %d)", corner, pt, tiny.X, tiny.Y)
			}
		}
	})

	t.Run("no work area returns distinct deterministic fallback per corner", func(t *testing.T) {
		t.Parallel()
		tl := widget.SummaryOriginForCorner(model.WidgetCornerTopLeft, model.WidgetLayoutCard, theme.SummaryCardWidth, 142, platform.WorkArea{}, false)
		tr := widget.SummaryOriginForCorner(model.WidgetCornerTopRight, model.WidgetLayoutCard, theme.SummaryCardWidth, 142, platform.WorkArea{}, false)
		bl := widget.SummaryOriginForCorner(model.WidgetCornerBottomLeft, model.WidgetLayoutCard, theme.SummaryCardWidth, 142, platform.WorkArea{}, false)
		br := widget.SummaryOriginForCorner(model.WidgetCornerBottomRight, model.WidgetLayoutCard, theme.SummaryCardWidth, 142, platform.WorkArea{}, false)
		if !(tl.X < tr.X && tl.Y == tr.Y && tl.X == bl.X && tl.Y < bl.Y && br.X == tr.X && br.Y == bl.Y) {
			t.Fatalf("fallback corners geometry invalid: TL=%+v TR=%+v BL=%+v BR=%+v", tl, tr, bl, br)
		}
	})

	t.Run("invalid corner falls back to DefaultSummaryOrigin", func(t *testing.T) {
		t.Parallel()
		area := platform.WorkArea{X: 0, Y: 0, Width: 1920, Height: 1040, Scale: 1.0}
		want := widget.DefaultSummaryOrigin(model.WidgetLayoutBar, 560, theme.SummaryBarHeight, area, true)
		if got := widget.SummaryOriginForCorner(0, model.WidgetLayoutBar, 560, theme.SummaryBarHeight, area, true); got != want {
			t.Fatalf("invalid corner = %+v, want DefaultSummaryOrigin %+v", got, want)
		}
	})
}

func TestSummaryOriginForCorner_ZeroAlloc(t *testing.T) {
	area := platform.WorkArea{X: 0, Y: 0, Width: 1920, Height: 1040, Scale: 1.5}
	allocs := testing.AllocsPerRun(1000, func() {
		_ = widget.SummaryOriginForCorner(model.WidgetCornerTopLeft, model.WidgetLayoutCard, theme.SummaryCardWidth, 142, area, true)
		_ = widget.SummaryOriginForCorner(model.WidgetCornerTopRight, model.WidgetLayoutCard, theme.SummaryCardWidth, 142, area, true)
		_ = widget.SummaryOriginForCorner(model.WidgetCornerBottomLeft, model.WidgetLayoutBar, 560, theme.SummaryBarHeight, area, true)
		_ = widget.SummaryOriginForCorner(model.WidgetCornerBottomRight, model.WidgetLayoutBar, 560, theme.SummaryBarHeight, platform.WorkArea{}, false)
	})
	if allocs != 0 {
		t.Fatalf("SummaryOriginForCorner allocs/op = %v, want 0", allocs)
	}
}
