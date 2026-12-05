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
	if card.NameText() != "NVIDIA GeForce RTX 4070 Ti Super" {
		t.Errorf("NameText() = %q, want adapter name", card.NameText())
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
	if !session.HasText(i18n.EN.MetricGPU) || !session.HasText("62%") || !session.HasText("5.0 / 16.0 GB") {
		t.Errorf("EN GPUCard missing expected texts; got %v", session.Texts())
	}

	// Switch to ZH and unified memory adapter.
	if !card.SetCatalog(i18n.ZH) {
		t.Error("SetCatalog(ZH) = false, want true")
	}
	unified := &collector.Snapshot{
		GPU: collector.GPUMetrics{
			Adapters: [collector.MaxGPUs]collector.GPUAdapterMetrics{
				{
					ID:            "0x100000691",
					Name:          "Apple M5 Pro",
					UtilPercent:   19,
					VRAMUsedBytes: 768 * (1 << 20),
					Valid:         true,
				},
			},
			Count:       1,
			ActiveIndex: 0,
			Available:   true,
		},
	}
	card.Apply(unified, widget.HistoryViews{GPU: rb})
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame(ZH): %v", err)
	}
	assertLayoutCleanAndNamed(t, session)
	if !session.HasText(i18n.ZH.MetricGPU) || !session.HasText("19%") || !session.HasText("768.0 MB") {
		t.Errorf("ZH GPUCard missing expected texts; got %v", session.Texts())
	}

	// Unavailable GPU state in ZH.
	card.Apply(&collector.Snapshot{}, widget.HistoryViews{})
	if card.NameText() != i18n.ZH.GPUUnavailable || card.PercentText() != "—" {
		t.Errorf("unavailable ZH GPUCard = (%q, %q), want (%q, —)", card.NameText(), card.PercentText(), i18n.ZH.GPUUnavailable)
	}
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame(unavailable ZH): %v", err)
	}
	assertLayoutCleanAndNamed(t, session)
}
