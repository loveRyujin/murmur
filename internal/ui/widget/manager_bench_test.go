package widget_test

import (
	"testing"

	"murmur/internal/config"
	"murmur/internal/model"
	"murmur/internal/ui/widget"
)

func BenchmarkManagerApply(b *testing.B) {
	snap, hist := benchmarkSnapshot()

	b.Run("AllDisabled", func(b *testing.B) {
		mgr := widget.NewManager(widget.Options{Opener: newFakeOpener()})
		defer mgr.CloseAll()

		b.ReportAllocs()
		for b.Loop() {
			_ = mgr.Apply(snap, hist)
		}
	})

	b.Run("TwoOpenSteadyState", func(b *testing.B) {
		mgr := widget.NewManager(widget.Options{Opener: newFakeOpener()})
		defer mgr.CloseAll()
		if err := mgr.SyncConfig(config.Default()); err != nil {
			b.Fatalf("SyncConfig failed: %v", err)
		}
		mgr.Apply(snap, hist)

		b.ReportAllocs()
		for b.Loop() {
			_ = mgr.Apply(snap, hist)
		}
	})

	b.Run("AllFourOpenSteadyState", func(b *testing.B) {
		mgr := widget.NewManager(widget.Options{Opener: newFakeOpener()})
		defer mgr.CloseAll()
		cfg := config.Default()
		for _, id := range model.AllWidgetIDs() {
			cfg.Widgets[id] = config.WidgetPlacement{Enabled: true}
		}
		if err := mgr.SyncConfig(cfg); err != nil {
			b.Fatalf("SyncConfig failed: %v", err)
		}
		mgr.Apply(snap, hist)

		b.ReportAllocs()
		for b.Loop() {
			_ = mgr.Apply(snap, hist)
		}
	})

	b.Run("AllFourOpenRollingTick", func(b *testing.B) {
		mgr := widget.NewManager(widget.Options{Opener: newFakeOpener()})
		defer mgr.CloseAll()
		cfg := config.Default()
		for _, id := range model.AllWidgetIDs() {
			cfg.Widgets[id] = config.WidgetPlacement{Enabled: true}
		}
		if err := mgr.SyncConfig(cfg); err != nil {
			b.Fatalf("SyncConfig failed: %v", err)
		}
		mgr.Apply(snap, hist)

		b.ReportAllocs()
		for b.Loop() {
			hist.CPU.Push(42.4)
			hist.Download.Push(12 * 1024)
			hist.Upload.Push(2 * 1024)
			_ = mgr.Apply(snap, hist)
		}
	})
}
