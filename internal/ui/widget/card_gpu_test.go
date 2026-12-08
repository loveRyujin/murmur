package widget_test

import (
	"testing"

	"murmur/internal/collector"
	"murmur/internal/config"
	"murmur/internal/i18n"
	"murmur/internal/model"
	"murmur/internal/ui/widget"
)

func TestGPUCard_IdentityApplyAndHeadlessSnapshot(t *testing.T) {
	t.Parallel()

	card := widget.NewGPUCard()
	if card.ID() != model.WidgetGPU {
		t.Fatalf("ID() = %q, want %q", card.ID(), model.WidgetGPU)
	}
	if card.Title() != widget.TitleGPU {
		t.Fatalf("Title() = %q, want %q", card.Title(), widget.TitleGPU)
	}
	if card.PercentText() != "—" || card.NameText() != i18n.EN.GPUUnavailable {
		t.Fatalf("initial GPUCard = (%q, %q), want (—, %q)", card.PercentText(), card.NameText(), i18n.EN.GPUUnavailable)
	}

	const gib = uint64(1) << 30
	rb := collector.NewRingBuffer()
	for i := range collector.HistoryPoints {
		rb.Push(float32(20 + i%50))
	}
	snap := &collector.Snapshot{
		GPU: collector.GPUMetrics{
			Adapters: [collector.MaxGPUs]collector.GPUAdapterMetrics{
				{
					ID:             "0x0000000000012345",
					Name:           "NVIDIA GeForce RTX 4070 Ti Super",
					UtilPercent:    62.4,
					VRAMUsedBytes:  5 * gib,
					VRAMTotalBytes: 16 * gib,
					CoreCount:      9728,
					IsDiscrete:     true,
					Valid:          true,
				},
			},
			Count:       1,
			ActiveIndex: 0,
			Available:   true,
		},
	}

	if !card.Apply(snap, widget.HistoryViews{GPU: rb}) {
		t.Fatal("first Apply() = false, want true")
	}
	if card.PercentText() != "62%" {
		t.Errorf("PercentText() = %q, want 62%%", card.PercentText())
	}
	if card.CoresText() != "9728C" {
		t.Errorf("CoresText() = %q, want 9728C", card.CoresText())
	}
	if card.NameText() != "NVIDIA GeForce RTX 4070 Ti Super" {
		t.Errorf("NameText() = %q, want adapter name", card.NameText())
	}
	if card.VRAMBadgeText() != "VRAM 31%" {
		t.Errorf("VRAMBadgeText() = %q, want VRAM 31%%", card.VRAMBadgeText())
	}
	if card.VRAMText() != "5.0 / 16.0 GB" {
		t.Errorf("VRAMText() = %q, want 5.0 / 16.0 GB", card.VRAMText())
	}
	if card.Apply(snap, widget.HistoryViews{GPU: rb}) {
		t.Error("unchanged second Apply() = true, want false")
	}

	session := openCardHeadless(t, card.WindowConfig(config.WidgetPlacement{Enabled: true}), card.PageConfig())
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame(EN): %v", err)
	}
	assertLayoutCleanAndNamed(t, session)
	if !session.HasText(i18n.EN.MetricGPU) || !session.HasText("9728C") || !session.HasText("62%") || !session.HasText("VRAM 31%") || !session.HasText("5.0 / 16.0 GB") {
		t.Errorf("EN GPUCard missing expected texts; got %v", session.Texts())
	}

	// Switch to ZH with dedicated VRAM adapter first.
	if !card.SetCatalog(i18n.ZH) {
		t.Error("SetCatalog(ZH) = false, want true")
	}
	if card.CoresText() != "9728核" || card.VRAMBadgeText() != "显存 31%" {
		t.Errorf("ZH dedicated GPUCard = (cores=%q, badge=%q), want (9728核, 显存 31%%)", card.CoresText(), card.VRAMBadgeText())
	}
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame(ZH dedicated): %v", err)
	}
	assertLayoutCleanAndNamed(t, session)
	if !session.HasText(i18n.ZH.MetricGPU) || !session.HasText("9728核") || !session.HasText("显存 31%") {
		t.Errorf("ZH dedicated GPUCard missing expected texts; got %v", session.Texts())
	}

	// Unified memory adapter in ZH and EN.
	unified := &collector.Snapshot{
		GPU: collector.GPUMetrics{
			Adapters: [collector.MaxGPUs]collector.GPUAdapterMetrics{
				{
					ID:            "0x100000691",
					Name:          "Apple M5 Pro",
					UtilPercent:   19,
					VRAMUsedBytes: 768 * (1 << 20),
					CoreCount:     20,
					Valid:         true,
				},
			},
			Count:       1,
			ActiveIndex: 0,
			Available:   true,
		},
	}
	card.Apply(unified, widget.HistoryViews{GPU: rb})
	if card.CoresText() != "20核" || card.VRAMBadgeText() != "" || card.VRAMText() != "768.0 MB 统一" {
		t.Errorf("ZH unified GPUCard = (cores=%q, badge=%q, vram=%q), want (20核, \"\", 768.0 MB 统一)",
			card.CoresText(), card.VRAMBadgeText(), card.VRAMText())
	}
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame(ZH unified): %v", err)
	}
	assertLayoutCleanAndNamed(t, session)
	if !session.HasText(i18n.ZH.MetricGPU) || !session.HasText("20核") || !session.HasText("19%") || !session.HasText("768.0 MB 统一") {
		t.Errorf("ZH unified GPUCard missing expected texts; got %v", session.Texts())
	}

	card.SetCatalog(i18n.EN)
	if card.CoresText() != "20C" || card.VRAMText() != "768.0 MB Unified" {
		t.Errorf("EN unified GPUCard = (cores=%q, vram=%q), want (20C, 768.0 MB Unified)", card.CoresText(), card.VRAMText())
	}
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame(EN unified): %v", err)
	}
	assertLayoutCleanAndNamed(t, session)

	// Unavailable GPU state in ZH.
	card.SetCatalog(i18n.ZH)
	card.Apply(&collector.Snapshot{}, widget.HistoryViews{})
	if card.NameText() != i18n.ZH.GPUUnavailable || card.PercentText() != "—" || card.CoresText() != "" || card.VRAMBadgeText() != "" {
		t.Errorf("unavailable ZH GPUCard = (%q, %q, cores=%q, badge=%q)", card.NameText(), card.PercentText(), card.CoresText(), card.VRAMBadgeText())
	}
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame(unavailable ZH): %v", err)
	}
	assertLayoutCleanAndNamed(t, session)
}

func TestGPUCard_SteadyStateZeroAllocs(t *testing.T) {
	const gib = uint64(1) << 30
	rb := collector.NewRingBuffer()
	rb.Push(42)

	for _, tc := range []struct {
		name string
		cat  *i18n.Catalog
		snap collector.Snapshot
	}{
		{
			name: "EN_Dedicated",
			cat:  i18n.EN,
			snap: collector.Snapshot{
				GPU: collector.GPUMetrics{
					Adapters: [collector.MaxGPUs]collector.GPUAdapterMetrics{
						{ID: "0x1", Name: "RTX 4070", UtilPercent: 42, VRAMUsedBytes: 5 * gib, VRAMTotalBytes: 16 * gib, CoreCount: 5888, IsDiscrete: true, Valid: true},
					},
					Count:     1,
					Available: true,
				},
			},
		},
		{
			name: "ZH_Unified",
			cat:  i18n.ZH,
			snap: collector.Snapshot{
				GPU: collector.GPUMetrics{
					Adapters: [collector.MaxGPUs]collector.GPUAdapterMetrics{
						{ID: "0x2", Name: "Apple M5 Pro", UtilPercent: 18, VRAMUsedBytes: 2 * gib, CoreCount: 20, Valid: true},
					},
					Count:     1,
					Available: true,
				},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			card := widget.NewGPUCard()
			card.SetCatalog(tc.cat)
			views := widget.HistoryViews{GPU: rb}
			card.Apply(&tc.snap, views)

			allocs := testing.AllocsPerRun(500, func() {
				if card.Apply(&tc.snap, views) {
					t.Fatal("unchanged GPUCard.Apply returned true")
				}
			})
			if allocs != 0 {
				t.Fatalf("%s GPUCard.Apply steady-state allocs = %.2f, want 0", tc.name, allocs)
			}
		})
	}
}
