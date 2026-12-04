package config_test

import (
	"testing"
	"time"

	"murmur/internal/config"
	"murmur/internal/model"
)

func TestDefault(t *testing.T) {
	t.Parallel()

	cfg := config.Default()

	if cfg.SampleIntervalMS != config.DefaultSampleIntervalMS {
		t.Fatalf("SampleIntervalMS = %d, want %d", cfg.SampleIntervalMS, config.DefaultSampleIntervalMS)
	}
	if cfg.SampleInterval() != time.Second {
		t.Fatalf("SampleInterval() = %v, want %v", cfg.SampleInterval(), time.Second)
	}
	if cfg.TrayStyle != model.StyleBars {
		t.Fatalf("TrayStyle = %v, want %v", cfg.TrayStyle, model.StyleBars)
	}
	if cfg.WidgetsLocked {
		t.Fatal("WidgetsLocked = true, want false")
	}
	if cfg.AutoStart {
		t.Fatal("AutoStart = true, want false")
	}
	if cfg.Widgets == nil {
		t.Fatal("Widgets map is nil")
	}

	allIDs := model.AllWidgetIDs()
	if len(cfg.Widgets) != len(allIDs) {
		t.Fatalf("len(Widgets) = %d, want %d", len(cfg.Widgets), len(allIDs))
	}

	wantEnabled := map[model.WidgetID]bool{
		model.WidgetCPU:     true,
		model.WidgetMemory:  true,
		model.WidgetNetwork: false,
		model.WidgetDisk:    false,
	}
	for _, id := range allIDs {
		got, ok := cfg.Widgets[id]
		if !ok {
			t.Fatalf("missing canonical widget %q in Default()", id)
		}
		if got.Enabled != wantEnabled[id] {
			t.Fatalf("Widgets[%q].Enabled = %v, want %v", id, got.Enabled, wantEnabled[id])
		}
		if got.X != 0 || got.Y != 0 || got.HasPosition {
			t.Fatalf("Widgets[%q] placement = %+v, want zero coordinates and HasPosition=false", id, got)
		}
	}

	// Mutating one Default() map must not affect subsequent Default() calls.
	cfg.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: false, X: 99, Y: 99, HasPosition: true}
	fresh := config.Default()
	if !fresh.Widgets[model.WidgetCPU].Enabled || fresh.Widgets[model.WidgetCPU].HasPosition {
		t.Fatalf("Default() shared mutable map state: got %+v", fresh.Widgets[model.WidgetCPU])
	}
}

func TestConfig_SampleInterval(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ms   int
		want time.Duration
	}{
		{name: "negative clamped to min", ms: -500, want: 250 * time.Millisecond},
		{name: "zero clamped to min", ms: 0, want: 250 * time.Millisecond},
		{name: "below min clamped", ms: 100, want: 250 * time.Millisecond},
		{name: "exact min", ms: 250, want: 250 * time.Millisecond},
		{name: "default 1000ms", ms: 1000, want: time.Second},
		{name: "exact max", ms: 10000, want: 10 * time.Second},
		{name: "above max clamped", ms: 60000, want: 10 * time.Second},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := config.Config{SampleIntervalMS: tc.ms}
			if got := cfg.SampleInterval(); got != tc.want {
				t.Fatalf("Config{SampleIntervalMS: %d}.SampleInterval() = %v, want %v", tc.ms, got, tc.want)
			}
		})
	}
}

func TestConfig_Normalize(t *testing.T) {
	t.Parallel()

	t.Run("nil receiver is safe no-op", func(t *testing.T) {
		t.Parallel()
		var nilCfg *config.Config
		nilCfg.Normalize()
	})

	tests := []struct {
		name string
		in   config.Config
		want config.Config
	}{
		{
			name: "zero value config populates defaults and clamps interval to min",
			in:   config.Config{},
			want: config.Config{
				SampleIntervalMS: config.MinSampleIntervalMS,
				TrayStyle:        model.StyleBars,
				WidgetsLocked:    false,
				AutoStart:        false,
				Widgets: map[model.WidgetID]config.WidgetPlacement{
					model.WidgetCPU:     {Enabled: true},
					model.WidgetMemory:  {Enabled: true},
					model.WidgetNetwork: {Enabled: false},
					model.WidgetDisk:    {Enabled: false},
				},
			},
		},
		{
			name: "clamps high interval and resets out-of-range TrayStyle",
			in: config.Config{
				SampleIntervalMS: 99999,
				TrayStyle:        model.TrayStyle(250),
				WidgetsLocked:    true,
				AutoStart:        true,
				Widgets:          config.Default().Widgets,
			},
			want: config.Config{
				SampleIntervalMS: config.MaxSampleIntervalMS,
				TrayStyle:        model.StyleBars,
				WidgetsLocked:    true,
				AutoStart:        true,
				Widgets:          config.Default().Widgets,
			},
		},
		{
			name: "prunes unknown widget IDs, backfills missing canonical IDs, and clamps coordinates",
			in: config.Config{
				SampleIntervalMS: 500,
				TrayStyle:        model.StyleTextNet,
				Widgets: map[model.WidgetID]config.WidgetPlacement{
					model.WidgetCPU:       {Enabled: false, X: -100000, Y: 100000, HasPosition: true},
					model.WidgetNetwork:   {Enabled: true, X: 32767, Y: -32768, HasPosition: true},
					model.WidgetID(""):    {Enabled: true, X: 10, Y: 20, HasPosition: true},
					model.WidgetID("gpu"): {Enabled: true, X: 50, Y: 60, HasPosition: true},
					model.WidgetID("CPU"): {Enabled: true, X: 70, Y: 80, HasPosition: true},
				},
			},
			want: config.Config{
				SampleIntervalMS: 500,
				TrayStyle:        model.StyleTextNet,
				Widgets: map[model.WidgetID]config.WidgetPlacement{
					model.WidgetCPU:     {Enabled: false, X: config.MinWidgetCoord, Y: config.MaxWidgetCoord, HasPosition: true},
					model.WidgetMemory:  {Enabled: true},
					model.WidgetNetwork: {Enabled: true, X: config.MaxWidgetCoord, Y: config.MinWidgetCoord, HasPosition: true},
					model.WidgetDisk:    {Enabled: false},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := tc.in.Clone()
			got.Normalize()
			if !got.Equal(tc.want) {
				t.Fatalf("Normalize() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestConfig_CloneAndEqual(t *testing.T) {
	t.Parallel()

	orig := config.Default()
	cloned := orig.Clone()
	if !orig.Equal(cloned) {
		t.Fatalf("Clone() does not equal original: %+v vs %+v", cloned, orig)
	}

	cloned.Widgets[model.WidgetDisk] = config.WidgetPlacement{Enabled: true, X: 120, Y: 240, HasPosition: true}
	if orig.Equal(cloned) {
		t.Fatal("Equal() returned true after mutating cloned Widgets map")
	}
	if orig.Widgets[model.WidgetDisk].Enabled {
		t.Fatal("mutating Clone().Widgets aliased original Widgets map")
	}
}
