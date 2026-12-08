package platform

import (
	"context"
	"math"
	"runtime"
	"testing"
	"time"
)

func TestSelectTopProcessesRankingAndTieBreaking(t *testing.T) {
	ts := time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC)
	procs := []ProcessInfo{
		{PID: 500, Name: "alpha", CPUPercent: 12.5, MemBytes: 200 << 20},
		{PID: 200, Name: "beta", CPUPercent: 12.5, MemBytes: 512 << 20},
		{PID: 900, Name: "gamma", CPUPercent: 42.0, MemBytes: 64 << 20},
		{PID: 100, Name: "delta", CPUPercent: 12.5, MemBytes: 512 << 20},
		{PID: 300, Name: "epsilon", CPUPercent: 85.0, MemBytes: 1024 << 20},
		{PID: 400, Name: "zeta", CPUPercent: 3.0, MemBytes: 2048 << 20},
		{PID: 600, Name: "eta", CPUPercent: 0.5, MemBytes: 128 << 20},
		{PID: 700, Name: "", CPUPercent: 99.0, MemBytes: 4096 << 20}, // ignored empty name
		{PID: 800, Name: "theta", CPUPercent: float32(math.NaN()), MemBytes: 300 << 20},
	}

	snap := selectTopProcesses(procs, ts)
	if !snap.Timestamp.Equal(ts) {
		t.Fatalf("Timestamp = %v, want %v", snap.Timestamp, ts)
	}
	if !snap.CPUReady {
		t.Fatal("CPUReady = false, want true")
	}
	if snap.TopCPUCount != MaxTopProcesses || snap.TopMemCount != MaxTopProcesses {
		t.Fatalf("counts = (%d, %d), want (%d, %d)", snap.TopCPUCount, snap.TopMemCount, MaxTopProcesses, MaxTopProcesses)
	}

	// Expected CPU order: epsilon (85), gamma (42), delta (12.5, PID 100), beta (12.5, PID 200), alpha (12.5, PID 500).
	wantCPUPIDs := [MaxTopProcesses]int32{300, 900, 100, 200, 500}
	for i, wantPID := range wantCPUPIDs {
		if snap.TopCPU[i].PID != wantPID {
			t.Errorf("TopCPU[%d] = %+v, want PID %d", i, snap.TopCPU[i], wantPID)
		}
	}

	// Expected Mem order: zeta (2048M), epsilon (1024M), delta (512M, PID 100), beta (512M, PID 200), theta (300M).
	wantMemPIDs := [MaxTopProcesses]int32{400, 300, 100, 200, 800}
	for i, wantPID := range wantMemPIDs {
		if snap.TopMem[i].PID != wantPID {
			t.Errorf("TopMem[%d] = %+v, want PID %d", i, snap.TopMem[i], wantPID)
		}
	}
	if snap.TopMem[4].CPUPercent != 0 {
		t.Errorf("NaN CPUPercent was not clamped to 0: got %v", snap.TopMem[4].CPUPercent)
	}
}

func TestTopProcessesSelectorColdStartSuppressesTopCPU(t *testing.T) {
	t.Parallel()

	var sel topProcessesSelector
	sel.insertMem(ProcessInfo{PID: 42, Name: "chrome.exe", MemBytes: 2 << 30})
	sel.insertMem(ProcessInfo{PID: 99, Name: "code.exe", MemBytes: 1 << 30})

	snap := sel.snapshot(time.Unix(100, 0), false)
	if snap.CPUReady {
		t.Fatal("cold snapshot CPUReady = true, want false")
	}
	if snap.TopCPUCount != 0 {
		t.Fatalf("cold snapshot TopCPUCount = %d, want 0 (no fake 0.0%% lowest-PID rows)", snap.TopCPUCount)
	}
	if snap.TopMemCount != 2 || snap.TopMem[0].PID != 42 {
		t.Fatalf("cold snapshot TopMem = (count=%d, top=%+v), want 2 entries led by PID 42", snap.TopMemCount, snap.TopMem[0])
	}
}

func TestCPUPercentFromDelta(t *testing.T) {
	t.Parallel()

	const sec100ns = uint64(10_000_000) // 1s in 100ns units

	cases := []struct {
		name    string
		prev    uint64
		cur     uint64
		elapsed time.Duration
		numCPU  int
		wantPct float32
		wantOK  bool
	}{
		{
			name:    "normal 25pct on 4 cores over 2s",
			prev:    10 * sec100ns,
			cur:     12 * sec100ns, // 2s CPU time across 4 cores * 2s wall = 25%
			elapsed: 2 * time.Second,
			numCPU:  4,
			wantPct: 25.0,
			wantOK:  true,
		},
		{
			name:    "zero delta valid idle process",
			prev:    5 * sec100ns,
			cur:     5 * sec100ns,
			elapsed: 2 * time.Second,
			numCPU:  8,
			wantPct: 0,
			wantOK:  true,
		},
		{
			name:    "clamps over 100pct",
			prev:    0,
			cur:     20 * sec100ns,
			elapsed: 1 * time.Second,
			numCPU:  4,
			wantPct: 100,
			wantOK:  true,
		},
		{
			name:    "stale baseline over maxBaselineAge rejected",
			prev:    0,
			cur:     10 * sec100ns,
			elapsed: maxBaselineAge + time.Millisecond,
			numCPU:  4,
			wantPct: 0,
			wantOK:  false,
		},
		{
			name:    "exact maxBaselineAge boundary accepted",
			prev:    0,
			cur:     20 * sec100ns, // 20s / (10s * 4) = 50%
			elapsed: maxBaselineAge,
			numCPU:  4,
			wantPct: 50,
			wantOK:  true,
		},
		{
			name:    "counter wraparound rejected",
			prev:    10 * sec100ns,
			cur:     9 * sec100ns,
			elapsed: 2 * time.Second,
			numCPU:  4,
			wantPct: 0,
			wantOK:  false,
		},
		{
			name:    "zero elapsed rejected",
			prev:    0,
			cur:     sec100ns,
			elapsed: 0,
			numCPU:  4,
			wantPct: 0,
			wantOK:  false,
		},
		{
			name:    "negative elapsed rejected",
			prev:    0,
			cur:     sec100ns,
			elapsed: -time.Second,
			numCPU:  4,
			wantPct: 0,
			wantOK:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gotPct, gotOK := cpuPercentFromDelta(tc.prev, tc.cur, tc.elapsed, tc.numCPU)
			if gotOK != tc.wantOK {
				t.Fatalf("cpuPercentFromDelta ok = %v, want %v (pct=%v)", gotOK, tc.wantOK, gotPct)
			}
			if math.Abs(float64(gotPct-tc.wantPct)) > 1e-4 {
				t.Fatalf("cpuPercentFromDelta pct = %v, want %v", gotPct, tc.wantPct)
			}
		})
	}
}

func TestProcessDeltaTrackerLifecycle(t *testing.T) {
	t.Parallel()

	const sec100ns = uint64(10_000_000)
	tracker := newProcessDeltaTracker()
	t0 := time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC)

	// Scan 1 (cold start): missing baseline -> ok=false.
	gen1 := tracker.beginScan()
	if pct, ok := tracker.record(100, 1111, 10*sec100ns, t0, gen1, 4); ok || pct != 0 {
		t.Fatalf("cold scan record = (%v, %v), want (0, false)", pct, ok)
	}
	if _, ok := tracker.record(200, 2222, 5*sec100ns, t0, gen1, 4); ok {
		t.Fatal("cold scan PID 200 ok = true, want false")
	}
	tracker.prune(gen1)

	// Scan 2 (+2s): PID 100 same creationTime -> 25% delta; PID 200 reused with different creationTime -> missing baseline.
	gen2 := tracker.beginScan()
	t1 := t0.Add(2 * time.Second)
	if pct, ok := tracker.record(100, 1111, 12*sec100ns, t1, gen2, 4); !ok || math.Abs(float64(pct-25.0)) > 1e-4 {
		t.Fatalf("scan 2 PID 100 = (%v, %v), want (25, true)", pct, ok)
	}
	if pct, ok := tracker.record(200, 9999, 1*sec100ns, t1, gen2, 4); ok || pct != 0 {
		t.Fatalf("PID reuse with new creationTime = (%v, %v), want (0, false)", pct, ok)
	}
	tracker.prune(gen2)
	if _, exists := tracker.prev[processCPUKey{pid: 200, creationTime: 2222}]; exists {
		t.Fatal("stale exited PID 200 (creationTime 2222) was not pruned")
	}

	// Scan 3 (+30s, stale pause > maxBaselineAge): baseline rejected and re-seeded cleanly.
	gen3 := tracker.beginScan()
	t2 := t1.Add(30 * time.Second)
	if pct, ok := tracker.record(100, 1111, 30*sec100ns, t2, gen3, 4); ok || pct != 0 {
		t.Fatalf("stale pause scan = (%v, %v), want (0, false)", pct, ok)
	}
	tracker.prune(gen3)

	// Scan 4 (+2s after re-seed): fresh delta succeeds again.
	gen4 := tracker.beginScan()
	t3 := t2.Add(2 * time.Second)
	if pct, ok := tracker.record(100, 1111, 34*sec100ns, t3, gen4, 4); !ok || math.Abs(float64(pct-50.0)) > 1e-4 {
		t.Fatalf("post-reseed scan = (%v, %v), want (50, true)", pct, ok)
	}

	// Reset clears all tracked baselines cleanly.
	tracker.reset()
	if len(tracker.prev) != 0 {
		t.Fatalf("after reset len(prev) = %d, want 0", len(tracker.prev))
	}
}

func TestParseDarwinPSOutputMultithreadedNormalization(t *testing.T) {
	t.Parallel()

	ts := time.Date(2026, 4, 15, 13, 0, 0, 0, time.UTC)
	// Higher PID (500) using 300% raw ps pcpu (3 busy cores) MUST outrank
	// lower PID (100) using 110% raw ps pcpu on an 8-core host (37.5% vs 13.75%).
	raw := []byte("" +
		"   100 110.0  204800 /Applications/LightWorker\n" +
		"   500 300.0  102400 /Applications/HeavyCompiler\n" +
		"   600 900.0   65536 /Applications/MaxBurst\n")

	snap := parseDarwinPSOutput(raw, ts, 8)
	if !snap.CPUReady {
		t.Fatal("Darwin snapshot CPUReady = false, want true")
	}
	if snap.TopCPUCount != 3 {
		t.Fatalf("TopCPUCount = %d, want 3", snap.TopCPUCount)
	}
	if snap.TopCPU[0].PID != 600 || snap.TopCPU[0].CPUPercent != 100 {
		t.Errorf("TopCPU[0] = %+v, want PID=600 clamped 100%%", snap.TopCPU[0])
	}
	if snap.TopCPU[1].PID != 500 || math.Abs(float64(snap.TopCPU[1].CPUPercent-37.5)) > 1e-4 {
		t.Errorf("TopCPU[1] = %+v, want PID=500 normalized 37.5%%", snap.TopCPU[1])
	}
	if snap.TopCPU[2].PID != 100 || math.Abs(float64(snap.TopCPU[2].CPUPercent-13.75)) > 1e-4 {
		t.Errorf("TopCPU[2] = %+v, want PID=100 normalized 13.75%%", snap.TopCPU[2])
	}
}

func TestParseDarwinPSOutputEdgeCases(t *testing.T) {
	t.Parallel()

	ts := time.Date(2026, 4, 15, 13, 0, 0, 0, time.UTC)
	raw := []byte("" +
		"   101  18.4  204800 /Applications/Google Chrome.app/Contents/Frameworks/Google Chrome Helper.app/Contents/MacOS/Google Chrome Helper\n" +
		"   202 185.0  102400 /Applications/Visual Studio Code.app/Contents/MacOS/Code Helper (Renderer)\n" +
		"   303   4.6  626688 /Users/lee/go/bin/gopls\n" +
		"   404   0.0    4096 /usr/libexec/WindowServer/\n" +
		"   505  -2.5   16384 murmur\n" +
		"   606   3.1  512000 /Applications/Docker.app/Contents/MacOS/Docker Desktop\n" +
		"   bad   1.0    1024 /bin/invalid\n" +
		"    -1   9.9    9999 /bin/negpid\n" +
		"   707   abc    1024 /bin/badcpu\n" +
		"   808   1.2    -500 /bin/negrss\n" +
		"   909   1.2\n" +
		"\n" +
		"  1010   0.0    2048    \n")

	snap := parseDarwinPSOutput(raw, ts, 1)
	if !snap.Timestamp.Equal(ts) {
		t.Fatalf("Timestamp = %v, want %v", snap.Timestamp, ts)
	}
	if snap.TopCPUCount != MaxTopProcesses {
		t.Fatalf("TopCPUCount = %d, want %d", snap.TopCPUCount, MaxTopProcesses)
	}

	if snap.TopCPU[0].PID != 202 || snap.TopCPU[0].Name != "Code Helper (Renderer)" || snap.TopCPU[0].CPUPercent != 100 {
		t.Errorf("TopCPU[0] = %+v, want PID=202 Code Helper (Renderer) 100%%", snap.TopCPU[0])
	}
	if snap.TopCPU[1].PID != 101 || snap.TopCPU[1].Name != "Google Chrome Helper" || snap.TopCPU[1].CPUPercent != 18.4 {
		t.Errorf("TopCPU[1] = %+v, want PID=101 Google Chrome Helper 18.4%%", snap.TopCPU[1])
	}
	if snap.TopCPU[2].PID != 303 || snap.TopCPU[2].Name != "gopls" {
		t.Errorf("TopCPU[2] = %+v, want PID=303 gopls", snap.TopCPU[2])
	}
	if snap.TopCPU[3].PID != 606 || snap.TopCPU[3].Name != "Docker Desktop" {
		t.Errorf("TopCPU[3] = %+v, want PID=606 Docker Desktop", snap.TopCPU[3])
	}
	if snap.TopCPU[4].PID != 404 || snap.TopCPU[4].Name != "WindowServer" || snap.TopCPU[4].CPUPercent != 0 {
		t.Errorf("TopCPU[4] = %+v, want PID=404 WindowServer 0%%", snap.TopCPU[4])
	}
	if snap.TopMem[0].PID != 303 || snap.TopMem[0].MemBytes != 626688*1024 {
		t.Errorf("TopMem[0] = %+v, want PID=303 MemBytes=%d", snap.TopMem[0], uint64(626688*1024))
	}
	if snap.TopMem[4].PID != 505 || snap.TopMem[4].Name != "murmur" || snap.TopMem[4].CPUPercent != 0 {
		t.Errorf("TopMem[4] = %+v, want PID=505 murmur 0%%", snap.TopMem[4])
	}
}

func TestCleanProcessName(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   string
		want string
	}{
		{"/usr/bin/gopls", "gopls"},
		{`C:\Program Files\Google\Chrome\chrome.exe`, "chrome.exe"},
		{"/Applications/App.app/Contents/MacOS/My App Helper/", "My App Helper"},
		{"   murmur  ", "murmur"},
		{"///", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := cleanProcessName(tc.in); got != tc.want {
			t.Errorf("cleanProcessName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestNewProcessSamplerContextCancelAndSmoke(t *testing.T) {
	sampler := NewProcessSampler()
	if sampler == nil {
		t.Fatal("NewProcessSampler returned nil")
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := sampler.SampleTopProcesses(cancelled); err == nil {
		t.Fatal("SampleTopProcesses with cancelled context returned nil error")
	}

	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		snap, err := sampler.SampleTopProcesses(ctx)
		if err != nil {
			t.Fatalf("SampleTopProcesses smoke test failed: %v", err)
		}
		if snap.TopMemCount == 0 {
			t.Fatalf("expected non-empty TopMem snapshot on %s", runtime.GOOS)
		}
		if runtime.GOOS == "darwin" && (!snap.CPUReady || snap.TopCPUCount == 0) {
			t.Fatalf("expected ready TopCPU snapshot on darwin, got ready=%v count=%d", snap.CPUReady, snap.TopCPUCount)
		}
		if snap.Timestamp.IsZero() {
			t.Fatal("expected non-zero Timestamp")
		}
	}
}

func TestSupportsGPUProcessMemory(t *testing.T) {
	t.Parallel()

	want := runtime.GOOS == "windows"
	if got := SupportsGPUProcessMemory(); got != want {
		t.Fatalf("SupportsGPUProcessMemory() = %v, want %v on %s", got, want, runtime.GOOS)
	}
}

func TestAggregatePDHGPUProcessMemoryAndRanking(t *testing.T) {
	t.Parallel()

	const (
		luidDiscrete   = uint64(0x0000000000012345)
		luidIntegrated = uint64(0x000000000000beef)
		mib            = uint64(1) << 20
	)
	samples := []pdhGPUProcessMemorySample{
		// dwm.exe (PID 100) across two partitions on discrete GPU -> summed 600 MiB.
		{InstanceName: "pid_100_luid_0x00000000_0x00012345_phys_0_part_0", Bytes: 400 * mib},
		{InstanceName: "pid_100_luid_0x00000000_0x00012345_phys_0_part_1", Bytes: 200 * mib},
		// game.exe (PID 200) on discrete GPU -> 2048 MiB.
		{InstanceName: "pid_200_luid_0x00000000_0x00012345_phys_0", Bytes: 2048 * mib},
		// browser.exe (PID 300) on integrated GPU -> 1024 MiB.
		{InstanceName: "pid_300_luid_0x00000000_0x0000beef_phys_0", Bytes: 1024 * mib},
		// zero-byte reading ignored.
		{InstanceName: "pid_400_luid_0x00000000_0x00012345_phys_0", Bytes: 0},
		// exited PID without name ignored by selector.
		{InstanceName: "pid_999_luid_0x00000000_0x00012345_phys_0", Bytes: 4096 * mib},
	}
	pidNames := map[uint32]string{
		100: "dwm.exe",
		200: "game.exe",
		300: "browser.exe",
		400: "idle.exe",
	}

	// Filtered to discrete GPU LUID: only game.exe (2048M) and dwm.exe (600M).
	pidVRAM := make(map[uint32]uint64, 8)
	aggregatePDHGPUProcessMemory(samples, luidDiscrete, pidVRAM)
	var sel topProcessesSelector
	selectTopGPUProcesses(pidVRAM, pidNames, &sel)
	snap := sel.snapshotWithGPU(time.Unix(100, 0), true, true)
	if !snap.GPUSupported || snap.TopGPUCount != 2 {
		t.Fatalf("filtered GPU snapshot = (supported=%v count=%d), want (true, 2)", snap.GPUSupported, snap.TopGPUCount)
	}
	if snap.TopGPU[0].Name != "game.exe" || snap.TopGPU[0].VRAMBytes != 2048*mib {
		t.Errorf("TopGPU[0] = %+v, want game.exe 2048 MiB", snap.TopGPU[0])
	}
	if snap.TopGPU[1].Name != "dwm.exe" || snap.TopGPU[1].VRAMBytes != 600*mib {
		t.Errorf("TopGPU[1] = %+v, want dwm.exe 600 MiB", snap.TopGPU[1])
	}

	// Unfiltered (targetLUID == 0): includes browser.exe on integrated GPU.
	aggregatePDHGPUProcessMemory(samples, 0, pidVRAM)
	var allSel topProcessesSelector
	selectTopGPUProcesses(pidVRAM, pidNames, &allSel)
	allSnap := allSel.snapshotWithGPU(time.Unix(100, 0), true, true)
	if allSnap.TopGPUCount != 3 || allSnap.TopGPU[1].Name != "browser.exe" || allSnap.TopGPU[1].VRAMBytes != 1024*mib {
		t.Fatalf("unfiltered TopGPU = (count=%d, rows=%+v), want 3 rows with browser.exe #2", allSnap.TopGPUCount, allSnap.TopGPU[:allSnap.TopGPUCount])
	}
}

func TestAddPDHGPUProcessVRAM_SaturationAndGuards(t *testing.T) {
	t.Parallel()

	dst := make(map[uint32]uint64, 4)
	addPDHGPUProcessVRAM(dst, 0, 0x1, 100, 0)                  // pid 0 ignored
	addPDHGPUProcessVRAM(dst, math.MaxInt32+1, 0x1, 100, 0)    // pid > MaxInt32 ignored
	addPDHGPUProcessVRAM(dst, 42, 0x1, 0, 0)                   // 0 bytes ignored
	addPDHGPUProcessVRAM(dst, 42, 0x2, 500, 0x1)               // mismatched LUID ignored
	addPDHGPUProcessVRAM(dst, 42, 0x1, math.MaxUint64-10, 0x1) // accepted
	addPDHGPUProcessVRAM(dst, 42, 0x1, 50, 0x1)                // saturates to MaxUint64

	if len(dst) != 1 || dst[42] != math.MaxUint64 {
		t.Fatalf("dst = %+v, want {42: MaxUint64}", dst)
	}
}
