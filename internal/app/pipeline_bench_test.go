package app

import (
	"net/netip"
	"runtime"
	"testing"
	"time"

	vivaapp "github.com/vivaui/viva/app"

	"murmur/internal/collector"
	"murmur/internal/config"
	"murmur/internal/model"
)

type pipelineMode struct {
	name            string
	openPanel       bool
	enabledWidgets  []model.WidgetID
	wantWidgetCount int
}

var pipelineModes = []pipelineMode{
	{
		name:            "TrayOnlyClosed",
		openPanel:       false,
		enabledWidgets:  nil,
		wantWidgetCount: 0,
	},
	{
		name:            "DefaultTwoWidgets",
		openPanel:       false,
		enabledWidgets:  []model.WidgetID{model.WidgetCPU, model.WidgetMemory},
		wantWidgetCount: 2,
	},
	{
		name:            "AllSurfacesOpen",
		openPanel:       true,
		enabledWidgets:  []model.WidgetID{model.WidgetCPU, model.WidgetMemory, model.WidgetNetwork, model.WidgetDisk},
		wantWidgetCount: 4,
	},
}

func configForPipelineMode(m pipelineMode) config.Config {
	cfg := config.Default()
	for _, id := range model.AllWidgetIDs() {
		cfg.Widgets[id] = config.WidgetPlacement{Enabled: false}
	}
	for _, id := range m.enabledWidgets {
		cfg.Widgets[id] = config.WidgetPlacement{Enabled: true}
	}
	return cfg
}

func realisticPipelineSnapshot(tick int) collector.Snapshot {
	const gib = uint64(1) << 30
	cpuPct := float32(20 + (tick*7)%75)
	memPct := float32(38 + (tick*5)%52)
	usedMem := uint64(float64(32*gib) * float64(memPct) / 100.0)

	var snap collector.Snapshot
	snap.Timestamp = time.Unix(1_700_000_000+int64(tick), 0)
	snap.Uptime = 3*24*time.Hour + 4*time.Hour + time.Duration(tick)*time.Second
	snap.CPU = collector.CPUMetrics{
		TotalPercent:     cpuPct,
		CoreCount:        8,
		LogicalCoreCount: 8,
	}
	for i := range 8 {
		snap.CPU.PerCore[i] = float32((int(cpuPct) + i*9) % 100)
	}
	snap.Memory = collector.MemoryMetrics{
		TotalBytes:     32 * gib,
		UsedBytes:      usedMem,
		AvailableBytes: 32*gib - usedMem,
		UsedPercent:    memPct,
		SwapPercent:    float32(8 + tick%20),
	}
	snap.Network = collector.NetworkMetrics{
		UploadBytesPerSec:   float64(120+(tick*37)%1800) * 1024,
		DownloadBytesPerSec: float64(850+(tick*113)%14000) * 1024,
		LocalIP:             netip.MustParseAddr("192.168.1.42"),
		InterfaceName:       "Ethernet",
	}
	snap.Disk = collector.DiskMetrics{
		TotalBytes:       512 * gib,
		UsedBytes:        320 * gib,
		FreeBytes:        192 * gib,
		UsedPercent:      62.5,
		ReadBytesPerSec:  float64(4+(tick*11)%90) * 1024 * 1024,
		WriteBytesPerSec: float64(250+(tick*29)%4000) * 1024,
	}
	return snap
}

func startPipelineHarness(tb testing.TB, mode pipelineMode) (*Coordinator, *fakeRuntime) {
	tb.Helper()

	cfg := configForPipelineMode(mode)
	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		LoadConfig:     func() (config.Config, error) { return cfg.Clone(), nil },
		SaveConfig:     func(config.Config) error { return nil },
		DisableSampler: true,
	})
	if err := coord.Start(rt); err != nil {
		tb.Fatalf("Start() error = %v", err)
	}
	tb.Cleanup(func() {
		if err := coord.Shutdown(); err != nil {
			tb.Errorf("Shutdown() error = %v", err)
		}
	})

	if mode.openPanel {
		coord.TogglePanel(vivaapp.StatusAnchor{})
	}
	if got := coord.Panel().Open(); got != mode.openPanel {
		tb.Fatalf("Panel().Open() = %v, want %v", got, mode.openPanel)
	}
	if got := coord.Widgets().OpenCount(); got != mode.wantWidgetCount {
		tb.Fatalf("Widgets().OpenCount() = %d, want %d", got, mode.wantWidgetCount)
	}
	return coord, rt
}

// BenchmarkPipeline1HzTick measures the full end-to-end 1 Hz dataflow from
// SnapshotMailbox.Publish -> keeper Invalidator.Invalidate / OnWake ->
// MetricsStore.Ingest -> tray.Controller.Update -> panel.Panel.Apply ->
// widget.Manager.Apply across tray-only, default-two-widget, and all-open modes.
func BenchmarkPipeline1HzTick(b *testing.B) {
	snap := realisticPipelineSnapshot(0)

	for _, mode := range pipelineModes {
		b.Run(mode.name, func(b *testing.B) {
			coord, rt := startPipelineHarness(b, mode)

			// Warm up initial cached labels, icon signature, and ring buffers.
			for range 2 {
				coord.PublishSnapshot(&snap)
				if woke := rt.drainWakes(); woke != 1 {
					b.Fatalf("warmup drainWakes() = %d, want 1", woke)
				}
			}

			b.ReportAllocs()
			for b.Loop() {
				coord.PublishSnapshot(&snap)
				_ = rt.drainWakes()
			}
		})
	}
}

// TestPipeline1HzZeroAllocs enforces the 0 allocs/op red-line across the full
// end-to-end 1 Hz tick pipeline (Publish -> keeper Wake/OnWake -> Ingest ->
// tray Update -> panel Apply -> widget Manager Apply).
//
// Intentionally non-parallel because testing.AllocsPerRun requires exclusive
// execution.
func TestPipeline1HzZeroAllocs(t *testing.T) {
	snap := realisticPipelineSnapshot(0)

	for _, mode := range pipelineModes {
		t.Run(mode.name, func(t *testing.T) {
			coord, rt := startPipelineHarness(t, mode)

			for range 2 {
				coord.PublishSnapshot(&snap)
				if woke := rt.drainWakes(); woke != 1 {
					t.Fatalf("warmup drainWakes() = %d, want 1", woke)
				}
			}

			beforeSamples := coord.Store().SampleCount()
			beforeCPUVersion := coord.Store().CPUHistory().Version()
			beforeWakes := rt.wakeCount.Load()

			const runs = 200
			allocs := testing.AllocsPerRun(runs, func() {
				coord.PublishSnapshot(&snap)
				if woke := rt.drainWakes(); woke != 1 {
					t.Fatalf("drainWakes() = %d, want 1", woke)
				}
			})

			if allocs != 0 {
				t.Errorf("%s end-to-end 1 Hz pipeline allocated %.2f allocs/op, want 0", mode.name, allocs)
			}
			// testing.AllocsPerRun executes 1 warmup call plus `runs` measured calls.
			const wantDelta = runs + 1
			if got := coord.Store().SampleCount() - beforeSamples; got != wantDelta {
				t.Errorf("SampleCount delta = %d, want %d", got, wantDelta)
			}
			if got := coord.Store().CPUHistory().Version() - beforeCPUVersion; got != wantDelta {
				t.Errorf("CPUHistory.Version delta = %d, want %d", got, wantDelta)
			}
			if got := rt.wakeCount.Load() - beforeWakes; got != wantDelta {
				t.Errorf("wakeCount delta = %d, want %d", got, wantDelta)
			}
		})
	}
}

// TestPipelineSustainedHeapStability exercises 600 simulated 1 Hz ticks (10
// simulated minutes) in both steady-state and continuously varying workloads to
// verify ~0 net live heap growth with no retained per-tick leaks.
//
// Intentionally non-parallel so runtime.ReadMemStats reflects only this test.
func TestPipelineSustainedHeapStability(t *testing.T) {
	const (
		warmupTicks     = collector.HistoryPoints // Fill all 60-point ring buffers.
		sustainedTicks  = 600                     // 10 simulated minutes at 1 Hz.
		maxNetHeapBytes = 64 << 10                // 64 KiB ceiling for GC/runtime jitter.
		maxNetObjects   = 128                     // Well below 1 object/tick over 600 ticks.
	)

	cases := []struct {
		name    string
		mode    pipelineMode
		varying bool
	}{
		{
			name:    "SteadyState_TrayOnlyClosed",
			mode:    pipelineModes[0],
			varying: false,
		},
		{
			name:    "SteadyState_AllSurfacesOpen",
			mode:    pipelineModes[2],
			varying: false,
		},
		{
			name:    "VaryingLoad_TrayOnlyClosed",
			mode:    pipelineModes[0],
			varying: true,
		},
		{
			name:    "VaryingLoad_AllSurfacesOpen",
			mode:    pipelineModes[2],
			varying: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			coord, rt := startPipelineHarness(t, tc.mode)
			steadySnap := realisticPipelineSnapshot(0)

			// Warm up caches, tray buffers, and 60-point ring buffers.
			for i := range warmupTicks {
				snap := steadySnap
				if tc.varying {
					snap = realisticPipelineSnapshot(i)
				}
				coord.PublishSnapshot(&snap)
				if woke := rt.drainWakes(); woke != 1 {
					t.Fatalf("warmup tick %d: drainWakes() = %d, want 1", i, woke)
				}
			}

			beforeSamples := coord.Store().SampleCount()
			beforeWakes := rt.wakeCount.Load()
			beforeIcons := statusItemIconUpdates(rt)

			runtime.GC()
			runtime.GC()
			var before runtime.MemStats
			runtime.ReadMemStats(&before)

			for i := range sustainedTicks {
				snap := steadySnap
				if tc.varying {
					snap = realisticPipelineSnapshot(warmupTicks + i)
				}
				coord.PublishSnapshot(&snap)
				if woke := rt.drainWakes(); woke != 1 {
					t.Fatalf("tick %d: drainWakes() = %d, want 1", i, woke)
				}
			}

			runtime.GC()
			runtime.GC()
			var after runtime.MemStats
			runtime.ReadMemStats(&after)

			if got := coord.Store().SampleCount() - beforeSamples; got != sustainedTicks {
				t.Errorf("SampleCount delta = %d, want %d", got, sustainedTicks)
			}
			if got := rt.wakeCount.Load() - beforeWakes; got != sustainedTicks {
				t.Errorf("wakeCount delta = %d, want %d", got, sustainedTicks)
			}
			if tc.varying {
				if iconDelta := statusItemIconUpdates(rt) - beforeIcons; iconDelta == 0 {
					t.Errorf("varying workload produced 0 tray icon updates over %d ticks", sustainedTicks)
				}
			}

			var netHeapGrowth uint64
			if after.HeapAlloc > before.HeapAlloc {
				netHeapGrowth = after.HeapAlloc - before.HeapAlloc
			}
			var netObjectGrowth uint64
			if after.HeapObjects > before.HeapObjects {
				netObjectGrowth = after.HeapObjects - before.HeapObjects
			}
			t.Logf("%s (%d ticks): heap=%d->%d B (growth +%d B), objects=%d->%d (growth +%d), sys=%d KiB",
				tc.name, sustainedTicks,
				before.HeapAlloc, after.HeapAlloc, netHeapGrowth,
				before.HeapObjects, after.HeapObjects, netObjectGrowth,
				after.Sys/1024,
			)

			if netHeapGrowth > maxNetHeapBytes {
				t.Errorf("net live heap grew by %d bytes over %d ticks (limit %d bytes)",
					netHeapGrowth, sustainedTicks, maxNetHeapBytes)
			}
			if netObjectGrowth > maxNetObjects {
				t.Errorf("net live heap objects grew by %d over %d ticks (limit %d)",
					netObjectGrowth, sustainedTicks, maxNetObjects)
			}
		})
	}
}

func statusItemIconUpdates(rt *fakeRuntime) int {
	rt.mu.Lock()
	var item *fakeStatusItem
	if len(rt.statusItems) > 0 {
		item = rt.statusItems[0]
	}
	rt.mu.Unlock()
	if item == nil {
		return 0
	}
	item.mu.Lock()
	defer item.mu.Unlock()
	return item.iconUpdates
}
