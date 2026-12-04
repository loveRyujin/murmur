package widget_test

import (
	"math"
	"testing"

	"github.com/vivaui/viva/app"

	"murmur/internal/collector"
	"murmur/internal/config"
	"murmur/internal/model"
	"murmur/internal/ui/widget"
)

func TestMemoryCard_ApplyAndFormatting(t *testing.T) {
	t.Parallel()

	card := widget.NewMemoryCard()
	if card.ID() != model.WidgetMemory {
		t.Fatalf("ID() = %q, want %q", card.ID(), model.WidgetMemory)
	}
	if card.Title() != "MurmurWidget_Memory" {
		t.Fatalf("Title() = %q, want %q", card.Title(), "MurmurWidget_Memory")
	}
	if card.Apply(nil, widget.HistoryViews{}) {
		t.Error("Apply(nil) = true, want false")
	}

	const gb = uint64(1) << 30
	snap := &collector.Snapshot{
		Memory: collector.MemoryMetrics{
			UsedBytes:   14*gb + gb/5,
			TotalBytes:  32 * gb,
			UsedPercent: 44.4,
			SwapPercent: 18.6,
		},
	}

	if !card.Apply(snap, widget.HistoryViews{}) {
		t.Fatal("first Apply should report changed = true")
	}
	if card.PercentText() != "44%" {
		t.Errorf("PercentText() = %q, want %q", card.PercentText(), "44%")
	}
	if card.RatioText() != "14.2 / 32.0 GB" {
		t.Errorf("RatioText() = %q, want %q", card.RatioText(), "14.2 / 32.0 GB")
	}
	if card.SwapText() != "19%" {
		t.Errorf("SwapText() = %q, want %q", card.SwapText(), "19%")
	}
	if math.Abs(float64(card.UsedFraction()-0.444)) > 1e-4 {
		t.Errorf("UsedFraction() = %v, want ~0.444", card.UsedFraction())
	}

	// Steady-state identical Apply must report unchanged.
	if card.Apply(snap, widget.HistoryViews{}) {
		t.Error("identical Apply should report changed = false")
	}

	// Critical threshold & NaN clamping.
	critSnap := &collector.Snapshot{
		Memory: collector.MemoryMetrics{
			UsedBytes:   30 * gb,
			TotalBytes:  32 * gb,
			UsedPercent: 93.8,
			SwapPercent: float32(math.NaN()),
		},
	}
	if !card.Apply(critSnap, widget.HistoryViews{}) {
		t.Fatal("Apply with updated memory values should report changed = true")
	}
	if card.PercentText() != "94%" {
		t.Errorf("PercentText() = %q, want %q", card.PercentText(), "94%")
	}
	if card.SwapText() != "0%" {
		t.Errorf("SwapText() on NaN = %q, want %q", card.SwapText(), "0%")
	}
}

func TestMemoryCard_HeadlessLayoutAndLockToggle(t *testing.T) {
	t.Parallel()

	const gb = uint64(1) << 30
	card := widget.NewMemoryCard()
	card.Apply(&collector.Snapshot{
		Memory: collector.MemoryMetrics{
			UsedBytes:   24*gb + gb/2,
			TotalBytes:  32 * gb,
			UsedPercent: 76.6,
			SwapPercent: 88.2,
		},
	}, widget.HistoryViews{})

	session := openCardHeadless(t, card.WindowConfig(config.WidgetPlacement{Enabled: true}), card.PageConfig())
	assertLayoutCleanAndNamed(t, session)

	for _, want := range []string{"Memory", "77%", "24.5 / 32.0 GB", "Swap", "88%"} {
		if !session.HasText(want) {
			t.Errorf("Memory card missing text %q; got %v", want, session.Texts())
		}
	}
	if session.HasText("Used") {
		t.Errorf("Memory card unexpectedly rendered redundant 'Used' label; got %v", session.Texts())
	}

	if got := session.PressAt(24, 16); got != app.PressMove {
		t.Errorf("unlocked PressAt(24, 16) = %v, want app.PressMove", got)
	}

	card.SetLocked(true)
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame() after lock: %v", err)
	}
	if got := session.PressAt(24, 16); got == app.PressMove {
		t.Errorf("locked PressAt(24, 16) = %v, want non-PressMove", got)
	}
	assertLayoutCleanAndNamed(t, session)
}
