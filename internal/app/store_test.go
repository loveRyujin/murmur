package app

import (
	"math"
	"testing"

	"murmur/internal/collector"
)

func TestMetricsStoreIngestAndHistory(t *testing.T) {
	t.Parallel()

	store := NewMetricsStore()
	if snap, ok := store.Latest(); ok || snap != nil {
		t.Fatalf("empty store Latest() = (%v, %v), want (nil, false)", snap, ok)
	}
	if store.SampleCount() != 0 {
		t.Fatalf("empty store SampleCount() = %d, want 0", store.SampleCount())
	}

	// Nil ingest is a no-op.
	store.Ingest(nil)
	if store.SampleCount() != 0 {
		t.Fatalf("SampleCount() after nil ingest = %d, want 0", store.SampleCount())
	}

	snap1 := collector.Snapshot{
		CPU: collector.CPUMetrics{TotalPercent: 42.5},
		Network: collector.NetworkMetrics{
			DownloadBytesPerSec: 12000,
			UploadBytesPerSec:   3400,
		},
	}
	store.Ingest(&snap1)

	got, ok := store.Latest()
	if !ok || got == nil {
		t.Fatal("Latest() returned not ok after Ingest")
	}
	if got.CPU.TotalPercent != 42.5 {
		t.Errorf("Latest CPU = %v, want 42.5", got.CPU.TotalPercent)
	}
	if store.SampleCount() != 1 {
		t.Errorf("SampleCount() = %d, want 1", store.SampleCount())
	}

	// Mutating caller's snapshot must not affect stored latest snapshot.
	snap1.CPU.TotalPercent = 99
	if got, _ := store.Latest(); got.CPU.TotalPercent != 42.5 {
		t.Errorf("mutating caller snapshot leaked into store: got %v", got.CPU.TotalPercent)
	}

	// Out-of-range and NaN/Inf readings must clamp cleanly into ring buffers.
	snap2 := collector.Snapshot{
		CPU: collector.CPUMetrics{TotalPercent: 150},
		Network: collector.NetworkMetrics{
			DownloadBytesPerSec: math.NaN(),
			UploadBytesPerSec:   math.Inf(1),
		},
	}
	store.Ingest(&snap2)

	if v, ok := store.CPUHistory().Latest(); !ok || v != 100 {
		t.Errorf("CPUHistory().Latest() = (%v, %v), want (100, true)", v, ok)
	}
	if v, ok := store.NetDownHistory().Latest(); !ok || v != 0 {
		t.Errorf("NetDownHistory().Latest() = (%v, %v), want (0, true)", v, ok)
	}
	if v, ok := store.NetUpHistory().Latest(); !ok || v != 0 {
		t.Errorf("NetUpHistory().Latest() = (%v, %v), want (0, true)", v, ok)
	}

	views := store.HistoryViews()
	if views.CPU != store.CPUHistory() || views.Download != store.NetDownHistory() || views.Upload != store.NetUpHistory() {
		t.Fatal("HistoryViews() pointers do not match store ring buffers")
	}
}

func TestMetricsStoreIngestZeroAllocs(t *testing.T) {
	store := NewMetricsStore()
	snap := collector.Snapshot{
		CPU: collector.CPUMetrics{TotalPercent: 37.5},
		Network: collector.NetworkMetrics{
			DownloadBytesPerSec: 1_500_000,
			UploadBytesPerSec:   250_000,
		},
	}
	store.Ingest(&snap)

	allocs := testing.AllocsPerRun(200, func() {
		store.Ingest(&snap)
		_ = store.HistoryViews()
	})
	if allocs != 0 {
		t.Fatalf("MetricsStore.Ingest allocated %.2f allocs/op, want 0", allocs)
	}
}
