package tray_test

import (
	"testing"

	"murmur/internal/collector"
	"murmur/internal/model"
	"murmur/internal/tray"
)

func BenchmarkPainter_RenderStraightRGBACacheHit(b *testing.B) {
	snap := collector.Snapshot{
		CPU:    collector.CPUMetrics{TotalPercent: 42},
		Memory: collector.MemoryMetrics{UsedPercent: 68},
		Network: collector.NetworkMetrics{
			UploadBytesPerSec:   420 * tray.BytesPerKB,
			DownloadBytesPerSec: 2.4 * tray.BytesPerMB,
		},
	}

	for _, style := range model.AllTrayStyles() {
		b.Run(style.String(), func(b *testing.B) {
			p := tray.NewPainter()
			_, _, _ = p.RenderStraightRGBA(style, snap)
			b.ReportAllocs()

			for b.Loop() {
				_, _, _ = p.RenderStraightRGBA(style, snap)
			}
		})
	}
}

func BenchmarkPainter_RenderStraightRGBADirty(b *testing.B) {
	for _, style := range model.AllTrayStyles() {
		b.Run(style.String(), func(b *testing.B) {
			p := tray.NewPainter()
			var tick int
			b.ReportAllocs()

			for b.Loop() {
				tick++
				pct := float32((tick*17)%85 + 15)
				snap := collector.Snapshot{
					CPU:    collector.CPUMetrics{TotalPercent: pct},
					Memory: collector.MemoryMetrics{UsedPercent: 114 - pct},
					Network: collector.NetworkMetrics{
						UploadBytesPerSec:   float64((tick*19)%990+1) * tray.BytesPerKB,
						DownloadBytesPerSec: float64((tick*23)%980+10) * tray.BytesPerMB,
					},
				}
				_, _, _ = p.RenderStraightRGBA(style, snap)
			}
		})
	}
}

func BenchmarkPainter_RenderCacheHit(b *testing.B) {
	snap := collector.Snapshot{
		CPU:    collector.CPUMetrics{TotalPercent: 42},
		Memory: collector.MemoryMetrics{UsedPercent: 68},
		Network: collector.NetworkMetrics{
			UploadBytesPerSec:   420 * tray.BytesPerKB,
			DownloadBytesPerSec: 2.4 * tray.BytesPerMB,
		},
	}

	for _, style := range model.AllTrayStyles() {
		b.Run(style.String(), func(b *testing.B) {
			p := tray.NewPainter()
			_, _, _ = p.Render(style, snap)
			b.ReportAllocs()

			for b.Loop() {
				_, _, _ = p.Render(style, snap)
			}
		})
	}
}

func BenchmarkPainter_RenderRGBA(b *testing.B) {
	for _, style := range model.AllTrayStyles() {
		b.Run(style.String(), func(b *testing.B) {
			p := tray.NewPainter()
			var tick int
			b.ReportAllocs()

			for b.Loop() {
				tick++
				pct := float32((tick*17)%85 + 15)
				snap := collector.Snapshot{
					CPU:    collector.CPUMetrics{TotalPercent: pct},
					Memory: collector.MemoryMetrics{UsedPercent: 114 - pct},
					Network: collector.NetworkMetrics{
						UploadBytesPerSec:   float64((tick*19)%990+1) * tray.BytesPerKB,
						DownloadBytesPerSec: float64((tick*23)%980+10) * tray.BytesPerMB,
					},
				}
				_, _, _ = p.RenderRGBA(style, snap)
			}
		})
	}
}

func BenchmarkPainter_RenderPNGDirty(b *testing.B) {
	for _, style := range model.AllTrayStyles() {
		b.Run(style.String(), func(b *testing.B) {
			p := tray.NewPainter()
			var tick int
			// Warm encoder buffer pool once before measurement.
			_, _, _ = p.Render(style, collector.Snapshot{})
			b.ReportAllocs()

			for b.Loop() {
				tick++
				pct := float32((tick*17)%85 + 15)
				snap := collector.Snapshot{
					CPU:    collector.CPUMetrics{TotalPercent: pct},
					Memory: collector.MemoryMetrics{UsedPercent: 114 - pct},
					Network: collector.NetworkMetrics{
						UploadBytesPerSec:   float64((tick*19)%990+1) * tray.BytesPerKB,
						DownloadBytesPerSec: float64((tick*23)%980+10) * tray.BytesPerMB,
					},
				}
				_, _, _ = p.Render(style, snap)
			}
		})
	}
}
