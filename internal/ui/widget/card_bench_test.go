package widget_test

import (
	"net/netip"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"murmur/internal/collector"
	"murmur/internal/ui/theme"
	"murmur/internal/ui/widget"
)

func benchmarkSnapshot() (*collector.Snapshot, widget.HistoryViews) {
	const gb = uint64(1) << 30
	snap := &collector.Snapshot{
		CPU: collector.CPUMetrics{
			TotalPercent: 42.4,
		},
		Memory: collector.MemoryMetrics{
			UsedBytes:   14*gb + gb/5,
			TotalBytes:  32 * gb,
			UsedPercent: 44.4,
			SwapPercent: 12.0,
		},
		Network: collector.NetworkMetrics{
			UploadBytesPerSec:   1.8 * 1024 * 1024,
			DownloadBytesPerSec: 12.4 * 1024 * 1024,
			LocalIP:             netip.MustParseAddr("192.168.1.42"),
		},
		Disk: collector.DiskMetrics{
			UsedBytes:        370 * gb,
			TotalBytes:       500 * gb,
			UsedPercent:      74.0,
			ReadBytesPerSec:  45.2 * 1024 * 1024,
			WriteBytesPerSec: 12.8 * 1024 * 1024,
		},
		GPU: collector.GPUMetrics{
			Adapters: [collector.MaxGPUs]collector.GPUAdapterMetrics{
				{
					ID:              "0x0000000000012345",
					Name:            "NVIDIA GeForce RTX 4070",
					UtilPercent:     38.2,
					VRAMUsedBytes:   4 * gb,
					VRAMTotalBytes:  12 * gb,
					SharedUsedBytes: 256 * (1 << 20),
					IsDiscrete:      true,
					Valid:           true,
				},
			},
			Count:       1,
			ActiveIndex: 0,
			Available:   true,
		},
	}
	snap.CPU.SetCores([]float32{22, 41, 35, 68, 19, 55, 48, 30, 62, 27, 44, 51})

	cpuRB := collector.NewRingBuffer()
	gpuRB := collector.NewRingBuffer()
	downRB := collector.NewRingBuffer()
	upRB := collector.NewRingBuffer()
	for i := range collector.HistoryPoints {
		cpuRB.Push(float32(30 + i%25))
		gpuRB.Push(float32(25 + i%40))
		downRB.Push(float32(1024 * (10 + i%20)))
		upRB.Push(float32(1024 * (2 + i%8)))
	}
	return snap, widget.HistoryViews{
		CPU:      cpuRB,
		GPU:      gpuRB,
		Download: downRB,
		Upload:   upRB,
	}
}

func BenchmarkCardsApplySteadyState(b *testing.B) {
	snap, hist := benchmarkSnapshot()

	b.Run("CPU", func(b *testing.B) {
		card := widget.NewCPUCard()
		card.Apply(snap, hist)
		b.ReportAllocs()
		for b.Loop() {
			_ = card.Apply(snap, hist)
		}
	})

	b.Run("Memory", func(b *testing.B) {
		card := widget.NewMemoryCard()
		card.Apply(snap, hist)
		b.ReportAllocs()
		for b.Loop() {
			_ = card.Apply(snap, hist)
		}
	})

	b.Run("Network", func(b *testing.B) {
		card := widget.NewNetworkCard()
		card.Apply(snap, hist)
		b.ReportAllocs()
		for b.Loop() {
			_ = card.Apply(snap, hist)
		}
	})

	b.Run("Disk", func(b *testing.B) {
		card := widget.NewDiskCard()
		card.Apply(snap, hist)
		b.ReportAllocs()
		for b.Loop() {
			_ = card.Apply(snap, hist)
		}
	})

	b.Run("GPU", func(b *testing.B) {
		card := widget.NewGPUCard()
		card.Apply(snap, hist)
		b.ReportAllocs()
		for b.Loop() {
			_ = card.Apply(snap, hist)
		}
	})
}

func BenchmarkCardsWarmPaint(b *testing.B) {
	snap, hist := benchmarkSnapshot()
	size := gfx.Size{Width: theme.WidgetWidth, Height: theme.WidgetHeight}

	benchPaint := func(b *testing.B, pageCfg ui.PageConfig) {
		b.Helper()
		page := ui.NewPage(pageCfg)
		defer page.Close()
		canvas := new(gfx.Canvas)

		// Warm layout, font measurement, and Viva node/chart caches.
		for range 3 {
			canvas.Reset()
			page.Paint(canvas, size)
		}

		b.ReportAllocs()
		for b.Loop() {
			canvas.Reset()
			page.Paint(canvas, size)
		}
	}

	b.Run("CPU", func(b *testing.B) {
		card := widget.NewCPUCard()
		card.Apply(snap, hist)
		benchPaint(b, card.PageConfig())
	})

	b.Run("Memory", func(b *testing.B) {
		card := widget.NewMemoryCard()
		card.Apply(snap, hist)
		benchPaint(b, card.PageConfig())
	})

	b.Run("Network", func(b *testing.B) {
		card := widget.NewNetworkCard()
		card.Apply(snap, hist)
		benchPaint(b, card.PageConfig())
	})

	b.Run("Disk", func(b *testing.B) {
		card := widget.NewDiskCard()
		card.Apply(snap, hist)
		benchPaint(b, card.PageConfig())
	})

	b.Run("GPU", func(b *testing.B) {
		card := widget.NewGPUCard()
		card.Apply(snap, hist)
		benchPaint(b, card.PageConfig())
	})
}

func TestCards_ZeroAllocSteadyStateApply(t *testing.T) {
	// Intentionally non-parallel: testing.AllocsPerRun requires exclusive execution.
	snap, hist := benchmarkSnapshot()

	cards := []struct {
		name  string
		apply func()
	}{
		{
			name: "CPU",
			apply: func() {
				c := widget.NewCPUCard()
				c.Apply(snap, hist)
				allocs := testing.AllocsPerRun(50, func() {
					_ = c.Apply(snap, hist)
				})
				if allocs != 0 {
					t.Errorf("CPUCard steady-state Apply allocs = %v, want 0", allocs)
				}
				rollingAllocs := testing.AllocsPerRun(50, func() {
					hist.CPU.Push(42.4)
					_ = c.Apply(snap, hist)
				})
				if rollingAllocs != 0 {
					t.Errorf("CPUCard rolling-tick Apply allocs = %v, want 0", rollingAllocs)
				}
			},
		},
		{
			name: "Memory",
			apply: func() {
				c := widget.NewMemoryCard()
				c.Apply(snap, hist)
				allocs := testing.AllocsPerRun(50, func() {
					_ = c.Apply(snap, hist)
				})
				if allocs != 0 {
					t.Errorf("MemoryCard steady-state Apply allocs = %v, want 0", allocs)
				}
			},
		},
		{
			name: "Network",
			apply: func() {
				c := widget.NewNetworkCard()
				c.Apply(snap, hist)
				allocs := testing.AllocsPerRun(50, func() {
					_ = c.Apply(snap, hist)
				})
				if allocs != 0 {
					t.Errorf("NetworkCard steady-state Apply allocs = %v, want 0", allocs)
				}
				rollingAllocs := testing.AllocsPerRun(50, func() {
					hist.Download.Push(12 * 1024)
					hist.Upload.Push(2 * 1024)
					_ = c.Apply(snap, hist)
				})
				if rollingAllocs != 0 {
					t.Errorf("NetworkCard rolling-tick Apply allocs = %v, want 0", rollingAllocs)
				}
			},
		},
		{
			name: "Disk",
			apply: func() {
				c := widget.NewDiskCard()
				c.Apply(snap, hist)
				allocs := testing.AllocsPerRun(50, func() {
					_ = c.Apply(snap, hist)
				})
				if allocs != 0 {
					t.Errorf("DiskCard steady-state Apply allocs = %v, want 0", allocs)
				}
			},
		},
		{
			name: "GPU",
			apply: func() {
				c := widget.NewGPUCard()
				c.Apply(snap, hist)
				allocs := testing.AllocsPerRun(50, func() {
					_ = c.Apply(snap, hist)
				})
				if allocs != 0 {
					t.Errorf("GPUCard steady-state Apply allocs = %v, want 0", allocs)
				}
				rollingAllocs := testing.AllocsPerRun(50, func() {
					hist.GPU.Push(38.2)
					_ = c.Apply(snap, hist)
				})
				if rollingAllocs != 0 {
					t.Errorf("GPUCard rolling-tick Apply allocs = %v, want 0", rollingAllocs)
				}
			},
		},
	}

	for _, tc := range cards {
		t.Run(tc.name, func(t *testing.T) {
			tc.apply()
		})
	}
}

func TestCards_ZeroAllocWarmPaint(t *testing.T) {
	// Intentionally non-parallel: testing.AllocsPerRun requires exclusive execution.
	snap, hist := benchmarkSnapshot()
	size := gfx.Size{Width: theme.WidgetWidth, Height: theme.WidgetHeight}

	checkWarmPaint := func(t *testing.T, pageCfg ui.PageConfig) {
		t.Helper()
		page := ui.NewPage(pageCfg)
		defer page.Close()
		canvas := new(gfx.Canvas)

		for range 3 {
			canvas.Reset()
			page.Paint(canvas, size)
		}

		allocs := testing.AllocsPerRun(20, func() {
			canvas.Reset()
			page.Paint(canvas, size)
		})
		if allocs != 0 {
			t.Errorf("warm Paint allocs = %v, want 0", allocs)
		}
	}

	t.Run("CPU", func(t *testing.T) {
		c := widget.NewCPUCard()
		c.Apply(snap, hist)
		checkWarmPaint(t, c.PageConfig())
	})
	t.Run("Memory", func(t *testing.T) {
		c := widget.NewMemoryCard()
		c.Apply(snap, hist)
		checkWarmPaint(t, c.PageConfig())
	})
	t.Run("Network", func(t *testing.T) {
		c := widget.NewNetworkCard()
		c.Apply(snap, hist)
		checkWarmPaint(t, c.PageConfig())
	})
	t.Run("Disk", func(t *testing.T) {
		c := widget.NewDiskCard()
		c.Apply(snap, hist)
		checkWarmPaint(t, c.PageConfig())
	})
	t.Run("GPU", func(t *testing.T) {
		c := widget.NewGPUCard()
		c.Apply(snap, hist)
		checkWarmPaint(t, c.PageConfig())
	})
}
