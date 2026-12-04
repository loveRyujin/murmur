package panel

import (
	"math"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"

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

func openHeadlessPanel(t *testing.T, p *Panel, inv *app.Invalidator, onWake, onClosed func()) *headless.Session {
	t.Helper()
	cfg := p.WindowConfig(app.StatusAnchor{}, inv, onWake, onClosed)
	session, err := headless.Open(cfg, nil, headless.Options{
		ReferenceText: true,
		Strict:        true,
	})
	if err != nil {
		t.Fatalf("headless.Open: %v", err)
	}
	p.SetOpen(true)
	t.Cleanup(session.Close)
	return session
}

func assertTextsPresent(t *testing.T, session *headless.Session, want ...string) {
	t.Helper()
	for _, s := range want {
		if !session.HasText(s) {
			t.Errorf("rendered frame missing text %q; got texts: %v", s, session.Texts())
		}
	}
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
	p.SetOpen(true)
	rb := collector.NewRingBuffer()
	rb.Push(20)
	rb.Push(42.3)

	initVer := p.cpuChart.Chart.Version
	snap := sampleSnapshot()
	if !p.Apply(&snap, rb) {
		t.Fatal("Apply returned false for open panel with non-nil snapshot")
	}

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
	if p.coreBarCount != 8 {
		t.Errorf("coreBarCount = %d, want 8", p.coreBarCount)
	}
	if p.cpuChart.Chart.Version <= initVer {
		t.Errorf("chart Version = %d, want > %d after binding new RingBuffer", p.cpuChart.Chart.Version, initVer)
	}
	verAfterFirst := p.cpuChart.Chart.Version
	// Re-applying with the same RingBuffer and unchanged Version must keep chartVersion stable.
	p.Apply(&snap, rb)
	if p.cpuChart.Chart.Version != verAfterFirst {
		t.Errorf("chart Version changed on unchanged RingBuffer: got %d, want %d", p.cpuChart.Chart.Version, verAfterFirst)
	}
	// Pushing into the same RingBuffer must advance chartVersion.
	rb.Push(55)
	p.Apply(&snap, rb)
	if p.cpuChart.Chart.Version <= verAfterFirst {
		t.Errorf("chart Version did not advance after RingBuffer.Push: got %d, want > %d", p.cpuChart.Chart.Version, verAfterFirst)
	}
	verAfterPush := p.cpuChart.Chart.Version
	// Swapping to a distinct RingBuffer with the EXACT same Version() must still advance chartVersion.
	rb2 := collector.NewRingBuffer()
	rb2.Push(10)
	rb2.Push(20)
	rb2.Push(30)
	if rb2.Version() != rb.Version() {
		t.Fatalf("test setup error: rb2.Version()=%d != rb.Version()=%d", rb2.Version(), rb.Version())
	}
	p.Apply(&snap, rb2)
	if p.cpuChart.Chart.Version <= verAfterPush {
		t.Errorf("chart Version did not advance when swapping RingBuffer pointer with equal Version(): got %d, want > %d", p.cpuChart.Chart.Version, verAfterPush)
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

func TestPanelApplyClosedNoOp(t *testing.T) {
	p := New(Actions{})
	rb := collector.NewRingBuffer()
	rb.Push(99)
	snap := sampleSnapshot()

	initVer := p.cpuChart.Chart.Version
	if p.Apply(&snap, rb) {
		t.Fatal("Apply returned true while panel is closed, want false")
	}
	if p.uptimeText != "Up 0m" {
		t.Errorf("closed Apply mutated uptimeText to %q, want %q", p.uptimeText, "Up 0m")
	}
	if p.cpuPercentText != "0%" {
		t.Errorf("closed Apply mutated cpuPercentText to %q, want %q", p.cpuPercentText, "0%")
	}
	if p.cpuChart.Chart.Version != initVer {
		t.Errorf("closed Apply mutated chart Version to %d, want %d", p.cpuChart.Chart.Version, initVer)
	}

	allocs := testing.AllocsPerRun(1000, func() {
		p.Apply(&snap, rb)
	})
	if allocs != 0 {
		t.Fatalf("closed Panel.Apply allocated %.2f allocs/op, want 0", allocs)
	}
}

func TestPanelApplyEdgeCases(t *testing.T) {
	t.Parallel()

	p := New(Actions{})
	p.SetOpen(true)

	// Nil snapshot is a no-op returning false.
	if p.Apply(nil, nil) {
		t.Fatal("Apply(nil, nil) = true, want false")
	}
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
	p.SetOpen(true)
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
	wantClear := toAppColor(theme.PanelBackgroundSolid)
	if cfg.ClearColor != wantClear {
		t.Errorf("ClearColor = %v, want %v", cfg.ClearColor, wantClear)
	}
	if cfg.ClearColor.Alpha != 1 {
		t.Errorf("ClearColor.Alpha = %v, want opaque 1.0 fallback for Acrylic", cfg.ClearColor.Alpha)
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

func TestPanelHeadlessRenderFourCardsCleanLayout(t *testing.T) {
	p := New(Actions{})
	p.SetOpen(true)
	rb := collector.NewRingBuffer()
	for i := range collector.HistoryPoints {
		rb.Push(float32((i * 7) % 100))
	}
	snap := sampleSnapshot()
	p.Apply(&snap, rb)

	session := openHeadlessPanel(t, p, nil, nil, nil)

	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("expected clean layout at 340x480: %v", err)
	}
	if err := session.Expect("named"); err != nil {
		t.Fatalf("expected all controls named: %v", err)
	}

	assertTextsPresent(t, session,
		"Up 3d 04h 12m",
		"CPU",
		"8C",
		"42%",
		"Memory",
		"44%",
		"14.2 / 32.0 GB",
		"Swap 12%",
		"Network",
		"↑ 1.5 MB/s",
		"↓ 12.4 MB/s",
		"192.168.1.42",
		"en0",
		"Disk",
		"75%",
		"Free / Total",
		"128.0 / 512.0 GB",
		"R 45.2 MB/s",
		"W 840 KB/s",
	)

	memBar, ok := session.AccessByRole(gfx.RoleProgressBar, "Memory Usage")
	if !ok {
		t.Fatal("missing Memory Usage progress bar in accessibility tree")
	}
	if !memBar.Range.Set || math.Abs(memBar.Range.Now-44.4) > 0.5 {
		t.Errorf("Memory Usage range = %+v, want ~44.4", memBar.Range)
	}

	diskBar, ok := session.AccessByRole(gfx.RoleProgressBar, "Disk Usage")
	if !ok {
		t.Fatal("missing Disk Usage progress bar in accessibility tree")
	}
	if !diskBar.Range.Set || math.Abs(diskBar.Range.Now-75.0) > 0.5 {
		t.Errorf("Disk Usage range = %+v, want ~75.0", diskBar.Range)
	}

	if _, ok := session.AccessByName(cpuChartLabel); !ok {
		t.Fatalf("missing %q control in accessibility tree", cpuChartLabel)
	}
}

func TestPanelHeadlessZeroAndOfflineSnapshot(t *testing.T) {
	p := New(Actions{})
	session := openHeadlessPanel(t, p, nil, nil, nil)

	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("expected clean layout for zero/offline snapshot: %v", err)
	}
	if err := session.Expect("named"); err != nil {
		t.Fatalf("expected all controls named: %v", err)
	}

	assertTextsPresent(t, session,
		"Up 0m",
		"0%",
		"0 / 0 B",
		"Swap 0%",
		"↑ 0 B/s",
		"↓ 0 B/s",
		"Offline",
		"R 0 B/s",
		"W 0 B/s",
	)
}

func TestPanelHeadlessHighCoreCountAndLongMetadata(t *testing.T) {
	p := New(Actions{})
	p.SetOpen(true)
	rb := collector.NewRingBuffer()
	for i := range collector.HistoryPoints {
		rb.Push(88 + float32(i%12))
	}

	cores := make([]float32, collector.MaxLogicalCores)
	for i := range cores {
		cores[i] = float32((i * 13) % 101)
	}

	const tib = uint64(1) << 40
	snap := collector.Snapshot{
		Uptime: 999*24*time.Hour + 23*time.Hour + 59*time.Minute,
		CPU: collector.CPUMetrics{
			TotalPercent: 92.4,
		},
		Memory: collector.MemoryMetrics{
			TotalBytes:  128 * (1 << 30),
			UsedBytes:   115 * (1 << 30),
			UsedPercent: 90.0,
			SwapPercent: 86.0,
		},
		Network: collector.NetworkMetrics{
			UploadBytesPerSec:   2.4 * 1024 * 1024 * 1024,
			DownloadBytesPerSec: 9.8 * 1024 * 1024 * 1024,
			LocalIP:             netip.MustParseAddr("fe80::1ff:fe23:4567:890a"),
			InterfaceName:       "Intel(R) Wi-Fi 6E AX211 160MHz Wireless Network Adapter",
		},
		Disk: collector.DiskMetrics{
			ReadBytesPerSec:  3.2 * 1024 * 1024 * 1024,
			WriteBytesPerSec: 1.9 * 1024 * 1024 * 1024,
			TotalBytes:       4 * tib,
			FreeBytes:        (5 * tib) / 10,
			UsedPercent:      88.0,
		},
	}
	snap.CPU.SetCores(cores)
	p.Apply(&snap, rb)

	session := openHeadlessPanel(t, p, nil, nil, nil)

	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("expected clean layout for 128-core high-load snapshot: %v", err)
	}
	if err := session.Expect("named"); err != nil {
		t.Fatalf("expected all controls named: %v", err)
	}

	assertTextsPresent(t, session,
		"Up 999d 23h 59m",
		"128C",
		"92%",
		"90%",
		"88%",
		"fe80::1ff:fe23:",
	)

	// Verify EllipsisTooltips reveals the complete IPv6 address on pointer hover.
	var ipBounds gfx.Rect
	var foundIP bool
	for _, label := range session.Snapshot().Labels {
		if strings.HasPrefix(label.Value, "fe80::1ff:fe23:") && strings.HasSuffix(label.Value, "…") {
			ipBounds = label.Bounds
			foundIP = true
			break
		}
	}
	if !foundIP {
		t.Fatalf("expected truncated IPv6 label with ellipsis; got texts: %v", session.Texts())
	}
	if err := session.Move(ipBounds.X+ipBounds.Width/2, ipBounds.Y+ipBounds.Height/2); err != nil {
		t.Fatalf("Move over truncated IPv6: %v", err)
	}
	if err := session.Advance(time.Second); err != nil {
		t.Fatalf("Advance tooltip delay: %v", err)
	}
	assertTextsPresent(t, session, "fe80::1ff:fe23:4567:890a")
}

func TestPanelHeadlessActionCallbacks(t *testing.T) {
	var (
		cycleClicks    int
		lockClicks     int
		settingsClicks int
	)

	var p *Panel
	p = New(Actions{
		OnCycleTrayStyle: func() { cycleClicks++ },
		OnToggleWidgetsLock: func() {
			lockClicks++
			p.SetWidgetsLocked(!p.WidgetsLocked())
		},
		OnOpenSettings: func() { settingsClicks++ },
	})
	p.SetOpen(true)
	snap := sampleSnapshot()
	p.Apply(&snap, nil)

	session := openHeadlessPanel(t, p, nil, nil, nil)

	if err := session.ClickLabel("Style"); err != nil {
		t.Fatalf("ClickLabel(Style): %v", err)
	}
	if cycleClicks != 1 {
		t.Errorf("cycleClicks = %d, want 1", cycleClicks)
	}

	if err := session.ClickLabel("Lock"); err != nil {
		t.Fatalf("ClickLabel(Lock): %v", err)
	}
	if lockClicks != 1 || !p.WidgetsLocked() {
		t.Errorf("after Lock click: lockClicks=%d locked=%v, want 1/true", lockClicks, p.WidgetsLocked())
	}

	if err := session.ClickLabel("Unlock"); err != nil {
		t.Fatalf("ClickLabel(Unlock): %v", err)
	}
	if lockClicks != 2 || p.WidgetsLocked() {
		t.Errorf("after Unlock click: lockClicks=%d locked=%v, want 2/false", lockClicks, p.WidgetsLocked())
	}

	if err := session.ClickLabel("Settings"); err != nil {
		t.Fatalf("ClickLabel(Settings): %v", err)
	}
	if settingsClicks != 1 {
		t.Errorf("settingsClicks = %d, want 1", settingsClicks)
	}

	// Nil action callbacks must not panic when clicked.
	nilPanel := New(Actions{})
	nilSession := openHeadlessPanel(t, nilPanel, nil, nil, nil)
	for _, label := range []string{"Style", "Lock", "Settings"} {
		if err := nilSession.ClickLabel(label); err != nil {
			t.Fatalf("nil-actions ClickLabel(%q): %v", label, err)
		}
	}
}

func TestPanelHeadlessLiveWakeAndCloseLifecycle(t *testing.T) {
	p := New(Actions{})
	p.SetOpen(true)
	rb := collector.NewRingBuffer()
	snap := sampleSnapshot()
	rb.Push(snap.CPU.TotalPercent)
	p.Apply(&snap, rb)

	inv := new(app.Invalidator)
	var (
		pending     collector.Snapshot
		hasPending  bool
		closedCount int
	)

	session := openHeadlessPanel(t, p, inv, func() {
		if hasPending {
			p.Apply(&pending, rb)
			hasPending = false
		}
	}, func() {
		closedCount++
	})

	assertTextsPresent(t, session, "42%", "192.168.1.42")

	// Simulate a 1 Hz sampler wakeup publishing an updated snapshot on the UI thread.
	pending = snap
	pending.CPU.TotalPercent = 87.6
	pending.Network.LocalIP = netip.MustParseAddr("10.0.0.5")
	rb.Push(pending.CPU.TotalPercent)
	hasPending = true
	inv.Invalidate()
	if err := session.Driver().Pump(); err != nil {
		t.Fatalf("Pump: %v", err)
	}

	assertTextsPresent(t, session, "88%", "10.0.0.5")
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("expected clean layout after live wakeup: %v", err)
	}

	// Closing the popup must invoke OnClosed and clear Panel.Open() so callers
	// skip subsequent Apply/Invalidate work.
	session.Close()
	if p.Open() {
		t.Fatal("Panel.Open() = true after session.Close(), want false")
	}
	if closedCount != 1 {
		t.Fatalf("closedCount = %d, want 1", closedCount)
	}
}

func TestPanelAggregateCoreBars(t *testing.T) {
	t.Parallel()

	t.Run("empty", func(t *testing.T) {
		t.Parallel()
		var dst [maxDisplayedCores]float32
		if got := aggregateCoreBars(&dst, nil); got != 0 {
			t.Fatalf("aggregateCoreBars(nil) = %d, want 0", got)
		}
	})

	t.Run("under_limit_maps_1_to_1_with_clamping", func(t *testing.T) {
		t.Parallel()
		var dst [maxDisplayedCores]float32
		cores := []float32{-5, 25, 110, float32(math.NaN())}
		got := aggregateCoreBars(&dst, cores)
		if got != len(cores) {
			t.Fatalf("count = %d, want %d", got, len(cores))
		}
		want := []float32{0, 25, 100, 0}
		for i, w := range want {
			if dst[i] != w {
				t.Errorf("bar[%d] = %v, want %v", i, dst[i], w)
			}
		}
	})

	t.Run("64_cores_busy_core_63_shows_in_final_bucket", func(t *testing.T) {
		t.Parallel()
		p := New(Actions{})
		p.SetOpen(true)

		cores := make([]float32, 64)
		for i := range cores {
			cores[i] = 5
		}
		cores[63] = 96.5

		snap := sampleSnapshot()
		snap.CPU.SetCores(cores)
		p.Apply(&snap, nil)

		if p.cpuCoresText != "64C" {
			t.Errorf("cpuCoresText = %q, want %q", p.cpuCoresText, "64C")
		}
		if p.coreBarCount != maxDisplayedCores {
			t.Fatalf("coreBarCount = %d, want %d", p.coreBarCount, maxDisplayedCores)
		}
		for i := range maxDisplayedCores - 1 {
			if p.coreBars[i] != 5 {
				t.Errorf("bar[%d] = %v, want 5", i, p.coreBars[i])
			}
		}
		if p.coreBars[maxDisplayedCores-1] != 96.5 {
			t.Errorf("final bar[%d] = %v, want 96.5 (from busy core 63)", maxDisplayedCores-1, p.coreBars[maxDisplayedCores-1])
		}
	})

	t.Run("128_cores_busy_cores_33_and_127_preserved", func(t *testing.T) {
		t.Parallel()
		var dst [maxDisplayedCores]float32
		cores := make([]float32, collector.MaxLogicalCores)
		cores[33] = 77
		cores[127] = 99
		got := aggregateCoreBars(&dst, cores)
		if got != maxDisplayedCores {
			t.Fatalf("count = %d, want %d", got, maxDisplayedCores)
		}
		// 128 cores / 32 buckets = 4 cores per bucket:
		// core 33 -> bucket 8 ([32..35]); core 127 -> bucket 31 ([124..127]).
		if dst[8] != 77 {
			t.Errorf("bucket[8] = %v, want 77", dst[8])
		}
		if dst[31] != 99 {
			t.Errorf("bucket[31] = %v, want 99", dst[31])
		}
	})
}

func TestPanelCoreBarFillHeight(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		pct  float32
		want float32
	}{
		{name: "zero", pct: 0, want: 0},
		{name: "negative", pct: -10, want: 0},
		{name: "nan", pct: float32(math.NaN()), want: 0},
		{name: "tiny non-zero floors to min", pct: 1, want: coreBarMinFill},
		{name: "half", pct: 50, want: coreBarHeight / 2},
		{name: "full", pct: 100, want: coreBarHeight},
		{name: "over 100 clamps", pct: 150, want: coreBarHeight},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := coreBarFillHeight(tt.pct, coreBarHeight)
			if math.Abs(float64(got-tt.want)) > 1e-4 {
				t.Errorf("coreBarFillHeight(%v, %v) = %v, want %v", tt.pct, coreBarHeight, got, tt.want)
			}
		})
	}
}

func TestPanelStatusForLoadLevel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		level theme.LoadLevel
		want  ui.Status
	}{
		{name: "normal", level: theme.LoadNormal, want: ui.StatusDefault},
		{name: "warning", level: theme.LoadWarning, want: ui.StatusWarning},
		{name: "critical", level: theme.LoadCritical, want: ui.StatusDanger},
		{name: "unknown falls back to default", level: theme.LoadLevel(99), want: ui.StatusDefault},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := statusForLoadLevel(tt.level); got != tt.want {
				t.Errorf("statusForLoadLevel(%v) = %v, want %v", tt.level, got, tt.want)
			}
		})
	}
}

func TestPanelWarmPaintZeroAllocs(t *testing.T) {
	p := New(Actions{})
	p.SetOpen(true)
	rb := collector.NewRingBuffer()
	for i := range collector.HistoryPoints {
		rb.Push(float32((i * 5) % 100))
	}
	snap := sampleSnapshot()
	p.Apply(&snap, rb)

	drv, err := app.NewDriver(p.WindowConfig(app.StatusAnchor{}, nil, nil, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer drv.Close()

	// Warm caches before measuring steady-state allocations.
	if err := drv.Paint(); err != nil {
		t.Fatal(err)
	}

	allocs := testing.AllocsPerRun(100, func() {
		if err := drv.Paint(); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("warm Panel paint allocated %.2f allocs/op, want 0", allocs)
	}
}

func TestPanelHeadlessTreeHasDistinctControls(t *testing.T) {
	p := New(Actions{})
	p.SetOpen(true)
	snap := sampleSnapshot()
	p.Apply(&snap, nil)
	session := openHeadlessPanel(t, p, nil, nil, nil)

	// Verify no two distinct control identities share an interactive label.
	// Note: Viva's chart.View emits both its ui.Control hit and inner plot hit
	// under the same gfx.ID, so we deduplicate by ID before checking labels.
	seenLabel := make(map[string]gfx.ID)
	for _, hit := range session.Snapshot().Hits {
		if hit.ID.IsZero() || hit.IsLabel || hit.Presentational || hit.Backdrop || hit.Block || hit.Label == "" {
			continue
		}
		if prev, exists := seenLabel[hit.Label]; exists && prev != hit.ID {
			t.Errorf("two distinct controls share label %q: %v and %v", hit.Label, prev, hit.ID)
		}
		seenLabel[hit.Label] = hit.ID
	}

	tree := session.Tree("")
	joined := strings.Join(tree, "\n")
	for _, want := range []string{"Style", "Lock", "Settings", cpuChartLabel, "Memory Usage", "Disk Usage"} {
		if !strings.Contains(joined, want) {
			t.Errorf("accessibility tree missing %q:\n%s", want, joined)
		}
	}
}

func BenchmarkPanelApplySteadyState(b *testing.B) {
	p := New(Actions{})
	p.SetOpen(true)
	rb := collector.NewRingBuffer()
	rb.Push(42.3)
	snap := sampleSnapshot()
	p.Apply(&snap, rb)

	b.ReportAllocs()
	for b.Loop() {
		p.Apply(&snap, rb)
	}
}

func BenchmarkPanelWarmPaint(b *testing.B) {
	p := New(Actions{})
	p.SetOpen(true)
	rb := collector.NewRingBuffer()
	for i := range collector.HistoryPoints {
		rb.Push(float32((i * 5) % 100))
	}
	snap := sampleSnapshot()
	p.Apply(&snap, rb)

	drv, err := app.NewDriver(p.WindowConfig(app.StatusAnchor{}, nil, nil, nil), nil)
	if err != nil {
		b.Fatal(err)
	}
	defer drv.Close()

	// Warm up caches on initial paint.
	if err := drv.Paint(); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	for b.Loop() {
		if err := drv.Paint(); err != nil {
			b.Fatal(err)
		}
	}
}
