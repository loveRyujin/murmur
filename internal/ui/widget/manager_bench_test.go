package widget_test

import (
	"testing"

	"murmur/internal/config"
	"murmur/internal/model"
	"murmur/internal/ui/widget"
)

func BenchmarkManagerApply(b *testing.B) {
	snap := benchmarkSnapshot()

	b.Run("Closed", func(b *testing.B) {
		mgr := widget.NewManager(widget.Options{Opener: newFakeOpener()})
		defer mgr.CloseAll()

		b.ReportAllocs()
		for b.Loop() {
			_ = mgr.Apply(snap)
		}
	})

	b.Run("CardSteadyState", func(b *testing.B) {
		mgr := widget.NewManager(widget.Options{Opener: newFakeOpener()})
		defer mgr.CloseAll()
		if err := mgr.SyncConfig(config.Default()); err != nil {
			b.Fatalf("SyncConfig failed: %v", err)
		}
		mgr.Apply(snap)

		b.ReportAllocs()
		for b.Loop() {
			_ = mgr.Apply(snap)
		}
	})

	b.Run("BarAllFiveSteadyState", func(b *testing.B) {
		mgr := widget.NewManager(widget.Options{Opener: newFakeOpener()})
		defer mgr.CloseAll()
		cfg := config.Default()
		cfg.WidgetLayout = model.WidgetLayoutBar
		for _, id := range model.AllWidgetIDs() {
			cfg.Widgets[id] = config.WidgetPlacement{Enabled: true}
		}
		if err := mgr.SyncConfig(cfg); err != nil {
			b.Fatalf("SyncConfig failed: %v", err)
		}
		mgr.Apply(snap)

		b.ReportAllocs()
		for b.Loop() {
			_ = mgr.Apply(snap)
		}
	})
}

func TestManager_ZeroAllocApply(t *testing.T) {
	// Intentionally non-parallel: testing.AllocsPerRun requires exclusive execution.
	snap := benchmarkSnapshot()

	t.Run("Closed", func(t *testing.T) {
		mgr := widget.NewManager(widget.Options{Opener: newFakeOpener()})
		defer mgr.CloseAll()

		allocs := testing.AllocsPerRun(50, func() {
			_ = mgr.Apply(snap)
		})
		if allocs != 0 {
			t.Errorf("Manager.Apply(Closed) allocs = %v, want 0", allocs)
		}
	})

	t.Run("CardSteadyState", func(t *testing.T) {
		mgr := widget.NewManager(widget.Options{Opener: newFakeOpener()})
		defer mgr.CloseAll()
		if err := mgr.SyncConfig(config.Default()); err != nil {
			t.Fatalf("SyncConfig failed: %v", err)
		}
		mgr.Apply(snap)

		allocs := testing.AllocsPerRun(50, func() {
			_ = mgr.Apply(snap)
		})
		if allocs != 0 {
			t.Errorf("Manager.Apply(CardSteadyState) allocs = %v, want 0", allocs)
		}
	})

	t.Run("BarAllFiveSteadyState", func(t *testing.T) {
		mgr := widget.NewManager(widget.Options{Opener: newFakeOpener()})
		defer mgr.CloseAll()
		cfg := config.Default()
		cfg.WidgetLayout = model.WidgetLayoutBar
		for _, id := range model.AllWidgetIDs() {
			cfg.Widgets[id] = config.WidgetPlacement{Enabled: true}
		}
		if err := mgr.SyncConfig(cfg); err != nil {
			t.Fatalf("SyncConfig failed: %v", err)
		}
		mgr.Apply(snap)

		allocs := testing.AllocsPerRun(50, func() {
			_ = mgr.Apply(snap)
		})
		if allocs != 0 {
			t.Errorf("Manager.Apply(BarAllFiveSteadyState) allocs = %v, want 0", allocs)
		}
	})
}
