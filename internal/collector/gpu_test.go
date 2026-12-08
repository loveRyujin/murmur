package collector_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"murmur/internal/collector"
	"murmur/internal/platform"
)

type stubGPUReader struct {
	mu       sync.Mutex
	adapters []platform.GPUAdapterStatus
	err      error
	samples  int
	closes   int
	closeErr error
}

func (r *stubGPUReader) Sample(ctx context.Context) ([]platform.GPUAdapterStatus, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.samples++
	if r.err != nil {
		return nil, r.err
	}
	return r.adapters, nil
}

func (r *stubGPUReader) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closes++
	return r.closeErr
}

func TestGPUProbe_AutoSelectPrefersDiscreteAndLargestVRAM(t *testing.T) {
	t.Parallel()

	reader := &stubGPUReader{
		adapters: []platform.GPUAdapterStatus{
			{
				ID:             "igpu-0",
				Name:           "Intel UHD Graphics 770",
				UtilPercent:    12,
				VRAMUsedBytes:  128 << 20,
				VRAMTotalBytes: 256 << 20,
				IsDiscrete:     false,
				Valid:          true,
			},
			{
				ID:              "dgpu-4070",
				Name:            "NVIDIA GeForce RTX 4070",
				UtilPercent:     64.5,
				VRAMUsedBytes:   4 << 30,
				VRAMTotalBytes:  12 << 30,
				SharedUsedBytes: 512 << 20,
				CoreCount:       5888,
				Engines: [platform.MaxGPUEngines]platform.GPUEngineUsage{
					{Kind: platform.GPUEngine3D, UtilPercent: 64.5},
					{Kind: platform.GPUEngineCompute, UtilPercent: 12.0},
					{Kind: platform.GPUEngineDecode, UtilPercent: 8.5},
					{Kind: platform.GPUEngineCopy, UtilPercent: 105.0},
				},
				EngineCount: 4,
				IsDiscrete:  true,
				Valid:       true,
			},
			{
				ID:             "dgpu-4090",
				Name:           "NVIDIA GeForce RTX 4090",
				UtilPercent:    38.0,
				VRAMUsedBytes:  6 << 30,
				VRAMTotalBytes: 24 << 30,
				CoreCount:      16384,
				IsDiscrete:     true,
				Valid:          true,
			},
		},
	}

	probe := collector.NewGPUProbeWithDemandGating(reader, false)
	var dst collector.GPUMetrics
	if err := probe.Collect(t.Context(), &dst); err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	if !dst.Available || dst.Count != 3 {
		t.Fatalf("Available=%v Count=%d, want true, 3", dst.Available, dst.Count)
	}
	active, ok := dst.Active()
	if !ok {
		t.Fatal("Active() = false, want true")
	}
	if active.ID != "dgpu-4090" || active.CoreCount != 16384 {
		t.Fatalf("Auto active GPU = (%q, cores=%d), want (dgpu-4090, 16384)", active.ID, active.CoreCount)
	}
	rtx4070 := dst.Adapters[1]
	engines := rtx4070.ActiveEngines()
	if rtx4070.CoreCount != 5888 || len(engines) != 4 ||
		engines[0] != (collector.GPUEngineUsage{Kind: collector.GPUEngine3D, UtilPercent: 64.5}) ||
		engines[1] != (collector.GPUEngineUsage{Kind: collector.GPUEngineCompute, UtilPercent: 12.0}) ||
		engines[2] != (collector.GPUEngineUsage{Kind: collector.GPUEngineDecode, UtilPercent: 8.5}) ||
		engines[3] != (collector.GPUEngineUsage{Kind: collector.GPUEngineCopy, UtilPercent: 100}) {
		t.Fatalf("rtx4070 cores/engines = (%d, %+v), want 5888 and clamped 4 engines", rtx4070.CoreCount, engines)
	}
}

func TestGPUProbe_ManualPinAndFallbackWhenDisappeared(t *testing.T) {
	t.Parallel()

	reader := &stubGPUReader{
		adapters: []platform.GPUAdapterStatus{
			{ID: "igpu-0", Name: "Intel UHD Graphics", UtilPercent: 18, VRAMTotalBytes: 128 << 20, IsDiscrete: false, Valid: true},
			{ID: "dgpu-1", Name: "NVIDIA RTX 4070", UtilPercent: 72, VRAMTotalBytes: 12 << 30, IsDiscrete: true, Valid: true},
		},
	}

	probe := collector.NewGPUProbeWithDemandGating(reader, false)
	probe.SetPinnedGPU("  igpu-0 ")
	if got := probe.PinnedGPU(); got != "igpu-0" {
		t.Fatalf("PinnedGPU() = %q, want igpu-0", got)
	}

	var dst collector.GPUMetrics
	if err := probe.Collect(t.Context(), &dst); err != nil {
		t.Fatalf("Collect(pinned by ID) error = %v", err)
	}
	active, ok := dst.Active()
	if !ok || active.ID != "igpu-0" || active.UtilPercent != 18 {
		t.Fatalf("pinned ID active = (%+v, %v), want igpu-0 @ 18%%", active, ok)
	}

	// Pin by exact display name fallback.
	probe.SetPinnedGPU("NVIDIA RTX 4070")
	if err := probe.Collect(t.Context(), &dst); err != nil {
		t.Fatalf("Collect(pinned by Name) error = %v", err)
	}
	active, _ = dst.Active()
	if active.ID != "dgpu-1" {
		t.Fatalf("pinned Name active = %q, want dgpu-1", active.ID)
	}

	// Simulate pinned eGPU unplugged -> falls back to Auto best remaining adapter.
	probe.SetPinnedGPU("egpu-gone")
	if err := probe.Collect(t.Context(), &dst); err != nil {
		t.Fatalf("Collect(missing pinned GPU) error = %v", err)
	}
	active, ok = dst.Active()
	if !ok || active.ID != "dgpu-1" {
		t.Fatalf("fallback active = (%+v, %v), want Auto dgpu-1", active, ok)
	}

	// Shrink adapter list -> stale trailing slots must be cleared.
	reader.mu.Lock()
	reader.adapters = reader.adapters[:1]
	reader.mu.Unlock()
	if err := probe.Collect(t.Context(), &dst); err != nil {
		t.Fatalf("Collect(shrunk) error = %v", err)
	}
	if dst.Count != 1 || dst.Adapters[1].Valid || dst.Adapters[1].ID != "" {
		t.Fatalf("stale trailing slot not cleared: count=%d slot1=%+v", dst.Count, dst.Adapters[1])
	}
}

func TestGPUProbe_DemandGating(t *testing.T) {
	t.Parallel()

	reader := &stubGPUReader{
		adapters: []platform.GPUAdapterStatus{
			{ID: "0x100000691", Name: "Apple M5 Pro", UtilPercent: 25, VRAMUsedBytes: 700 << 20, Valid: true},
		},
	}

	probe := collector.NewGPUProbeWithDemandGating(reader, true)
	var dst collector.GPUMetrics

	// Inactive on demand-gated host -> zero reader.Sample calls.
	if err := probe.Collect(t.Context(), &dst); err != nil {
		t.Fatalf("Collect(inactive) error = %v", err)
	}
	if reader.samples != 0 {
		t.Fatalf("inactive demand-gated reader.samples = %d, want 0", reader.samples)
	}
	if dst.Available {
		t.Error("inactive initial Collect should report Available=false")
	}

	// Activate -> samples immediately.
	probe.SetActive(true)
	if !probe.Active() {
		t.Fatal("Active() = false, want true")
	}
	if err := probe.Collect(t.Context(), &dst); err != nil {
		t.Fatalf("Collect(active) error = %v", err)
	}
	if reader.samples != 1 || !dst.Available || dst.Adapters[0].Name != "Apple M5 Pro" {
		t.Fatalf("active Collect = samples:%d dst:%+v", reader.samples, dst)
	}

	// Deactivate -> returns cached reading without calling reader.Sample again.
	probe.SetActive(false)
	if err := probe.Collect(t.Context(), &dst); err != nil {
		t.Fatalf("Collect(deactivated) error = %v", err)
	}
	if reader.samples != 1 {
		t.Fatalf("deactivated reader.samples = %d, want 1", reader.samples)
	}
	if !dst.Available {
		t.Error("deactivated Collect should preserve cached Available=true")
	}
}

func TestGPUProbe_ErrorResilienceAndCloseIdempotency(t *testing.T) {
	t.Parallel()

	reader := &stubGPUReader{
		adapters: []platform.GPUAdapterStatus{
			{ID: "gpu-0", Name: "RTX 4080", UtilPercent: 45, VRAMUsedBytes: 3 << 30, VRAMTotalBytes: 16 << 30, IsDiscrete: true, Valid: true},
		},
	}
	probe := collector.NewGPUProbeWithDemandGating(reader, false)

	var dst collector.GPUMetrics
	if err := probe.Collect(t.Context(), &dst); err != nil {
		t.Fatalf("initial Collect() error = %v", err)
	}

	// Transient error preserves cached metrics while returning wrapped error.
	wantErr := errors.New("dxgi device removed")
	reader.mu.Lock()
	reader.err = wantErr
	reader.mu.Unlock()

	var afterErr collector.GPUMetrics
	err := probe.Collect(t.Context(), &afterErr)
	if !errors.Is(err, wantErr) {
		t.Fatalf("Collect(err) = %v, want errors.Is(_, %v)", err, wantErr)
	}
	if !afterErr.Available || afterErr.Adapters[0].Name != "RTX 4080" {
		t.Fatalf("transient error did not preserve cached GPU metrics: %+v", afterErr)
	}

	// Close delegates exactly once and prevents further reader sampling.
	if err := probe.Close(); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}
	if err := probe.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
	if reader.closes != 1 {
		t.Fatalf("reader.closes = %d, want 1", reader.closes)
	}
	samplesBefore := reader.samples
	if err := probe.Collect(t.Context(), &dst); err != nil {
		t.Fatalf("Collect(after Close) error = %v", err)
	}
	if reader.samples != samplesBefore || dst.Available {
		t.Fatalf("Collect after Close unexpectedly sampled: samples %d->%d, available=%v", samplesBefore, reader.samples, dst.Available)
	}
}

func TestGPUProbe_ZeroAllocSteadyState(t *testing.T) {
	// Intentionally non-parallel: testing.AllocsPerRun requires exclusive execution.
	reader := &stubGPUReader{
		adapters: []platform.GPUAdapterStatus{
			{ID: "0x0000000000012345", Name: "NVIDIA GeForce RTX 4070", UtilPercent: 42, VRAMUsedBytes: 4 << 30, VRAMTotalBytes: 12 << 30, SharedUsedBytes: 256 << 20, IsDiscrete: true, Valid: true},
			{ID: "0x000000000000beef", Name: "Intel UHD Graphics", UtilPercent: 5, VRAMUsedBytes: 64 << 20, VRAMTotalBytes: 128 << 20, IsDiscrete: false, Valid: true},
		},
	}
	probe := collector.NewGPUProbeWithDemandGating(reader, false)
	ctx := t.Context()
	var dst collector.GPUMetrics
	if err := probe.Collect(ctx, &dst); err != nil {
		t.Fatalf("warmup Collect() error = %v", err)
	}

	allocs := testing.AllocsPerRun(500, func() {
		if err := probe.Collect(ctx, &dst); err != nil {
			t.Fatalf("Collect() error = %v", err)
		}
	})
	if allocs != 0 {
		t.Fatalf("GPUProbe.Collect steady-state allocs = %v, want 0", allocs)
	}
}

// raceCheckGPUReader intentionally mutates an unprotected field inside both
// Sample and Close so `go test -race` catches any unserialized interleaving.
type raceCheckGPUReader struct {
	state    int
	closed   bool
	adapters []platform.GPUAdapterStatus
}

func (r *raceCheckGPUReader) Sample(ctx context.Context) ([]platform.GPUAdapterStatus, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.closed {
		return nil, errors.New("sample called after close")
	}
	r.state++
	time.Sleep(50 * time.Microsecond)
	return r.adapters, nil
}

func (r *raceCheckGPUReader) Close() error {
	r.state++
	r.closed = true
	return nil
}

type activeTrackingGPUReader struct {
	stubGPUReader
	activeCalls []bool
}

func (r *activeTrackingGPUReader) SetActive(active bool) {
	r.mu.Lock()
	r.activeCalls = append(r.activeCalls, active)
	r.mu.Unlock()
}

func TestGPUProbe_ForwardsActiveStateToGPUActiveSetter(t *testing.T) {
	t.Parallel()

	reader := &activeTrackingGPUReader{}
	probe := collector.NewGPUProbeWithDemandGating(reader, false)

	probe.SetActive(true)
	probe.SetActive(false)
	probe.SetActive(true)

	reader.mu.Lock()
	got := append([]bool(nil), reader.activeCalls...)
	reader.mu.Unlock()

	want := []bool{true, false, true}
	if len(got) != len(want) {
		t.Fatalf("SetActive calls = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("SetActive calls = %v, want %v", got, want)
		}
	}
}

func TestGPUProbe_ConcurrentCollectAndCloseRaceFree(t *testing.T) {
	t.Parallel()

	reader := &raceCheckGPUReader{
		adapters: []platform.GPUAdapterStatus{
			{ID: "gpu-0", Name: "RTX 4070", UtilPercent: 30, VRAMUsedBytes: 2 << 30, VRAMTotalBytes: 12 << 30, IsDiscrete: true, Valid: true},
		},
	}
	probe := collector.NewGPUProbeWithDemandGating(reader, false)

	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 4 {
		wg.Go(func() {
			<-start
			var dst collector.GPUMetrics
			for range 40 {
				if err := probe.Collect(t.Context(), &dst); err != nil {
					t.Errorf("Collect() unexpected error during concurrent Close: %v", err)
					return
				}
			}
		})
	}
	wg.Go(func() {
		<-start
		time.Sleep(200 * time.Microsecond)
		if err := probe.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})

	close(start)
	wg.Wait()
}
