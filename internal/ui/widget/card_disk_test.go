package widget_test

import (
	"math"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"murmur/internal/collector"
	"murmur/internal/config"
	"murmur/internal/model"
	"murmur/internal/ui/widget"
)

func TestDiskCard_ApplyAndFormatting(t *testing.T) {
	t.Parallel()

	card := widget.NewDiskCard()
	if card.ID() != model.WidgetDisk {
		t.Fatalf("ID() = %q, want %q", card.ID(), model.WidgetDisk)
	}
	if card.Title() != "MurmurWidget_Disk" {
		t.Fatalf("Title() = %q, want %q", card.Title(), "MurmurWidget_Disk")
	}
	if card.Apply(nil, widget.HistoryViews{}) {
		t.Error("Apply(nil) = true, want false")
	}

	const gb = uint64(1) << 30
	snap := &collector.Snapshot{
		Disk: collector.DiskMetrics{
			UsedBytes:        370 * gb,
			TotalBytes:       500 * gb,
			FreeBytes:        130 * gb,
			UsedPercent:      74.0,
			ReadBytesPerSec:  45.2 * 1024 * 1024,
			WriteBytesPerSec: 12.8 * 1024 * 1024,
		},
	}

	if !card.Apply(snap, widget.HistoryViews{}) {
		t.Fatal("first Apply should report changed = true")
	}
	if card.PercentText() != "74%" {
		t.Errorf("PercentText() = %q, want %q", card.PercentText(), "74%")
	}
	if card.RatioText() != "370.0 / 500.0 GB" {
		t.Errorf("RatioText() = %q, want %q", card.RatioText(), "370.0 / 500.0 GB")
	}
	if card.ReadText() != "R 45.2 MB/s" {
		t.Errorf("ReadText() = %q, want %q", card.ReadText(), "R 45.2 MB/s")
	}
	if card.WriteText() != "W 12.8 MB/s" {
		t.Errorf("WriteText() = %q, want %q", card.WriteText(), "W 12.8 MB/s")
	}
	if math.Abs(float64(card.UsedFraction()-0.74)) > 1e-4 {
		t.Errorf("UsedFraction() = %v, want ~0.74", card.UsedFraction())
	}

	// Steady-state identical Apply must report unchanged.
	if card.Apply(snap, widget.HistoryViews{}) {
		t.Error("identical steady-state Apply should report changed = false")
	}

	// Non-finite and out-of-range sanitization.
	edgeSnap := &collector.Snapshot{
		Disk: collector.DiskMetrics{
			UsedBytes:        900 * gb,
			TotalBytes:       1000 * gb,
			UsedPercent:      120.0,
			ReadBytesPerSec:  math.NaN(),
			WriteBytesPerSec: -500,
		},
	}
	if !card.Apply(edgeSnap, widget.HistoryViews{}) {
		t.Fatal("Apply with updated disk metrics should report changed = true")
	}
	if card.PercentText() != "100%" {
		t.Errorf("PercentText() = %q, want %q", card.PercentText(), "100%")
	}
	if card.ReadText() != "R 0 B/s" || card.WriteText() != "W 0 B/s" {
		t.Errorf("sanitized I/O rates = (%q, %q), want R/W 0 B/s", card.ReadText(), card.WriteText())
	}
}

func TestDiskCard_HeadlessLayoutAndLockToggle(t *testing.T) {
	t.Parallel()

	const gb = uint64(1) << 30
	card := widget.NewDiskCard()
	card.Apply(&collector.Snapshot{
		Disk: collector.DiskMetrics{
			UsedBytes:        880 * gb,
			TotalBytes:       1000 * gb,
			UsedPercent:      88.0,
			ReadBytesPerSec:  512.4 * 1024 * 1024,
			WriteBytesPerSec: 256.8 * 1024 * 1024,
		},
	}, widget.HistoryViews{})

	session := openCardHeadless(t, card.WindowConfig(config.WidgetPlacement{Enabled: true}), card.PageConfig())
	assertLayoutCleanAndNamed(t, session)

	for _, want := range []string{"Disk", "88%", "880.0 / 1000.0 GB", "R 512.4 MB/s", "W 256.8 MB/s"} {
		if !session.HasText(want) {
			t.Errorf("Disk card missing text %q; got %v", want, session.Texts())
		}
	}
	if session.HasText("Used") {
		t.Errorf("Disk card unexpectedly rendered redundant 'Used' label; got %v", session.Texts())
	}

	diskBar, ok := session.AccessByRole(gfx.RoleProgressBar, "Disk capacity")
	if !ok {
		t.Fatal("missing Disk capacity RoleProgressBar in accessibility tree")
	}
	if !diskBar.Range.Set || math.Abs(diskBar.Range.Now-88.0) > 0.5 {
		t.Errorf("Disk capacity progress range = %+v, want ~88.0", diskBar.Range)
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

func TestDiskCard_PrimaryMountDisplay(t *testing.T) {
	t.Parallel()

	const gb = uint64(1) << 30
	card := widget.NewDiskCard()
	card.Apply(&collector.Snapshot{
		Disk: collector.DiskMetrics{
			PrimaryMount:     "/Volumes/Work",
			UsedBytes:        400 * gb,
			TotalBytes:       1000 * gb,
			UsedPercent:      40.0,
			ReadBytesPerSec:  10 * 1024 * 1024,
			WriteBytesPerSec: 5 * 1024 * 1024,
		},
	}, widget.HistoryViews{})

	if card.MountText() != "/Volumes/Work" {
		t.Fatalf("MountText() = %q, want /Volumes/Work", card.MountText())
	}
	session := openCardHeadless(t, card.WindowConfig(config.WidgetPlacement{Enabled: true}), card.PageConfig())
	assertLayoutCleanAndNamed(t, session)
	if !session.HasText("/Volumes/Work") {
		t.Errorf("Disk card missing primary mount text; got %v", session.Texts())
	}
}
