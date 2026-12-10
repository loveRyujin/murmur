package panel

import (
	"math"
	"net/netip"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"murmur/internal/collector"
	"murmur/internal/i18n"
	"murmur/internal/model"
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
		TotalRecvBytes:      14*gib + 800*(1<<20),
		TotalSentBytes:      2*gib + 310*(1<<20),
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

	snap.GPU = collector.GPUMetrics{
		Adapters: [collector.MaxGPUs]collector.GPUAdapterMetrics{
			{
				ID:              "0x0000000000012345",
				Name:            "NVIDIA GeForce RTX 4070",
				UtilPercent:     36.5,
				VRAMUsedBytes:   4 * gib,
				VRAMTotalBytes:  12 * gib,
				SharedUsedBytes: 512 * (1 << 20),
				CoreCount:       5888,
				Engines: [collector.MaxGPUEngines]collector.GPUEngineUsage{
					{Kind: collector.GPUEngine3D, UtilPercent: 36.5},
					{Kind: collector.GPUEngineCompute, UtilPercent: 12.0},
					{Kind: collector.GPUEngineDecode, UtilPercent: 8.0},
					{Kind: collector.GPUEngineCopy, UtilPercent: 2.0},
				},
				EngineCount: 4,
				IsDiscrete:  true,
				Valid:       true,
			},
			{
				ID:             "0x000000000000beef",
				Name:           "Intel UHD Graphics 770",
				UtilPercent:    8.0,
				VRAMUsedBytes:  64 * (1 << 20),
				VRAMTotalBytes: 128 * (1 << 20),
				IsDiscrete:     false,
				Valid:          true,
			},
		},
		Count:       2,
		ActiveIndex: 0,
		Available:   true,
	}
	return snap
}

func sampleHistories() HistoryViews {
	cpuRB := collector.NewRingBuffer()
	gpuRB := collector.NewRingBuffer()
	memRB := collector.NewRingBuffer()
	downRB := collector.NewRingBuffer()
	upRB := collector.NewRingBuffer()
	readRB := collector.NewRingBuffer()
	writeRB := collector.NewRingBuffer()
	for i := range collector.HistoryPoints {
		cpuRB.Push(float32((i * 7) % 100))
		gpuRB.Push(float32((i * 5) % 100))
		memRB.Push(float32(40 + (i % 30)))
		downRB.Push(float32(i+1) * 1024 * 1024)
		upRB.Push(float32(i+1) * 256 * 1024)
		readRB.Push(float32(i+1) * 512 * 1024)
		writeRB.Push(float32(i+1) * 128 * 1024)
	}
	return HistoryViews{
		CPU:       cpuRB,
		GPU:       gpuRB,
		Memory:    memRB,
		Download:  downRB,
		Upload:    upRB,
		DiskRead:  readRB,
		DiskWrite: writeRB,
	}
}

func sampleProcesses() collector.ProcessSnapshot {
	const gib = uint64(1) << 30
	const mib = uint64(1) << 20
	return collector.ProcessSnapshot{
		Timestamp:   time.Now(),
		CPUReady:    true,
		TopCPUCount: 5,
		TopCPU: [collector.MaxTopProcesses]collector.ProcessEntry{
			{PID: 101, Name: "Google Chrome Helper", CPUPercent: 18.4, MemBytes: 2 * gib},
			{PID: 202, Name: "Code Helper (Renderer)", CPUPercent: 9.2, MemBytes: 1 * gib},
			{PID: 303, Name: "gopls", CPUPercent: 4.6, MemBytes: 612 * mib},
			{PID: 404, Name: "WindowServer", CPUPercent: 3.1, MemBytes: 384 * mib},
			{PID: 505, Name: "murmur", CPUPercent: 0.3, MemBytes: 22 * mib},
		},
		TopMemCount: 5,
		TopMem: [collector.MaxTopProcesses]collector.ProcessEntry{
			{PID: 100, Name: "Google Chrome", CPUPercent: 5.0, MemBytes: 3*gib + 420*mib},
			{PID: 200, Name: "Visual Studio Code", CPUPercent: 2.0, MemBytes: 1*gib + 850*mib},
			{PID: 300, Name: "Docker Desktop", CPUPercent: 1.5, MemBytes: 1*gib + 240*mib},
			{PID: 303, Name: "gopls", CPUPercent: 4.6, MemBytes: 612 * mib},
			{PID: 404, Name: "Herdr", CPUPercent: 0.8, MemBytes: 384 * mib},
		},
	}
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

func TestTabMethods(t *testing.T) {
	t.Parallel()

	wantGPUProcs := runtime.GOOS == "windows"
	cases := []struct {
		tab   Tab
		valid bool
		label string
		procs bool
	}{
		{TabAll, true, "All", false},
		{TabCPU, true, "CPU", true},
		{TabGPU, true, "GPU", wantGPUProcs},
		{TabMem, true, "Mem", true},
		{TabNet, true, "Net", false},
		{TabDisk, true, "Disk", false},
		{Tab(99), false, "All", false},
	}
	for _, tc := range cases {
		if tc.tab.Valid() != tc.valid {
			t.Errorf("Tab(%d).Valid() = %v, want %v", tc.tab, tc.tab.Valid(), tc.valid)
		}
		if tc.tab.String() != tc.label {
			t.Errorf("Tab(%d).String() = %q, want %q", tc.tab, tc.tab.String(), tc.label)
		}
		if tc.tab.NeedsProcesses() != tc.procs {
			t.Errorf("Tab(%d).NeedsProcesses() = %v, want %v", tc.tab, tc.tab.NeedsProcesses(), tc.procs)
		}
	}
}

func TestNewAndVisibility(t *testing.T) {
	t.Parallel()

	p := New(Actions{})
	if p.Open() {
		t.Fatal("new panel Open() = true, want false")
	}
	if p.Tab() != TabAll {
		t.Fatalf("initial Tab() = %v, want TabAll", p.Tab())
	}
	if p.uptimeText != "Up 0m" {
		t.Fatalf("initial uptimeText = %q, want %q", p.uptimeText, "Up 0m")
	}
	if p.netIPText != i18n.EN.Offline {
		t.Fatalf("initial netIPText = %q, want %q", p.netIPText, i18n.EN.Offline)
	}

	p.SetOpen(true)
	if !p.Open() {
		t.Fatal("after SetOpen(true), Open() = false")
	}
	if p.SetTab(Tab(99)) {
		t.Fatal("SetTab(invalid) returned true, want false")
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
	if p.cpuPercentText != "42%" || p.cpuPercent1DP != "42.3%" {
		t.Errorf("cpuPercentText = (%q, %q), want (42%%, 42.3%%)", p.cpuPercentText, p.cpuPercent1DP)
	}
	if p.cpuHeroColor != theme.TextPrimary {
		t.Errorf("normal cpuHeroColor = %v, want TextPrimary %v", p.cpuHeroColor, theme.TextPrimary)
	}
	if p.cpuChartColor != theme.LoadNormalColor {
		t.Errorf("cpuChartColor = %v, want %v", p.cpuChartColor, theme.LoadNormalColor)
	}
	if p.cpuCoresText != "8 cores" {
		t.Errorf("cpuCoresText = %q, want %q", p.cpuCoresText, "8 cores")
	}
	if p.coreBarCount != 8 {
		t.Errorf("coreBarCount = %d, want 8", p.coreBarCount)
	}
	if p.cpuChart.Chart.Version <= initVer {
		t.Errorf("chart Version = %d, want > %d after binding new RingBuffer", p.cpuChart.Chart.Version, initVer)
	}
	verAfterFirst := p.cpuChart.Chart.Version
	p.Apply(&snap, rb)
	if p.cpuChart.Chart.Version != verAfterFirst {
		t.Errorf("chart Version changed on unchanged RingBuffer: got %d, want %d", p.cpuChart.Chart.Version, verAfterFirst)
	}
	rb.Push(55)
	p.Apply(&snap, rb)
	if p.cpuChart.Chart.Version <= verAfterFirst {
		t.Errorf("chart Version did not advance after RingBuffer.Push: got %d, want > %d", p.cpuChart.Chart.Version, verAfterFirst)
	}
	verAfterPush := p.cpuChart.Chart.Version
	rb2 := collector.NewRingBuffer()
	rb2.Push(10)
	rb2.Push(20)
	rb2.Push(30)
	p.Apply(&snap, rb2)
	if p.cpuChart.Chart.Version <= verAfterPush {
		t.Errorf("chart Version did not advance when swapping RingBuffer pointer: got %d, want > %d", p.cpuChart.Chart.Version, verAfterPush)
	}
	if p.memOfText != "14.2 / 32.0 GB" {
		t.Errorf("memOfText = %q, want %q", p.memOfText, "14.2 / 32.0 GB")
	}
	if p.memMetaText != "14.2 / 32.0 GB · Swap 12%" {
		t.Errorf("memMetaText = %q, want %q", p.memMetaText, "14.2 / 32.0 GB · Swap 12%")
	}
	if p.netUpText != "↑ 1.5 MB/s" || p.netDownText != "↓ 12.4 MB/s" {
		t.Errorf("net rates = (%q, %q), want (↑ 1.5 MB/s, ↓ 12.4 MB/s)", p.netUpText, p.netDownText)
	}
	if p.netStatusText != "en0 · Online" {
		t.Errorf("netStatusText = %q, want %q", p.netStatusText, "en0 · Online")
	}
	if p.diskPercentText != "75%" || p.diskLevel != theme.LoadWarning || p.diskHeroColor != theme.LoadWarningColor {
		t.Errorf("disk = (%q, %v, %v), want (75%%, warning, LoadWarningColor)", p.diskPercentText, p.diskLevel, p.diskHeroColor)
	}
	if p.diskFreeShortText != "128.0 GB free" {
		t.Errorf("diskFreeShortText = %q, want %q", p.diskFreeShortText, "128.0 GB free")
	}
	if p.diskReadText != "R 45.2 MB/s" || p.diskWriteText != "W 840 KB/s" {
		t.Errorf("disk io = (%q, %q), want (R 45.2 MB/s, W 840 KB/s)", p.diskReadText, p.diskWriteText)
	}
}

func TestPanelApplyClosedNoOp(t *testing.T) {
	p := New(Actions{})
	hist := sampleHistories()
	snap := sampleSnapshot()
	ps := sampleProcesses()

	initVer := p.cpuChart.Chart.Version
	if p.ApplyHistories(&snap, hist) {
		t.Fatal("ApplyHistories returned true while panel is closed, want false")
	}
	if p.ApplyProcesses(&ps) {
		t.Fatal("ApplyProcesses returned true while panel is closed, want false")
	}
	if p.cpuChart.Chart.Version != initVer {
		t.Errorf("closed Apply mutated chart Version to %d, want %d", p.cpuChart.Chart.Version, initVer)
	}

	allocs := testing.AllocsPerRun(1000, func() {
		p.ApplyHistories(&snap, hist)
		p.ApplyProcesses(&ps)
	})
	if allocs != 0 {
		t.Fatalf("closed Panel.Apply/ApplyProcesses allocated %.2f allocs/op, want 0", allocs)
	}
}

func TestPanelApplyEdgeCases(t *testing.T) {
	t.Parallel()

	p := New(Actions{})
	p.SetOpen(true)

	if p.ApplyHistories(nil, HistoryViews{}) {
		t.Fatal("ApplyHistories(nil) = true, want false")
	}
	if p.ApplyProcesses(nil) {
		t.Fatal("ApplyProcesses(nil) = true, want false")
	}

	snap := collector.Snapshot{
		Uptime: -5 * time.Second,
		CPU: collector.CPUMetrics{
			TotalPercent:     float32(math.NaN()),
			LogicalCoreCount: 1,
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
	p.ApplyHistories(&snap, HistoryViews{})

	if p.uptimeText != "Up 0m" {
		t.Errorf("negative uptimeText = %q, want %q", p.uptimeText, "Up 0m")
	}
	if p.cpuCoresText != "1 core" {
		t.Errorf("single core label = %q, want %q", p.cpuCoresText, "1 core")
	}
	if p.memPercentText != "70%" || p.memLevel != theme.LoadWarning || p.memHeroColor != theme.LoadWarningColor {
		t.Errorf("69.6%% mem = (%q, %v, %v), want warning", p.memPercentText, p.memLevel, p.memHeroColor)
	}
	if p.memMetaText != "0 / 0 B · Swap 100%" {
		t.Errorf("+Inf memMetaText = %q, want %q", p.memMetaText, "0 / 0 B · Swap 100%")
	}
	if p.netIPText != i18n.EN.Offline || p.netStatusText != i18n.EN.Offline {
		t.Errorf("offline net = (%q, %q), want Offline", p.netIPText, p.netStatusText)
	}
	if p.diskLevel != theme.LoadCritical || p.diskHeroColor != theme.LoadCriticalColor {
		t.Errorf("85%% disk = (%v, %v), want critical", p.diskLevel, p.diskHeroColor)
	}
}

func TestPanelApplySteadyStateZeroAllocs(t *testing.T) {
	p := New(Actions{})
	p.SetOpen(true)
	p.SetTab(TabCPU)
	hist := sampleHistories()
	snap := sampleSnapshot()
	// Include a >64-byte adapter name to verify cached netStatusText stays 0 allocs/op.
	snap.Network.InterfaceName = "Intel(R) Wi-Fi 6E AX211 160MHz Ultra-Long Wireless Network Adapter Name"
	ps := sampleProcesses()
	p.ApplyHistories(&snap, hist)
	p.ApplyProcesses(&ps)

	allocs := testing.AllocsPerRun(1000, func() {
		p.ApplyHistories(&snap, hist)
		if p.ApplyProcesses(&ps) {
			t.Fatal("unchanged ApplyProcesses reported changed=true")
		}
	})
	if allocs != 0 {
		t.Fatalf("steady-state Panel.ApplyHistories + ApplyProcesses allocated %.2f allocs/op, want 0", allocs)
	}
}

func TestPanelApplyProcessesDirtyGatingAndStates(t *testing.T) {
	t.Parallel()

	p := New(Actions{})
	p.SetOpen(true)
	ps := sampleProcesses()

	// On TabAll (non-process tab), ApplyProcesses updates cache but returns false (skip GPU repaint).
	if p.ApplyProcesses(&ps) {
		t.Fatal("ApplyProcesses on TabAll returned true, want false")
	}

	// Switch to TabCPU with identical snapshot -> already cached, returns false.
	p.SetTab(TabCPU)
	if p.ApplyProcesses(&ps) {
		t.Fatal("unchanged ApplyProcesses on TabCPU returned true, want false")
	}

	// Mutating only TopMem while on TabCPU must NOT trigger TabCPU repaint.
	memOnly := ps
	memOnly.TopMem[0].MemBytes += 512 << 20
	if p.ApplyProcesses(&memOnly) {
		t.Fatal("TopMem-only update on TabCPU returned true, want false")
	}

	// Mutating TopCPU while on TabCPU triggers repaint once, then deduplicates.
	cpuUpdated := memOnly
	cpuUpdated.TopCPU[0].CPUPercent = 44.5
	if !p.ApplyProcesses(&cpuUpdated) {
		t.Fatal("TopCPU update on TabCPU returned false, want true")
	}
	if p.ApplyProcesses(&cpuUpdated) {
		t.Fatal("repeated TopCPU update on TabCPU returned true, want false")
	}

	// Unavailable transition reports changed=true once, then deduplicates.
	unavail := collector.ProcessSnapshot{Timestamp: time.Now(), Unavailable: true}
	if !p.ApplyProcesses(&unavail) {
		t.Fatal("Unavailable transition returned false, want true")
	}
	if p.ApplyProcesses(&unavail) {
		t.Fatal("repeated Unavailable returned true, want false")
	}

	// ClearProcesses resets state back to initial loading cleanly.
	p.ClearProcesses()
	if p.hasProcesses || p.procUnavailable || p.procCPUReady || p.cpuProcCount != 0 || p.memProcCount != 0 {
		t.Fatalf("ClearProcesses left stale fields: has=%v unavail=%v ready=%v counts=(%d,%d)",
			p.hasProcesses, p.procUnavailable, p.procCPUReady, p.cpuProcCount, p.memProcCount)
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
	if cfg.ClearColor != wantClear || cfg.ClearColor.Alpha != 1 {
		t.Errorf("ClearColor = %v, want opaque %v", cfg.ClearColor, wantClear)
	}
	if cfg.WindowBackdrop == nil || cfg.WindowBackdrop().Kind != app.BackdropAcrylic || !cfg.WindowBackdrop().Dark {
		t.Fatal("WindowBackdrop must return dark BackdropAcrylic")
	}
	cfg.OnWake()
	if !wakeCalled {
		t.Error("OnWake did not invoke caller callback")
	}
	cfg.OnClosed()
	if p.Open() || !closedCalled {
		t.Errorf("OnClosed: open=%v closedCalled=%v, want false/true", p.Open(), closedCalled)
	}
}

func TestPanelHeadlessAllFiveTabsCleanLayoutAndNamed(t *testing.T) {
	var tabEvents []Tab
	p := New(Actions{
		OnTabChange: func(tab Tab) {
			tabEvents = append(tabEvents, tab)
		},
	})
	p.SetOpen(true)
	snap := sampleSnapshot()
	hist := sampleHistories()
	ps := sampleProcesses()
	p.ApplyHistories(&snap, hist)

	session := openHeadlessPanel(t, p, nil, nil, nil)

	// 1. TabAll (default)
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("TabAll layout not clean at %dx%d: %v", theme.PanelWidth, theme.PanelHeight, err)
	}
	if err := session.Expect("named"); err != nil {
		t.Fatalf("TabAll controls not named: %v", err)
	}
	assertTextsPresent(t, session,
		"Murmur",
		"Up 3d 04h 12m",
		"All", "CPU", "GPU", "Mem", "Net", "Disk",
		"8 cores", "42%",
		"5888C", "NVIDIA GeForce RTX 4070", "37%", "VRAM 33%", "4.0 / 12.0 GB",
		"Memory", "44%", "14.2 / 32.0 GB · Swap 12%",
		"Network", "↓ 12.4 MB/s", "↑ 1.5 MB/s", "192.168.1.42", "en0",
		"Disk", "75%", "128.0 GB free", "R 45.2 MB/s", "W 840 KB/s",
	)

	memBar, ok := session.AccessByRole(gfx.RoleProgressBar, "Memory Usage")
	if !ok || !memBar.Range.Set || math.Abs(memBar.Range.Now-44.4) > 0.5 {
		t.Fatalf("Memory Usage progress bar = (%+v, ok=%v), want ~44.4", memBar, ok)
	}
	vramBarAll, ok := session.AccessByRole(gfx.RoleProgressBar, i18n.EN.ProgressVRAMUsage)
	if !ok || !vramBarAll.Range.Set || math.Abs(vramBarAll.Range.Now-33.33) > 0.5 {
		t.Fatalf("TabAll VRAM Usage progress bar = (%+v, ok=%v), want ~33.3", vramBarAll, ok)
	}
	diskBarAll, ok := session.AccessByRole(gfx.RoleProgressBar, "Disk Usage")
	if !ok || !diskBarAll.Range.Set || math.Abs(diskBarAll.Range.Now-75.0) > 0.5 {
		t.Fatalf("TabAll Disk Usage progress bar = (%+v, ok=%v), want ~75.0", diskBarAll, ok)
	}

	// 2. Click "CPU" segmented tab — initially shows graceful loading state before ApplyProcesses.
	if err := session.ClickLabel("CPU"); err != nil {
		t.Fatalf("ClickLabel(CPU): %v", err)
	}
	if p.Tab() != TabCPU {
		t.Fatalf("after clicking CPU tab, Tab() = %v, want TabCPU", p.Tab())
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("TabCPU loading state layout not clean: %v", err)
	}
	if err := session.Expect("named"); err != nil {
		t.Fatalf("TabCPU loading state controls not named: %v", err)
	}
	assertTextsPresent(t, session, "42.3%", "Top Processes", "CPU %", i18n.EN.ProcessLoading)

	// Cold Windows baseline (CPUReady=false, TopMem populated): TabCPU shows measuring message.
	coldWin := ps
	coldWin.CPUReady = false
	coldWin.TopCPUCount = 0
	p.ApplyProcesses(&coldWin)
	if err := session.Driver().Paint(); err != nil {
		t.Fatalf("Paint TabCPU measuring state: %v", err)
	}
	assertTextsPresent(t, session, i18n.EN.ProcessMeasuring)

	// Unavailable error state renders clear notice instead of hanging on loading forever.
	unavail := collector.ProcessSnapshot{Timestamp: time.Now(), Unavailable: true}
	p.ApplyProcesses(&unavail)
	if err := session.Driver().Paint(); err != nil {
		t.Fatalf("Paint TabCPU unavailable state: %v", err)
	}
	assertTextsPresent(t, session, i18n.EN.ProcessUnavailable)

	// Populate Top 5 processes and repaint TabCPU.
	p.ApplyProcesses(&ps)
	if err := session.Driver().Paint(); err != nil {
		t.Fatalf("Paint TabCPU with processes: %v", err)
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("TabCPU populated layout not clean: %v", err)
	}
	assertTextsPresent(t, session,
		"Google Chrome Helper", "18.4%",
		"Code Helper (Renderer)", "9.2%",
		"gopls", "4.6%",
		"WindowServer", "3.1%",
		"murmur", "0.3%",
	)

	// 3. Click "Mem" segmented tab.
	if err := session.ClickLabel("Mem"); err != nil {
		t.Fatalf("ClickLabel(Mem): %v", err)
	}
	if p.Tab() != TabMem {
		t.Fatalf("after clicking Mem tab, Tab() = %v, want TabMem", p.Tab())
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("TabMem layout not clean: %v", err)
	}
	if err := session.Expect("named"); err != nil {
		t.Fatalf("TabMem controls not named: %v", err)
	}
	assertTextsPresent(t, session,
		"44.4%", "14.2 / 32.0 GB", "17.8 GB free · Swap 12%",
		"Top Processes", "Google Chrome", "Visual Studio Code", "Docker Desktop", "gopls", "Herdr",
	)

	// 4. Click "Net" segmented tab.
	if err := session.ClickLabel("Net"); err != nil {
		t.Fatalf("ClickLabel(Net): %v", err)
	}
	if p.Tab() != TabNet {
		t.Fatalf("after clicking Net tab, Tab() = %v, want TabNet", p.Tab())
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("TabNet layout not clean: %v", err)
	}
	if err := session.Expect("named"); err != nil {
		t.Fatalf("TabNet controls not named: %v", err)
	}
	assertTextsPresent(t, session,
		"en0 · Online", "Download", "Upload", "↓ 12.4 MB/s", "↑ 1.5 MB/s",
		"Connection", "LAN Address", "192.168.1.42", "Interface", "en0", "Downloaded", "Uploaded",
	)

	// 5. Click "Disk" segmented tab.
	if err := session.ClickLabel("Disk"); err != nil {
		t.Fatalf("ClickLabel(Disk): %v", err)
	}
	if p.Tab() != TabDisk {
		t.Fatalf("after clicking Disk tab, Tab() = %v, want TabDisk", p.Tab())
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("TabDisk layout not clean: %v", err)
	}
	if err := session.Expect("named"); err != nil {
		t.Fatalf("TabDisk controls not named: %v", err)
	}
	assertTextsPresent(t, session,
		"75%", "Storage", "Used", "384.0 GB", "Free", "128.0 GB", "Read", "45.2 MB/s", "Write", "840 KB/s",
	)
	diskBarDetail, ok := session.AccessByRole(gfx.RoleProgressBar, "Disk Usage")
	if !ok || !diskBarDetail.Range.Set || math.Abs(diskBarDetail.Range.Now-75.0) > 0.5 {
		t.Fatalf("TabDisk Disk Usage progress bar = (%+v, ok=%v), want ~75.0", diskBarDetail, ok)
	}

	if len(tabEvents) != 4 || tabEvents[0] != TabCPU || tabEvents[1] != TabMem || tabEvents[2] != TabNet || tabEvents[3] != TabDisk {
		t.Errorf("OnTabChange events = %v, want [CPU Mem Net Disk]", tabEvents)
	}
}

func TestPanelHeadlessOverviewCardClickAndArrowKeySwitch(t *testing.T) {
	p := New(Actions{})
	p.SetOpen(true)
	snap := sampleSnapshot()
	p.ApplyHistories(&snap, sampleHistories())

	session := openHeadlessPanel(t, p, nil, nil, nil)

	// Clicking each overview tile jumps directly to that metric's tab.
	jumps := []struct {
		tileLabel string
		wantTab   Tab
	}{
		{"Open CPU tab", TabCPU},
		{"Open Memory tab", TabMem},
		{"Open Network tab", TabNet},
		{"Open Disk tab", TabDisk},
	}
	for _, j := range jumps {
		p.SetTab(TabAll)
		if err := session.Driver().Paint(); err != nil {
			t.Fatalf("Paint TabAll: %v", err)
		}
		if err := session.ClickLabel(j.tileLabel); err != nil {
			t.Fatalf("ClickLabel(%q): %v", j.tileLabel, err)
		}
		if p.Tab() != j.wantTab {
			t.Fatalf("after clicking %q, Tab() = %v, want %v", j.tileLabel, p.Tab(), j.wantTab)
		}
	}

	// Keyboard Left/Right arrows step tabs cleanly with wrap-around.
	p.SetTab(TabAll)
	if err := session.Driver().Paint(); err != nil {
		t.Fatalf("Paint TabAll: %v", err)
	}
	if err := session.Keys("right"); err != nil {
		t.Fatalf("Keys(right): %v", err)
	}
	if p.Tab() != TabCPU {
		t.Fatalf("after Right from All, Tab() = %v, want TabCPU", p.Tab())
	}
	if err := session.Keys("left"); err != nil {
		t.Fatalf("Keys(left): %v", err)
	}
	if p.Tab() != TabAll {
		t.Fatalf("after Left from CPU, Tab() = %v, want TabAll", p.Tab())
	}
	if err := session.Keys("left"); err != nil {
		t.Fatalf("Keys(left wrap): %v", err)
	}
	if p.Tab() != TabDisk {
		t.Fatalf("after Left wrap from All, Tab() = %v, want TabDisk", p.Tab())
	}

	// Focused tab keyboard navigation: clicking "All" focuses the tab strip;
	// pressing Right moves focus AND selection together to "CPU", so pressing
	// Space or Enter does NOT revert to "All".
	if err := session.ClickLabel("All"); err != nil {
		t.Fatalf("ClickLabel(All): %v", err)
	}
	if p.Tab() != TabAll {
		t.Fatalf("after clicking All, Tab() = %v, want TabAll", p.Tab())
	}
	if err := session.Keys("right"); err != nil {
		t.Fatalf("focused Keys(right): %v", err)
	}
	if p.Tab() != TabCPU {
		t.Fatalf("focused Right from All: Tab() = %v, want TabCPU", p.Tab())
	}
	if err := session.Keys("space"); err != nil {
		t.Fatalf("focused Keys(space): %v", err)
	}
	if p.Tab() != TabCPU {
		t.Fatalf("after Space on focused CPU tab, Tab() = %v, want TabCPU (must not revert)", p.Tab())
	}
	if err := session.Keys("enter"); err != nil {
		t.Fatalf("focused Keys(enter): %v", err)
	}
	if p.Tab() != TabCPU {
		t.Fatalf("after Enter on focused CPU tab, Tab() = %v, want TabCPU (must not revert)", p.Tab())
	}
	if err := session.Keys("right"); err != nil {
		t.Fatalf("focused Keys(right) -> GPU: %v", err)
	}
	if p.Tab() != TabGPU {
		t.Fatalf("focused Right from CPU: Tab() = %v, want TabGPU", p.Tab())
	}
	if err := session.Keys("right"); err != nil {
		t.Fatalf("focused Keys(right) -> Mem: %v", err)
	}
	if p.Tab() != TabMem {
		t.Fatalf("focused Right from GPU: Tab() = %v, want TabMem", p.Tab())
	}
	if err := session.Keys("left"); err != nil {
		t.Fatalf("focused Keys(left) -> GPU: %v", err)
	}
	if p.Tab() != TabGPU {
		t.Fatalf("focused Left from Mem: Tab() = %v, want TabGPU", p.Tab())
	}
	if err := session.Keys("left"); err != nil {
		t.Fatalf("focused Keys(left) -> CPU: %v", err)
	}
	if p.Tab() != TabCPU {
		t.Fatalf("focused Left from GPU: Tab() = %v, want TabCPU", p.Tab())
	}
}

func TestPanelHeadlessZeroAndOfflineSnapshot(t *testing.T) {
	p := New(Actions{})
	session := openHeadlessPanel(t, p, nil, nil, nil)

	for _, tab := range allTabs {
		p.SetTab(tab)
		if err := session.Driver().Paint(); err != nil {
			t.Fatalf("Paint(%v): %v", tab, err)
		}
		if err := session.Expect("layout", "clean"); err != nil {
			t.Fatalf("zero/offline layout not clean on %v: %v", tab, err)
		}
		if err := session.Expect("named"); err != nil {
			t.Fatalf("zero/offline controls not named on %v: %v", tab, err)
		}
	}

	p.SetTab(TabAll)
	if err := session.Driver().Paint(); err != nil {
		t.Fatalf("Paint(TabAll): %v", err)
	}
	assertTextsPresent(t, session,
		"Murmur", "Up 0m", "0%", "0 / 0 B · Swap 0%",
		"↓ 0 B/s", "↑ 0 B/s", "Offline", "0 B free", "R 0 B/s", "W 0 B/s",
	)
}

func TestPanelHeadlessHighCoreCountAndLongMetadata(t *testing.T) {
	p := New(Actions{})
	p.SetOpen(true)
	hist := sampleHistories()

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
			TotalBytes:     128 * (1 << 30),
			UsedBytes:      115 * (1 << 30),
			AvailableBytes: 13 * (1 << 30),
			UsedPercent:    90.0,
			SwapPercent:    86.0,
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
			UsedBytes:        (35 * tib) / 10,
			FreeBytes:        (5 * tib) / 10,
			UsedPercent:      88.0,
		},
	}
	snap.CPU.SetCores(cores)
	p.ApplyHistories(&snap, hist)
	ps := sampleProcesses()
	ps.TopCPU[0].Name = "Very Long Application Helper Process Name That Must Ellipsize Cleanly"
	p.ApplyProcesses(&ps)

	session := openHeadlessPanel(t, p, nil, nil, nil)

	for _, tab := range allTabs {
		p.SetTab(tab)
		if err := session.Driver().Paint(); err != nil {
			t.Fatalf("Paint(%v): %v", tab, err)
		}
		if err := session.Expect("layout", "clean"); err != nil {
			t.Fatalf("128-core stress layout not clean on %v: %v", tab, err)
		}
		if err := session.Expect("named"); err != nil {
			t.Fatalf("128-core stress controls not named on %v: %v", tab, err)
		}
	}
}

func TestPanelHeadlessActionCallbacks(t *testing.T) {
	var settingsClicks int

	p := New(Actions{
		OnOpenSettings: func() { settingsClicks++ },
	})
	p.SetOpen(true)
	snap := sampleSnapshot()
	p.Apply(&snap, nil)

	session := openHeadlessPanel(t, p, nil, nil, nil)

	for _, hit := range session.Snapshot().Hits {
		if hit.Label == "" {
			continue
		}
		switch hit.Label {
		case "Style", "Lock", "Unlock":
			t.Errorf("rendered hits unexpectedly contain removed header button %q", hit.Label)
		}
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
	if err := nilSession.ClickLabel("Settings"); err != nil {
		t.Fatalf("nil-actions ClickLabel(Settings): %v", err)
	}
}

func TestPanelHeadlessLiveWakeAndCloseLifecycle(t *testing.T) {
	p := New(Actions{})
	p.SetOpen(true)
	hist := sampleHistories()
	snap := sampleSnapshot()
	p.ApplyHistories(&snap, hist)

	inv := new(app.Invalidator)
	var (
		pending     collector.Snapshot
		hasPending  bool
		closedCount int
	)

	session := openHeadlessPanel(t, p, inv, func() {
		if hasPending {
			p.ApplyHistories(&pending, hist)
			hasPending = false
		}
	}, func() {
		closedCount++
	})

	assertTextsPresent(t, session, "42%", "192.168.1.42")

	pending = snap
	pending.CPU.TotalPercent = 87.6
	pending.Network.LocalIP = netip.MustParseAddr("10.0.0.5")
	hist.CPU.Push(pending.CPU.TotalPercent)
	hasPending = true
	inv.Invalidate()
	if err := session.Driver().Pump(); err != nil {
		t.Fatalf("Pump: %v", err)
	}

	assertTextsPresent(t, session, "88%", "10.0.0.5")
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("expected clean layout after live wakeup: %v", err)
	}

	session.Close()
	if p.Open() || closedCount != 1 {
		t.Fatalf("after close: open=%v closedCount=%d, want false/1", p.Open(), closedCount)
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

		if p.cpuCoresText != "64 cores" {
			t.Errorf("cpuCoresText = %q, want %q", p.cpuCoresText, "64 cores")
		}
		if p.coreBarCount != maxDisplayedCores || p.coreBars[maxDisplayedCores-1] != 96.5 {
			t.Fatalf("final bucket = (count=%d, val=%v), want (%d, 96.5)", p.coreBarCount, p.coreBars[maxDisplayedCores-1], maxDisplayedCores)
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
		{name: "half", pct: 50, want: coreBarOverviewHeight / 2},
		{name: "full", pct: 100, want: coreBarOverviewHeight},
		{name: "over 100 clamps", pct: 150, want: coreBarOverviewHeight},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := coreBarFillHeight(tt.pct, coreBarOverviewHeight)
			if math.Abs(float64(got-tt.want)) > 1e-4 {
				t.Errorf("coreBarFillHeight(%v, %v) = %v, want %v", tt.pct, coreBarOverviewHeight, got, tt.want)
			}
		})
	}
}

func TestPanelWarmPaintZeroAllocs(t *testing.T) {
	p := New(Actions{})
	p.SetOpen(true)
	hist := sampleHistories()
	snap := sampleSnapshot()
	snap.Network.AvailableAdapters[0] = "en0"
	snap.Network.AvailableAdapters[1] = "en5"
	snap.Network.AdapterCount = 2
	const gib = uint64(1) << 30
	snap.Disk.PrimaryMount = "/"
	snap.Disk.VolumeCount = 2
	snap.Disk.Volumes[0] = collector.DiskVolume{Mount: "/", TotalBytes: 512 * gib, UsedBytes: 384 * gib, FreeBytes: 128 * gib, UsedPercent: 75}
	snap.Disk.Volumes[1] = collector.DiskVolume{Mount: "/Volumes/Work", Label: "Work", TotalBytes: 1000 * gib, UsedBytes: 400 * gib, FreeBytes: 600 * gib, UsedPercent: 40}
	ps := sampleProcesses()
	p.ApplyHistories(&snap, hist)
	p.ApplyProcesses(&ps)

	drv, err := app.NewDriver(p.WindowConfig(app.StatusAnchor{}, nil, nil, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer drv.Close()

	for _, tab := range allTabs {
		t.Run(tab.String(), func(t *testing.T) {
			p.SetTab(tab)
			// Warm caches on initial paint for this tab.
			if err := drv.Paint(); err != nil {
				t.Fatal(err)
			}
			allocs := testing.AllocsPerRun(50, func() {
				if err := drv.Paint(); err != nil {
					t.Fatal(err)
				}
			})
			if allocs != 0 {
				t.Fatalf("warm Panel paint on %v allocated %.2f allocs/op, want 0", tab, allocs)
			}
		})
	}
}

func TestPanelHeadlessTreeHasDistinctControls(t *testing.T) {
	p := New(Actions{})
	p.SetOpen(true)
	snap := sampleSnapshot()
	p.ApplyHistories(&snap, sampleHistories())
	session := openHeadlessPanel(t, p, nil, nil, nil)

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
	for _, want := range []string{"Settings", "All", "CPU", "Mem", "Net", "Disk", "Memory Usage", "Disk Usage"} {
		if !strings.Contains(joined, want) {
			t.Errorf("accessibility tree missing %q:\n%s", want, joined)
		}
	}
	for _, absent := range []string{"Style", "Lock", "Unlock", i18n.EN.ChartCPUHistory, i18n.EN.ChartGPUHistory} {
		if id, exists := seenLabel[absent]; exists {
			t.Errorf("accessibility controls unexpectedly contain %q (id=%v)", absent, id)
		}
	}
}

func BenchmarkPanelApplySteadyState(b *testing.B) {
	p := New(Actions{})
	p.SetOpen(true)
	hist := sampleHistories()
	snap := sampleSnapshot()
	snap.Network.AvailableAdapters[0] = "en0"
	snap.Network.AvailableAdapters[1] = "en5"
	snap.Network.AdapterCount = 2
	const gib = uint64(1) << 30
	snap.Disk.PrimaryMount = "/"
	snap.Disk.VolumeCount = 2
	snap.Disk.Volumes[0] = collector.DiskVolume{Mount: "/", TotalBytes: 512 * gib, UsedBytes: 384 * gib, FreeBytes: 128 * gib, UsedPercent: 75}
	snap.Disk.Volumes[1] = collector.DiskVolume{Mount: "/Volumes/Work", Label: "Work", TotalBytes: 1000 * gib, UsedBytes: 400 * gib, FreeBytes: 600 * gib, UsedPercent: 40}
	ps := sampleProcesses()
	p.ApplyHistories(&snap, hist)
	p.ApplyProcesses(&ps)

	b.ReportAllocs()
	for b.Loop() {
		p.ApplyHistories(&snap, hist)
		p.ApplyProcesses(&ps)
	}
}

func BenchmarkPanelWarmPaint(b *testing.B) {
	p := New(Actions{})
	p.SetOpen(true)
	hist := sampleHistories()
	snap := sampleSnapshot()
	snap.Network.AvailableAdapters[0] = "en0"
	snap.Network.AvailableAdapters[1] = "en5"
	snap.Network.AdapterCount = 2
	const gib = uint64(1) << 30
	snap.Disk.PrimaryMount = "/"
	snap.Disk.VolumeCount = 2
	snap.Disk.Volumes[0] = collector.DiskVolume{Mount: "/", TotalBytes: 512 * gib, UsedBytes: 384 * gib, FreeBytes: 128 * gib, UsedPercent: 75}
	snap.Disk.Volumes[1] = collector.DiskVolume{Mount: "/Volumes/Work", Label: "Work", TotalBytes: 1000 * gib, UsedBytes: 400 * gib, FreeBytes: 600 * gib, UsedPercent: 40}
	ps := sampleProcesses()
	p.ApplyHistories(&snap, hist)
	p.ApplyProcesses(&ps)

	drv, err := app.NewDriver(p.WindowConfig(app.StatusAnchor{}, nil, nil, nil), nil)
	if err != nil {
		b.Fatal(err)
	}
	defer drv.Close()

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

func TestPanelSetCatalogHotSwitch(t *testing.T) {
	t.Parallel()

	p := New(Actions{})
	snap := sampleSnapshot()
	hist := sampleHistories()
	ps := sampleProcesses()

	session := openHeadlessPanel(t, p, nil, nil, nil)
	p.ApplyHistories(&snap, hist)
	p.ApplyProcesses(&ps)

	// Hot-switch to Simplified Chinese and verify every tab renders cleanly.
	p.SetCatalog(i18n.ZH)
	if p.Catalog() != i18n.ZH {
		t.Fatalf("Catalog() = %v, want ZH", p.Catalog().Code)
	}
	if err := session.Frame(); err != nil {
		t.Fatalf("ZH All tab Frame: %v", err)
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("ZH All tab layout check failed: %v", err)
	}
	assertTextsPresent(t, session, "设置", "总览", "CPU", "内存", "网络", "磁盘", "运行 3d 04h 12m", "8 核")

	p.SetTab(TabCPU)
	if err := session.Frame(); err != nil {
		t.Fatalf("ZH CPU tab Frame: %v", err)
	}
	assertTextsPresent(t, session, "进程排行", "CPU %")

	p.SetTab(TabNet)
	if err := session.Frame(); err != nil {
		t.Fatalf("ZH Net tab Frame: %v", err)
	}
	assertTextsPresent(t, session, "连接信息", "局域网 IP", "网络接口", "累计下载", "累计上传", "en0 · 在线")

	p.SetTab(TabDisk)
	if err := session.Frame(); err != nil {
		t.Fatalf("ZH Disk tab Frame: %v", err)
	}
	assertTextsPresent(t, session, "存储详情", "已用", "可用", "读取", "写入")

	// Nil catalog resets cleanly back to EN.
	p.SetTab(TabAll)
	p.SetCatalog(nil)
	if p.Catalog() != i18n.EN {
		t.Fatalf("SetCatalog(nil) = %v, want EN", p.Catalog().Code)
	}
	if err := session.Frame(); err != nil {
		t.Fatalf("EN restored Frame: %v", err)
	}
	assertTextsPresent(t, session, "Settings", "All", "Mem", "Net", "Disk")
}

func TestPanelApplySteadyStateZeroAllocsZH(t *testing.T) {
	p := New(Actions{})
	p.SetCatalog(i18n.ZH)
	p.SetOpen(true)
	hist := sampleHistories()
	snap := sampleSnapshot()
	snap.Network.AvailableAdapters[0] = "en0"
	snap.Network.AvailableAdapters[1] = "en5"
	snap.Network.AdapterCount = 2
	const gib = uint64(1) << 30
	snap.Disk.PrimaryMount = "/"
	snap.Disk.VolumeCount = 2
	snap.Disk.Volumes[0] = collector.DiskVolume{Mount: "/", TotalBytes: 512 * gib, UsedBytes: 384 * gib, FreeBytes: 128 * gib, UsedPercent: 75}
	snap.Disk.Volumes[1] = collector.DiskVolume{Mount: "/Volumes/Work", Label: "Work", TotalBytes: 1000 * gib, UsedBytes: 400 * gib, FreeBytes: 600 * gib, UsedPercent: 40}
	ps := sampleProcesses()
	p.ApplyHistories(&snap, hist)
	p.ApplyProcesses(&ps)

	allocs := testing.AllocsPerRun(500, func() {
		p.ApplyHistories(&snap, hist)
		p.ApplyProcesses(&ps)
	})
	if allocs != 0 {
		t.Fatalf("steady-state ZH ApplyHistories+ApplyProcesses allocs = %v, want 0", allocs)
	}
}

func TestPanelNetUnitSwitchAndPinnedOffline(t *testing.T) {
	t.Parallel()

	var (
		selectedUnits []model.NetUnit
		selectedNICs  []string
	)
	p := New(Actions{
		OnSelectNetUnit: func(u model.NetUnit) { selectedUnits = append(selectedUnits, u) },
		OnSelectNIC:     func(name string) { selectedNICs = append(selectedNICs, name) },
	})
	p.SetOpen(true)
	p.SetPinnedNIC("en5")

	snap := sampleSnapshot()
	snap.Network.UploadBytesPerSec = 1_500_000    // 12.0 Mbps
	snap.Network.DownloadBytesPerSec = 12_500_000 // 100.0 Mbps
	snap.Network.AvailableAdapters[0] = "en0"
	snap.Network.AvailableAdapters[1] = "en5"
	snap.Network.AdapterCount = 2
	snap.Network.PinnedOffline = true
	snap.Network.LocalIP = netip.Addr{}
	snap.Network.InterfaceName = "en5"

	p.ApplyHistories(&snap, sampleHistories())
	p.SetTab(TabNet)

	session := openHeadlessPanel(t, p, nil, nil, nil)
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("TabNet pinned-offline layout not clean: %v", err)
	}
	assertTextsPresent(t, session, "Pinned adapter offline", "Switch to Auto", "B/s", "bps")

	// Click "bps" -> formats rates in bps and triggers OnSelectNetUnit(NetUnitBits).
	if err := session.ClickLabel("bps"); err != nil {
		t.Fatalf("ClickLabel(bps): %v", err)
	}
	if p.NetUnit() != model.NetUnitBits {
		t.Fatalf("NetUnit() = %v, want NetUnitBits", p.NetUnit())
	}
	if len(selectedUnits) != 1 || selectedUnits[0] != model.NetUnitBits {
		t.Fatalf("OnSelectNetUnit = %v, want [bits]", selectedUnits)
	}
	assertTextsPresent(t, session, "↓ 100.0 Mbps", "↑ 12.0 Mbps")

	// Click "Switch to Auto" -> clears pinned NIC and invokes OnSelectNIC("").
	if err := session.ClickLabel("Switch to Auto"); err != nil {
		t.Fatalf("ClickLabel(Switch to Auto): %v", err)
	}
	if p.PinnedNIC() != "" {
		t.Fatalf("PinnedNIC() = %q, want empty", p.PinnedNIC())
	}
	if len(selectedNICs) != 1 || selectedNICs[0] != "" {
		t.Fatalf("OnSelectNIC = %v, want [\"\"]", selectedNICs)
	}

	// Verify ZH localization on TabNet pinned offline banner stays clean.
	p.SetCatalog(i18n.ZH)
	if err := session.Frame(); err != nil {
		t.Fatalf("ZH TabNet Frame(): %v", err)
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("ZH TabNet pinned-offline layout not clean: %v", err)
	}
	assertTextsPresent(t, session, i18n.ZH.NetPinnedOffline, i18n.ZH.NetSwitchToAuto)
}

func TestPanelMultiVolumeDiskListAndClickPin(t *testing.T) {
	t.Parallel()

	var pinnedVolumes []string
	p := New(Actions{
		OnSelectPrimaryVolume: func(mount string) {
			pinnedVolumes = append(pinnedVolumes, mount)
		},
	})
	p.SetOpen(true)

	const gib = uint64(1) << 30
	snap := sampleSnapshot()
	snap.Disk.PrimaryIndex = 0
	snap.Disk.PrimaryMount = "/"
	snap.Disk.PinnedFallback = true
	snap.Disk.VolumeCount = 3
	snap.Disk.Volumes[0] = collector.DiskVolume{Mount: "/", TotalBytes: 512 * gib, UsedBytes: 384 * gib, FreeBytes: 128 * gib, UsedPercent: 75}
	snap.Disk.Volumes[1] = collector.DiskVolume{Mount: "/Volumes/Work", Label: "Work", TotalBytes: 1000 * gib, UsedBytes: 400 * gib, FreeBytes: 600 * gib, UsedPercent: 40}
	snap.Disk.Volumes[2] = collector.DiskVolume{Mount: "/Volumes/Media", Label: "Media", TotalBytes: 2000 * gib, UsedBytes: 1800 * gib, FreeBytes: 200 * gib, UsedPercent: 90}

	p.ApplyHistories(&snap, sampleHistories())
	p.SetTab(TabDisk)

	session := openHeadlessPanel(t, p, nil, nil, nil)
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("TabDisk multi-volume layout not clean: %v", err)
	}
	assertTextsPresent(t, session,
		"Volumes", i18n.EN.VolumeClickHint, "Primary", "/", "/Volumes/Work", "/Volumes/Media",
		i18n.EN.VolumeFallbackHint,
	)

	// Clicking "/Volumes/Work" triggers OnSelectPrimaryVolume("/Volumes/Work").
	if err := session.ClickLabel("/Volumes/Work"); err != nil {
		t.Fatalf("ClickLabel(/Volumes/Work): %v", err)
	}
	if len(pinnedVolumes) != 1 || pinnedVolumes[0] != "/Volumes/Work" {
		t.Fatalf("OnSelectPrimaryVolume = %v, want [/Volumes/Work]", pinnedVolumes)
	}

	// Verify 8 volumes (MaxDiskVolumes) render cleanly with scroll.
	snap.Disk.VolumeCount = collector.MaxDiskVolumes
	for i := range collector.MaxDiskVolumes {
		snap.Disk.Volumes[i] = collector.DiskVolume{
			Mount:       "/Volumes/Disk" + string(rune('A'+i)),
			TotalBytes:  500 * gib,
			UsedBytes:   uint64(i+1) * 50 * gib,
			FreeBytes:   500*gib - uint64(i+1)*50*gib,
			UsedPercent: float32((i + 1) * 10),
		}
	}
	p.ApplyHistories(&snap, sampleHistories())
	if err := session.Frame(); err != nil {
		t.Fatalf("8-volume TabDisk Frame(): %v", err)
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("8-volume TabDisk layout not clean: %v", err)
	}
}

func TestPanelBatteryStrip_WithAndWithoutBattery_ENAndZH(t *testing.T) {
	t.Parallel()

	t.Run("WithoutBattery renders nothing", func(t *testing.T) {
		t.Parallel()
		p := New(Actions{})
		p.SetOpen(true)
		snap := sampleSnapshot()
		snap.Battery = collector.BatteryMetrics{Present: false}
		p.ApplyHistories(&snap, sampleHistories())

		session := openHeadlessPanel(t, p, nil, nil, nil)
		if err := session.Expect("layout", "clean"); err != nil {
			t.Fatalf("WithoutBattery EN layout not clean: %v", err)
		}
		if err := session.Expect("named"); err != nil {
			t.Fatalf("WithoutBattery EN controls not named: %v", err)
		}
		for _, label := range []string{
			i18n.EN.OpenCPUTab,
			i18n.EN.OpenGPUTab,
			i18n.EN.OpenMemTab,
			i18n.EN.OpenNetTab,
			i18n.EN.OpenDiskTab,
		} {
			if _, ok := session.AccessByRole(gfx.RoleButton, label); !ok {
				t.Fatalf("overview EN missing clickable tile button %q", label)
			}
		}
		for _, txt := range session.Texts() {
			if txt == "›" {
				t.Fatal("overview EN unexpectedly rendered legacy text chevron \"›\"")
			}
		}
		if session.HasText(i18n.EN.MetricBattery) {
			t.Fatalf("WithoutBattery rendered %q text unexpectedly", i18n.EN.MetricBattery)
		}
		if _, ok := session.AccessByRole(gfx.RoleProgressBar, i18n.EN.ProgressBatteryLevel); ok {
			t.Fatalf("WithoutBattery rendered Battery Level progress bar unexpectedly")
		}

		p.SetCatalog(i18n.ZH)
		if err := session.Frame(); err != nil {
			t.Fatalf("WithoutBattery ZH Frame: %v", err)
		}
		if err := session.Expect("layout", "clean"); err != nil {
			t.Fatalf("WithoutBattery ZH layout not clean: %v", err)
		}
		if err := session.Expect("named"); err != nil {
			t.Fatalf("WithoutBattery ZH controls not named: %v", err)
		}
		for _, label := range []string{
			i18n.ZH.OpenCPUTab,
			i18n.ZH.OpenGPUTab,
			i18n.ZH.OpenMemTab,
			i18n.ZH.OpenNetTab,
			i18n.ZH.OpenDiskTab,
		} {
			if _, ok := session.AccessByRole(gfx.RoleButton, label); !ok {
				t.Fatalf("overview ZH missing clickable tile button %q", label)
			}
		}
		for _, txt := range session.Texts() {
			if txt == "›" {
				t.Fatal("overview ZH unexpectedly rendered legacy text chevron \"›\"")
			}
		}
		if session.HasText(i18n.ZH.MetricBattery) {
			t.Fatalf("WithoutBattery ZH rendered %q text unexpectedly", i18n.ZH.MetricBattery)
		}
	})

	t.Run("WithBattery states EN and ZH", func(t *testing.T) {
		t.Parallel()

		p := New(Actions{})
		p.SetOpen(true)
		hist := sampleHistories()
		session := openHeadlessPanel(t, p, nil, nil, nil)

		cases := []struct {
			name        string
			cat         *i18n.Catalog
			battery     collector.BatteryMetrics
			wantTexts   []string
			forbidTexts []string
			wantLevel   theme.LoadLevel
		}{
			{
				name: "discharging EN with time and watts",
				cat:  i18n.EN,
				battery: collector.BatteryMetrics{
					Present:          true,
					Discharging:      true,
					Percent:          64,
					RemainingSeconds: 4*3600 + 20*60,
					PowerMilliwatts:  14200,
					HasPowerRate:     true,
				},
				wantTexts:   []string{"Battery", "On Battery", "64%", "4h 20m left · 14.2 W"},
				forbidTexts: []string{"-1", "0.0 W"},
				wantLevel:   theme.LoadNormal,
			},
			{
				name: "charging ZH with time and watts",
				cat:  i18n.ZH,
				battery: collector.BatteryMetrics{
					Present:          true,
					ACOnline:         true,
					Charging:         true,
					Percent:          72,
					RemainingSeconds: 45 * 60,
					PowerMilliwatts:  28500,
					HasPowerRate:     true,
				},
				wantTexts:   []string{"电池", "充电中", "72%", "剩余 45m · 28.5 W"},
				forbidTexts: []string{"-1", "0.0 W"},
				wantLevel:   theme.LoadNormal,
			},
			{
				name: "full EN omits unknown time and unavailable watts",
				cat:  i18n.EN,
				battery: collector.BatteryMetrics{
					Present:          true,
					ACOnline:         true,
					Percent:          100,
					RemainingSeconds: -1,
					PowerMilliwatts:  0,
					HasPowerRate:     false,
				},
				wantTexts:   []string{"Battery", "Full", "100%"},
				forbidTexts: []string{"-1", "0.0 W", "left", "·"},
				wantLevel:   theme.LoadNormal,
			},
			{
				name: "plugged in ZH omits sub-0.1W power",
				cat:  i18n.ZH,
				battery: collector.BatteryMetrics{
					Present:          true,
					ACOnline:         true,
					Percent:          80,
					RemainingSeconds: -1,
					PowerMilliwatts:  25, // rounds to 0.0 W -> must be omitted
					HasPowerRate:     true,
				},
				wantTexts:   []string{"电池", "已接电源", "80%"},
				forbidTexts: []string{"-1", "0.0 W", "剩余"},
				wantLevel:   theme.LoadNormal,
			},
			{
				name: "low battery critical discharging EN with watts only",
				cat:  i18n.EN,
				battery: collector.BatteryMetrics{
					Present:          true,
					Discharging:      true,
					Percent:          12,
					RemainingSeconds: -1,
					PowerMilliwatts:  16400,
					HasPowerRate:     true,
				},
				wantTexts:   []string{"Battery", "On Battery", "12%", "16.4 W"},
				forbidTexts: []string{"-1", "left", "·"},
				wantLevel:   theme.LoadCritical,
			},
			{
				name: "low battery warning discharging EN with time only",
				cat:  i18n.EN,
				battery: collector.BatteryMetrics{
					Present:          true,
					Discharging:      true,
					Percent:          28,
					RemainingSeconds: 95 * 60,
					HasPowerRate:     false,
				},
				wantTexts:   []string{"Battery", "On Battery", "28%", "1h 35m left"},
				forbidTexts: []string{"0.0 W", "·"},
				wantLevel:   theme.LoadWarning,
			},
			{
				name: "low battery charging stays healthy green",
				cat:  i18n.EN,
				battery: collector.BatteryMetrics{
					Present:          true,
					ACOnline:         true,
					Charging:         true,
					Percent:          10,
					RemainingSeconds: 50 * 60,
					PowerMilliwatts:  45000,
					HasPowerRate:     true,
				},
				wantTexts: []string{"Battery", "Charging", "10%", "50m left · 45.0 W"},
				wantLevel: theme.LoadNormal,
			},
		}

		for _, tc := range cases {
			p.SetCatalog(tc.cat)
			snap := sampleSnapshot()
			snap.Battery = tc.battery
			p.ApplyHistories(&snap, hist)

			if p.batteryLevel != tc.wantLevel {
				t.Errorf("%s: batteryLevel = %v, want %v", tc.name, p.batteryLevel, tc.wantLevel)
			}
			if err := session.Frame(); err != nil {
				t.Fatalf("%s: Frame() error = %v", tc.name, err)
			}
			if err := session.Expect("layout", "clean"); err != nil {
				t.Fatalf("%s: layout not clean: %v", tc.name, err)
			}
			if err := session.Expect("named"); err != nil {
				t.Fatalf("%s: controls not named: %v", tc.name, err)
			}
			for _, label := range []string{
				tc.cat.OpenCPUTab,
				tc.cat.OpenGPUTab,
				tc.cat.OpenMemTab,
				tc.cat.OpenNetTab,
				tc.cat.OpenDiskTab,
			} {
				if _, ok := session.AccessByRole(gfx.RoleButton, label); !ok {
					t.Errorf("%s: overview missing clickable tile button %q", tc.name, label)
				}
			}
			if _, ok := session.AccessByRole(gfx.RoleButton, tc.cat.MetricBattery); ok {
				t.Errorf("%s: Battery strip must not register as a clickable overview tile button", tc.name)
			}
			assertTextsPresent(t, session, tc.wantTexts...)
			for _, bad := range tc.forbidTexts {
				if strings.Contains(p.batteryMetaText, bad) {
					t.Errorf("%s: batteryMetaText %q contains forbidden %q", tc.name, p.batteryMetaText, bad)
				}
			}
			bar, ok := session.AccessByRole(gfx.RoleProgressBar, tc.cat.ProgressBatteryLevel)
			if !ok || !bar.Range.Set || math.Abs(bar.Range.Now-float64(tc.battery.Percent)) > 0.5 {
				t.Errorf("%s: battery progress bar = (%+v, ok=%v), want ~%.1f", tc.name, bar, ok, tc.battery.Percent)
			}
		}
	})
}

func TestPanelBatterySteadyStateZeroAllocs(t *testing.T) {
	for _, cat := range []*i18n.Catalog{i18n.EN, i18n.ZH} {
		for _, present := range []bool{false, true} {
			name := cat.Code + "_WithoutBattery"
			if present {
				name = cat.Code + "_WithBattery"
			}
			t.Run(name, func(t *testing.T) {
				p := New(Actions{})
				p.SetCatalog(cat)
				p.SetOpen(true)
				hist := sampleHistories()
				snap := sampleSnapshot()
				if present {
					snap.Battery = collector.BatteryMetrics{
						Present:          true,
						Discharging:      true,
						Percent:          64,
						RemainingSeconds: 4*3600 + 20*60,
						PowerMilliwatts:  14200,
						HasPowerRate:     true,
					}
				}
				p.ApplyHistories(&snap, hist)

				applyAllocs := testing.AllocsPerRun(500, func() {
					p.ApplyHistories(&snap, hist)
				})
				if applyAllocs != 0 {
					t.Fatalf("%s ApplyHistories allocated %.2f allocs/op, want 0", name, applyAllocs)
				}

				drv, err := app.NewDriver(p.WindowConfig(app.StatusAnchor{}, nil, nil, nil), nil)
				if err != nil {
					t.Fatal(err)
				}
				defer drv.Close()

				if err := drv.Paint(); err != nil {
					t.Fatal(err)
				}
				paintAllocs := testing.AllocsPerRun(50, func() {
					if err := drv.Paint(); err != nil {
						t.Fatal(err)
					}
				})
				if paintAllocs != 0 {
					t.Fatalf("%s warm Paint allocated %.2f allocs/op, want 0", name, paintAllocs)
				}
			})
		}
	}
}

func TestPanelGPUTab_MultiGPUUnifiedUnavailableAndOverviewClick(t *testing.T) {
	t.Parallel()

	var selectedGPU string
	p := New(Actions{
		OnSelectGPU: func(id string) {
			selectedGPU = id
		},
	})
	session := openHeadlessPanel(t, p, nil, nil, nil)
	hist := sampleHistories()
	snap := sampleSnapshot()
	p.ApplyHistories(&snap, hist)

	// Overview GPU tile exposes accessible VRAM ProgressBar AND clicking still jumps to TabGPU.
	if err := session.Frame(); err != nil {
		t.Fatalf("overview Frame(): %v", err)
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("overview layout not clean: %v", err)
	}
	if vramBar, ok := session.AccessByRole(gfx.RoleProgressBar, i18n.EN.ProgressVRAMUsage); !ok || !vramBar.Range.Set || math.Abs(vramBar.Range.Now-33.33) > 0.5 {
		t.Fatalf("TabAll VRAM ProgressBar = (%+v, ok=%v), want ~33.3", vramBar, ok)
	}
	if err := session.ClickLabel(i18n.EN.OpenGPUTab); err != nil {
		t.Fatalf("ClickLabel(OpenGPUTab): %v", err)
	}
	if p.Tab() != TabGPU {
		t.Fatalf("Tab() after GPU overview click = %v, want TabGPU", p.Tab())
	}

	// Render TabGPU with multi-GPU discrete adapter in EN and ZH.
	for _, cat := range []*i18n.Catalog{i18n.EN, i18n.ZH} {
		p.SetCatalog(cat)
		if err := session.Frame(); err != nil {
			t.Fatalf("TabGPU multi-GPU %s Frame(): %v", cat.Code, err)
		}
		if err := session.Expect("layout", "clean"); err != nil {
			t.Fatalf("TabGPU multi-GPU %s layout not clean: %v", cat.Code, err)
		}
		if err := session.Expect("named"); err != nil {
			t.Fatalf("TabGPU multi-GPU %s named check failed: %v", cat.Code, err)
		}
		if vramBar, ok := session.AccessByRole(gfx.RoleProgressBar, cat.ProgressVRAMUsage); !ok || !vramBar.Range.Set || math.Abs(vramBar.Range.Now-33.33) > 0.5 {
			t.Fatalf("TabGPU %s VRAM ProgressBar = (%+v, ok=%v), want ~33.3", cat.Code, vramBar, ok)
		}
		assertTextsPresent(t, session, cat.MetricGPU, "36.5%", "NVIDIA GeForce RTX 4070", "4.0 / 12.0 GB", cat.RowSharedMemory)
	}

	// Trigger UI GPU selection callback.
	p.selectGPUFromUI("0x000000000000beef")
	if selectedGPU != "0x000000000000beef" || p.PinnedGPU() != "0x000000000000beef" {
		t.Fatalf("selectGPUFromUI = (%q, pinned=%q), want 0x000000000000beef", selectedGPU, p.PinnedGPU())
	}
	p.SetPinnedGPU("")
	if p.PinnedGPU() != "" {
		t.Fatalf("SetPinnedGPU(\"\") left pinned=%q", p.PinnedGPU())
	}

	// Apple Silicon unified memory single-GPU rendering.
	unifiedSnap := sampleSnapshot()
	unifiedSnap.GPU = collector.GPUMetrics{
		Adapters: [collector.MaxGPUs]collector.GPUAdapterMetrics{
			{
				ID:              "0x100000691",
				Name:            "Apple M5 Pro",
				UtilPercent:     18.2,
				VRAMUsedBytes:   765 * (1 << 20),
				VRAMTotalBytes:  0,
				SharedUsedBytes: 9 * (1 << 30),
				CoreCount:       20,
				Engines: [collector.MaxGPUEngines]collector.GPUEngineUsage{
					{Kind: collector.GPUEngineRenderer, UtilPercent: 18},
					{Kind: collector.GPUEngineTiler, UtilPercent: 7},
				},
				EngineCount: 2,
				IsDiscrete:  false,
				Valid:       true,
			},
		},
		Count:       1,
		ActiveIndex: 0,
		Available:   true,
	}
	p.SetCatalog(i18n.EN)
	p.ApplyHistories(&unifiedSnap, hist)
	if err := session.Frame(); err != nil {
		t.Fatalf("TabGPU unified Frame(): %v", err)
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("TabGPU unified layout not clean: %v", err)
	}
	assertTextsPresent(t, session, "Apple M5 Pro", "20 cores", "18.2%", "Render", "Tiler", i18n.EN.RowUnifiedGPUMem)
	if session.HasText(i18n.EN.RowDedicatedVRAM) {
		t.Errorf("unified GPU tab unexpectedly rendered %q", i18n.EN.RowDedicatedVRAM)
	}
	if session.HasText(i18n.EN.RowSharedMemory) {
		t.Errorf("unified GPU tab unexpectedly rendered misleading %q row", i18n.EN.RowSharedMemory)
	}
	if _, ok := session.AccessByRole(gfx.RoleProgressBar, i18n.EN.ProgressVRAMUsage); ok {
		t.Errorf("unified GPU tab unexpectedly rendered VRAM ProgressBar")
	}

	// Switch to TabAll with Apple Silicon unified GPU and verify overview row.
	p.SetTab(TabAll)
	if err := session.Frame(); err != nil {
		t.Fatalf("TabAll unified Frame(): %v", err)
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("TabAll unified layout not clean: %v", err)
	}
	assertTextsPresent(t, session, "20C", "Apple M5 Pro", "Render", "Tiler", i18n.EN.RowUnifiedGPUMem)
	p.SetTab(TabGPU)

	// Unavailable GPU placeholder in EN & ZH.
	unavailSnap := sampleSnapshot()
	unavailSnap.GPU = collector.GPUMetrics{}
	for _, cat := range []*i18n.Catalog{i18n.EN, i18n.ZH} {
		p.SetCatalog(cat)
		p.ApplyHistories(&unavailSnap, hist)
		if err := session.Frame(); err != nil {
			t.Fatalf("TabGPU unavailable %s Frame(): %v", cat.Code, err)
		}
		if err := session.Expect("layout", "clean"); err != nil {
			t.Fatalf("TabGPU unavailable %s layout not clean: %v", cat.Code, err)
		}
		assertTextsPresent(t, session, cat.GPUUnavailable)
	}
}

func sampleGPUProcesses() collector.ProcessSnapshot {
	const gib = uint64(1) << 30
	const mib = uint64(1) << 20
	ps := sampleProcesses()
	ps.GPUSupported = true
	ps.TopGPUCount = 5
	ps.TopGPU = [collector.MaxTopProcesses]collector.ProcessEntry{
		{PID: 1001, Name: "Cyberpunk2077.exe", VRAMBytes: 6*gib + 400*mib},
		{PID: 1002, Name: "dwm.exe", VRAMBytes: 720 * mib},
		{PID: 1003, Name: "chrome.exe", VRAMBytes: 512 * mib},
		{PID: 1004, Name: "obs64.exe", VRAMBytes: 380 * mib},
		{PID: 1005, Name: "Code.exe", VRAMBytes: 210 * mib},
	}
	return ps
}

func TestPanelGPUTab_WindowsVRAMProcessesAndOverflow_ENAndZH(t *testing.T) {
	t.Parallel()

	p := New(Actions{})
	p.SetOpen(true)
	hist := sampleHistories()
	snap := sampleSnapshot()
	ps := sampleGPUProcesses()
	p.ApplyHistories(&snap, hist)
	p.SetTab(TabGPU)

	// First ApplyProcesses on TabGPU reports changed=true, repeat reports false.
	if !p.ApplyProcesses(&ps) {
		t.Fatal("first ApplyProcesses on TabGPU = false, want true")
	}
	if p.ApplyProcesses(&ps) {
		t.Fatal("unchanged ApplyProcesses on TabGPU = true, want false")
	}
	// Mutating only TopCPU must not trigger TabGPU repaint.
	cpuOnly := ps
	cpuOnly.TopCPU[0].CPUPercent = 99.0
	if p.ApplyProcesses(&cpuOnly) {
		t.Fatal("TopCPU-only update on TabGPU = true, want false")
	}
	// Mutating TopGPU triggers repaint once.
	gpuUpdated := cpuOnly
	gpuUpdated.TopGPU[0].VRAMBytes += 256 << 20
	if !p.ApplyProcesses(&gpuUpdated) {
		t.Fatal("TopGPU update on TabGPU = false, want true")
	}

	session := openHeadlessPanel(t, p, nil, nil, nil)
	for _, cat := range []*i18n.Catalog{i18n.EN, i18n.ZH} {
		p.SetCatalog(cat)
		if err := session.Frame(); err != nil {
			t.Fatalf("TabGPU Windows VRAM %s Frame(): %v", cat.Code, err)
		}
		if err := session.Expect("layout", "clean"); err != nil {
			t.Fatalf("TabGPU Windows VRAM %s layout not clean: %v", cat.Code, err)
		}
		if err := session.Expect("named"); err != nil {
			t.Fatalf("TabGPU Windows VRAM %s controls not named: %v", cat.Code, err)
		}
		assertTextsPresent(t, session,
			cat.MetricGPU,
			cat.GPUEngine3D, cat.GPUEngineCompute, cat.GPUEngineDecode, cat.GPUEngineCopy,
			cat.RowDedicatedVRAM, "33%",
			cat.SectionTopVRAMProcesses, cat.ProcessUnitVRAM,
			"Cyberpunk2077.exe", "dwm.exe", "Code.exe",
		)
	}

	// ClearProcesses clears GPU process cache cleanly.
	p.ClearProcesses()
	if p.gpuProcSupported || p.gpuProcCount != 0 {
		t.Fatalf("ClearProcesses left GPU procs: supported=%v count=%d", p.gpuProcSupported, p.gpuProcCount)
	}
}

func TestPanelHeadlessWorstCaseOverflow_TabAllBatteryAndTabGPUUnifiedProcs(t *testing.T) {
	t.Parallel()

	t.Run("TabAll_Battery_32Cores_4Engines_DedicatedVRAM", func(t *testing.T) {
		t.Parallel()
		p := New(Actions{})
		p.SetOpen(true)
		hist := sampleHistories()
		snap := sampleSnapshot()
		cores := make([]float32, 32)
		for i := range cores {
			cores[i] = float32((i * 11) % 100)
		}
		snap.CPU.SetCores(cores)
		snap.Battery = collector.BatteryMetrics{
			Present:          true,
			Discharging:      true,
			Percent:          64,
			RemainingSeconds: 4*3600 + 20*60,
			PowerMilliwatts:  14200,
			HasPowerRate:     true,
		}
		p.ApplyHistories(&snap, hist)

		session := openHeadlessPanel(t, p, nil, nil, nil)
		for _, cat := range []*i18n.Catalog{i18n.EN, i18n.ZH} {
			p.SetCatalog(cat)
			if err := session.Frame(); err != nil {
				t.Fatalf("TabAll worst-case %s Frame(): %v", cat.Code, err)
			}
			if err := session.Expect("layout", "clean"); err != nil {
				t.Fatalf("TabAll worst-case %s layout not clean: %v", cat.Code, err)
			}
			if err := session.Expect("named"); err != nil {
				t.Fatalf("TabAll worst-case %s controls not named: %v", cat.Code, err)
			}
		}
	})

	t.Run("TabGPU_ZeroDedicatedVRAM_GPUSupported_5Procs", func(t *testing.T) {
		t.Parallel()
		p := New(Actions{})
		p.SetOpen(true)
		p.SetTab(TabGPU)
		hist := sampleHistories()
		snap := sampleSnapshot()
		snap.GPU.Adapters[0].VRAMTotalBytes = 0
		snap.GPU.Adapters[0].VRAMUsedBytes = 2 * (1 << 30)
		snap.GPU.Adapters[0].IsDiscrete = false
		ps := sampleGPUProcesses()
		p.ApplyHistories(&snap, hist)
		p.ApplyProcesses(&ps)

		session := openHeadlessPanel(t, p, nil, nil, nil)
		for _, cat := range []*i18n.Catalog{i18n.EN, i18n.ZH} {
			p.SetCatalog(cat)
			if err := session.Frame(); err != nil {
				t.Fatalf("TabGPU zero-VRAM+5procs %s Frame(): %v", cat.Code, err)
			}
			if err := session.Expect("layout", "clean"); err != nil {
				t.Fatalf("TabGPU zero-VRAM+5procs %s layout not clean: %v", cat.Code, err)
			}
			if err := session.Expect("named"); err != nil {
				t.Fatalf("TabGPU zero-VRAM+5procs %s controls not named: %v", cat.Code, err)
			}
			if session.HasText(cat.RowSharedMemory) {
				t.Errorf("TabGPU zero-VRAM %s unexpectedly rendered %q", cat.Code, cat.RowSharedMemory)
			}
		}
	})
}

func TestPanelGPUTab_SteadyStateZeroAllocs(t *testing.T) {
	p := New(Actions{})
	p.SetOpen(true)
	p.SetTab(TabGPU)
	hist := sampleHistories()
	snap := sampleSnapshot()
	ps := sampleGPUProcesses()
	p.ApplyHistories(&snap, hist)
	p.ApplyProcesses(&ps)

	applyAllocs := testing.AllocsPerRun(500, func() {
		p.ApplyHistories(&snap, hist)
		if p.ApplyProcesses(&ps) {
			t.Fatal("unchanged ApplyProcesses on TabGPU returned true")
		}
	})
	if applyAllocs != 0 {
		t.Fatalf("TabGPU ApplyHistories+ApplyProcesses allocated %.2f allocs/op, want 0", applyAllocs)
	}

	drv, err := app.NewDriver(p.WindowConfig(app.StatusAnchor{}, nil, nil, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer drv.Close()

	if err := drv.Paint(); err != nil {
		t.Fatal(err)
	}
	paintAllocs := testing.AllocsPerRun(50, func() {
		if err := drv.Paint(); err != nil {
			t.Fatal(err)
		}
	})
	if paintAllocs != 0 {
		t.Fatalf("TabGPU warm Paint allocated %.2f allocs/op, want 0", paintAllocs)
	}
}

func TestPanelSetDarkAndBackdropFallback(t *testing.T) {
	t.Parallel()

	p := New(Actions{})
	p.SetOpen(true)
	snap := sampleSnapshot()
	snap.Battery = collector.BatteryMetrics{
		Present:     true,
		Discharging: true,
		Percent:     28, // warning tier
	}
	p.ApplyHistories(&snap, sampleHistories())

	if !p.Dark() {
		t.Fatal("new panel Dark() = false, want true")
	}
	if p.SetDark(true) {
		t.Fatal("SetDark(true) when already dark = true, want false")
	}

	inv := new(app.Invalidator)
	cfg := p.WindowConfig(app.StatusAnchor{}, inv, nil, nil)
	if cfg.WindowBackdrop == nil || cfg.WindowBackdrop().Kind != app.BackdropAcrylic || !cfg.WindowBackdrop().Dark {
		t.Fatal("dark WindowBackdrop mismatch")
	}
	if cfg.OnBackdropChange == nil {
		t.Fatal("OnBackdropChange callback must be attached")
	}

	// Switch to light mode while backdrop is active.
	if !p.SetDark(false) {
		t.Fatal("SetDark(false) = false, want true")
	}
	if p.Dark() {
		t.Fatal("Dark() = true after SetDark(false)")
	}
	light := theme.LightPalette()
	if p.theme.Background != light.PanelBackground {
		t.Errorf("light theme.Background = %+v, want translucent %+v", p.theme.Background, light.PanelBackground)
	}
	if p.cpuHeroColor != light.TextPrimary || p.cpuChartColor != light.LoadNormal || p.cpuSeries[0].Color != light.LoadNormal {
		t.Errorf("light CPU colors not refreshed: hero=%+v chart=%+v series=%+v", p.cpuHeroColor, p.cpuChartColor, p.cpuSeries[0].Color)
	}
	if p.gpuChartColor != light.AccentGPU || p.gpuSeries[0].Color != light.AccentGPU {
		t.Errorf("light GPU chart color not refreshed: %+v / %+v", p.gpuChartColor, p.gpuSeries[0].Color)
	}
	if p.gpuVRAMBarColor != light.AccentVRAM {
		t.Errorf("light GPU VRAM bar color = %+v, want %+v", p.gpuVRAMBarColor, light.AccentVRAM)
	}
	if p.memAccentColor != light.AccentMemory || p.memSeries[0].Color != light.AccentMemory {
		t.Errorf("light Memory color not refreshed")
	}
	if p.netSeries[0].Color != light.AccentDownload || p.netSeries[1].Color != light.AccentUpload {
		t.Errorf("light Network series colors not refreshed")
	}
	if p.diskHeroColor != light.LoadWarning || p.diskSeries[0].Color != light.AccentDiskRead || p.diskSeries[1].Color != light.AccentDiskWrite {
		t.Errorf("light Disk colors not refreshed")
	}
	if p.batteryHeroColor != light.LoadWarning || p.batteryStatusColor != light.LoadWarning {
		t.Errorf("light Battery warning colors = (%+v, %+v), want LoadWarning %+v", p.batteryHeroColor, p.batteryStatusColor, light.LoadWarning)
	}
	if cfg.WindowBackdrop().Dark {
		t.Error("WindowBackdrop().Dark = true after SetDark(false), want false")
	}

	// Deactivate backdrop -> opaque PanelBackgroundSolid fallback, preserved across SetDark.
	cfg.OnBackdropChange(false)
	if p.theme.Background != light.PanelBackgroundSolid {
		t.Errorf("light opaque fallback Background = %+v, want %+v", p.theme.Background, light.PanelBackgroundSolid)
	}
	if !p.SetDark(true) {
		t.Fatal("SetDark(true) = false, want true")
	}
	dark := theme.DarkPalette()
	if p.theme.Background != dark.PanelBackgroundSolid {
		t.Errorf("dark opaque fallback Background after SetDark(true) = %+v, want %+v", p.theme.Background, dark.PanelBackgroundSolid)
	}
	cfg.OnBackdropChange(true)
	if p.theme.Background != dark.PanelBackground {
		t.Errorf("dark translucent Background after backdrop restore = %+v, want %+v", p.theme.Background, dark.PanelBackground)
	}

	// Stale OnBackdropChange after OnClosed is ignored.
	cfg.OnClosed()
	cfg.OnBackdropChange(false)
	if p.theme.Background != dark.PanelBackground {
		t.Errorf("stale OnBackdropChange mutated Background after OnClosed: %+v", p.theme.Background)
	}

	// WindowConfig opened in light mode sets light ClearColor and light backdrop.
	p.SetDark(false)
	lightCfg := p.WindowConfig(app.StatusAnchor{}, nil, nil, nil)
	if wantClear := toAppColor(light.PanelBackgroundSolid); lightCfg.ClearColor != wantClear {
		t.Errorf("light WindowConfig ClearColor = %+v, want %+v", lightCfg.ClearColor, wantClear)
	}
	if lightCfg.WindowBackdrop().Dark {
		t.Error("light WindowConfig WindowBackdrop().Dark = true, want false")
	}
}

func TestPanelHeadlessLightModeAllTabsAndZeroAllocs(t *testing.T) {
	p := New(Actions{})
	p.SetDark(false)
	p.SetOpen(true)
	snap := sampleSnapshot()
	snap.Battery = collector.BatteryMetrics{
		Present:          true,
		Charging:         true,
		Percent:          82,
		RemainingSeconds: 45 * 60,
	}
	hist := sampleHistories()
	ps := sampleProcesses()
	p.ApplyHistories(&snap, hist)
	p.ApplyProcesses(&ps)

	session := openHeadlessPanel(t, p, nil, nil, nil)
	for _, tab := range allTabs {
		p.SetTab(tab)
		if err := session.Driver().Paint(); err != nil {
			t.Fatalf("light Paint(%v): %v", tab, err)
		}
		if err := session.Expect("layout", "clean"); err != nil {
			t.Fatalf("light layout not clean on %v: %v", tab, err)
		}
		if err := session.Expect("named"); err != nil {
			t.Fatalf("light controls not named on %v: %v", tab, err)
		}
	}

	// Steady-state 0 allocs/op in light mode for ApplyHistories + ApplyProcesses + SetDark color refresh.
	p.SetTab(TabCPU)
	applyAllocs := testing.AllocsPerRun(500, func() {
		p.ApplyHistories(&snap, hist)
		if p.ApplyProcesses(&ps) {
			t.Fatal("unchanged ApplyProcesses reported changed=true in light mode")
		}
	})
	if applyAllocs != 0 {
		t.Fatalf("light mode steady-state Apply allocated %.2f allocs/op, want 0", applyAllocs)
	}

	setDarkAllocs := testing.AllocsPerRun(200, func() {
		p.SetDark(true)
		p.SetDark(false)
	})
	if setDarkAllocs != 0 {
		t.Fatalf("Panel.SetDark toggle allocated %.2f allocs/op, want 0", setDarkAllocs)
	}

	drv, err := app.NewDriver(p.WindowConfig(app.StatusAnchor{}, nil, nil, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer drv.Close()
	if err := drv.Paint(); err != nil {
		t.Fatal(err)
	}
	paintAllocs := testing.AllocsPerRun(50, func() {
		if err := drv.Paint(); err != nil {
			t.Fatal(err)
		}
	})
	if paintAllocs != 0 {
		t.Fatalf("light mode warm Paint allocated %.2f allocs/op, want 0", paintAllocs)
	}
}

func TestPanelEscapeDismissalAndSelectPopupPriority(t *testing.T) {
	t.Parallel()

	closeCalls := 0
	p := New(Actions{
		OnClose: func() { closeCalls++ },
	})
	p.SetOpen(true)
	snap := sampleSnapshot()
	snap.Network.AvailableAdapters[0] = "en0"
	snap.Network.AvailableAdapters[1] = "en5"
	snap.Network.AdapterCount = 2
	p.ApplyHistories(&snap, sampleHistories())

	session := openHeadlessPanel(t, p, nil, nil, nil)

	// 1. Escape on TabAll invokes Actions.OnClose.
	if err := session.Keys("escape"); err != nil {
		t.Fatalf("Keys(escape) on TabAll: %v", err)
	}
	if closeCalls != 1 {
		t.Fatalf("closeCalls after Escape on TabAll = %d, want 1", closeCalls)
	}

	// 2. On TabNet with open NIC Select popup: first Escape closes popup without
	// calling OnClose; second Escape calls OnClose.
	p.SetTab(TabNet)
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame(TabNet): %v", err)
	}
	if err := session.ClickLabel(i18n.EN.SettingsNetAdapterLabel); err != nil {
		t.Fatalf("ClickLabel(Network Adapter): %v", err)
	}
	if _, ok := session.AccessByRole(gfx.RoleOption, "en5"); !ok {
		t.Fatalf("expected open NIC Select popup to expose option en5; tree:\n%s", strings.Join(session.Tree(""), "\n"))
	}
	if err := session.Keys("escape"); err != nil {
		t.Fatalf("first Escape with open NIC Select: %v", err)
	}
	if closeCalls != 1 {
		t.Fatalf("first Escape with open NIC Select unexpectedly called OnClose (closeCalls=%d)", closeCalls)
	}
	if _, ok := session.AccessByRole(gfx.RoleOption, "en5"); ok {
		t.Fatal("first Escape did not close NIC Select popup")
	}
	if err := session.Keys("escape"); err != nil {
		t.Fatalf("second Escape after closing NIC Select: %v", err)
	}
	if closeCalls != 2 {
		t.Fatalf("second Escape closeCalls = %d, want 2", closeCalls)
	}

	// 3. On TabGPU with open GPU Select popup: first Escape closes popup without
	// calling OnClose; second Escape calls OnClose.
	p.SetTab(TabGPU)
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame(TabGPU): %v", err)
	}
	if err := session.ClickLabel(i18n.EN.SettingsGPUAdapterLabel); err != nil {
		t.Fatalf("ClickLabel(GPU Adapter): %v", err)
	}
	if _, ok := session.AccessByRole(gfx.RoleOption, "Intel UHD Graphics 770"); !ok {
		t.Fatalf("expected open GPU Select popup to expose Intel UHD Graphics 770; tree:\n%s", strings.Join(session.Tree(""), "\n"))
	}
	if err := session.Keys("escape"); err != nil {
		t.Fatalf("first Escape with open GPU Select: %v", err)
	}
	if closeCalls != 2 {
		t.Fatalf("first Escape with open GPU Select unexpectedly called OnClose (closeCalls=%d)", closeCalls)
	}
	if _, ok := session.AccessByRole(gfx.RoleOption, "Intel UHD Graphics 770"); ok {
		t.Fatal("first Escape did not close GPU Select popup")
	}
	if err := session.Keys("escape"); err != nil {
		t.Fatalf("second Escape after closing GPU Select: %v", err)
	}
	if closeCalls != 3 {
		t.Fatalf("second Escape on TabGPU closeCalls = %d, want 3", closeCalls)
	}
}

func TestPanelA11yCleanChartsRolesAndTabStops(t *testing.T) {
	t.Parallel()

	var (
		unitEvents   []model.NetUnit
		volumeEvents []string
	)
	p := New(Actions{
		OnSelectNetUnit:       func(u model.NetUnit) { unitEvents = append(unitEvents, u) },
		OnSelectPrimaryVolume: func(m string) { volumeEvents = append(volumeEvents, m) },
	})
	p.SetOpen(true)

	const gib = uint64(1) << 30
	snap := sampleSnapshot()
	snap.Network.AvailableAdapters[0] = "en0"
	snap.Network.AvailableAdapters[1] = "en5"
	snap.Network.AdapterCount = 2
	snap.Disk.PrimaryIndex = 0
	snap.Disk.PrimaryMount = "/"
	snap.Disk.VolumeCount = 2
	snap.Disk.Volumes[0] = collector.DiskVolume{Mount: "/", TotalBytes: 512 * gib, UsedBytes: 384 * gib, FreeBytes: 128 * gib, UsedPercent: 75}
	snap.Disk.Volumes[1] = collector.DiskVolume{Mount: "/Volumes/Work", Label: "Work", TotalBytes: 1000 * gib, UsedBytes: 400 * gib, FreeBytes: 600 * gib, UsedPercent: 40}
	ps := sampleProcesses()
	p.ApplyHistories(&snap, sampleHistories())
	p.ApplyProcesses(&ps)

	session := openHeadlessPanel(t, p, nil, nil, nil)

	// 1. TabAll has zero focusable chart hits beneath overview tiles, while detail
	// tabs preserve keyboard-focusable history inspection charts (Home/Right inspect
	// samples without switching panel tabs).
	p.SetTab(TabAll)
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame(TabAll): %v", err)
	}
	for _, hit := range session.Snapshot().Hits {
		if !hit.ID.IsZero() && hit.Focusable && (hit.Label == i18n.EN.ChartCPUHistory || hit.Label == i18n.EN.ChartGPUHistory) {
			t.Errorf("TabAll unexpectedly has focusable chart hit %q (id=%v)", hit.Label, hit.ID)
		}
	}
	// Verify Settings pillGhostButton target size >= 24x24px.
	settingsHit, err := session.Locate(i18n.EN.PanelSettingsButton)
	if err != nil {
		t.Fatalf("Locate(Settings): %v", err)
	}
	if settingsHit.Bounds.Width < 24 || settingsHit.Bounds.Height < 24 {
		t.Fatalf("Settings pillGhostButton size = %.1fx%.1f, want >= 24x24", settingsHit.Bounds.Width, settingsHit.Bounds.Height)
	}

	// On TabCPU, Tab to CPU History chart -> Home & Right inspect samples and stay on TabCPU.
	p.SetTab(TabCPU)
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame(TabCPU): %v", err)
	}
	cpuChartHit, err := session.Locate(i18n.EN.ChartCPUHistory)
	if err != nil {
		t.Fatalf("Locate(ChartCPUHistory) on TabCPU: %v", err)
	}
	focusedChart := false
	for range 10 {
		if err := session.Keys("tab"); err != nil {
			t.Fatalf("Keys(tab) to CPU History chart: %v", err)
		}
		if session.Snapshot().Focused == cpuChartHit.ID {
			focusedChart = true
			break
		}
	}
	if !focusedChart {
		t.Fatalf("could not focus ChartCPUHistory on TabCPU via Tab; tree:\n%s", strings.Join(session.Tree(""), "\n"))
	}
	if err := session.Keys("home"); err != nil {
		t.Fatalf("Keys(home) on ChartCPUHistory: %v", err)
	}
	if p.Tab() != TabCPU {
		t.Fatalf("Home inside ChartCPUHistory switched tab to %v", p.Tab())
	}
	valAtHome := ""
	for _, h := range session.Snapshot().Hits {
		if h.ID == cpuChartHit.ID && h.Value != "" {
			valAtHome = h.Value
		}
	}
	if valAtHome == "" {
		t.Fatalf("expected non-empty sample value on ChartCPUHistory after Home; tree:\n%s", strings.Join(session.Tree(""), "\n"))
	}
	if err := session.Keys("right"); err != nil {
		t.Fatalf("Keys(right) on ChartCPUHistory: %v", err)
	}
	if p.Tab() != TabCPU {
		t.Fatalf("Right arrow inside ChartCPUHistory leaked to tab switch: Tab() = %v, want TabCPU", p.Tab())
	}
	valAfterRight := ""
	for _, h := range session.Snapshot().Hits {
		if h.ID == cpuChartHit.ID && h.Value != "" {
			valAfterRight = h.Value
		}
	}
	if valAfterRight == "" || valAfterRight == valAtHome {
		t.Fatalf("Right arrow on ChartCPUHistory did not advance inspected sample: home=%q right=%q", valAtHome, valAfterRight)
	}

	// 2. SegmentedBar initial Tab lands directly on p.activeTab when not TabAll,
	// and Right arrow moves immediately from there.
	// Blur focus back to Settings first by opening a fresh session on TabMem.
	memSession := openHeadlessPanel(t, p, nil, nil, nil)
	p.SetTab(TabMem)
	if err := memSession.Frame(); err != nil {
		t.Fatalf("Frame(TabMem): %v", err)
	}
	// First Tab -> Settings; second Tab -> active tab ("Mem").
	for range 2 {
		if err := memSession.Keys("tab"); err != nil {
			t.Fatalf("Keys(tab): %v", err)
		}
	}
	memCtrl, ok := memSession.AccessByRole(gfx.RoleTab, "Mem")
	if !ok || !memCtrl.Focused || !memCtrl.Selected {
		t.Fatalf("expected Tab into segmented bar to focus selected active tab Mem; got %+v (ok=%v)", memCtrl, ok)
	}
	if err := memSession.Keys("right"); err != nil {
		t.Fatalf("Keys(right) from Mem tab: %v", err)
	}
	if p.Tab() != TabNet {
		t.Fatalf("after Right from focused Mem tab, Tab() = %v, want TabNet", p.Tab())
	}
	if memAfter, ok := memSession.AccessByRole(gfx.RoleTab, "Mem"); !ok || memAfter.Selected {
		t.Fatalf("expected Mem tab unselected after Right to Net; got %+v (ok=%v)", memAfter, ok)
	}
	if netCtrl, ok := memSession.AccessByRole(gfx.RoleTab, "Net"); !ok || !netCtrl.Focused || !netCtrl.Selected {
		t.Fatalf("expected Net tab focused and selected after Right; got %+v (ok=%v)", netCtrl, ok)
	}

	// 3. NetUnit toggle on TabNet: exposes RoleRadio + Checked/Selected, Tab lands
	// on active unit, arrows switch unit without leaking to Panel tab shortcuts,
	// and both pills + Switch to Auto pillGhostButton meet >= 24x24px target size.
	p.SetNetUnit(model.NetUnitBits)
	p.SetTab(TabNet)
	if err := memSession.Frame(); err != nil {
		t.Fatalf("Frame(TabNet): %v", err)
	}
	bytesRadio, ok := memSession.AccessByRole(gfx.RoleRadio, i18n.EN.NetUnitBytes)
	if !ok || bytesRadio.Checked || bytesRadio.Selected {
		t.Fatalf("B/s radio when NetUnitBits active = (%+v, ok=%v), want unchecked/unselected RoleRadio", bytesRadio, ok)
	}
	bitsRadio, ok := memSession.AccessByRole(gfx.RoleRadio, i18n.EN.NetUnitBits)
	if !ok || !bitsRadio.Checked || !bitsRadio.Selected {
		t.Fatalf("bps radio when NetUnitBits active = (%+v, ok=%v), want checked+selected RoleRadio", bitsRadio, ok)
	}
	for _, unitLabel := range []string{i18n.EN.NetUnitBytes, i18n.EN.NetUnitBits} {
		h, locErr := memSession.Locate(unitLabel)
		if locErr != nil {
			t.Fatalf("Locate(%q): %v", unitLabel, locErr)
		}
		if h.Bounds.Width < 24 || h.Bounds.Height < 24 {
			t.Fatalf("NetUnit pill %q size = %.1fx%.1f, want >= 24x24", unitLabel, h.Bounds.Width, h.Bounds.Height)
		}
	}
	// Tab forward from Net tab -> NIC Select -> NetUnit toggle (must land on active "bps").
	for range 2 {
		if err := memSession.Keys("tab"); err != nil {
			t.Fatalf("Keys(tab) to NetUnit toggle: %v", err)
		}
	}
	bitsRadio, _ = memSession.AccessByRole(gfx.RoleRadio, i18n.EN.NetUnitBits)
	if !bitsRadio.Focused {
		t.Fatalf("expected Tab into NetUnit toggle to land on active bps radio; focused tree:\n%s", strings.Join(memSession.Tree(""), "\n"))
	}
	// Left arrow switches unit from bps -> B/s AND stays on TabNet (no tab leak!).
	if err := memSession.Keys("left"); err != nil {
		t.Fatalf("Keys(left) on NetUnit toggle: %v", err)
	}
	if p.Tab() != TabNet {
		t.Fatalf("Left arrow on NetUnit toggle leaked to tab switch: Tab() = %v, want TabNet", p.Tab())
	}
	if p.NetUnit() != model.NetUnitBytes {
		t.Fatalf("after Left arrow on NetUnit toggle, NetUnit() = %v, want NetUnitBytes", p.NetUnit())
	}
	if len(unitEvents) != 1 || unitEvents[0] != model.NetUnitBytes {
		t.Fatalf("OnSelectNetUnit events = %v, want [bytes]", unitEvents)
	}
	// Right arrow switches unit back from B/s -> bps AND stays on TabNet.
	if err := memSession.Keys("right"); err != nil {
		t.Fatalf("Keys(right) on NetUnit toggle: %v", err)
	}
	if p.Tab() != TabNet || p.NetUnit() != model.NetUnitBits {
		t.Fatalf("after Right arrow on NetUnit toggle: Tab=%v NetUnit=%v, want (TabNet, NetUnitBits)", p.Tab(), p.NetUnit())
	}

	// Verify pinned-offline "Switch to Auto" pillGhostButton target size >= 24x24px.
	offlineSnap := snap
	offlineSnap.Network.PinnedOffline = true
	p.ApplyHistories(&offlineSnap, sampleHistories())
	if err := memSession.Frame(); err != nil {
		t.Fatalf("Frame(TabNet pinned offline): %v", err)
	}
	switchAutoHit, err := memSession.Locate(i18n.EN.NetSwitchToAuto)
	if err != nil {
		t.Fatalf("Locate(Switch to Auto): %v", err)
	}
	if switchAutoHit.Bounds.Width < 24 || switchAutoHit.Bounds.Height < 24 {
		t.Fatalf("Switch to Auto pillGhostButton size = %.1fx%.1f, want >= 24x24", switchAutoHit.Bounds.Width, switchAutoHit.Bounds.Height)
	}
	p.ApplyHistories(&snap, sampleHistories())

	// 4. VolumeRow on TabDisk: exposes RoleRadio + Checked/Selected on primary only,
	// clicking the already-primary volume never toggles it off, and selecting a
	// non-primary volume via keyboard Tab + Space invokes OnSelectPrimaryVolume.
	p.SetTab(TabDisk)
	if err := memSession.Frame(); err != nil {
		t.Fatalf("Frame(TabDisk): %v", err)
	}
	primaryVol, ok := memSession.AccessByRole(gfx.RoleRadio, "/")
	if !ok || !primaryVol.Checked || !primaryVol.Selected {
		t.Fatalf("primary volume radio = (%+v, ok=%v), want RoleRadio checked+selected", primaryVol, ok)
	}
	workVol, ok := memSession.AccessByRole(gfx.RoleRadio, "/Volumes/Work")
	if !ok || workVol.Checked || workVol.Selected {
		t.Fatalf("non-primary volume radio = (%+v, ok=%v), want RoleRadio unchecked/unselected", workVol, ok)
	}
	if err := memSession.ClickLabel("/"); err != nil {
		t.Fatalf("ClickLabel(/): %v", err)
	}
	primaryVol, ok = memSession.AccessByRole(gfx.RoleRadio, "/")
	if !ok || !primaryVol.Checked || !primaryVol.Selected {
		t.Fatalf("after clicking already-primary volume, radio = (%+v, ok=%v), want still checked+selected", primaryVol, ok)
	}
	if len(volumeEvents) != 1 || volumeEvents[0] != "/" {
		t.Fatalf("OnSelectPrimaryVolume events = %v, want [/]", volumeEvents)
	}
	// Keyboard Tab from "/" -> "/Volumes/Work" and activate with Space.
	workHit, err := memSession.Locate("/Volumes/Work")
	if err != nil {
		t.Fatalf("Locate(/Volumes/Work): %v", err)
	}
	focusedWork := false
	for range 10 {
		if err := memSession.Keys("tab"); err != nil {
			t.Fatalf("Keys(tab) to /Volumes/Work: %v", err)
		}
		if memSession.Snapshot().Focused == workHit.ID {
			focusedWork = true
			break
		}
	}
	if !focusedWork {
		t.Fatalf("could not focus /Volumes/Work via Tab; tree:\n%s", strings.Join(memSession.Tree(""), "\n"))
	}
	if err := memSession.Keys("space"); err != nil {
		t.Fatalf("Keys(space) on /Volumes/Work: %v", err)
	}
	if len(volumeEvents) != 2 || volumeEvents[1] != "/Volumes/Work" {
		t.Fatalf("OnSelectPrimaryVolume after keyboard Space on /Volumes/Work = %v, want [/ /Volumes/Work]", volumeEvents)
	}

	// 5. Verify CheckStrict and clean layout across all 6 tabs in Dark/Light & EN/ZH.
	for _, dark := range []bool{true, false} {
		p.SetDark(dark)
		for _, cat := range []*i18n.Catalog{i18n.EN, i18n.ZH} {
			p.SetCatalog(cat)
			for _, tab := range allTabs {
				p.SetTab(tab)
				if err := session.Frame(); err != nil {
					t.Fatalf("Frame(dark=%v lang=%s tab=%v): %v", dark, cat.Code, tab, err)
				}
				if err := session.CheckStrict(); err != nil {
					t.Fatalf("CheckStrict(dark=%v lang=%s tab=%v): %v", dark, cat.Code, tab, err)
				}
				if err := session.Expect("layout", "clean"); err != nil {
					t.Fatalf("layout clean(dark=%v lang=%s tab=%v): %v", dark, cat.Code, tab, err)
				}
			}
		}
	}
}

func TestPanelVisualUpgrade_RingGaugesAndOpaqueFallback(t *testing.T) {
	t.Parallel()

	p := New(Actions{})
	if p.appIcon.Width <= 0 || len(p.appIcon.Pix) == 0 || p.appIcon.ID != panelIconBitmapID {
		t.Fatalf("appIcon = %+v, want decoded 64px bitmap with ID 0x%x", p.appIcon, panelIconBitmapID)
	}
	p.SetOpen(true)

	snap := sampleSnapshot()
	snap.Battery = collector.BatteryMetrics{
		Present:          true,
		Charging:         false,
		Discharging:      true,
		Percent:          62,
		RemainingSeconds: 2*3600 + 15*60,
		HasPowerRate:     true,
		PowerMilliwatts:  12400,
	}
	ps := sampleProcesses()
	p.ApplyHistories(&snap, sampleHistories())
	p.ApplyProcesses(&ps)

	cfg := p.WindowConfig(app.StatusAnchor{}, nil, nil, nil)
	session := openHeadlessPanel(t, p, nil, nil, nil)

	for _, backdrop := range []bool{true, false} {
		if cfg.OnBackdropChange != nil {
			cfg.OnBackdropChange(backdrop)
		}
		for _, dark := range []bool{true, false} {
			p.SetDark(dark)
			for _, cat := range []*i18n.Catalog{i18n.EN, i18n.ZH} {
				p.SetCatalog(cat)
				for _, tab := range allTabs {
					p.SetTab(tab)
					if err := session.Frame(); err != nil {
						t.Fatalf("Frame(backdrop=%v dark=%v lang=%s tab=%v): %v", backdrop, dark, cat.Code, tab, err)
					}
					if err := session.CheckStrict(); err != nil {
						t.Fatalf("CheckStrict(backdrop=%v dark=%v lang=%s tab=%v): %v", backdrop, dark, cat.Code, tab, err)
					}
					if err := session.Expect("layout", "clean"); err != nil {
						t.Fatalf("layout clean(backdrop=%v dark=%v lang=%s tab=%v): %v", backdrop, dark, cat.Code, tab, err)
					}
					if tab == TabAll {
						settingsHit, err := session.Locate(cat.PanelSettingsButton)
						if err != nil {
							t.Fatalf("Locate(Settings, lang=%s): %v", cat.Code, err)
						}
						if settingsHit.Bounds.Width < 24 || settingsHit.Bounds.Height < 24 {
							t.Fatalf("Settings pill size (lang=%s) = %.1fx%.1f, want >= 24x24",
								cat.Code, settingsHit.Bounds.Width, settingsHit.Bounds.Height)
						}
						memBar, ok := session.AccessByRole(gfx.RoleProgressBar, cat.ProgressMemoryUsage)
						if !ok || !memBar.Range.Set || math.Abs(memBar.Range.Now-44.4) > 0.5 {
							t.Fatalf("TabAll Memory ring hit = (%+v, ok=%v), want ~44.4", memBar, ok)
						}
						diskBar, ok := session.AccessByRole(gfx.RoleProgressBar, cat.ProgressDiskUsage)
						if !ok || !diskBar.Range.Set || math.Abs(diskBar.Range.Now-75.0) > 0.5 {
							t.Fatalf("TabAll Disk ring hit = (%+v, ok=%v), want ~75.0", diskBar, ok)
						}
					}
				}
			}
		}
	}
}

func TestPanelOverviewBatteryStrip_WidthFitAt384(t *testing.T) {
	t.Parallel()

	snap := sampleSnapshot()
	snap.Battery = collector.BatteryMetrics{
		Present:          true,
		Charging:         false,
		Discharging:      true,
		Percent:          62,
		RemainingSeconds: 31 * 60,
		HasPowerRate:     true,
		PowerMilliwatts:  5200,
	}

	for _, cat := range []*i18n.Catalog{i18n.EN, i18n.ZH} {
		for _, refText := range []bool{false, true} {
			p := New(Actions{})
			p.SetOpen(true)
			p.SetCatalog(cat)
			p.ApplyHistories(&snap, sampleHistories())

			cfg := p.WindowConfig(app.StatusAnchor{}, nil, nil, nil)
			session, err := headless.Open(cfg, nil, headless.Options{Strict: true, ReferenceText: refText})
			if err != nil {
				t.Fatalf("headless.Open(lang=%s ref=%v): %v", cat.Code, refText, err)
			}
			t.Cleanup(session.Close)

			if err := session.CheckStrict(); err != nil {
				t.Fatalf("CheckStrict(lang=%s ref=%v): %v", cat.Code, refText, err)
			}
			if err := session.Expect("layout", "clean"); err != nil {
				t.Fatalf("layout clean(lang=%s ref=%v): %v", cat.Code, refText, err)
			}

			maxX := float32(theme.PanelWidth)
			bar, ok := session.AccessByRole(gfx.RoleProgressBar, cat.ProgressBatteryLevel)
			if !ok {
				t.Fatalf("missing Battery progress bar (lang=%s ref=%v)", cat.Code, refText)
			}
			if right := bar.Bounds.X + bar.Bounds.Width; right > maxX {
				t.Errorf("Battery progress bar (lang=%s ref=%v) right=%.1f > %.1f (bounds=%+v)",
					cat.Code, refText, right, maxX, bar.Bounds)
			}

			wantTexts := map[string]bool{
				cat.MetricBattery:    false,
				p.batteryPercentText: false,
				p.batteryMetaText:    false,
			}
			for _, txt := range session.Snapshot().Texts {
				if _, tracked := wantTexts[txt.Value]; tracked {
					wantTexts[txt.Value] = true
				}
				if right := txt.Bounds.X + txt.Bounds.Width; right > maxX {
					t.Errorf("painted text %q (lang=%s ref=%v) right=%.1f > %.1f (bounds=%+v)",
						txt.Value, cat.Code, refText, right, maxX, txt.Bounds)
				}
			}
			for want, seen := range wantTexts {
				if !seen {
					t.Errorf("expected Battery strip text %q not painted (lang=%s ref=%v)", want, cat.Code, refText)
				}
			}
		}
	}
}
