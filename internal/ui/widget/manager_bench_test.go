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
			hist.GPU.Push(38.2)
			hist.Download.Push(12 * 1024)
			hist.Upload.Push(2 * 1024)
			_ = mgr.Apply(snap, hist)
		}
	})
}

func TestManager_ZeroAllocApply(t *testing.T) {
	// Intentionally non-parallel: testing.AllocsPerRun requires exclusive execution.
	snap, hist := benchmarkSnapshot()

	t.Run("AllDisabled", func(t *testing.T) {
		mgr := widget.NewManager(widget.Options{Opener: newFakeOpener()})
		defer mgr.CloseAll()

		allocs := testing.AllocsPerRun(50, func() {
			_ = mgr.Apply(snap, hist)
		})
		if allocs != 0 {
			t.Errorf("Manager.Apply(AllDisabled) allocs = %v, want 0", allocs)
		}
	})

	t.Run("TwoOpenSteadyState", func(t *testing.T) {
		mgr := widget.NewManager(widget.Options{Opener: newFakeOpener()})
		defer mgr.CloseAll()
		if err := mgr.SyncConfig(config.Default()); err != nil {
			t.Fatalf("SyncConfig failed: %v", err)
		}
		mgr.Apply(snap, hist)

		allocs := testing.AllocsPerRun(50, func() {
			_ = mgr.Apply(snap, hist)
		})
		if allocs != 0 {
			t.Errorf("Manager.Apply(TwoOpenSteadyState) allocs = %v, want 0", allocs)
		}
	})

	t.Run("AllFourOpenRollingTick", func(t *testing.T) {
		mgr := widget.NewManager(widget.Options{Opener: newFakeOpener()})
		defer mgr.CloseAll()
		cfg := config.Default()
		for _, id := range model.AllWidgetIDs() {
			cfg.Widgets[id] = config.WidgetPlacement{Enabled: true}
		}
		if err := mgr.SyncConfig(cfg); err != nil {
			t.Fatalf("SyncConfig failed: %v", err)
		}
		mgr.Apply(snap, hist)

		allocs := testing.AllocsPerRun(50, func() {
			hist.CPU.Push(42.4)
			hist.GPU.Push(38.2)
			hist.Download.Push(12 * 1024)
			hist.Upload.Push(2 * 1024)
			_ = mgr.Apply(snap, hist)
		})
		if allocs != 0 {
			t.Errorf("Manager.Apply(AllFourOpenRollingTick) allocs = %v, want 0", allocs)
		}
	})
}
