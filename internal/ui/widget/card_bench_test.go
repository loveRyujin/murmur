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
	}
	snap.CPU.SetCores([]float32{22, 41, 35, 68, 19, 55, 48, 30, 62, 27, 44, 51})

	cpuRB := collector.NewRingBuffer()
	downRB := collector.NewRingBuffer()
	upRB := collector.NewRingBuffer()
	for i := range collector.HistoryPoints {
		cpuRB.Push(float32(30 + i%25))
		downRB.Push(float32(1024 * (10 + i%20)))
		upRB.Push(float32(1024 * (2 + i%8)))
	}
	return snap, widget.HistoryViews{
		CPU:      cpuRB,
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
}
