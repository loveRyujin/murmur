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
	if snap.TopCPUCount != MaxTopProcesses {
		t.Fatalf("TopCPUCount = %d, want %d", snap.TopCPUCount, MaxTopProcesses)
	}
	if snap.TopMemCount != MaxTopProcesses {
		t.Fatalf("TopMemCount = %d, want %d", snap.TopMemCount, MaxTopProcesses)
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

func TestSelectTopProcessesFewerThanMax(t *testing.T) {
	snap := selectTopProcesses([]ProcessInfo{
		{PID: 42, Name: "murmur", CPUPercent: 150.0, MemBytes: 18 << 20},
		{PID: 7, Name: "init", CPUPercent: -5.0, MemBytes: 4 << 20},
	}, time.Unix(100, 0))

	if snap.TopCPUCount != 2 || snap.TopMemCount != 2 {
		t.Fatalf("counts = (%d, %d), want (2, 2)", snap.TopCPUCount, snap.TopMemCount)
	}
	if snap.TopCPU[0].CPUPercent != 100 {
		t.Errorf("TopCPU[0].CPUPercent = %v, want clamped 100", snap.TopCPU[0].CPUPercent)
	}
	if snap.TopCPU[1].CPUPercent != 0 {
		t.Errorf("TopCPU[1].CPUPercent = %v, want clamped 0", snap.TopCPU[1].CPUPercent)
	}
}

func TestParseDarwinPSOutput(t *testing.T) {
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

	snap := parseDarwinPSOutput(raw, ts)
	if !snap.Timestamp.Equal(ts) {
		t.Fatalf("Timestamp = %v, want %v", snap.Timestamp, ts)
	}
	if snap.TopCPUCount != MaxTopProcesses {
		t.Fatalf("TopCPUCount = %d, want %d", snap.TopCPUCount, MaxTopProcesses)
	}

	// Top CPU: 202 (clamped 100%), 101 (18.4%), 303 (4.6%), 606 (3.1%), 404 (0%, PID 404 < 505)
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

	// Top Mem: 303 (626688 KiB), 606 (512000 KiB), 101 (204800 KiB), 202 (102400 KiB), 505 (16384 KiB)
	if snap.TopMem[0].PID != 303 || snap.TopMem[0].MemBytes != 626688*1024 {
		t.Errorf("TopMem[0] = %+v, want PID=303 MemBytes=%d", snap.TopMem[0], uint64(626688*1024))
	}
	if snap.TopMem[4].PID != 505 || snap.TopMem[4].Name != "murmur" || snap.TopMem[4].CPUPercent != 0 {
		t.Errorf("TopMem[4] = %+v, want PID=505 murmur 0%%", snap.TopMem[4])
	}
}

func TestCleanProcessName(t *testing.T) {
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
		if snap.TopCPUCount == 0 || snap.TopMemCount == 0 {
			t.Fatalf("expected non-empty process snapshot on %s, got counts (%d, %d)", runtime.GOOS, snap.TopCPUCount, snap.TopMemCount)
		}
		if snap.Timestamp.IsZero() {
			t.Fatal("expected non-zero Timestamp")
		}
	}
}
