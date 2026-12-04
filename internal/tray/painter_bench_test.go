package tray_test

import (
	"testing"

	"murmur/internal/collector"
	"murmur/internal/model"
	"murmur/internal/tray"
)

func BenchmarkPainter_RenderRGBA_Bars(b *testing.B) {
	p := tray.NewPainter()
	snap := collector.Snapshot{
		CPU:    collector.CPUMetrics{TotalPercent: 48},
		Memory: collector.MemoryMetrics{UsedPercent: 74},
	}
	b.ReportAllocs()

	for b.Loop() {
		snap.CPU.TotalPercent = float32(int(snap.CPU.TotalPercent+1) % 101)
		_, _ = p.RenderRGBA(model.StyleBars, snap)
	}
}

func BenchmarkPainter_RenderRGBA_Ring(b *testing.B) {
	p := tray.NewPainter()
	snap := collector.Snapshot{
		CPU:    collector.CPUMetrics{TotalPercent: 62},
		Memory: collector.MemoryMetrics{UsedPercent: 85},
	}
	b.ReportAllocs()

	for b.Loop() {
		snap.CPU.TotalPercent = float32(int(snap.CPU.TotalPercent+1) % 101)
		_, _ = p.RenderRGBA(model.StyleRing, snap)
	}
}

func BenchmarkPainter_RenderPNG_Bars(b *testing.B) {
	p := tray.NewPainter()
	snap := collector.Snapshot{
		CPU:    collector.CPUMetrics{TotalPercent: 48},
		Memory: collector.MemoryMetrics{UsedPercent: 74},
	}
	// Warm encoder buffer pool once outside timed loop.
	_, _, _ = p.Render(model.StyleBars, snap)
	b.ReportAllocs()

	for b.Loop() {
		snap.CPU.TotalPercent = float32(int(snap.CPU.TotalPercent+1) % 101)
		_, _, _ = p.Render(model.StyleBars, snap)
	}
}
