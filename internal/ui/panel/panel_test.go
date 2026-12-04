package panel

import (
	"math"
	"net/netip"
	"testing"
	"time"

	"github.com/vivaui/viva/app"

	"murmur/internal/collector"
	"murmur/internal/ui/theme"
)

func sampleSnapshot() collector.Snapshot {
	var snap collector.Snapshot
	snap.Uptime = 3*24*time.Hour + 4*time.Hour + 12*time.Minute
	snap.CPU.TotalPercent = 42.3
	snap.CPU.SetCores([]float32{18, 45, 72, 88, 30, 55, 64, 91})

	const gib = uint64(1) << 30
	snap.Memory = collector.MemoryMetrics{
		TotalBytes:     32 * gib,
		UsedBytes:      (142 * gib) / 10,
		AvailableBytes: (178 * gib) / 10,
		UsedPercent:    44.4,
		SwapPercent:    12.0,
	}

	snap.Network = collector.NetworkMetrics{
		UploadBytesPerSec:   1.5 * 1024 * 1024,
		DownloadBytesPerSec: 12.4 * 1024 * 1024,
		LocalIP:             netip.MustParseAddr("192.168.1.42"),
		InterfaceName:       "en0",
	}

	snap.Disk = collector.DiskMetrics{
		ReadBytesPerSec:  45.2 * 1024 * 1024,
		WriteBytesPerSec: 840 * 1024,
		TotalBytes:       512 * gib,
		UsedBytes:        384 * gib,
		FreeBytes:        128 * gib,
		UsedPercent:      75.0,
	}
	return snap
}

func TestNewAndVisibility(t *testing.T) {
	t.Parallel()

	p := New(Actions{})
	if p.Open() {
		t.Fatal("new panel Open() = true, want false")
	}
	if p.WidgetsLocked() {
		t.Fatal("new panel WidgetsLocked() = true, want false")
	}
	if p.uptimeText != "Up 0m" {
		t.Fatalf("initial uptimeText = %q, want %q", p.uptimeText, "Up 0m")
	}
	if p.netIPText != offlineLabel {
		t.Fatalf("initial netIPText = %q, want %q", p.netIPText, offlineLabel)
	}

	p.SetOpen(true)
	if !p.Open() {
		t.Fatal("after SetOpen(true), Open() = false")
	}
	p.SetWidgetsLocked(true)
	if !p.WidgetsLocked() {
		t.Fatal("after SetWidgetsLocked(true), WidgetsLocked() = false")
	}
}

func TestPanelApplyFormattingAndChartSync(t *testing.T) {
	t.Parallel()

	p := New(Actions{})
	rb := collector.NewRingBuffer()
	rb.Push(20)
	rb.Push(42.3)

	snap := sampleSnapshot()
	p.Apply(&snap, rb)

	if p.uptimeText != "Up 3d 04h 12m" {
		t.Errorf("uptimeText = %q, want %q", p.uptimeText, "Up 3d 04h 12m")
	}
	if p.cpuPercentText != "42%" {
		t.Errorf("cpuPercentText = %q, want %q", p.cpuPercentText, "42%")
	}
	if p.cpuColor != theme.LoadNormalColor {
		t.Errorf("cpuColor = %v, want %v", p.cpuColor, theme.LoadNormalColor)
	}
	if p.cpuCoresText != "8C" {
		t.Errorf("cpuCoresText = %q, want %q", p.cpuCoresText, "8C")
	}
	if p.coreCount != 8 {
		t.Errorf("coreCount = %d, want 8", p.coreCount)
	}
	if p.cpuChart.Chart.Version != rb.Version() {
		t.Errorf("chart Version = %d, want %d", p.cpuChart.Chart.Version, rb.Version())
	}
	if len(p.cpuChart.Chart.Values) != 1 || len(p.cpuChart.Chart.Values[0]) != collector.HistoryPoints {
		t.Fatalf("unexpected chart Values shape: %d series", len(p.cpuChart.Chart.Values))
	}
	if p.memRatioText != "14.2 / 32.0 GB" {
		t.Errorf("memRatioText = %q, want %q", p.memRatioText, "14.2 / 32.0 GB")
	}
	if p.swapPercentText != "Swap 12%" {
		t.Errorf("swapPercentText = %q, want %q", p.swapPercentText, "Swap 12%")
	}
	if p.netUpText != "↑ 1.5 MB/s" {
		t.Errorf("netUpText = %q, want %q", p.netUpText, "↑ 1.5 MB/s")
	}
	if p.netDownText != "↓ 12.4 MB/s" {
		t.Errorf("netDownText = %q, want %q", p.netDownText, "↓ 12.4 MB/s")
	}
	if p.netIPText != "192.168.1.42" {
		t.Errorf("netIPText = %q, want %q", p.netIPText, "192.168.1.42")
	}
	if p.netIfaceText != "en0" {
		t.Errorf("netIfaceText = %q, want %q", p.netIfaceText, "en0")
	}
	if p.diskPercentText != "75%" {
		t.Errorf("diskPercentText = %q, want %q", p.diskPercentText, "75%")
	}
	if p.diskLevel != theme.LoadWarning {
		t.Errorf("diskLevel = %v, want %v", p.diskLevel, theme.LoadWarning)
	}
	if p.diskCapText != "128.0 / 512.0 GB" {
		t.Errorf("diskCapText = %q, want %q", p.diskCapText, "128.0 / 512.0 GB")
	}
	if p.diskReadText != "R 45.2 MB/s" {
		t.Errorf("diskReadText = %q, want %q", p.diskReadText, "R 45.2 MB/s")
	}
	if p.diskWriteText != "W 840 KB/s" {
		t.Errorf("diskWriteText = %q, want %q", p.diskWriteText, "W 840 KB/s")
	}
}

func TestPanelApplyEdgeCases(t *testing.T) {
	t.Parallel()

	p := New(Actions{})

	// Nil snapshot is a no-op.
	p.Apply(nil, nil)
	if p.uptimeText != "Up 0m" {
		t.Fatalf("after nil Apply, uptimeText = %q, want %q", p.uptimeText, "Up 0m")
	}

	// Non-finite and boundary values clamp safely without panicking.
	snap := collector.Snapshot{
		Uptime: -5 * time.Second,
		CPU: collector.CPUMetrics{
			TotalPercent: float32(math.NaN()),
		},
		Memory: collector.MemoryMetrics{
			UsedPercent: 69.6, // rounds to 70% -> warning tier
			SwapPercent: float32(math.Inf(1)),
		},
		Network: collector.NetworkMetrics{
			UploadBytesPerSec:   math.NaN(),
			DownloadBytesPerSec: math.Inf(-1),
		},
		Disk: collector.DiskMetrics{
			ReadBytesPerSec:  math.Inf(1),
			WriteBytesPerSec: -100,
			UsedPercent:      85.0, // critical tier
		},
	}
	p.Apply(&snap, nil)

	if p.uptimeText != "Up 0m" {
		t.Errorf("negative uptimeText = %q, want %q", p.uptimeText, "Up 0m")
	}
	if p.cpuPercentText != "0%" {
		t.Errorf("NaN cpuPercentText = %q, want %q", p.cpuPercentText, "0%")
	}
	if p.memPercentText != "70%" || p.memLevel != theme.LoadWarning {
		t.Errorf("69.6%% mem = (%q, %v), want (\"70%%\", warning)", p.memPercentText, p.memLevel)
	}
	if p.swapPercentText != "Swap 100%" {
		t.Errorf("+Inf swapPercentText = %q, want %q", p.swapPercentText, "Swap 100%")
	}
	if p.netIPText != offlineLabel {
		t.Errorf("invalid LocalIP netIPText = %q, want %q", p.netIPText, offlineLabel)
	}
	if p.netUpText != "↑ 0 B/s" || p.netDownText != "↓ 0 B/s" {
		t.Errorf("non-finite net rates = (%q, %q), want 0 B/s", p.netUpText, p.netDownText)
	}
	if p.diskLevel != theme.LoadCritical {
		t.Errorf("85%% diskLevel = %v, want critical", p.diskLevel)
	}
}

func TestPanelApplySteadyStateZeroAllocs(t *testing.T) {
	p := New(Actions{})
	rb := collector.NewRingBuffer()
	rb.Push(42.3)
	snap := sampleSnapshot()
	p.Apply(&snap, rb)

	allocs := testing.AllocsPerRun(1000, func() {
		p.Apply(&snap, rb)
	})
	if allocs != 0 {
		t.Fatalf("steady-state Panel.Apply allocated %.2f allocs/op, want 0", allocs)
	}
}

func TestPanelWindowConfig(t *testing.T) {
	t.Parallel()

	p := New(Actions{})
	p.SetOpen(true)

	inv := new(app.Invalidator)
	var wakeCalled, closedCalled bool
	cfg := p.WindowConfig(
		app.StatusAnchor{},
		inv,
		func() { wakeCalled = true },
		func() { closedCalled = true },
	)

	if cfg.WindowMode != app.WindowPanel {
		t.Errorf("WindowMode = %v, want %v", cfg.WindowMode, app.WindowPanel)
	}
	if cfg.Width != theme.PanelWidth || cfg.Height != theme.PanelHeight {
		t.Errorf("dimensions = %dx%d, want %dx%d", cfg.Width, cfg.Height, theme.PanelWidth, theme.PanelHeight)
	}
	wantClear := toAppColor(theme.PanelBackground)
	if cfg.ClearColor != wantClear {
		t.Errorf("ClearColor = %v, want %v", cfg.ClearColor, wantClear)
	}
	if cfg.Invalidator != inv {
		t.Error("Invalidator was not preserved")
	}
	if cfg.WindowBackdrop == nil {
		t.Fatal("WindowBackdrop is nil, want dark glass backdrop callback")
	}
	backdrop := cfg.WindowBackdrop()
	if backdrop.Kind != app.BackdropAcrylic || !backdrop.Dark {
		t.Errorf("WindowBackdrop() = %+v, want dark BackdropAcrylic", backdrop)
	}
	if cfg.OnWake == nil {
		t.Fatal("OnWake is nil")
	}
	cfg.OnWake()
	if !wakeCalled {
		t.Error("OnWake did not invoke caller callback")
	}
	if cfg.OnClosed == nil {
		t.Fatal("OnClosed is nil")
	}
	cfg.OnClosed()
	if p.Open() {
		t.Error("OnClosed did not mark panel closed")
	}
	if !closedCalled {
		t.Error("OnClosed did not invoke caller callback")
	}
}

func BenchmarkPanelApplySteadyState(b *testing.B) {
	p := New(Actions{})
	rb := collector.NewRingBuffer()
	rb.Push(42.3)
	snap := sampleSnapshot()
	p.Apply(&snap, rb)

	b.ReportAllocs()
	for b.Loop() {
		p.Apply(&snap, rb)
	}
}
