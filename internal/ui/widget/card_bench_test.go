package widget_test

import (
	"net/netip"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"murmur/internal/collector"
	"murmur/internal/model"
	"murmur/internal/ui/widget"
)

func benchmarkSnapshot() *collector.Snapshot {
	const gb = uint64(1) << 30
	snap := &collector.Snapshot{
		CPU: collector.CPUMetrics{
			TotalPercent:     42.4,
			LogicalCoreCount: 12,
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
	return snap
}

func BenchmarkSummaryCardApplySteadyState(b *testing.B) {
	snap := benchmarkSnapshot()

	b.Run("Card", func(b *testing.B) {
		card := widget.NewSummaryCard()
		card.SetLayout(model.WidgetLayoutCard)
		card.SetMetrics(widget.SummaryMetrics{CPU: true, GPU: true, Memory: true, Network: true, Disk: true})
		card.Apply(snap)
		b.ReportAllocs()
		for b.Loop() {
			_ = card.Apply(snap)
		}
	})

	b.Run("Bar", func(b *testing.B) {
		card := widget.NewSummaryCard()
		card.SetLayout(model.WidgetLayoutBar)
		card.SetMetrics(widget.SummaryMetrics{CPU: true, GPU: true, Memory: true, Network: true, Disk: true})
		card.Apply(snap)
		b.ReportAllocs()
		for b.Loop() {
			_ = card.Apply(snap)
		}
	})
}

func BenchmarkSummaryCardWarmPaint(b *testing.B) {
	snap := benchmarkSnapshot()

	benchPaint := func(b *testing.B, layout model.WidgetLayout) {
		b.Helper()
		card := widget.NewSummaryCard()
		card.SetLayout(layout)
		card.SetMetrics(widget.SummaryMetrics{CPU: true, GPU: true, Memory: true, Network: true, Disk: true})
		card.Apply(snap)

		w, h := card.Dimensions()
		size := gfx.Size{Width: float32(w), Height: float32(h)}
		page := ui.NewPage(card.PageConfig())
		defer page.Close()
		canvas := new(gfx.Canvas)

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

	b.Run("Card", func(b *testing.B) {
		benchPaint(b, model.WidgetLayoutCard)
	})
	b.Run("Bar", func(b *testing.B) {
		benchPaint(b, model.WidgetLayoutBar)
	})
}

func TestSummaryCard_ZeroAllocSteadyStateApply(t *testing.T) {
	// Intentionally non-parallel: testing.AllocsPerRun requires exclusive execution.
	snap := benchmarkSnapshot()

	for _, layout := range model.AllWidgetLayouts() {
		t.Run(layout.String(), func(t *testing.T) {
			card := widget.NewSummaryCard()
			card.SetLayout(layout)
			card.SetMetrics(widget.SummaryMetrics{CPU: true, GPU: true, Memory: true, Network: true, Disk: true})
			card.Apply(snap)

			allocs := testing.AllocsPerRun(50, func() {
				_ = card.Apply(snap)
			})
			if allocs != 0 {
				t.Errorf("SummaryCard(%v) steady-state Apply allocs = %v, want 0", layout, allocs)
			}
		})
	}
}

func TestSummaryCard_ZeroAllocWarmPaint(t *testing.T) {
	// Intentionally non-parallel: testing.AllocsPerRun requires exclusive execution.
	snap := benchmarkSnapshot()

	for _, layout := range model.AllWidgetLayouts() {
		t.Run(layout.String(), func(t *testing.T) {
			card := widget.NewSummaryCard()
			card.SetLayout(layout)
			card.SetMetrics(widget.SummaryMetrics{CPU: true, GPU: true, Memory: true, Network: true, Disk: true})
			card.Apply(snap)

			w, h := card.Dimensions()
			size := gfx.Size{Width: float32(w), Height: float32(h)}
			page := ui.NewPage(card.PageConfig())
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
				t.Errorf("SummaryCard(%v) warm Paint allocs = %v, want 0", layout, allocs)
			}
		})
	}
}
