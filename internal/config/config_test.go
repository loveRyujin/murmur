package config_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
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

func TestLoad_MissingDirOrFile(t *testing.T) {
	t.Parallel()

	t.Run("missing directory returns Default without creating dir", func(t *testing.T) {
		t.Parallel()
		missingDir := filepath.Join(t.TempDir(), "nested", "Murmur")

		cfg, err := config.Load(missingDir)
		if err != nil {
			t.Fatalf("Load(%q) unexpected error: %v", missingDir, err)
		}
		if !cfg.Equal(config.Default()) {
			t.Fatalf("Load(%q) = %+v, want Default()", missingDir, cfg)
		}
		if _, statErr := os.Stat(missingDir); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("Load(%q) unexpectedly created directory; stat err = %v", missingDir, statErr)
		}
	})

	t.Run("existing empty directory returns Default", func(t *testing.T) {
		t.Parallel()
		emptyDir := t.TempDir()

		cfg, err := config.Load(emptyDir)
		if err != nil {
			t.Fatalf("Load(%q) unexpected error: %v", emptyDir, err)
		}
		if !cfg.Equal(config.Default()) {
			t.Fatalf("Load(%q) = %+v, want Default()", emptyDir, cfg)
		}
	})

	t.Run("empty directory argument returns ErrEmptyDir", func(t *testing.T) {
		t.Parallel()
		_, err := config.Load("")
		if !errors.Is(err, config.ErrEmptyDir) {
			t.Fatalf("Load(\"\") error = %v, want ErrEmptyDir", err)
		}
	})
}

func TestLoad_PartialAndNormalizedJSON(t *testing.T) {
	t.Parallel()

	modifyDefault := func(fn func(*config.Config)) config.Config {
		cfg := config.Default()
		fn(&cfg)
		return cfg
	}

	tests := []struct {
		name string
		raw  string
		want config.Config
	}{
		{
			name: "empty JSON object fills all defaults",
			raw:  `{}`,
			want: config.Default(),
		},
		{
			name: "partial top-level fields preserve remaining defaults",
			raw:  `{"auto_start": true, "widgets_locked": true}`,
			want: modifyDefault(func(c *config.Config) {
				c.AutoStart = true
				c.WidgetsLocked = true
			}),
		},
		{
			name: "partial widget entry preserves CPU default Enabled=true",
			raw:  `{"tray_style": "  RING ", "widgets": {"cpu": {"x": 240, "y": 120, "has_position": true}}}`,
			want: modifyDefault(func(c *config.Config) {
				c.TrayStyle = model.StyleRing
				c.Widgets[model.WidgetCPU] = config.WidgetPlacement{
					Enabled:     true,
					X:           240,
					Y:           120,
					HasPosition: true,
				}
			}),
		},
		{
			name: "explicitly disabling default-enabled CPU widget persists false",
			raw:  `{"widgets": {"cpu": {"enabled": false}, "disk": {"enabled": true, "x": 16, "y": 32, "has_position": true}}}`,
			want: modifyDefault(func(c *config.Config) {
				c.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: false}
				c.Widgets[model.WidgetDisk] = config.WidgetPlacement{
					Enabled:     true,
					X:           16,
					Y:           32,
					HasPosition: true,
				}
			}),
		},
		{
			name: "null widgets and null tray_style restore canonical defaults",
			raw:  `{"tray_style": null, "widgets": null}`,
			want: config.Default(),
		},
		{
			name: "clamps out-of-bounds values, prunes unknown widgets, and ignores unknown JSON fields",
			raw: `{
				"sample_interval_ms": 50,
				"tray_style": "text_net",
				"future_unknown_field": "ignored",
				"widgets": {
					"cpu": {"enabled": true, "x": 999999, "y": -999999, "has_position": true},
					"gpu": {"enabled": true, "x": 100, "y": 100, "has_position": true}
				}
			}`,
			want: modifyDefault(func(c *config.Config) {
				c.SampleIntervalMS = config.MinSampleIntervalMS
				c.TrayStyle = model.StyleTextNet
				c.Widgets[model.WidgetCPU] = config.WidgetPlacement{
					Enabled:     true,
					X:           config.MaxWidgetCoord,
					Y:           config.MinWidgetCoord,
					HasPosition: true,
				}
			}),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, config.FileName)
			if err := os.WriteFile(path, []byte(tc.raw), 0o600); err != nil {
				t.Fatalf("WriteFile(%q): %v", path, err)
			}

			got, err := config.Load(dir)
			if err != nil {
				t.Fatalf("Load(%q) unexpected error: %v", dir, err)
			}
			if !got.Equal(tc.want) {
				t.Fatalf("Load(%q) = %+v, want %+v", dir, got, tc.want)
			}
		})
	}
}

func TestLoad_CorruptAndErrorPaths(t *testing.T) {
	t.Parallel()

	corruptCases := []struct {
		name      string
		payload   []byte
		wantErrIs error
	}{
		{name: "empty file", payload: []byte{}},
		{name: "truncated object", payload: []byte(`{"sample_interval_ms":`)},
		{name: "wrong type for interval", payload: []byte(`{"sample_interval_ms": "fast"}`)},
		{name: "trailing garbage", payload: []byte(`{"auto_start": true} trailing`)},
		{name: "duplicate JSON keys", payload: []byte(`{"auto_start": true, "auto_start": false}`)},
		{
			name:      "unrecognized tray_style token",
			payload:   []byte(`{"tray_style": "sparkline"}`),
			wantErrIs: model.ErrInvalidTrayStyle,
		},
		{
			name:      "oversized config file",
			payload:   bytes.Repeat([]byte(" "), config.MaxConfigBytes+1),
			wantErrIs: config.ErrConfigTooLarge,
		},
	}

	for _, tc := range corruptCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, config.FileName)
			if err := os.WriteFile(path, tc.payload, 0o600); err != nil {
				t.Fatalf("WriteFile(%q): %v", path, err)
			}

			_, err := config.Load(dir)
			if err == nil {
				t.Fatalf("Load(%q) succeeded on corrupt input %q, want error", dir, tc.name)
			}
			if !strings.Contains(err.Error(), "config:") {
				t.Fatalf("Load(%q) error = %q, want descriptive 'config:' context", dir, err.Error())
			}
			if tc.wantErrIs != nil && !errors.Is(err, tc.wantErrIs) {
				t.Fatalf("Load(%q) error = %v, want errors.Is(_, %v)", dir, err, tc.wantErrIs)
			}
		})
	}

	t.Run("dir is a regular file", func(t *testing.T) {
		t.Parallel()
		filePath := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(filePath, []byte("{}"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if _, err := config.Load(filePath); err == nil {
			t.Fatalf("Load(%q) succeeded when dir is a regular file, want error", filePath)
		}
	})

	t.Run("config.json is a subdirectory", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, config.FileName), 0o700); err != nil {
			t.Fatalf("Mkdir: %v", err)
		}
		if _, err := config.Load(dir); err == nil {
			t.Fatalf("Load(%q) succeeded when %s is a directory, want error", dir, config.FileName)
		}
	})

	t.Run("os.Root blocks symlink escaping config directory", func(t *testing.T) {
		t.Parallel()
		outer := t.TempDir()
		outsideFile := filepath.Join(outer, "outside.json")
		if err := os.WriteFile(outsideFile, []byte(`{"auto_start": true}`), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		cfgDir := filepath.Join(outer, "Murmur")
		if err := os.MkdirAll(cfgDir, 0o700); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.Symlink(filepath.Join("..", "outside.json"), filepath.Join(cfgDir, config.FileName)); err != nil {
			t.Skipf("symlink creation unsupported in test environment: %v", err)
		}

		if _, err := config.Load(cfgDir); err == nil {
			t.Fatal("Load followed symlink escaping os.Root, want error")
		}
	})
}
