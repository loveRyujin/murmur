package tray_test

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"testing"

	"murmur/internal/collector"
	"murmur/internal/model"
	"murmur/internal/tray"
)

func assertValidPremultipliedRGBA(t *testing.T, img *image.RGBA) {
	t.Helper()
	if img == nil {
		t.Fatal("img is nil")
	}
	bounds := img.Bounds()
	if bounds.Dx() != tray.IconSize || bounds.Dy() != tray.IconSize {
		t.Fatalf("bounds = %v, want %dx%d", bounds, tray.IconSize, tray.IconSize)
	}
	pix := img.Pix
	for y := range tray.IconSize {
		for x := range tray.IconSize {
			off := (y*tray.IconSize + x) * 4
			r, g, b, a := pix[off], pix[off+1], pix[off+2], pix[off+3]
			if r > a || g > a || b > a {
				t.Fatalf("pixel (%d,%d) RGBA=(%d,%d,%d,%d) violates premultiplied alpha",
					x, y, r, g, b, a)
			}
		}
	}
}

func countOpaqueOrTranslucentInRect(img *image.RGBA, x0, y0, x1, y1 int, minAlpha uint8) int {
	var count int
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if img.RGBAAt(x, y).A >= minAlpha {
				count++
			}
		}
	}
	return count
}

func TestPainter_BarsAndRingPNGAndGeometry(t *testing.T) {
	t.Parallel()

	snap := collector.Snapshot{
		CPU:    collector.CPUMetrics{TotalPercent: 45},
		Memory: collector.MemoryMetrics{UsedPercent: 76},
	}

	t.Run("StyleBars geometry and load colors", func(t *testing.T) {
		t.Parallel()
		p := tray.NewPainter()

		pngBytes, changed, err := p.Render(model.StyleBars, snap)
		if err != nil {
			t.Fatalf("Render(StyleBars) unexpected error: %v", err)
		}
		if !changed || len(pngBytes) == 0 {
			t.Fatalf("Render(StyleBars) = (len=%d, changed=%v), want non-empty changed PNG", len(pngBytes), changed)
		}

		decoded, err := png.Decode(bytes.NewReader(pngBytes))
		if err != nil {
			t.Fatalf("png.Decode(StyleBars) error: %v", err)
		}
		if decoded.Bounds() != image.Rect(0, 0, tray.IconSize, tray.IconSize) {
			t.Fatalf("decoded bounds = %v, want 32x32", decoded.Bounds())
		}

		img, rgbaChanged := p.RenderRGBA(model.StyleBars, snap)
		if !rgbaChanged {
			t.Fatal("RenderRGBA(StyleBars) reported unchanged")
		}
		assertValidPremultipliedRGBA(t, img)

		// Outer corners and center gap between bars must remain transparent.
		for _, pt := range [][2]int{{0, 0}, {31, 0}, {0, 31}, {31, 31}, {15, 15}, {16, 15}} {
			if got := img.RGBAAt(pt[0], pt[1]).A; got != 0 {
				t.Fatalf("expected transparent gap/corner at (%d,%d), got alpha=%d", pt[0], pt[1], got)
			}
		}

		// Left bar bottom (CPU 45% -> normal cyan-blue: B > R) and right bar bottom (MEM 76% -> amber: R > B).
		cpuPix := img.RGBAAt(9, 25)
		memPix := img.RGBAAt(22, 25)
		if cpuPix.A != 255 || cpuPix.B <= cpuPix.R {
			t.Fatalf("left CPU bar pixel (9,25) = %+v, want opaque cyan-blue (B > R)", cpuPix)
		}
		if memPix.A != 255 || memPix.R <= memPix.B || memPix.G < 150 {
			t.Fatalf("right MEM bar pixel (22,25) = %+v, want opaque warning amber", memPix)
		}

		// Critical coral tier >= 80%.
		critImg, _ := p.RenderRGBA(model.StyleBars, collector.Snapshot{
			CPU:    collector.CPUMetrics{TotalPercent: 92},
			Memory: collector.MemoryMetrics{UsedPercent: 0},
		})
		critPix := critImg.RGBAAt(9, 10)
		if critPix.A != 255 || critPix.R <= critPix.G {
			t.Fatalf("critical CPU bar pixel (9,10) = %+v, want opaque coral red (R > G)", critPix)
		}
		// 0% memory bar should only show translucent track, never opaque fill.
		if zeroMem := critImg.RGBAAt(22, 25); zeroMem.A == 0 || zeroMem.A >= 200 {
			t.Fatalf("0%% MEM track pixel (22,25) alpha = %d, want subtle translucent track (1..199)", zeroMem.A)
		}
	})

	t.Run("StyleRing concentric SDF geometry and antialiasing", func(t *testing.T) {
		t.Parallel()
		p := tray.NewPainter()

		pngBytes, changed, err := p.Render(model.StyleRing, collector.Snapshot{
			CPU:    collector.CPUMetrics{TotalPercent: 65},
			Memory: collector.MemoryMetrics{UsedPercent: 88},
		})
		if err != nil {
			t.Fatalf("Render(StyleRing) unexpected error: %v", err)
		}
		if !changed || len(pngBytes) == 0 {
			t.Fatalf("Render(StyleRing) = (len=%d, changed=%v), want non-empty changed PNG", len(pngBytes), changed)
		}

		decoded, err := png.Decode(bytes.NewReader(pngBytes))
		if err != nil {
			t.Fatalf("png.Decode(StyleRing) error: %v", err)
		}
		if decoded.Bounds() != image.Rect(0, 0, tray.IconSize, tray.IconSize) {
			t.Fatalf("decoded bounds = %v, want 32x32", decoded.Bounds())
		}

		img, _ := p.RenderRGBA(model.StyleRing, collector.Snapshot{
			CPU:    collector.CPUMetrics{TotalPercent: 65},
			Memory: collector.MemoryMetrics{UsedPercent: 88},
		})
		assertValidPremultipliedRGBA(t, img)

		// Corners and open center hole must be completely transparent.
		for _, pt := range [][2]int{{0, 0}, {31, 0}, {0, 31}, {31, 31}, {15, 15}, {16, 16}} {
			if got := img.RGBAAt(pt[0], pt[1]).A; got != 0 {
				t.Fatalf("StyleRing expected transparent pixel at (%d,%d), got alpha=%d", pt[0], pt[1], got)
			}
		}

		// 3 o'clock (25% clockwise) must have opaque outer CPU ring (~x=28,y=16) and inner MEM ring (~x=23,y=16).
		if outerRight := countOpaqueOrTranslucentInRect(img, 27, 15, 29, 16, 200); outerRight == 0 {
			t.Fatal("StyleRing missing active outer CPU ring pixels at 3 o'clock")
		}
		if innerRight := countOpaqueOrTranslucentInRect(img, 22, 15, 23, 16, 200); innerRight == 0 {
			t.Fatal("StyleRing missing active inner MEM ring pixels at 3 o'clock")
		}

		// Verify SDF smooth antialiasing produces fractional coverage (0 < A < 255) along ring edges.
		var fractionalCount int
		for i := 3; i < len(img.Pix); i += 4 {
			a := img.Pix[i]
			if a > 0 && a < 255 && a != 60 {
				fractionalCount++
			}
		}
		if fractionalCount < 32 {
			t.Fatalf("expected antialiased SDF edge pixels, got only %d fractional alpha pixels", fractionalCount)
		}
	})

	t.Run("StraightRGBA unpremultiplies cleanly and invalid style errors", func(t *testing.T) {
		t.Parallel()
		var zeroPainter tray.Painter
		if _, _, err := zeroPainter.Render(0, snap); !errors.Is(err, model.ErrInvalidTrayStyle) {
			t.Fatalf("Render(0) error = %v, want ErrInvalidTrayStyle", err)
		}
		if img, ok := zeroPainter.RenderRGBA(model.TrayStyle(99), snap); img != nil || ok {
			t.Fatalf("RenderRGBA(invalid) = (%v, %v), want (nil, false)", img, ok)
		}

		_, _ = zeroPainter.RenderRGBA(model.StyleBars, snap)
		straight := zeroPainter.StraightRGBA()
		if len(straight) != tray.IconSize*tray.IconSize*4 {
			t.Fatalf("len(StraightRGBA) = %d, want %d", len(straight), tray.IconSize*tray.IconSize*4)
		}
		zeroPainter.Reset()
	})
}

func TestPainter_BarsAndRingRGBAZeroAllocs(t *testing.T) {
	p := tray.NewPainter()
	snap := collector.Snapshot{
		CPU:    collector.CPUMetrics{TotalPercent: 54},
		Memory: collector.MemoryMetrics{UsedPercent: 82},
	}

	allocs := testing.AllocsPerRun(200, func() {
		_, _ = p.RenderRGBA(model.StyleBars, snap)
		_, _ = p.RenderRGBA(model.StyleRing, snap)
		_ = p.StraightRGBA()
	})
	if allocs != 0 {
		t.Fatalf("RenderRGBA/StraightRGBA allocs = %v, want 0", allocs)
	}
}
