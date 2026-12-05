package widget_test

import (
	"math"
	"net/netip"
	"testing"

	"github.com/vivaui/viva/app"

	"murmur/internal/collector"
	"murmur/internal/config"
	"murmur/internal/model"
	"murmur/internal/ui/widget"
)

func TestNetworkCard_ApplyDualCurveAndOffline(t *testing.T) {
	t.Parallel()

	card := widget.NewNetworkCard()
	if card.ID() != model.WidgetNetwork {
		t.Fatalf("ID() = %q, want %q", card.ID(), model.WidgetNetwork)
	}
	if card.Title() != "MurmurWidget_Network" {
		t.Fatalf("Title() = %q, want %q", card.Title(), "MurmurWidget_Network")
	}
	if card.Apply(nil, widget.HistoryViews{}) {
		t.Error("Apply(nil, empty) = true, want false")
	}

	downRB := collector.NewRingBuffer()
	downRB.Push(12.4)
	upRB := collector.NewRingBuffer()
	upRB.Push(1.8)

	snap := &collector.Snapshot{
		Network: collector.NetworkMetrics{
			UploadBytesPerSec:   1.8 * 1024 * 1024,
			DownloadBytesPerSec: 12.4 * 1024 * 1024,
			LocalIP:             netip.MustParseAddr("192.168.1.42"),
		},
	}

	// Download-only binding syncs version directly to downRB.Version().
	if !card.Apply(snap, widget.HistoryViews{Download: downRB}) {
		t.Fatal("first Apply should report changed = true")
	}
	if card.UploadText() != "↑ 1.8 MB/s" {
		t.Errorf("UploadText() = %q, want %q", card.UploadText(), "↑ 1.8 MB/s")
	}
	if card.DownloadText() != "↓ 12.4 MB/s" {
		t.Errorf("DownloadText() = %q, want %q", card.DownloadText(), "↓ 12.4 MB/s")
	}
	if card.IPText() != "192.168.1.42" || !card.Online() {
		t.Errorf("IPText()=%q Online()=%v, want 192.168.1.42 / true", card.IPText(), card.Online())
	}
	if card.SeriesCount() != 1 {
		t.Errorf("SeriesCount() = %d, want 1", card.SeriesCount())
	}
	if card.ChartVersion() != downRB.Version() {
		t.Errorf("ChartVersion() = %d, want %d", card.ChartVersion(), downRB.Version())
	}

	// Steady-state identical Apply must report unchanged.
	if card.Apply(snap, widget.HistoryViews{Download: downRB}) {
		t.Error("identical steady-state Apply should report changed = false")
	}

	// Swapping Download RingBuffer instance with identical Version() must bump ChartVersion().
	prevVer := card.ChartVersion()
	downRB2 := collector.NewRingBuffer()
	downRB2.Push(20.0)
	if !card.Apply(snap, widget.HistoryViews{Download: downRB2}) {
		t.Error("swapping Download RingBuffer should report changed = true")
	}
	if card.ChartVersion() == prevVer {
		t.Errorf("ChartVersion() stayed %d across RingBuffer swap", prevVer)
	}

	// Attaching Upload buffer switches to 2-series dual curve and advances version.
	prevVer = card.ChartVersion()
	if !card.Apply(snap, widget.HistoryViews{Download: downRB2, Upload: upRB}) {
		t.Error("attaching Upload buffer should report changed = true")
	}
	if card.SeriesCount() != 2 {
		t.Errorf("SeriesCount() = %d, want 2", card.SeriesCount())
	}
	if card.ChartVersion() == prevVer {
		t.Error("ChartVersion() did not advance when Upload buffer attached")
	}

	// Pushing Upload buffer alone advances ChartVersion().
	prevVer = card.ChartVersion()
	upRB.Push(3.2)
	if !card.Apply(snap, widget.HistoryViews{Download: downRB2, Upload: upRB}) {
		t.Error("Apply after Upload push should report changed = true")
	}
	if card.ChartVersion() == prevVer {
		t.Error("ChartVersion() did not advance after Upload push")
	}

	// Offline state and non-finite rate sanitization.
	offlineSnap := &collector.Snapshot{
		Network: collector.NetworkMetrics{
			UploadBytesPerSec:   math.NaN(),
			DownloadBytesPerSec: math.Inf(1),
		},
	}
	if !card.Apply(offlineSnap, widget.HistoryViews{}) {
		t.Fatal("offline Apply should report changed = true")
	}
	if card.IPText() != "Offline" || card.Online() {
		t.Errorf("offline IPText()=%q Online()=%v, want Offline / false", card.IPText(), card.Online())
	}
	if card.UploadText() != "↑ 0 B/s" || card.DownloadText() != "↓ 0 B/s" {
		t.Errorf("sanitized rates = (%q, %q), want 0 B/s", card.UploadText(), card.DownloadText())
	}
}

func TestNetworkCard_HeadlessLayoutAndLockToggle(t *testing.T) {
	t.Parallel()

	card := widget.NewNetworkCard()
	downRB := collector.NewRingBuffer()
	upRB := collector.NewRingBuffer()
	for i := range 24 {
		downRB.Push(float32(100 + i*15))
		upRB.Push(float32(25 + i*4))
	}
	card.Apply(&collector.Snapshot{
		Network: collector.NetworkMetrics{
			UploadBytesPerSec:   980.5 * 1024 * 1024,
			DownloadBytesPerSec: 999.9 * 1024 * 1024,
			LocalIP:             netip.MustParseAddr("192.168.100.242"),
		},
	}, widget.HistoryViews{Download: downRB, Upload: upRB})

	session := openCardHeadless(t, card.WindowConfig(config.WidgetPlacement{Enabled: true}), card.PageConfig())
	assertLayoutCleanAndNamed(t, session)

	for _, want := range []string{"Network", "192.168.100.242", "↑ 980.5 MB/s", "↓ 999.9 MB/s"} {
		if !session.HasText(want) {
			t.Errorf("Network card missing text %q; got %v", want, session.Texts())
		}
	}

	if got := session.PressAt(20, 14); got != app.PressMove {
		t.Errorf("unlocked PressAt(20, 14) = %v, want app.PressMove", got)
	}

	card.SetLocked(true)
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame() after lock: %v", err)
	}
	if got := session.PressAt(20, 14); got == app.PressMove {
		t.Errorf("locked PressAt(20, 14) = %v, want non-PressMove", got)
	}
	assertLayoutCleanAndNamed(t, session)
}

func TestNetworkCard_SetNetUnitAndZeroAllocs(t *testing.T) {
	card := widget.NewNetworkCard()
	snap := &collector.Snapshot{
		Network: collector.NetworkMetrics{
			UploadBytesPerSec:   1_500_000,  // 12.0 Mbps
			DownloadBytesPerSec: 12_500_000, // 100.0 Mbps
			LocalIP:             netip.MustParseAddr("192.168.1.42"),
		},
	}

	card.Apply(snap, widget.HistoryViews{})
	if card.NetUnit() != model.NetUnitBytes {
		t.Fatalf("initial NetUnit() = %v, want NetUnitBytes", card.NetUnit())
	}

	if !card.SetNetUnit(model.NetUnitBits) {
		t.Fatal("SetNetUnit(NetUnitBits) returned false, want true")
	}
	if card.NetUnit() != model.NetUnitBits {
		t.Fatalf("NetUnit() = %v, want NetUnitBits", card.NetUnit())
	}
	if card.UploadText() != "↑ 12.0 Mbps" || card.DownloadText() != "↓ 100.0 Mbps" {
		t.Fatalf("bps rates = (%q, %q), want (↑ 12.0 Mbps, ↓ 100.0 Mbps)", card.UploadText(), card.DownloadText())
	}

	// Steady-state Apply in bps mode must be 0 allocs.
	allocs := testing.AllocsPerRun(500, func() {
		if card.Apply(snap, widget.HistoryViews{}) {
			t.Fatal("unchanged bps Apply reported changed=true")
		}
	})
	if allocs != 0 {
		t.Fatalf("steady-state bps NetworkCard.Apply allocs = %v, want 0", allocs)
	}

	// Invalid unit falls back to B/s.
	if !card.SetNetUnit(0) || card.NetUnit() != model.NetUnitBytes {
		t.Fatalf("SetNetUnit(0) = %v, want NetUnitBytes", card.NetUnit())
	}
}
