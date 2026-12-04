package tray_test

import (
	"testing"

	"murmur/internal/collector"
	"murmur/internal/model"
	"murmur/internal/tray"
)

func BenchmarkController_UpdateUnchanged(b *testing.B) {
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
			sink := &fakeStatusItemSink{}
			ctrl := tray.NewController(nil, style, false, tray.Callbacks{})
			_ = ctrl.StatusItemConfig(style, snap)
			ctrl.Attach(sink)

			b.ReportAllocs()
			for b.Loop() {
				_, _ = ctrl.Update(snap)
			}
		})
	}
}

func BenchmarkController_UpdateDirty(b *testing.B) {
	for _, style := range model.AllTrayStyles() {
		b.Run(style.String(), func(b *testing.B) {
			sink := &fakeStatusItemSink{}
			ctrl := tray.NewController(nil, style, false, tray.Callbacks{})
			_ = ctrl.StatusItemConfig(style, collector.Snapshot{})
			ctrl.Attach(sink)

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
				_, _ = ctrl.Update(snap)
			}
		})
	}
}
