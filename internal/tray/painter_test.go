package tray_test

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"math"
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

func assertGlyphMatchesAt(t *testing.T, img *image.RGBA, x0, y0 int, wantRune rune) {
	t.Helper()
	wantGlyph, ok := tray.LookupGlyph(wantRune)
	if !ok {
		t.Fatalf("LookupGlyph(%q) failed", wantRune)
	}
	for row := range tray.GlyphHeight {
		for col := range tray.GlyphWidth {
			// Lit glyph pixels are opaque (A == 255); unlit pixels show the
			// translucent charcoal pill backdrop (A < 255).
			gotLit := img.RGBAAt(x0+col, y0+row).A == 255
			wantLit := wantGlyph.Pixel(col, row)
			if gotLit != wantLit {
				t.Fatalf("glyph %q pixel mismatch at cell (%d,%d) canvas (%d,%d): got lit=%v (RGBA=%+v), want lit=%v",
					wantRune, col, row, x0+col, y0+row, gotLit, img.RGBAAt(x0+col, y0+row), wantLit)
			}
		}
	}
}

func TestPainter_AllStylesValidPNGAndRegions(t *testing.T) {
	t.Parallel()

	snap := collector.Snapshot{
		CPU:    collector.CPUMetrics{TotalPercent: 42},
		Memory: collector.MemoryMetrics{UsedPercent: 68},
		Network: collector.NetworkMetrics{
			UploadBytesPerSec:   2.4 * tray.BytesPerMB,
			DownloadBytesPerSec: 125 * tray.BytesPerMB,
		},
	}

	for _, style := range model.AllTrayStyles() {
		t.Run(style.String(), func(t *testing.T) {
			t.Parallel()
			p := tray.NewPainter()

			pngBytes, changed, err := p.Render(style, snap)
			if err != nil {
				t.Fatalf("Render(%v) unexpected error: %v", style, err)
			}
			if !changed || len(pngBytes) == 0 {
				t.Fatalf("Render(%v) = (len=%d, changed=%v), want changed non-empty PNG", style, len(pngBytes), changed)
			}

			decoded, err := png.Decode(bytes.NewReader(pngBytes))
			if err != nil {
				t.Fatalf("png.Decode(%v) error: %v", style, err)
			}
			if decoded.Bounds() != image.Rect(0, 0, tray.IconSize, tray.IconSize) {
				t.Fatalf("decoded bounds = %v, want 32x32", decoded.Bounds())
			}

			// Render already drew into canvas; RenderRGBA with same snapshot hits cache cleanly.
			img, rgbaChanged, err := p.RenderRGBA(style, snap)
			if err != nil {
				t.Fatalf("RenderRGBA(%v) unexpected error: %v", style, err)
			}
			if rgbaChanged {
				t.Fatalf("RenderRGBA(%v) after matching Render reported changed=true, want false", style)
			}
			assertValidPremultipliedRGBA(t, img)

			// Primary Viva StatusItem path RenderStraightRGBA populates straight RGBA from current canvas.
			straight, straightChanged, err := p.RenderStraightRGBA(style, snap)
			if err != nil {
				t.Fatalf("RenderStraightRGBA(%v) unexpected error: %v", style, err)
			}
			if !straightChanged || len(straight) != tray.IconSize*tray.IconSize*4 {
				t.Fatalf("RenderStraightRGBA(%v) = (len=%d, changed=%v), want (4096, true)", style, len(straight), straightChanged)
			}
			// Repeating RenderStraightRGBA with unchanged snapshot short-circuits cleanly.
			if _, hitChanged, err := p.RenderStraightRGBA(style, snap); err != nil || hitChanged {
				t.Fatalf("repeated RenderStraightRGBA(%v) = (changed=%v, err=%v), want (false, nil)", style, hitChanged, err)
			}

			// All four modes keep extreme corners transparent while painting
			// the Apple neutral-charcoal pill backdrop across the interior.
			for _, pt := range [][2]int{{0, 0}, {31, 0}, {0, 31}, {31, 31}} {
				if a := img.RGBAAt(pt[0], pt[1]).A; a != 0 {
					t.Fatalf("%v corner (%d,%d) alpha = %d, want 0", style, pt[0], pt[1], a)
				}
			}
			// Interior pill pixel near top-center (16, 3) must carry the ~94%
			// neutral charcoal backdrop (non-zero, < 255) for legibility on both
			// light and dark menu bars/taskbars.
			bgPix := img.RGBAAt(16, 3)
			if bgPix.A < 220 || bgPix.A == 255 {
				t.Fatalf("%v charcoal pill backdrop at (16,3) = %+v, want ~94%% alpha", style, bgPix)
			}
			// Softened 1px inner rim at (16, 1) stays subtly brighter than the
			// interior charcoal fill without forming a harsh grey outline.
			// With backdropAlpha=240 (R≈26) and rimAlpha=22 at 0.5 edge coverage
			// (sa=11), the premultiplied R channel lifts by ~10 (+1..+12 bound).
			rimPix := img.RGBAAt(16, 1)
			if rimPix.R <= bgPix.R || rimPix.R-bgPix.R > 12 {
				t.Fatalf("%v inner rim at (16,1) = %+v vs interior (16,3) = %+v, want subtle softened rim (+1..+12 R)", style, rimPix, bgPix)
			}
			if lit := countOpaqueOrTranslucentInRect(img, 0, 0, 31, 31, 1); lit == 0 {
				t.Fatalf("%v produced a completely blank 32x32 image", style)
			}
		})
	}
}

func TestPainter_BarsAndRingGeometryAndTiers(t *testing.T) {
	t.Parallel()

	t.Run("StyleBars load color transitions and track", func(t *testing.T) {
		t.Parallel()
		p := tray.NewPainter()

		img, changed, err := p.RenderRGBA(model.StyleBars, collector.Snapshot{
			CPU:    collector.CPUMetrics{TotalPercent: 45},
			Memory: collector.MemoryMetrics{UsedPercent: 76},
		})
		if err != nil || !changed {
			t.Fatalf("first RenderRGBA(StyleBars) = (changed=%v, err=%v), want (true, nil)", changed, err)
		}
		assertValidPremultipliedRGBA(t, img)

		// Center gap between left and right capsules shows pure charcoal pill backdrop (no opaque bar bleed).
		if gapOpaque := countOpaqueOrTranslucentInRect(img, 14, 5, 17, 26, 255); gapOpaque != 0 {
			t.Fatalf("center gap has %d opaque pixels, want 0 (pill backdrop only)", gapOpaque)
		}

		// Left CPU 69% -> Apple System Blue (#0A84FF: B > G > R), right MEM 84% -> System Orange (#FF9F0A).
		imgBoundary, _, err := p.RenderRGBA(model.StyleBars, collector.Snapshot{
			CPU:    collector.CPUMetrics{TotalPercent: 69},
			Memory: collector.MemoryMetrics{UsedPercent: 84},
		})
		if err != nil {
			t.Fatalf("RenderRGBA(69/84) error: %v", err)
		}
		assertValidPremultipliedRGBA(t, imgBoundary)
		cpu69 := imgBoundary.RGBAAt(9, 22)
		mem84 := imgBoundary.RGBAAt(22, 22)
		if cpu69.A != 255 || cpu69.B <= cpu69.R {
			t.Fatalf("CPU 69%% pixel (9,22) = %+v, want opaque Apple System Blue", cpu69)
		}
		if mem84.A != 255 || mem84.R <= mem84.B || mem84.G < 140 {
			t.Fatalf("MEM 84%% pixel (22,22) = %+v, want opaque Apple System Orange (< 85%%)", mem84)
		}

		// Critical Apple System Red (>= 85%) and 0% empty bar track over charcoal pill.
		critImg, changed, err := p.RenderRGBA(model.StyleBars, collector.Snapshot{
			CPU:    collector.CPUMetrics{TotalPercent: 85},
			Memory: collector.MemoryMetrics{UsedPercent: 0},
		})
		if err != nil || !changed {
			t.Fatalf("RenderRGBA(85/0) = (changed=%v, err=%v), want (true, nil)", changed, err)
		}
		assertValidPremultipliedRGBA(t, critImg)
		critPix := critImg.RGBAAt(9, 12)
		if critPix.A != 255 || critPix.R <= critPix.G {
			t.Fatalf("CPU 85%% critical pixel (9,12) = %+v, want opaque Apple System Red", critPix)
		}
		bgOnly := critImg.RGBAAt(15, 22)
		zeroTrack := critImg.RGBAAt(22, 22)
		if zeroTrack.A == 255 || zeroTrack.R <= bgOnly.R {
			t.Fatalf("0%% MEM bar track pixel (22,22) = %+v vs backdrop %+v, want lighter translucent track", zeroTrack, bgOnly)
		}
	})

	t.Run("StyleRing concentric SDF antialiasing, center status dot, and sector sweep", func(t *testing.T) {
		t.Parallel()
		p := tray.NewPainter()

		img, changed, err := p.RenderRGBA(model.StyleRing, collector.Snapshot{
			CPU:    collector.CPUMetrics{TotalPercent: 35},   // < 50% sector branch
			Memory: collector.MemoryMetrics{UsedPercent: 85}, // > 50% sector branch + critical red
		})
		if err != nil || !changed {
			t.Fatalf("first RenderRGBA(StyleRing) = (changed=%v, err=%v), want (true, nil)", changed, err)
		}
		assertValidPremultipliedRGBA(t, img)

		// Center status dot at (15..16, 15..16) is lit and escalates to critical red when MEM >= 85%.
		centerDot := img.RGBAAt(16, 16)
		if centerDot.A < 250 || centerDot.R <= centerDot.B {
			t.Fatalf("center status dot (16,16) = %+v, want opaque critical red status dot", centerDot)
		}

		// 3 o'clock (25%) is covered by both 35% outer CPU (r=10.5 -> x=26) and 85% inner MEM (r=6.2 -> x=22);
		// 9 o'clock (75%) is covered by 85% inner MEM (x=10) but only track on 35% outer CPU (x=5)!
		outerEast := img.RGBAAt(26, 16)
		if outerEast.A != 255 || outerEast.B <= outerEast.R {
			t.Fatalf("outer CPU arc at 3 o'clock (26,16) = %+v, want opaque Apple System Blue", outerEast)
		}
		outerWest := img.RGBAAt(5, 16)
		if outerWest.A == 255 {
			t.Fatalf("unexpected opaque outer CPU arc at 9 o'clock (5,16) for 35%% sweep: %+v", outerWest)
		}
		innerWest := img.RGBAAt(10, 16)
		if innerWest.A != 255 || innerWest.R <= innerWest.G {
			t.Fatalf("inner MEM arc at 9 o'clock (10,16) = %+v, want opaque Apple System Red", innerWest)
		}

		// Verify 0% and 100% boundary sweeps also render cleanly.
		boundaryImg, _, err := p.RenderRGBA(model.StyleRing, collector.Snapshot{
			CPU:    collector.CPUMetrics{TotalPercent: 0},
			Memory: collector.MemoryMetrics{UsedPercent: 100},
		})
		if err != nil {
			t.Fatalf("RenderRGBA(0/100) error: %v", err)
		}
		assertValidPremultipliedRGBA(t, boundaryImg)

		// Explicit quadrant/sector pixel checks for 50% (exact pi boundary) and >50% (60%, 90%) sweeps
		// along the outer ring (radius 10.5 centered at (16, 16)).
		sweepCases := []struct {
			name        string
			cpuPct      float32
			activePts   [][2]int // expected opaque active arc pixels (A == 255, blue > red)
			inactivePts [][2]int // expected track-only pixels over charcoal backdrop (A < 255)
		}{
			{
				name:        "50_percent_half_circle",
				cpuPct:      50,
				activePts:   [][2]int{{26, 16}, {17, 26}},
				inactivePts: [][2]int{{8, 23}, {5, 16}},
			},
			{
				name:        "60_percent_southwest_sector",
				cpuPct:      60,
				activePts:   [][2]int{{26, 16}, {16, 26}, {11, 25}},
				inactivePts: [][2]int{{6, 20}, {5, 16}},
			},
			{
				name:        "90_percent_northwest_sector",
				cpuPct:      90,
				activePts:   [][2]int{{26, 16}, {16, 26}, {5, 16}, {7, 10}},
				inactivePts: [][2]int{{12, 6}},
			},
		}

		for _, sc := range sweepCases {
			t.Run(sc.name, func(t *testing.T) {
				sp := tray.NewPainter()
				ringImg, ok, err := sp.RenderRGBA(model.StyleRing, collector.Snapshot{
					CPU: collector.CPUMetrics{TotalPercent: sc.cpuPct},
				})
				if err != nil || !ok {
					t.Fatalf("RenderRGBA(%v%%) = (ok=%v, err=%v), want (true, nil)", sc.cpuPct, ok, err)
				}
				assertValidPremultipliedRGBA(t, ringImg)

				for _, pt := range sc.activePts {
					px := ringImg.RGBAAt(pt[0], pt[1])
					if px.A != 255 {
						t.Fatalf("sweep %.0f%% expected opaque active arc at (%d,%d), got %+v",
							sc.cpuPct, pt[0], pt[1], px)
					}
				}
				for _, pt := range sc.inactivePts {
					px := ringImg.RGBAAt(pt[0], pt[1])
					if px.A == 255 {
						t.Fatalf("sweep %.0f%% expected track-only pixel at (%d,%d), got opaque %+v",
							sc.cpuPct, pt[0], pt[1], px)
					}
				}
			})
		}
	})
}

func TestPainter_TextLoadAndTextNetExactPixels(t *testing.T) {
	t.Parallel()

	t.Run("FormatLoadRunes boundaries", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			prefix rune
			pct    float32
			want   string
		}{
			{prefix: 'C', pct: 0, want: "C  0%"},
			{prefix: 'C', pct: float32(math.NaN()), want: "C  0%"},
			{prefix: 'M', pct: -5, want: "M  0%"},
			{prefix: 'C', pct: 7.4, want: "C  7%"},
			{prefix: 'C', pct: 42.2, want: "C 42%"},
			{prefix: 'M', pct: 68.0, want: "M 68%"},
			{prefix: 'C', pct: 99.6, want: "C100%"},
			{prefix: 'M', pct: 150.0, want: "M100%"},
		}
		for _, tc := range cases {
			got := tray.FormatLoadRunes(tc.prefix, tc.pct)
			if string(got[:]) != tc.want {
				t.Fatalf("FormatLoadRunes(%q, %v) = %q, want %q", tc.prefix, tc.pct, string(got[:]), tc.want)
			}
		}
	})

	t.Run("StyleTextLoad crisp 4x7 glyph alignment and load tinting", func(t *testing.T) {
		t.Parallel()
		p := tray.NewPainter()

		img, _, err := p.RenderRGBA(model.StyleTextLoad, collector.Snapshot{
			CPU:    collector.CPUMetrics{TotalPercent: 100},
			Memory: collector.MemoryMetrics{UsedPercent: 68},
		})
		if err != nil {
			t.Fatalf("RenderRGBA(StyleTextLoad) error: %v", err)
		}
		assertValidPremultipliedRGBA(t, img)

		// Top row "C100%" at y=6, x=4,9,14,19,24; bottom row "M 68%" at y=19.
		wantTop := [...]rune{'C', '1', '0', '0', '%'}
		wantBottom := [...]rune{'M', ' ', '6', '8', '%'}
		for i := range tray.RateCharCount {
			x0 := 4 + i*5
			assertGlyphMatchesAt(t, img, x0, 6, wantTop[i])
			assertGlyphMatchesAt(t, img, x0, 19, wantBottom[i])
		}

		// Middle band y=13..18 between lines has zero opaque foreground bleed (charcoal pill backdrop only).
		if bleed := countOpaqueOrTranslucentInRect(img, 4, 13, 27, 18, 255); bleed != 0 {
			t.Fatalf("StyleTextLoad middle separator has %d opaque pixels, want 0", bleed)
		}
	})

	t.Run("StyleTextNet 5-char compact rate alignment and idle vs active tint", func(t *testing.T) {
		t.Parallel()
		p := tray.NewPainter()

		img, _, err := p.RenderRGBA(model.StyleTextNet, collector.Snapshot{
			Network: collector.NetworkMetrics{
				UploadBytesPerSec:   0,
				DownloadBytesPerSec: 1.2 * tray.BytesPerGB,
			},
		})
		if err != nil {
			t.Fatalf("RenderRGBA(StyleTextNet) error: %v", err)
		}
		assertValidPremultipliedRGBA(t, img)

		wantUp := [...]rune{'↑', ' ', ' ', '0', 'K'}
		wantDown := [...]rune{'↓', '1', '.', '2', 'G'}
		for i := range tray.RateCharCount {
			x0 := 4 + i*5
			assertGlyphMatchesAt(t, img, x0, 6, wantUp[i])
			assertGlyphMatchesAt(t, img, x0, 19, wantDown[i])
		}

		// Active download 'G' at cell 4 (x=24..27, y=19..25) is crisp white, brighter than idle upload 'K' at (x=24..27, y=6..12).
		idleKPix := img.RGBAAt(24, 6)    // top-left pixel of 'K'
		activeGPix := img.RGBAAt(25, 19) // top bar pixel of 'G'
		if activeGPix.R <= idleKPix.R {
			t.Fatalf("expected active rate glyph (%+v) brighter than idle 0K glyph (%+v)", activeGPix, idleKPix)
		}

		// Also verify active upload + idle download (0K) exercises both idle branches.
		img2, _, err := p.RenderRGBA(model.StyleTextNet, collector.Snapshot{
			Network: collector.NetworkMetrics{
				UploadBytesPerSec:   420 * tray.BytesPerKB,
				DownloadBytesPerSec: 0,
			},
		})
		if err != nil {
			t.Fatalf("RenderRGBA(StyleTextNet 420K/0) error: %v", err)
		}
		assertValidPremultipliedRGBA(t, img2)
	})

	t.Run("zero-value Painter initializes lazily and StraightRGBA unpremultiplies translucent pixels", func(t *testing.T) {
		t.Parallel()
		var zp tray.Painter
		img, changed, err := zp.RenderRGBA(model.StyleBars, collector.Snapshot{
			CPU:    collector.CPUMetrics{TotalPercent: 50},
			Memory: collector.MemoryMetrics{UsedPercent: 0},
		})
		if err != nil || !changed || img == nil {
			t.Fatalf("zero-value Painter.RenderRGBA = (%v, %v, %v), want non-nil changed=true", img, changed, err)
		}
		straight := zp.StraightRGBA()
		if len(straight) != tray.IconSize*tray.IconSize*4 {
			t.Fatalf("len(StraightRGBA) = %d, want %d", len(straight), tray.IconSize*tray.IconSize*4)
		}
		// Translucent charcoal backdrop pixel in the center gap (15, 15) has alpha ~240 and unpremultiplies back to #1C1C1E (28,28,30).
		off := (15*tray.IconSize + 15) * 4
		sr, sg, sb, sa := straight[off], straight[off+1], straight[off+2], straight[off+3]
		if sa != 240 || sr < 26 || sr > 30 || sg < 26 || sg > 30 || sb < 28 || sb > 32 {
			t.Fatalf("StraightRGBA backdrop pixel (15,15) = (%d,%d,%d,%d), want ~charcoal (28,28,30,240)", sr, sg, sb, sa)
		}
	})
}

func TestPainter_DirtySignatureShortCircuitAndReset(t *testing.T) {
	t.Parallel()

	p := tray.NewPainter()
	base := collector.Snapshot{
		CPU:    collector.CPUMetrics{TotalPercent: 42.1},
		Memory: collector.MemoryMetrics{UsedPercent: 68.4},
		Network: collector.NetworkMetrics{
			UploadBytesPerSec:   120, // rounds to "↑  0K"
			DownloadBytesPerSec: 2.41 * tray.BytesPerMB,
		},
	}

	png1, changed1, err := p.Render(model.StyleBars, base)
	if err != nil || !changed1 {
		t.Fatalf("first Render = (changed=%v, err=%v), want (true, nil)", changed1, err)
	}
	snapshotCopy := bytes.Clone(png1)

	// StyleBars pixel-height quantization: 40% and 42% both map to 9px fill in normal tier -> cache hit!
	sameBarHeight := base
	sameBarHeight.CPU.TotalPercent = 40.0
	sameBarHeight.Memory.UsedPercent = 68.0
	png2, changed2, err := p.Render(model.StyleBars, sameBarHeight)
	if err != nil || changed2 {
		t.Fatalf("41%%->42%% identical bar height Render = (changed=%v, err=%v), want (false, nil)", changed2, err)
	}
	if !bytes.Equal(png2, snapshotCopy) {
		t.Fatal("cached PNG bytes differed from initial render")
	}

	// Tier boundary with equal bar pixel height (84% -> 85%, both 22px fill, amber -> coral) MUST invalidate!
	if _, changed, err := p.Render(model.StyleBars, collector.Snapshot{
		CPU: collector.CPUMetrics{TotalPercent: 84},
	}); err != nil || !changed {
		t.Fatalf("Render(84%%) = (%v, %v), want (true, nil)", changed, err)
	}
	if _, changed, err := p.Render(model.StyleBars, collector.Snapshot{
		CPU: collector.CPUMetrics{TotalPercent: 85},
	}); err != nil || !changed {
		t.Fatalf("Render(84%%->85%% tier change) = (%v, %v), want (true, nil)", changed, err)
	}
	// Restore base StyleBars before testing style switch.
	_, _, _ = p.Render(model.StyleBars, sameBarHeight)

	// Style switch with identical Snapshot MUST invalidate signature and re-encode.
	pngRing, changedRing, err := p.Render(model.StyleRing, sameBarHeight)
	if err != nil || !changedRing {
		t.Fatalf("style switch Render(StyleRing) = (changed=%v, err=%v), want (true, nil)", changedRing, err)
	}
	if bytes.Equal(pngRing, snapshotCopy) {
		t.Fatal("StyleRing PNG unexpectedly identical to StyleBars PNG")
	}

	// StyleTextNet cache hit when byte rates differ (120 B/s vs 350 B/s) but both format to "↑  0K" / "↓2.4M".
	if _, changed, err := p.Render(model.StyleTextNet, base); err != nil || !changed {
		t.Fatalf("initial StyleTextNet Render = (%v, %v), want (true, nil)", changed, err)
	}
	sameNetGlyphs := base
	sameNetGlyphs.Network.UploadBytesPerSec = 350
	sameNetGlyphs.Network.DownloadBytesPerSec = 2.44 * tray.BytesPerMB
	if _, changed, err := p.Render(model.StyleTextNet, sameNetGlyphs); err != nil || changed {
		t.Fatalf("same-glyph StyleTextNet Render = (%v, %v), want (false, nil)", changed, err)
	}

	// Crossing 500 B/s changes "↑  0K" -> "↑  1K" and MUST invalidate cache.
	diffNetGlyphs := base
	diffNetGlyphs.Network.UploadBytesPerSec = 600
	if _, changed, err := p.Render(model.StyleTextNet, diffNetGlyphs); err != nil || !changed {
		t.Fatalf("changed-glyph StyleTextNet Render = (%v, %v), want (true, nil)", changed, err)
	}

	// Interleaving RenderRGBA with a new snapshot MUST NOT cause Render to falsely skip PNG encoding,
	// AND Render(A) -> RenderRGBA(B) -> Render(A) MUST NOT leave split-brain canvas/straight/PNG state!
	snapA := collector.Snapshot{CPU: collector.CPUMetrics{TotalPercent: 15}}
	snapB := collector.Snapshot{CPU: collector.CPUMetrics{TotalPercent: 95}}

	pngA1, changed, err := p.Render(model.StyleTextLoad, snapA)
	if err != nil || !changed {
		t.Fatalf("Render(A) #1 = (%v, %v), want (true, nil)", changed, err)
	}
	wantPNGA := bytes.Clone(pngA1)
	imgA1, rgbaChanged, err := p.RenderRGBA(model.StyleTextLoad, snapA)
	if err != nil || rgbaChanged {
		t.Fatalf("RenderRGBA(A) after Render(A) = (%v, %v), want (false, nil)", rgbaChanged, err)
	}
	wantPixA := bytes.Clone(imgA1.Pix)

	if _, bChanged, err := p.RenderRGBA(model.StyleTextLoad, snapB); err != nil || !bChanged {
		t.Fatalf("RenderRGBA(B) = (%v, %v), want (true, nil)", bChanged, err)
	}
	pngA2, aChanged, err := p.Render(model.StyleTextLoad, snapA)
	if err != nil || !aChanged || !bytes.Equal(pngA2, wantPNGA) {
		t.Fatalf("Render(A) after RenderRGBA(B) = (changed=%v, err=%v, match=%v), want (true, nil, true)",
			aChanged, err, bytes.Equal(pngA2, wantPNGA))
	}
	// Canvas must now hold A again (not stale B), so RenderRGBA(A) reports changed=false with A's pixels!
	imgA2, rgbaChangedAfter, err := p.RenderRGBA(model.StyleTextLoad, snapA)
	if err != nil || rgbaChangedAfter || !bytes.Equal(imgA2.Pix, wantPixA) {
		t.Fatalf("RenderRGBA(A) post-interleave = (changed=%v, err=%v, pixMatch=%v), want (false, nil, true)",
			rgbaChangedAfter, err, bytes.Equal(imgA2.Pix, wantPixA))
	}

	// Same interleaving check for primary RenderStraightRGBA(A) -> RenderRGBA(B) -> RenderStraightRGBA(A).
	straightA1, sChanged1, err := p.RenderStraightRGBA(model.StyleTextLoad, snapA)
	if err != nil || !sChanged1 {
		t.Fatalf("RenderStraightRGBA(A) #1 = (%v, %v), want (true, nil)", sChanged1, err)
	}
	wantStraightA := bytes.Clone(straightA1)
	if _, bChanged, err := p.RenderRGBA(model.StyleTextLoad, snapB); err != nil || !bChanged {
		t.Fatalf("RenderRGBA(B) #2 = (%v, %v), want (true, nil)", bChanged, err)
	}
	straightA2, sChanged2, err := p.RenderStraightRGBA(model.StyleTextLoad, snapA)
	if err != nil || !sChanged2 || !bytes.Equal(straightA2, wantStraightA) {
		t.Fatalf("RenderStraightRGBA(A) after RenderRGBA(B) = (changed=%v, err=%v, match=%v), want (true, nil, true)",
			sChanged2, err, bytes.Equal(straightA2, wantStraightA))
	}

	// Reset invalidates RGBA, StraightRGBA, and PNG signatures.
	p.Reset()
	if _, sChangedReset, err := p.RenderStraightRGBA(model.StyleTextLoad, snapA); err != nil || !sChangedReset {
		t.Fatalf("RenderStraightRGBA after Reset() = (changed=%v, err=%v), want (true, nil)", sChangedReset, err)
	}

	// Invalid style returns ErrUnsupportedTrayStyle (wrapping model.ErrInvalidTrayStyle) symmetrically across all 3 renderers.
	for _, bad := range []model.TrayStyle{0, model.TrayStyle(99)} {
		if _, _, err := p.Render(bad, base); !errors.Is(err, tray.ErrUnsupportedTrayStyle) || !errors.Is(err, model.ErrInvalidTrayStyle) {
			t.Fatalf("Render(%d) error = %v, want ErrUnsupportedTrayStyle & ErrInvalidTrayStyle", bad, err)
		}
		if img, ok, err := p.RenderRGBA(bad, base); img != nil || ok || !errors.Is(err, tray.ErrUnsupportedTrayStyle) || !errors.Is(err, model.ErrInvalidTrayStyle) {
			t.Fatalf("RenderRGBA(%d) = (%v, %v, %v), want (nil, false, ErrUnsupportedTrayStyle)", bad, img, ok, err)
		}
		if raw, ok, err := p.RenderStraightRGBA(bad, base); raw != nil || ok || !errors.Is(err, tray.ErrUnsupportedTrayStyle) || !errors.Is(err, model.ErrInvalidTrayStyle) {
			t.Fatalf("RenderStraightRGBA(%d) = (%v, %v, %v), want (nil, false, ErrUnsupportedTrayStyle)", bad, raw, ok, err)
		}
	}
}

func TestPainter_ZeroAllocs(t *testing.T) {
	p := tray.NewPainter()
	snapA := collector.Snapshot{
		CPU:    collector.CPUMetrics{TotalPercent: 38},
		Memory: collector.MemoryMetrics{UsedPercent: 64},
		Network: collector.NetworkMetrics{
			UploadBytesPerSec:   420 * tray.BytesPerKB,
			DownloadBytesPerSec: 12.5 * tray.BytesPerMB,
		},
	}
	snapB := collector.Snapshot{
		CPU:    collector.CPUMetrics{TotalPercent: 88},
		Memory: collector.MemoryMetrics{UsedPercent: 72},
		Network: collector.NetworkMetrics{
			UploadBytesPerSec:   2.4 * tray.BytesPerMB,
			DownloadBytesPerSec: 1.2 * tray.BytesPerGB,
		},
	}

	// Warm up encoder pool once.
	_, _, _ = p.Render(model.StyleBars, snapA)

	t.Run("unchanged signature Render is 0 allocs across all 4 styles", func(t *testing.T) {
		for _, style := range model.AllTrayStyles() {
			_, _, _ = p.Render(style, snapA)
			allocs := testing.AllocsPerRun(500, func() {
				pngBytes, changed, err := p.Render(style, snapA)
				if err != nil || changed || len(pngBytes) == 0 {
					t.Fatalf("unexpected cache-hit result: len=%d changed=%v err=%v", len(pngBytes), changed, err)
				}
			})
			if allocs != 0 {
				t.Fatalf("unchanged Render(%v) allocs = %v, want 0", style, allocs)
			}
		}
	})

	t.Run("primary RenderStraightRGBA is 0 allocs from cold NewPainter without png.Encoder", func(t *testing.T) {
		fresh := tray.NewPainter()
		allocs := testing.AllocsPerRun(300, func() {
			for _, style := range model.AllTrayStyles() {
				if raw, changed, err := fresh.RenderStraightRGBA(style, snapA); err != nil || !changed || len(raw) != tray.IconSize*tray.IconSize*4 {
					t.Fatalf("dirty RenderStraightRGBA(%v) = (len=%d, changed=%v, err=%v)", style, len(raw), changed, err)
				}
				if raw, changed, err := fresh.RenderStraightRGBA(style, snapA); err != nil || changed || len(raw) != tray.IconSize*tray.IconSize*4 {
					t.Fatalf("hit RenderStraightRGBA(%v) = (len=%d, changed=%v, err=%v)", style, len(raw), changed, err)
				}
			}
		})
		if allocs != 0 {
			t.Fatalf("RenderStraightRGBA cold+hot allocs = %v, want 0", allocs)
		}
	})

	t.Run("RGBA redraw path is 0 allocs across all 4 styles", func(t *testing.T) {
		allocs := testing.AllocsPerRun(200, func() {
			_, _, _ = p.RenderRGBA(model.StyleBars, snapA)
			_, _, _ = p.RenderRGBA(model.StyleBars, snapB)
			_, _, _ = p.RenderRGBA(model.StyleRing, snapA)
			_, _, _ = p.RenderRGBA(model.StyleRing, snapB)
			_, _, _ = p.RenderRGBA(model.StyleTextLoad, snapA)
			_, _, _ = p.RenderRGBA(model.StyleTextLoad, snapB)
			_, _, _ = p.RenderRGBA(model.StyleTextNet, snapA)
			_, _, _ = p.RenderRGBA(model.StyleTextNet, snapB)
			_ = p.StraightRGBA()
		})
		if allocs != 0 {
			t.Fatalf("RenderRGBA/StraightRGBA draw path allocs = %v, want 0", allocs)
		}
	})

	t.Run("steady-state PNG re-encode with pooled encoder is 0 allocs", func(t *testing.T) {
		allocs := testing.AllocsPerRun(100, func() {
			_, _, _ = p.Render(model.StyleTextNet, snapA)
			_, _, _ = p.Render(model.StyleTextNet, snapB)
		})
		if allocs != 0 {
			t.Fatalf("pooled PNG Render cache-miss allocs = %v, want 0", allocs)
		}
	})
}

func TestPainter_StyleTextNetBitsUnitAndDirtySignature(t *testing.T) {
	t.Parallel()

	p := tray.NewPainter()
	if p.NetUnit() != model.NetUnitBytes {
		t.Fatalf("initial NetUnit() = %v, want NetUnitBytes", p.NetUnit())
	}

	snap := collector.Snapshot{
		Network: collector.NetworkMetrics{
			UploadBytesPerSec:   0,          // idle -> "↑  0k" in bps mode
			DownloadBytesPerSec: 12_000_000, // 96 Mbps -> "↓ 96m"
		},
	}

	// Render in B/s first.
	rgbaBytes, changed1, err := p.RenderStraightRGBA(model.StyleTextNet, snap)
	if err != nil || !changed1 {
		t.Fatalf("initial B/s RenderStraightRGBA = (changed=%v, err=%v), want (true, nil)", changed1, err)
	}
	bytesCopy := bytes.Clone(rgbaBytes)

	// Switch to bps -> signature MUST invalidate and render lowercase k/m glyphs.
	p.SetNetUnit(model.NetUnitBits)
	if p.NetUnit() != model.NetUnitBits {
		t.Fatalf("NetUnit() = %v, want NetUnitBits", p.NetUnit())
	}

	rgbaBits, changed2, err := p.RenderStraightRGBA(model.StyleTextNet, snap)
	if err != nil || !changed2 {
		t.Fatalf("bps switch RenderStraightRGBA = (changed=%v, err=%v), want (true, nil)", changed2, err)
	}
	if bytes.Equal(rgbaBits, bytesCopy) {
		t.Fatal("bps icon pixels unexpectedly equal to B/s icon pixels")
	}

	img, rgbaChanged, err := p.RenderRGBA(model.StyleTextNet, snap)
	if err != nil || rgbaChanged {
		t.Fatalf("RenderRGBA after matching RenderStraightRGBA = (changed=%v, err=%v), want (false, nil)", rgbaChanged, err)
	}
	assertValidPremultipliedRGBA(t, img)

	wantUp := [...]rune{'↑', ' ', ' ', '0', 'k'}
	wantDown := [...]rune{'↓', ' ', '9', '6', 'm'}
	for i := range tray.RateCharCount {
		x0 := 4 + i*5
		assertGlyphMatchesAt(t, img, x0, 6, wantUp[i])
		assertGlyphMatchesAt(t, img, x0, 19, wantDown[i])
	}

	// Idle '0k' upload glyph should be muted relative to active '96m' download glyph.
	idlePix := img.RGBAAt(24, 6)    // left stem of 'k'
	activePix := img.RGBAAt(24, 21) // lit pixel of 'm'
	if activePix.R <= idlePix.R {
		t.Fatalf("expected active bps glyph (%+v) brighter than idle 0k glyph (%+v)", activePix, idlePix)
	}

	// Invalid NetUnit falls back safely to NetUnitBytes.
	p.SetNetUnit(0)
	if p.NetUnit() != model.NetUnitBytes {
		t.Fatalf("SetNetUnit(0) -> %v, want NetUnitBytes", p.NetUnit())
	}
}
