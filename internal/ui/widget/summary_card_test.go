package widget_test

import (
	"math"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"

	"murmur/internal/collector"
	"murmur/internal/config"
	"murmur/internal/i18n"
	"murmur/internal/model"
	"murmur/internal/ui/theme"
	"murmur/internal/ui/widget"
)

func openHeadlessSummary(t *testing.T, card *widget.SummaryCard, opts headless.Options) *headless.Session {
	t.Helper()
	page := ui.NewPage(card.PageConfig())
	t.Cleanup(page.Close)

	cfg := ui.Configure(page, card.WindowConfig(config.WidgetPosition{}))
	session, err := headless.Open(cfg, nil, opts)
	if err != nil {
		t.Fatalf("headless.Open(%s): %v", card.Title(), err)
	}
	t.Cleanup(session.Close)
	if err := session.CheckStrict(); err != nil {
		t.Fatalf("headless CheckStrict(%s): %v", card.Title(), err)
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("headless layout check failed (%s, layout=%v, cat=%s): %v",
			card.Title(), card.Layout(), card.Catalog().Code, err)
	}
	return session
}

func worstCaseSnapshot() *collector.Snapshot {
	const gb = uint64(1) << 30
	snap := &collector.Snapshot{
		CPU: collector.CPUMetrics{
			TotalPercent:     100,
			LogicalCoreCount: 128,
		},
		GPU: collector.GPUMetrics{
			Adapters: [collector.MaxGPUs]collector.GPUAdapterMetrics{
				{
					ID:             "gpu0",
					Name:           "NVIDIA GeForce RTX 4090",
					UtilPercent:    100,
					VRAMUsedBytes:  24 * gb,
					VRAMTotalBytes: 24 * gb,
					IsDiscrete:     true,
					Valid:          true,
				},
			},
			Count:       1,
			ActiveIndex: 0,
			Available:   true,
		},
		Memory: collector.MemoryMetrics{
			UsedBytes:   128 * gb,
			TotalBytes:  256 * gb,
			UsedPercent: 100,
		},
		Disk: collector.DiskMetrics{
			UsedBytes:   1000 * gb,
			TotalBytes:  2023 * gb, // 1023 GiB free -> "1023G free" / "1023G 余"
			UsedPercent: 100,
		},
		Network: collector.NetworkMetrics{
			DownloadBytesPerSec: 1023 * 1024 * 1024, // "1023M/s" / "8.8Gbps"
			UploadBytesPerSec:   1023 * 1024 * 1024,
		},
	}
	return snap
}

func TestSummaryMetrics_HelpersAndFromConfig(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	m := widget.SummaryMetricsFromConfig(cfg)
	if !m.CPU || !m.GPU || !m.Memory || !m.Network || m.Disk {
		t.Fatalf("SummaryMetricsFromConfig(Default) = %+v, want CPU/GPU/Mem/Net=true Disk=false", m)
	}
	if m.Count() != 4 || !m.Any() {
		t.Fatalf("Count=%d Any=%v, want 4/true", m.Count(), m.Any())
	}

	empty := widget.SummaryMetrics{}
	if empty.Count() != 0 || empty.Any() {
		t.Fatalf("empty SummaryMetrics Count=%d Any=%v, want 0/false", empty.Count(), empty.Any())
	}

	all := widget.SummaryMetrics{CPU: true, GPU: true, Memory: true, Network: true, Disk: true}
	if all.Count() != 5 || !all.Any() {
		t.Fatalf("all SummaryMetrics Count=%d Any=%v, want 5/true", all.Count(), all.Any())
	}
}

func TestSummaryCard_DimensionsCornerRadiusAndWindowConfig(t *testing.T) {
	t.Parallel()

	card := widget.NewSummaryCard()
	if card.Title() != widget.TitleSummary {
		t.Fatalf("Title() = %q, want %q", card.Title(), widget.TitleSummary)
	}

	// Card heights: 24 + n*22 + (n-1)*10 for n=1..5 (and n=0 clamped to 1).
	cardCases := []struct {
		name    string
		metrics widget.SummaryMetrics
		wantH   int
	}{
		{name: "0 metrics clamped to 1", metrics: widget.SummaryMetrics{}, wantH: 46},
		{name: "1 metric", metrics: widget.SummaryMetrics{CPU: true}, wantH: 46},
		{name: "2 metrics", metrics: widget.SummaryMetrics{CPU: true, Memory: true}, wantH: 78},
		{name: "3 metrics", metrics: widget.SummaryMetrics{CPU: true, GPU: true, Memory: true}, wantH: 110},
		{name: "4 metrics", metrics: widget.SummaryMetrics{CPU: true, GPU: true, Memory: true, Network: true}, wantH: 142},
		{name: "5 metrics", metrics: widget.SummaryMetrics{CPU: true, GPU: true, Memory: true, Network: true, Disk: true}, wantH: 174},
	}
	for _, tc := range cardCases {
		t.Run("Card/"+tc.name, func(t *testing.T) {
			c := widget.NewSummaryCard()
			c.SetLayout(model.WidgetLayoutCard)
			c.SetMetrics(tc.metrics)
			w, h := c.Dimensions()
			if w != theme.SummaryCardWidth || h != tc.wantH {
				t.Fatalf("Dimensions() = %dx%d, want %dx%d", w, h, theme.SummaryCardWidth, tc.wantH)
			}
			if got := c.CornerRadius(); got != theme.SummaryCardRadius {
				t.Fatalf("CornerRadius() = %v, want %v", got, theme.SummaryCardRadius)
			}
		})
	}

	// Bar height is always 34, radius is 17 when transparent, 0 when opaque.
	card.SetLayout(model.WidgetLayoutBar)
	bw, bh := card.Dimensions()
	if bh != theme.SummaryBarHeight || bw <= 0 {
		t.Fatalf("Bar Dimensions() = %dx%d, want >0x%d", bw, bh, theme.SummaryBarHeight)
	}
	if got := card.CornerRadius(); got != theme.SummaryBarRadius {
		t.Fatalf("Bar CornerRadius() = %v, want %v", got, theme.SummaryBarRadius)
	}

	// WindowConfig carries Transparent=true, ClearColor={}, and optional Origin.
	winCfg := card.WindowConfig(config.WidgetPosition{X: 320, Y: 48, HasPosition: true})
	if winCfg.Title != widget.TitleSummary || winCfg.Width != bw || winCfg.Height != bh {
		t.Fatalf("WindowConfig identity/size = (%q, %dx%d), want (%q, %dx%d)",
			winCfg.Title, winCfg.Width, winCfg.Height, widget.TitleSummary, bw, bh)
	}
	if !winCfg.Transparent || winCfg.ClearColor != (app.Color{}) || winCfg.WindowBackdrop != nil {
		t.Fatalf("unexpected surface config: Transparent=%v ClearColor=%+v hasBackdrop=%t",
			winCfg.Transparent, winCfg.ClearColor, winCfg.WindowBackdrop != nil)
	}
	if winCfg.Origin == nil || *winCfg.Origin != (gfx.Point{X: 320, Y: 48}) {
		t.Fatalf("WindowConfig.Origin = %+v, want {320, 48}", winCfg.Origin)
	}

	// Non-transparent window forces CornerRadius = 0; preferOpaqueFill preserves CornerRadius.
	if !card.SetPreferOpaqueFill(true) || !card.OpaqueFallback() || card.CornerRadius() != theme.SummaryBarRadius {
		t.Fatalf("preferOpaqueFill state = (opaque=%v radius=%v), want (true, %v)",
			card.OpaqueFallback(), card.CornerRadius(), theme.SummaryBarRadius)
	}
	if !card.SetTransparent(false) || card.CornerRadius() != 0 {
		t.Fatalf("non-transparent CornerRadius() = %v, want 0", card.CornerRadius())
	}
}

func TestSummaryCard_ApplyFormattingAndSteadyState(t *testing.T) {
	t.Parallel()

	const gb = uint64(1) << 30
	card := widget.NewSummaryCard()
	card.SetMetrics(widget.SummaryMetrics{CPU: true, GPU: true, Memory: true, Network: true, Disk: true})

	if card.Apply(nil) {
		t.Fatal("Apply(nil) = true, want false")
	}

	snap := &collector.Snapshot{
		CPU: collector.CPUMetrics{
			TotalPercent:     42.4,
			LogicalCoreCount: 8,
		},
		GPU: collector.GPUMetrics{
			Adapters: [collector.MaxGPUs]collector.GPUAdapterMetrics{
				{
					ID:             "gpu0",
					Name:           "RTX 4070",
					UtilPercent:    38.2,
					VRAMUsedBytes:  4 * gb,
					VRAMTotalBytes: 12 * gb,
					IsDiscrete:     true,
					Valid:          true,
				},
			},
			Count:       1,
			ActiveIndex: 0,
			Available:   true,
		},
		Memory: collector.MemoryMetrics{
			UsedBytes:   14 * gb,
			TotalBytes:  32 * gb,
			UsedPercent: 43.75,
		},
		Disk: collector.DiskMetrics{
			UsedBytes:   352 * gb,
			TotalBytes:  500 * gb,
			UsedPercent: 70.4,
		},
		Network: collector.NetworkMetrics{
			DownloadBytesPerSec: 999 * 1024,
			UploadBytesPerSec:   12.4 * 1024 * 1024,
		},
	}

	if !card.Apply(snap) {
		t.Fatal("first Apply(snap) = false, want true")
	}
	if card.CPUPercentText() != "42%" || card.CPUMetaText() != "8C" {
		t.Errorf("CPU = (%q, %q), want (42%%, 8C)", card.CPUPercentText(), card.CPUMetaText())
	}
	if !card.GPUAvailable() || card.GPUPercentText() != "38%" || card.GPUMetaText() != "VRAM 33%" || card.GPUVRAMBadgeText() != "VRAM 33%" {
		t.Errorf("GPU = (avail=%v pct=%q meta=%q badge=%q), want (true, 38%%, VRAM 33%%, VRAM 33%%)",
			card.GPUAvailable(), card.GPUPercentText(), card.GPUMetaText(), card.GPUVRAMBadgeText())
	}
	if card.MemoryPercentText() != "44%" || card.MemoryMetaText() != "14/32G" {
		t.Errorf("Memory = (%q, %q), want (44%%, 14/32G)", card.MemoryPercentText(), card.MemoryMetaText())
	}
	if card.DiskPercentText() != "70%" || card.DiskMetaText() != "148G free" {
		t.Errorf("Disk = (%q, %q), want (70%%, 148G free)", card.DiskPercentText(), card.DiskMetaText())
	}
	if card.NetDownText() != "↓ 999K/s" || card.NetUpText() != "↑ 12.4M/s" {
		t.Errorf("Network = (%q, %q), want (↓ 999K/s, ↑ 12.4M/s)", card.NetDownText(), card.NetUpText())
	}

	// Steady-state identical Apply must return false.
	if card.Apply(snap) {
		t.Fatal("steady-state Apply(snap) = true, want false")
	}

	// Disabled metric change must return false.
	card.SetMetrics(widget.SummaryMetrics{CPU: true, GPU: true, Memory: true, Network: true, Disk: false})
	snap.Disk.UsedPercent = 91
	snap.Disk.UsedBytes = 455 * gb
	if card.Apply(snap) {
		t.Fatal("changing disabled Disk metric returned true, want false")
	}

	// Switching to ZH updates core unit, VRAM label, and disk free suffix immediately.
	if !card.SetCatalog(i18n.ZH) {
		t.Fatal("SetCatalog(ZH) = false, want true")
	}
	if card.CPUMetaText() != "8核" || card.GPUMetaText() != "显存 33%" || card.GPUVRAMBadgeText() != "显存 33%" || card.DiskMetaText() != "45G 余" {
		t.Errorf("ZH localized meta = (cpu=%q gpu=%q badge=%q disk=%q)",
			card.CPUMetaText(), card.GPUMetaText(), card.GPUVRAMBadgeText(), card.DiskMetaText())
	}

	// Switching NetUnit to Bits reformats network rates cleanly.
	if !card.SetNetUnit(model.NetUnitBits) {
		t.Fatal("SetNetUnit(Bits) = false, want true")
	}
	if card.NetDownText() != "↓ 8.2Mbps" || card.NetUpText() != "↑ 104Mbps" {
		t.Errorf("Bits network rates = (%q, %q), want (↓ 8.2Mbps, ↑ 104Mbps)", card.NetDownText(), card.NetUpText())
	}

	// Unified GPU (VRAMTotalBytes == 0, VRAMUsedBytes > 0) clears badge and shows compact GB.
	snap.GPU.Adapters[0].VRAMTotalBytes = 0
	snap.GPU.Adapters[0].VRAMUsedBytes = 4*gb + 200*(1<<20)
	if !card.Apply(snap) {
		t.Fatal("Apply(unified GPU) = false, want true")
	}
	if card.GPUVRAMBadgeText() != "" || card.GPUMetaText() != "4.2G" {
		t.Errorf("unified GPU = (badge=%q meta=%q), want (\"\", \"4.2G\")", card.GPUVRAMBadgeText(), card.GPUMetaText())
	}

	// Unavailable GPU shows "—" and clears VRAM badge.
	snap.GPU = collector.GPUMetrics{}
	if !card.Apply(snap) {
		t.Fatal("Apply(unavailable GPU) = false, want true")
	}
	if card.GPUAvailable() || card.GPUPercentText() != "—" || card.GPUMetaText() != "—" || card.GPUVRAMBadgeText() != "" {
		t.Errorf("unavailable GPU = (avail=%v pct=%q meta=%q badge=%q)",
			card.GPUAvailable(), card.GPUPercentText(), card.GPUMetaText(), card.GPUVRAMBadgeText())
	}

	// NaN / Inf inputs are sanitized safely without panicking.
	edgeSnap := &collector.Snapshot{
		CPU:     collector.CPUMetrics{TotalPercent: float32(math.NaN())},
		Memory:  collector.MemoryMetrics{UsedPercent: float32(math.Inf(1))},
		Network: collector.NetworkMetrics{DownloadBytesPerSec: math.NaN(), UploadBytesPerSec: math.Inf(1)},
	}
	_ = card.Apply(edgeSnap)
	if card.CPUPercentText() != "0%" || card.MemoryPercentText() != "100%" {
		t.Errorf("edge sanitized = (cpu=%q mem=%q), want (0%%, 100%%)", card.CPUPercentText(), card.MemoryPercentText())
	}
}

func TestSummaryCard_HeadlessStrictLayoutMatrix(t *testing.T) {
	t.Parallel()

	metricSets := []struct {
		name    string
		metrics widget.SummaryMetrics
	}{
		{name: "CPUOnly", metrics: widget.SummaryMetrics{CPU: true}},
		{name: "GPUOnly", metrics: widget.SummaryMetrics{GPU: true}},
		{name: "Default4", metrics: widget.SummaryMetrics{CPU: true, GPU: true, Memory: true, Network: true}},
		{name: "All5", metrics: widget.SummaryMetrics{CPU: true, GPU: true, Memory: true, Network: true, Disk: true}},
	}

	layouts := model.AllWidgetLayouts()
	catalogs := []*i18n.Catalog{i18n.EN, i18n.ZH}
	units := []model.NetUnit{model.NetUnitBytes, model.NetUnitBits}

	for _, layout := range layouts {
		for _, cat := range catalogs {
			for _, ms := range metricSets {
				for _, unit := range units {
					name := layout.String() + "/" + cat.Code + "/" + ms.name + "/" + unit.String()
					t.Run(name, func(t *testing.T) {
						t.Parallel()
						card := widget.NewSummaryCard()
						card.SetLayout(layout)
						card.SetCatalog(cat)
						card.SetMetrics(ms.metrics)
						card.SetNetUnit(unit)
						card.Apply(worstCaseSnapshot())

						// Check both standard and ReferenceText strict layout.
						openHeadlessSummary(t, card, headless.Options{Strict: true})
						openHeadlessSummary(t, card, headless.Options{Strict: true, ReferenceText: true})
					})
				}
			}
		}
	}

	// Verify light mode, locked mode, opaque fallback (both EN & ZH), and unified GPU Bar mode.
	t.Run("LightLockedOpaqueFallbackENAndZH", func(t *testing.T) {
		t.Parallel()
		for _, cat := range catalogs {
			for _, layout := range layouts {
				card := widget.NewSummaryCard()
				card.SetLayout(layout)
				card.SetCatalog(cat)
				card.SetDark(false)
				card.SetLocked(true)
				card.SetPreferOpaqueFill(true)
				card.SetMetrics(widget.SummaryMetrics{CPU: true, GPU: true, Memory: true, Network: true, Disk: true})
				card.Apply(worstCaseSnapshot())
				openHeadlessSummary(t, card, headless.Options{Strict: true})
				openHeadlessSummary(t, card, headless.Options{Strict: true, ReferenceText: true})
			}
		}
	})

	t.Run("UnifiedGPUBarModeDisplaysActiveMemory", func(t *testing.T) {
		t.Parallel()
		const gb = uint64(1) << 30
		snap := worstCaseSnapshot()
		snap.GPU.Adapters[0].VRAMTotalBytes = 0
		snap.GPU.Adapters[0].VRAMUsedBytes = 4*gb + 200*(1<<20)

		for _, cat := range catalogs {
			card := widget.NewSummaryCard()
			card.SetLayout(model.WidgetLayoutBar)
			card.SetCatalog(cat)
			card.SetMetrics(widget.SummaryMetrics{CPU: true, GPU: true, Memory: true, Network: true, Disk: true})
			card.Apply(snap)

			if card.GPUVRAMBadgeText() != "" || card.GPUMetaText() != "4.2G" {
				t.Fatalf("unified GPU state = (badge=%q meta=%q), want (\"\", \"4.2G\")", card.GPUVRAMBadgeText(), card.GPUMetaText())
			}

			// Updating only unified memory usage in Bar mode must mark card dirty.
			snapCopy := *snap
			snapCopy.GPU.Adapters[0].VRAMUsedBytes = 6*gb + 400*(1<<20)
			if !card.Apply(&snapCopy) {
				t.Fatal("unified GPU memory update in Bar mode returned changed=false, want true")
			}

			session := openHeadlessSummary(t, card, headless.Options{Strict: true})
			if err := session.Expect("text", "6.4G"); err != nil {
				t.Fatalf("Bar mode missing unified GPU memory text (%s): %v", cat.Code, err)
			}
			openHeadlessSummary(t, card, headless.Options{Strict: true, ReferenceText: true})
		}
	})

	t.Run("LockedUnlockedStableDimensionsAndSheenMatrix", func(t *testing.T) {
		t.Parallel()

		all := widget.SummaryMetrics{CPU: true, GPU: true, Memory: true, Network: true, Disk: true}
		for _, layout := range layouts {
			for _, dark := range []bool{true, false} {
				for _, opaque := range []bool{false, true} {
					for _, cat := range catalogs {
						card := widget.NewSummaryCard()
						card.SetLayout(layout)
						card.SetDark(dark)
						card.SetPreferOpaqueFill(opaque)
						card.SetCatalog(cat)
						card.SetMetrics(all)
						card.Apply(worstCaseSnapshot())

						card.SetLocked(false)
						uw, uh := card.Dimensions()
						openHeadlessSummary(t, card, headless.Options{Strict: true})
						openHeadlessSummary(t, card, headless.Options{Strict: true, ReferenceText: true})

						card.SetLocked(true)
						lw, lh := card.Dimensions()
						if uw != lw || uh != lh {
							t.Fatalf("layout=%v dimensions shifted on lock toggle: unlocked=%dx%d locked=%dx%d",
								layout, uw, uh, lw, lh)
						}
						openHeadlessSummary(t, card, headless.Options{Strict: true})
						openHeadlessSummary(t, card, headless.Options{Strict: true, ReferenceText: true})
					}
				}
			}
		}
	})
}
