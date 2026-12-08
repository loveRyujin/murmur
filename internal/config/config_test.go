package config_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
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
	if cfg.Language != model.LangAuto {
		t.Fatalf("Language = %v, want %v", cfg.Language, model.LangAuto)
	}
	if cfg.Theme != model.ThemeAuto {
		t.Fatalf("Theme = %v, want %v", cfg.Theme, model.ThemeAuto)
	}
	if cfg.NetUnit != model.NetUnitBytes {
		t.Fatalf("NetUnit = %v, want %v", cfg.NetUnit, model.NetUnitBytes)
	}
	if cfg.PinnedNIC != "" {
		t.Fatalf("PinnedNIC = %q, want empty", cfg.PinnedNIC)
	}
	if cfg.PrimaryVolume != "" {
		t.Fatalf("PrimaryVolume = %q, want empty", cfg.PrimaryVolume)
	}
	if cfg.PinnedGPU != "" {
		t.Fatalf("PinnedGPU = %q, want empty", cfg.PinnedGPU)
	}
	if !cfg.WidgetVisible {
		t.Fatal("WidgetVisible = false, want true")
	}
	if cfg.WidgetLayout != model.WidgetLayoutCard {
		t.Fatalf("WidgetLayout = %v, want %v", cfg.WidgetLayout, model.WidgetLayoutCard)
	}
	if cfg.WidgetPosition != (config.WidgetPosition{}) {
		t.Fatalf("WidgetPosition = %+v, want zero", cfg.WidgetPosition)
	}
	if !cfg.AnyWidgetMetricEnabled() {
		t.Fatal("AnyWidgetMetricEnabled() = false, want true")
	}
	if !cfg.SummaryWidgetShouldOpen() {
		t.Fatal("SummaryWidgetShouldOpen() = false, want true")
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
		model.WidgetNetwork: true,
		model.WidgetDisk:    false,
		model.WidgetGPU:     true,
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
		{name: "negative defaults to 1000ms", ms: -5, want: time.Second},
		{name: "zero defaults to 1000ms", ms: 0, want: time.Second},
		{name: "positive 1ms clamped to min 250ms", ms: 1, want: 250 * time.Millisecond},
		{name: "positive 100ms clamped to min 250ms", ms: 100, want: 250 * time.Millisecond},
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
			name: "zero value config populates defaults including 1000ms interval while preserving bool WidgetVisible=false",
			in:   config.Config{},
			want: func() config.Config {
				cfg := config.Default()
				cfg.WidgetVisible = false
				return cfg
			}(),
		},
		{
			name: "negative sample interval defaults to 1000ms",
			in:   config.Config{SampleIntervalMS: -5, WidgetVisible: true},
			want: config.Default(),
		},
		{
			name: "positive sub-minimum sample interval clamps to 250ms",
			in:   config.Config{SampleIntervalMS: 100, WidgetVisible: true},
			want: func() config.Config {
				cfg := config.Default()
				cfg.SampleIntervalMS = config.MinSampleIntervalMS
				return cfg
			}(),
		},
		{
			name: "clamps high interval and resets out-of-range enums and summary widget coordinates",
			in: config.Config{
				SampleIntervalMS: 99999,
				TrayStyle:        model.TrayStyle(250),
				Language:         model.Language(250),
				Theme:            model.ThemeMode(250),
				NetUnit:          model.NetUnit(250),
				PinnedNIC:        " \x00en0\t\x7f\n ",
				PrimaryVolume:    " \x1f/Volumes/Media\x07 ",
				PinnedGPU:        " \x000x0000000000012345\t\x7f\n ",
				WidgetVisible:    true,
				WidgetLayout:     model.WidgetLayout(250),
				WidgetPosition:   config.WidgetPosition{X: -99999, Y: 99999, HasPosition: true},
				WidgetsLocked:    true,
				AutoStart:        true,
				Widgets:          config.Default().Widgets,
			},
			want: config.Config{
				SampleIntervalMS: config.MaxSampleIntervalMS,
				TrayStyle:        model.StyleBars,
				Language:         model.LangAuto,
				Theme:            model.ThemeAuto,
				NetUnit:          model.NetUnitBytes,
				PinnedNIC:        "en0",
				PrimaryVolume:    "/Volumes/Media",
				PinnedGPU:        "0x0000000000012345",
				WidgetVisible:    true,
				WidgetLayout:     model.WidgetLayoutCard,
				WidgetPosition:   config.WidgetPosition{X: config.MinWidgetCoord, Y: config.MaxWidgetCoord, HasPosition: true},
				WidgetsLocked:    true,
				AutoStart:        true,
				Widgets:          config.Default().Widgets,
			},
		},
		{
			name: "sanitizes long ASCII and multi-byte UTF-8 selection strings to MaxSelectionBytes",
			in: config.Config{
				SampleIntervalMS: 1000,
				TrayStyle:        model.StyleBars,
				Language:         model.LangAuto,
				Theme:            model.ThemeLight,
				NetUnit:          model.NetUnitBits,
				PinnedNIC:        "  " + strings.Repeat("a", 200) + "  ",
				PrimaryVolume:    "/Volumes/" + strings.Repeat("盘", 50),
				PinnedGPU:        "  " + strings.Repeat("g", 180) + "\x01  ",
				WidgetVisible:    true,
				WidgetLayout:     model.WidgetLayoutBar,
				Widgets:          config.Default().Widgets,
			},
			want: config.Config{
				SampleIntervalMS: 1000,
				TrayStyle:        model.StyleBars,
				Language:         model.LangAuto,
				Theme:            model.ThemeLight,
				NetUnit:          model.NetUnitBits,
				PinnedNIC:        strings.Repeat("a", config.MaxSelectionBytes),
				PrimaryVolume:    "/Volumes/" + strings.Repeat("盘", (config.MaxSelectionBytes-len("/Volumes/"))/3),
				PinnedGPU:        strings.Repeat("g", config.MaxSelectionBytes),
				WidgetVisible:    true,
				WidgetLayout:     model.WidgetLayoutBar,
				Widgets:          config.Default().Widgets,
			},
		},
		{
			name: "prunes unknown widget IDs, backfills missing canonical IDs, and clamps coordinates",
			in: config.Config{
				SampleIntervalMS: 500,
				TrayStyle:        model.StyleTextNet,
				Language:         model.LangZH,
				Theme:            model.ThemeDark,
				NetUnit:          model.NetUnitBits,
				PinnedNIC:        "Ethernet",
				PrimaryVolume:    `D:\`,
				PinnedGPU:        "luid:00000000:00012345",
				WidgetVisible:    true,
				WidgetLayout:     model.WidgetLayoutCard,
				Widgets: map[model.WidgetID]config.WidgetPlacement{
					model.WidgetCPU:        {Enabled: false, X: -100000, Y: 100000, HasPosition: true},
					model.WidgetNetwork:    {Enabled: true, X: 32767, Y: -32768, HasPosition: true},
					model.WidgetGPU:        {Enabled: true, X: 50, Y: 60, HasPosition: true},
					model.WidgetID(""):     {Enabled: true, X: 10, Y: 20, HasPosition: true},
					model.WidgetID("temp"): {Enabled: true, X: 50, Y: 60, HasPosition: true},
					model.WidgetID("CPU"):  {Enabled: true, X: 70, Y: 80, HasPosition: true},
				},
			},
			want: config.Config{
				SampleIntervalMS: 500,
				TrayStyle:        model.StyleTextNet,
				Language:         model.LangZH,
				Theme:            model.ThemeDark,
				NetUnit:          model.NetUnitBits,
				PinnedNIC:        "Ethernet",
				PrimaryVolume:    `D:\`,
				PinnedGPU:        "luid:00000000:00012345",
				WidgetVisible:    true,
				WidgetLayout:     model.WidgetLayoutCard,
				Widgets: map[model.WidgetID]config.WidgetPlacement{
					model.WidgetCPU:     {Enabled: false, X: config.MinWidgetCoord, Y: config.MaxWidgetCoord, HasPosition: true},
					model.WidgetMemory:  {Enabled: true},
					model.WidgetNetwork: {Enabled: true, X: config.MaxWidgetCoord, Y: config.MinWidgetCoord, HasPosition: true},
					model.WidgetDisk:    {Enabled: false},
					model.WidgetGPU:     {Enabled: true, X: 50, Y: 60, HasPosition: true},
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

	themeDiff := orig.Clone()
	themeDiff.Theme = model.ThemeLight
	if orig.Equal(themeDiff) {
		t.Fatal("Equal() returned true after mutating Theme")
	}

	visDiff := orig.Clone()
	visDiff.WidgetVisible = false
	if orig.Equal(visDiff) {
		t.Fatal("Equal() returned true after mutating WidgetVisible")
	}

	layoutDiff := orig.Clone()
	layoutDiff.WidgetLayout = model.WidgetLayoutBar
	if orig.Equal(layoutDiff) {
		t.Fatal("Equal() returned true after mutating WidgetLayout")
	}

	posDiff := orig.Clone()
	posDiff.WidgetPosition = config.WidgetPosition{X: 120, Y: 48, HasPosition: true}
	if orig.Equal(posDiff) {
		t.Fatal("Equal() returned true after mutating WidgetPosition")
	}
}

func TestConfig_SummaryWidgetVisibilityHelpers(t *testing.T) {
	t.Parallel()

	cfg := config.Default()
	if !cfg.AnyWidgetMetricEnabled() || !cfg.SummaryWidgetShouldOpen() {
		t.Fatalf("Default() AnyWidgetMetricEnabled=%v SummaryWidgetShouldOpen=%v, want true/true",
			cfg.AnyWidgetMetricEnabled(), cfg.SummaryWidgetShouldOpen())
	}

	cfg.WidgetVisible = false
	if !cfg.AnyWidgetMetricEnabled() {
		t.Fatal("AnyWidgetMetricEnabled() = false when metrics still enabled")
	}
	if cfg.SummaryWidgetShouldOpen() {
		t.Fatal("SummaryWidgetShouldOpen() = true when WidgetVisible is false")
	}

	cfg.WidgetVisible = true
	for _, id := range model.AllWidgetIDs() {
		cfg.Widgets[id] = config.WidgetPlacement{Enabled: false}
	}
	if cfg.AnyWidgetMetricEnabled() {
		t.Fatal("AnyWidgetMetricEnabled() = true when all metrics disabled")
	}
	if cfg.SummaryWidgetShouldOpen() {
		t.Fatal("SummaryWidgetShouldOpen() = true when all metrics disabled")
	}

	// Nil Widgets map must be safe.
	nilMapCfg := config.Config{WidgetVisible: true}
	if nilMapCfg.AnyWidgetMetricEnabled() || nilMapCfg.SummaryWidgetShouldOpen() {
		t.Fatal("nil Widgets map reported enabled metric")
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

	t.Run("empty directory argument returns Default and ErrEmptyDir", func(t *testing.T) {
		t.Parallel()
		got, err := config.Load("")
		if !errors.Is(err, config.ErrEmptyDir) {
			t.Fatalf("Load(\"\") error = %v, want ErrEmptyDir", err)
		}
		if !got.Equal(config.Default()) {
			t.Fatalf("Load(\"\") fallback config = %+v, want Default()", got)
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
			name: "partial widget entry preserves CPU default Enabled=true and migrates legacy position",
			raw:  `{"tray_style": "  RING ", "widgets": {"cpu": {"x": 240, "y": 120, "has_position": true}}}`,
			want: modifyDefault(func(c *config.Config) {
				c.TrayStyle = model.StyleRing
				c.WidgetPosition = config.WidgetPosition{X: 240, Y: 120, HasPosition: true}
				c.Widgets[model.WidgetCPU] = config.WidgetPlacement{
					Enabled:     true,
					X:           240,
					Y:           120,
					HasPosition: true,
				}
			}),
		},
		{
			name: "explicitly disabling default-enabled CPU widget persists false and migrates first enabled legacy position",
			raw:  `{"widgets": {"cpu": {"enabled": false}, "disk": {"enabled": true, "x": 16, "y": 32, "has_position": true}}}`,
			want: modifyDefault(func(c *config.Config) {
				c.WidgetPosition = config.WidgetPosition{X: 16, Y: 32, HasPosition: true}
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
			name: "null widgets, null sample_interval_ms, null tray_style, null language, null theme, null net_unit, and null widget_layout restore canonical defaults",
			raw:  `{"sample_interval_ms": null, "tray_style": null, "language": null, "theme": null, "net_unit": null, "widget_layout": null, "widget_position": null, "pinned_nic": null, "primary_volume": null, "pinned_gpu": null, "widgets": null}`,
			want: config.Default(),
		},
		{
			name: "legacy config without widget_position migrates first enabled widget position in canonical order",
			raw: `{
				"sample_interval_ms": 1000,
				"tray_style": "bars",
				"widgets": {
					"cpu": {"enabled": false, "x": 50, "y": 60, "has_position": true},
					"memory": {"enabled": true, "x": 100, "y": 200, "has_position": true},
					"network": {"enabled": false},
					"disk": {"enabled": true, "x": 300, "y": 400, "has_position": true},
					"gpu": {"enabled": false}
				}
			}`,
			want: modifyDefault(func(c *config.Config) {
				c.WidgetVisible = true
				c.WidgetLayout = model.WidgetLayoutCard
				c.WidgetPosition = config.WidgetPosition{X: 100, Y: 200, HasPosition: true}
				c.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: false, X: 50, Y: 60, HasPosition: true}
				c.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: true, X: 100, Y: 200, HasPosition: true}
				c.Widgets[model.WidgetNetwork] = config.WidgetPlacement{Enabled: false}
				c.Widgets[model.WidgetDisk] = config.WidgetPlacement{Enabled: true, X: 300, Y: 400, HasPosition: true}
				c.Widgets[model.WidgetGPU] = config.WidgetPlacement{Enabled: false}
			}),
		},
		{
			name: "explicit empty widget_position is respected and does not migrate from legacy widgets",
			raw: `{
				"widget_position": {"x": 0, "y": 0, "has_position": false},
				"widgets": {
					"cpu": {"enabled": true, "x": 100, "y": 200, "has_position": true}
				}
			}`,
			want: modifyDefault(func(c *config.Config) {
				c.WidgetPosition = config.WidgetPosition{}
				c.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: true, X: 100, Y: 200, HasPosition: true}
			}),
		},
		{
			name: "explicit non-empty widget_position takes precedence over legacy widgets positions",
			raw: `{
				"widget_position": {"x": 777, "y": 88, "has_position": true},
				"widgets": {
					"cpu": {"enabled": true, "x": 100, "y": 200, "has_position": true}
				}
			}`,
			want: modifyDefault(func(c *config.Config) {
				c.WidgetPosition = config.WidgetPosition{X: 777, Y: 88, HasPosition: true}
				c.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: true, X: 100, Y: 200, HasPosition: true}
			}),
		},
		{
			name: "explicit widget_visible, widget_layout, and widget_position parse and clamp",
			raw:  `{"widget_visible": false, "widget_layout": "  BAR ", "widget_position": {"x": 99999, "y": -99999, "has_position": true}}`,
			want: modifyDefault(func(c *config.Config) {
				c.WidgetVisible = false
				c.WidgetLayout = model.WidgetLayoutBar
				c.WidgetPosition = config.WidgetPosition{
					X:           config.MaxWidgetCoord,
					Y:           config.MinWidgetCoord,
					HasPosition: true,
				}
			}),
		},
		{
			name: "unknown string widget_layout downgrades to WidgetLayoutCard while preserving other fields",
			raw:  `{"widget_layout": "floating_grid", "widget_visible": true, "auto_start": true}`,
			want: modifyDefault(func(c *config.Config) {
				c.WidgetVisible = true
				c.WidgetLayout = model.WidgetLayoutCard
				c.AutoStart = true
			}),
		},
		{
			name: "explicit theme tokens parse case-insensitively including system alias",
			raw:  `{"theme": "  LIGHT ", "auto_start": true}`,
			want: modifyDefault(func(c *config.Config) {
				c.Theme = model.ThemeLight
				c.AutoStart = true
			}),
		},
		{
			name: "system alias theme parses as ThemeAuto",
			raw:  `{"theme": "System", "widgets_locked": true}`,
			want: modifyDefault(func(c *config.Config) {
				c.Theme = model.ThemeAuto
				c.WidgetsLocked = true
			}),
		},
		{
			name: "unknown string theme downgrades to ThemeAuto while preserving other fields",
			raw:  `{"sample_interval_ms": 2000, "theme": "solarized", "tray_style": "ring", "auto_start": true}`,
			want: modifyDefault(func(c *config.Config) {
				c.SampleIntervalMS = 2000
				c.Theme = model.ThemeAuto
				c.TrayStyle = model.StyleRing
				c.AutoStart = true
			}),
		},
		{
			name: "empty string theme downgrades to ThemeAuto",
			raw:  `{"theme": "", "widgets_locked": true}`,
			want: modifyDefault(func(c *config.Config) {
				c.Theme = model.ThemeAuto
				c.WidgetsLocked = true
			}),
		},
		{
			name: "explicit net_unit, pinned_nic, primary_volume, and pinned_gpu parse and sanitize",
			raw:  `{"net_unit": "  BITS ", "pinned_nic": "  en0\u0000 ", "primary_volume": "  /Volumes/Data\u001f ", "pinned_gpu": "  0x100000691\u0007 "}`,
			want: modifyDefault(func(c *config.Config) {
				c.NetUnit = model.NetUnitBits
				c.PinnedNIC = "en0"
				c.PrimaryVolume = "/Volumes/Data"
				c.PinnedGPU = "0x100000691"
			}),
		},
		{
			name: "unknown string net_unit downgrades to NetUnitBytes while preserving other fields",
			raw:  `{"net_unit": "packets", "pinned_nic": "Wi-Fi", "primary_volume": "D:\\", "auto_start": true}`,
			want: modifyDefault(func(c *config.Config) {
				c.NetUnit = model.NetUnitBytes
				c.PinnedNIC = "Wi-Fi"
				c.PrimaryVolume = `D:\`
				c.AutoStart = true
			}),
		},
		{
			name: "explicit language tokens parse case-insensitively",
			raw:  `{"language": "  ZH-CN ", "auto_start": true}`,
			want: modifyDefault(func(c *config.Config) {
				c.Language = model.LangZH
				c.AutoStart = true
			}),
		},
		{
			name: "unknown string language downgrades to LangAuto while preserving other fields",
			raw:  `{"sample_interval_ms": 2000, "language": "fr-FR", "tray_style": "ring", "auto_start": true}`,
			want: modifyDefault(func(c *config.Config) {
				c.SampleIntervalMS = 2000
				c.Language = model.LangAuto
				c.TrayStyle = model.StyleRing
				c.AutoStart = true
			}),
		},
		{
			name: "empty string language downgrades to LangAuto",
			raw:  `{"language": "", "widgets_locked": true}`,
			want: modifyDefault(func(c *config.Config) {
				c.Language = model.LangAuto
				c.WidgetsLocked = true
			}),
		},
		{
			name: "zero and negative sample_interval_ms fall back to 1000ms default",
			raw:  `{"sample_interval_ms": 0}`,
			want: config.Default(),
		},
		{
			name: "negative sample_interval_ms falls back to 1000ms while positive 100 clamps to 250ms",
			raw:  `{"sample_interval_ms": -5, "auto_start": true}`,
			want: modifyDefault(func(c *config.Config) {
				c.AutoStart = true
			}),
		},
		{
			name: "unknown string tray_style downgrades to StyleBars while preserving other fields",
			raw:  `{"sample_interval_ms": 2500, "tray_style": "sparkline_v2", "auto_start": true, "widgets_locked": true, "widgets": {"disk": {"enabled": true, "x": 144, "y": 288, "has_position": true}}}`,
			want: modifyDefault(func(c *config.Config) {
				c.SampleIntervalMS = 2500
				c.TrayStyle = model.StyleBars
				c.AutoStart = true
				c.WidgetsLocked = true
				c.WidgetPosition = config.WidgetPosition{X: 144, Y: 288, HasPosition: true}
				c.Widgets[model.WidgetDisk] = config.WidgetPlacement{
					Enabled:     true,
					X:           144,
					Y:           288,
					HasPosition: true,
				}
			}),
		},
		{
			name: "empty string tray_style downgrades to StyleBars",
			raw:  `{"tray_style": "", "widgets_locked": true}`,
			want: modifyDefault(func(c *config.Config) {
				c.TrayStyle = model.StyleBars
				c.WidgetsLocked = true
			}),
		},
		{
			name: "null per-widget entry preserves default placement for that widget",
			raw:  `{"widgets": {"cpu": null, "disk": {"enabled": true, "x": 40, "y": 80, "has_position": true}}}`,
			want: modifyDefault(func(c *config.Config) {
				c.WidgetPosition = config.WidgetPosition{X: 40, Y: 80, HasPosition: true}
				c.Widgets[model.WidgetDisk] = config.WidgetPlacement{
					Enabled:     true,
					X:           40,
					Y:           80,
					HasPosition: true,
				}
			}),
		},
		{
			name: "clamps positive sub-min interval to 250ms, prunes unknown widgets, and ignores unknown JSON fields",
			raw: `{
				"sample_interval_ms": 100,
				"tray_style": "text_net",
				"future_unknown_field": "ignored",
				"widgets": {
					"cpu": {"enabled": true, "x": 999999, "y": -999999, "has_position": true},
					"temp": {"enabled": true, "x": 100, "y": 100, "has_position": true}
				}
			}`,
			want: modifyDefault(func(c *config.Config) {
				c.SampleIntervalMS = config.MinSampleIntervalMS
				c.TrayStyle = model.StyleTextNet
				c.WidgetPosition = config.WidgetPosition{
					X:           config.MaxWidgetCoord,
					Y:           config.MinWidgetCoord,
					HasPosition: true,
				}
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
		{name: "empty file", payload: []byte{}, wantErrIs: config.ErrCorrupt},
		{name: "whitespace only", payload: []byte("   \n\t "), wantErrIs: config.ErrCorrupt},
		{name: "top-level null", payload: []byte("null"), wantErrIs: config.ErrCorrupt},
		{name: "top-level array", payload: []byte("[]"), wantErrIs: config.ErrCorrupt},
		{name: "top-level number", payload: []byte("42"), wantErrIs: config.ErrCorrupt},
		{name: "top-level string", payload: []byte(`"bars"`), wantErrIs: config.ErrCorrupt},
		{name: "truncated object", payload: []byte(`{"sample_interval_ms":`), wantErrIs: config.ErrCorrupt},
		{name: "wrong type for interval", payload: []byte(`{"sample_interval_ms": "fast"}`), wantErrIs: config.ErrCorrupt},
		{name: "numeric tray_style rejected", payload: []byte(`{"tray_style": 2}`), wantErrIs: config.ErrCorrupt},
		{name: "array tray_style rejected", payload: []byte(`{"tray_style": []}`), wantErrIs: config.ErrCorrupt},
		{name: "object tray_style rejected", payload: []byte(`{"tray_style": {}}`), wantErrIs: config.ErrCorrupt},
		{name: "boolean tray_style rejected", payload: []byte(`{"tray_style": true}`), wantErrIs: config.ErrCorrupt},
		{name: "numeric language rejected", payload: []byte(`{"language": 1}`), wantErrIs: config.ErrCorrupt},
		{name: "array language rejected", payload: []byte(`{"language": []}`), wantErrIs: config.ErrCorrupt},
		{name: "object language rejected", payload: []byte(`{"language": {}}`), wantErrIs: config.ErrCorrupt},
		{name: "boolean language rejected", payload: []byte(`{"language": true}`), wantErrIs: config.ErrCorrupt},
		{name: "numeric theme rejected", payload: []byte(`{"theme": 1}`), wantErrIs: config.ErrCorrupt},
		{name: "array theme rejected", payload: []byte(`{"theme": []}`), wantErrIs: config.ErrCorrupt},
		{name: "object theme rejected", payload: []byte(`{"theme": {}}`), wantErrIs: config.ErrCorrupt},
		{name: "boolean theme rejected", payload: []byte(`{"theme": true}`), wantErrIs: config.ErrCorrupt},
		{name: "numeric net_unit rejected", payload: []byte(`{"net_unit": 1}`), wantErrIs: config.ErrCorrupt},
		{name: "array net_unit rejected", payload: []byte(`{"net_unit": []}`), wantErrIs: config.ErrCorrupt},
		{name: "object net_unit rejected", payload: []byte(`{"net_unit": {}}`), wantErrIs: config.ErrCorrupt},
		{name: "boolean net_unit rejected", payload: []byte(`{"net_unit": true}`), wantErrIs: config.ErrCorrupt},
		{name: "numeric widget_layout rejected", payload: []byte(`{"widget_layout": 1}`), wantErrIs: config.ErrCorrupt},
		{name: "array widget_layout rejected", payload: []byte(`{"widget_layout": []}`), wantErrIs: config.ErrCorrupt},
		{name: "object widget_layout rejected", payload: []byte(`{"widget_layout": {}}`), wantErrIs: config.ErrCorrupt},
		{name: "boolean widget_layout rejected", payload: []byte(`{"widget_layout": true}`), wantErrIs: config.ErrCorrupt},
		{name: "string widget_visible rejected", payload: []byte(`{"widget_visible": "yes"}`), wantErrIs: config.ErrCorrupt},
		{name: "non-object widget_position rejected", payload: []byte(`{"widget_position": 42}`), wantErrIs: config.ErrCorrupt},
		{name: "numeric pinned_nic rejected", payload: []byte(`{"pinned_nic": 42}`), wantErrIs: config.ErrCorrupt},
		{name: "numeric primary_volume rejected", payload: []byte(`{"primary_volume": 42}`), wantErrIs: config.ErrCorrupt},
		{name: "numeric pinned_gpu rejected", payload: []byte(`{"pinned_gpu": 42}`), wantErrIs: config.ErrCorrupt},
		{name: "non-object widget placement rejected", payload: []byte(`{"widgets": {"cpu": 123}}`), wantErrIs: config.ErrCorrupt},
		{name: "trailing garbage", payload: []byte(`{"auto_start": true} trailing`), wantErrIs: config.ErrCorrupt},
		{name: "duplicate JSON keys", payload: []byte(`{"auto_start": true, "auto_start": false}`), wantErrIs: config.ErrCorrupt},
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

			got, err := config.Load(dir)
			if err == nil {
				t.Fatalf("Load(%q) succeeded on corrupt input %q, want error", dir, tc.name)
			}
			if !got.Equal(config.Default()) {
				t.Fatalf("Load(%q) on error returned %+v, want safe Default()", dir, got)
			}
			if !strings.Contains(err.Error(), "config:") {
				t.Fatalf("Load(%q) error = %q, want descriptive 'config:' context", dir, err.Error())
			}
			if tc.wantErrIs != nil && !errors.Is(err, tc.wantErrIs) {
				t.Fatalf("Load(%q) error = %v, want errors.Is(_, %v)", dir, err, tc.wantErrIs)
			}
			// Read-only invariant: Load must never rename or delete the corrupt file.
			diskBytes, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatalf("corrupt %s was removed or renamed by Load: %v", config.FileName, readErr)
			}
			if !bytes.Equal(diskBytes, tc.payload) {
				t.Fatalf("Load mutated corrupt %s on disk", config.FileName)
			}
		})
	}

	t.Run("dir is a regular file returns Default and error", func(t *testing.T) {
		t.Parallel()
		filePath := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(filePath, []byte("{}"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		got, err := config.Load(filePath)
		if err == nil {
			t.Fatalf("Load(%q) succeeded when dir is a regular file, want error", filePath)
		}
		if !got.Equal(config.Default()) {
			t.Fatalf("Load(%q) on error = %+v, want Default()", filePath, got)
		}
	})

	t.Run("config.json is a subdirectory returns Default and error", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, config.FileName), 0o700); err != nil {
			t.Fatalf("Mkdir: %v", err)
		}
		got, err := config.Load(dir)
		if err == nil {
			t.Fatalf("Load(%q) succeeded when %s is a directory, want error", dir, config.FileName)
		}
		if !got.Equal(config.Default()) {
			t.Fatalf("Load(%q) on error = %+v, want Default()", dir, got)
		}
	})

	t.Run("os.Root blocks symlink escaping config directory and returns Default", func(t *testing.T) {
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

		got, err := config.Load(cfgDir)
		if err == nil {
			t.Fatal("Load followed symlink escaping os.Root, want error")
		}
		if !got.Equal(config.Default()) {
			t.Fatalf("Load(%q) on error = %+v, want Default()", cfgDir, got)
		}
	})

	t.Run("unreadable config.json returns Default and permission error", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("POSIX read-bit removal does not block owner reads on Windows")
		}
		if os.Geteuid() == 0 {
			t.Skip("root bypasses 0o000 file read permissions")
		}

		dir := t.TempDir()
		cfgPath := filepath.Join(dir, config.FileName)
		if err := os.WriteFile(cfgPath, []byte(`{"auto_start": true}`), 0o000); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		t.Cleanup(func() {
			_ = os.Chmod(cfgPath, 0o600)
		})

		got, err := config.Load(dir)
		if err == nil {
			t.Fatalf("Load(%q) succeeded on 0o000 %s, want error", dir, config.FileName)
		}
		if !got.Equal(config.Default()) {
			t.Fatalf("Load(%q) on error = %+v, want Default()", dir, got)
		}
	})
}

func TestSaveAndLoad_RoundTripNormalizationAndIdempotency(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "sub", "Murmur")
	callerWidgets := map[model.WidgetID]config.WidgetPlacement{
		model.WidgetCPU:        {Enabled: false, X: -50000, Y: 50000, HasPosition: true},
		model.WidgetDisk:       {Enabled: true, X: 320, Y: 640, HasPosition: true},
		model.WidgetID("temp"): {Enabled: true, X: 10, Y: 20, HasPosition: true},
	}
	rawCfg := config.Config{
		SampleIntervalMS: 999999,
		TrayStyle:        0, // invalid zero value -> fallback to StyleBars
		WidgetsLocked:    true,
		AutoStart:        true,
		Widgets:          callerWidgets,
	}

	if err := config.Save(dir, rawCfg); err != nil {
		t.Fatalf("first Save(%q): %v", dir, err)
	}

	// Save must not mutate the caller's map in place.
	if _, exists := callerWidgets[model.WidgetID("temp")]; !exists {
		t.Fatal("Save mutated caller's Widgets map by deleting unknown key")
	}
	if callerWidgets[model.WidgetCPU].X != -50000 {
		t.Fatalf("Save mutated caller's CPU X = %d, want -50000", callerWidgets[model.WidgetCPU].X)
	}

	if runtime.GOOS != "windows" {
		dirInfo, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("Stat(%q): %v", dir, err)
		}
		if perm := dirInfo.Mode().Perm(); perm != 0o700 {
			t.Fatalf("dir perm = %#o, want 0o700", perm)
		}
	}

	cfgPath := filepath.Join(dir, config.FileName)
	firstBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("ReadFile(%q): %v", cfgPath, err)
	}
	if len(firstBytes) == 0 || firstBytes[len(firstBytes)-1] != '\n' {
		t.Fatalf("%s does not end with trailing newline: %q", config.FileName, firstBytes)
	}
	if !bytes.Contains(firstBytes, []byte("\n  \"sample_interval_ms\": 10000,")) {
		t.Fatalf("%s is not 2-space indented as expected:\n%s", config.FileName, firstBytes)
	}
	if bytes.Contains(firstBytes, []byte(`"temp"`)) {
		t.Fatalf("%s persisted pruned unknown widget key 'temp':\n%s", config.FileName, firstBytes)
	}

	loaded, err := config.Load(dir)
	if err != nil {
		t.Fatalf("Load(%q): %v", dir, err)
	}

	want := rawCfg.Clone()
	want.Normalize()
	if !loaded.Equal(want) {
		t.Fatalf("Load(%q) = %+v, want %+v", dir, loaded, want)
	}

	// Second Save with identical logical config must overwrite atomically and
	// produce byte-for-byte identical output with zero leftover temp files.
	if err := config.Save(dir, loaded); err != nil {
		t.Fatalf("second Save(%q): %v", dir, err)
	}
	secondBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("ReadFile(%q) after second Save: %v", cfgPath, err)
	}
	if !bytes.Equal(firstBytes, secondBytes) {
		t.Fatalf("Save is not byte-idempotent:\nfirst:\n%s\nsecond:\n%s", firstBytes, secondBytes)
	}

	assertNoTempFiles(t, dir)

	// Third Save with distinct settings must atomically replace previous values.
	updated := config.Default()
	updated.SampleIntervalMS = 500
	updated.TrayStyle = model.StyleTextLoad
	updated.Language = model.LangZH
	updated.Theme = model.ThemeLight
	updated.NetUnit = model.NetUnitBits
	updated.PinnedNIC = "en0"
	updated.PrimaryVolume = "/Volumes/Work"
	updated.PinnedGPU = "0x100000691"
	updated.WidgetVisible = false
	updated.WidgetLayout = model.WidgetLayoutBar
	updated.WidgetPosition = config.WidgetPosition{X: 400, Y: 24, HasPosition: true}
	if err := config.Save(dir, updated); err != nil {
		t.Fatalf("third Save(%q): %v", dir, err)
	}
	reloaded, err := config.Load(dir)
	if err != nil {
		t.Fatalf("Load(%q) after overwrite: %v", dir, err)
	}
	if !reloaded.Equal(updated) {
		t.Fatalf("Load(%q) after overwrite = %+v, want %+v", dir, reloaded, updated)
	}
	assertNoTempFiles(t, dir)
}

func TestSave_AtomicConcurrentReadersAndWriters(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	styles := model.AllTrayStyles()
	langs := model.AllLanguages()

	// Deterministic self-consistent non-default state keyed by stateID >= 1 so
	// readers can verify they never see Default() or cross-writer torn fields.
	writerState := func(stateID int) config.Config {
		cfg := config.Default()
		cfg.SampleIntervalMS = 250 + ((stateID % 80) * 100)
		cfg.TrayStyle = styles[stateID%len(styles)]
		cfg.Language = langs[stateID%len(langs)]
		cfg.WidgetsLocked = stateID%2 == 1
		cfg.AutoStart = true
		cfg.Widgets[model.WidgetCPU] = config.WidgetPlacement{
			Enabled:     stateID%3 == 0,
			X:           stateID * 3,
			Y:           -stateID * 2,
			HasPosition: true,
		}
		cfg.Widgets[model.WidgetDisk] = config.WidgetPlacement{
			Enabled:     true,
			X:           stateID,
			Y:           -stateID,
			HasPosition: true,
		}
		return cfg
	}

	// Seed an initial non-default state before launching concurrent readers.
	if err := config.Save(dir, writerState(1)); err != nil {
		t.Fatalf("seed Save(%q): %v", dir, err)
	}

	var wg sync.WaitGroup
	for writerID := range 3 {
		wg.Go(func() {
			for i := range 25 {
				stateID := writerID*100 + i + 2
				if err := config.Save(dir, writerState(stateID)); err != nil {
					t.Errorf("concurrent Save(stateID=%d) failed: %v", stateID, err)
					return
				}
			}
		})
	}
	for range 4 {
		wg.Go(func() {
			for range 35 {
				cfg, err := config.Load(dir)
				if err != nil {
					t.Errorf("concurrent Load observed torn or invalid config: %v", err)
					return
				}
				disk := cfg.Widgets[model.WidgetDisk]
				if !disk.Enabled || !disk.HasPosition || disk.X < 1 {
					t.Errorf("concurrent Load fell back to Default or lost Disk state: %+v", cfg)
					return
				}
				want := writerState(disk.X)
				if !cfg.Equal(want) {
					t.Errorf("concurrent Load observed incoherent state:\ngot:  %+v\nwant: %+v", cfg, want)
					return
				}
			}
		})
	}
	wg.Wait()

	assertNoTempFiles(t, dir)
}

func TestSave_ErrorPathsAndTempCleanup(t *testing.T) {
	t.Parallel()

	t.Run("empty dir returns ErrEmptyDir", func(t *testing.T) {
		t.Parallel()
		if err := config.Save("", config.Default()); !errors.Is(err, config.ErrEmptyDir) {
			t.Fatalf("Save(\"\", Default()) error = %v, want ErrEmptyDir", err)
		}
	})

	t.Run("dir path obstructed by regular file", func(t *testing.T) {
		t.Parallel()
		blocker := filepath.Join(t.TempDir(), "file-blocker")
		if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if err := config.Save(blocker, config.Default()); err == nil {
			t.Fatalf("Save(%q) succeeded when target dir is a regular file, want error", blocker)
		}
	})

	t.Run("failed atomic rename cleans up temporary file", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		// Create a non-empty directory named config.json so Rename fails on all platforms.
		blockingDir := filepath.Join(dir, config.FileName)
		if err := os.MkdirAll(blockingDir, 0o700); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(filepath.Join(blockingDir, "keep"), []byte("1"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		if err := config.Save(dir, config.Default()); err == nil {
			t.Fatalf("Save(%q) succeeded over non-empty directory %s, want error", dir, config.FileName)
		}
		assertNoTempFiles(t, dir)
	})

	t.Run("read-only directory rejects Save", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("POSIX directory write-bit enforcement does not apply on Windows")
		}
		if os.Geteuid() == 0 {
			t.Skip("root bypasses 0o500 directory write permissions")
		}

		dir := t.TempDir()
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatalf("Chmod: %v", err)
		}
		t.Cleanup(func() {
			_ = os.Chmod(dir, 0o700)
		})

		if err := config.Save(dir, config.Default()); err == nil {
			t.Fatalf("Save(%q) succeeded in read-only 0o500 directory, want error", dir)
		}
	})

	t.Run("Save never overwrites target of escaping symlink", func(t *testing.T) {
		t.Parallel()
		outer := t.TempDir()
		outsideFile := filepath.Join(outer, "outside.json")
		const sentinel = `{"sentinel": true}`
		if err := os.WriteFile(outsideFile, []byte(sentinel), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		cfgDir := filepath.Join(outer, "Murmur")
		if err := os.MkdirAll(cfgDir, 0o700); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.Symlink(filepath.Join("..", "outside.json"), filepath.Join(cfgDir, config.FileName)); err != nil {
			t.Skipf("symlink creation unsupported in test environment: %v", err)
		}

		_ = config.Save(cfgDir, config.Default())

		gotOutside, err := os.ReadFile(outsideFile)
		if err != nil {
			t.Fatalf("ReadFile(outsideFile): %v", err)
		}
		if string(gotOutside) != sentinel {
			t.Fatalf("Save modified file outside os.Root: got %q, want %q", gotOutside, sentinel)
		}
	})

	t.Run("Save sweeps stale .config.json.*.tmp orphans while sparing fresh and unrelated files", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()

		staleTmp := filepath.Join(dir, ".config.json.deadbeef01234567.tmp")
		freshTmp := filepath.Join(dir, ".config.json.cafebabe89abcdef.tmp")
		unrelatedTmp := filepath.Join(dir, "unrelated.tmp")

		for _, p := range []string{staleTmp, freshTmp, unrelatedTmp} {
			if err := os.WriteFile(p, []byte("leftover"), 0o600); err != nil {
				t.Fatalf("WriteFile(%q): %v", p, err)
			}
		}

		oldTime := time.Now().Add(-5 * time.Minute)
		if err := os.Chtimes(staleTmp, oldTime, oldTime); err != nil {
			t.Fatalf("Chtimes(staleTmp): %v", err)
		}
		if err := os.Chtimes(unrelatedTmp, oldTime, oldTime); err != nil {
			t.Fatalf("Chtimes(unrelatedTmp): %v", err)
		}

		if err := config.Save(dir, config.Default()); err != nil {
			t.Fatalf("Save(%q): %v", dir, err)
		}

		if _, err := os.Stat(staleTmp); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("stale temp file %q was not swept; stat err = %v", staleTmp, err)
		}
		if _, err := os.Stat(freshTmp); err != nil {
			t.Fatalf("fresh in-flight temp file %q was unexpectedly removed: %v", freshTmp, err)
		}
		if _, err := os.Stat(unrelatedTmp); err != nil {
			t.Fatalf("unrelated file %q was unexpectedly removed: %v", unrelatedTmp, err)
		}
	})

	t.Run("Save atomically replaces read-only 0o400 config.json on POSIX", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("read-only target attribute blocks replace without chmod on Windows")
		}

		dir := t.TempDir()
		cfgPath := filepath.Join(dir, config.FileName)
		if err := os.WriteFile(cfgPath, []byte(`{}`), 0o400); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		updated := config.Default()
		updated.AutoStart = true
		if err := config.Save(dir, updated); err != nil {
			t.Fatalf("Save(%q) over 0o400 %s failed: %v", dir, config.FileName, err)
		}

		got, err := config.Load(dir)
		if err != nil {
			t.Fatalf("Load(%q): %v", dir, err)
		}
		if !got.Equal(updated) {
			t.Fatalf("Load(%q) = %+v, want %+v", dir, got, updated)
		}
	})
}

func TestDefaultDir_AndDefaultWrappers(t *testing.T) {
	// Intentionally sequential (no t.Parallel) because t.Setenv mutates process env.
	fakeRoot := t.TempDir()
	t.Setenv("HOME", fakeRoot)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(fakeRoot, ".config"))
	t.Setenv("APPDATA", filepath.Join(fakeRoot, "AppData", "Roaming"))

	dir, err := config.DefaultDir()
	if err != nil {
		t.Fatalf("DefaultDir() unexpected error: %v", err)
	}
	if filepath.Base(dir) != config.AppDirName {
		t.Fatalf("filepath.Base(DefaultDir()) = %q, want %q", filepath.Base(dir), config.AppDirName)
	}
	if !strings.HasPrefix(dir, fakeRoot) {
		t.Fatalf("DefaultDir() = %q, want prefix %q", dir, fakeRoot)
	}

	initial, err := config.LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault() on missing dir unexpected error: %v", err)
	}
	if !initial.Equal(config.Default()) {
		t.Fatalf("LoadDefault() = %+v, want Default()", initial)
	}

	custom := config.Default()
	custom.SampleIntervalMS = 2000
	custom.TrayStyle = model.StyleRing
	custom.AutoStart = true
	if err := config.SaveDefault(custom); err != nil {
		t.Fatalf("SaveDefault() unexpected error: %v", err)
	}

	reloaded, err := config.LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault() after SaveDefault unexpected error: %v", err)
	}
	if !reloaded.Equal(custom) {
		t.Fatalf("LoadDefault() = %+v, want %+v", reloaded, custom)
	}

	// Verify error propagation when os.UserConfigDir cannot determine a home/config directory.
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("APPDATA", "")
	if _, err := config.DefaultDir(); err == nil {
		t.Fatal("DefaultDir() succeeded with cleared user config env vars, want error")
	}
	if got, err := config.LoadDefault(); err == nil {
		t.Fatal("LoadDefault() succeeded with cleared user config env vars, want error")
	} else if !got.Equal(config.Default()) {
		t.Fatalf("LoadDefault() on error = %+v, want Default()", got)
	}
	if err := config.SaveDefault(custom); err == nil {
		t.Fatal("SaveDefault() succeeded with cleared user config env vars, want error")
	}
}

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", dir, err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatalf("leftover temporary file %q found in %q", entry.Name(), dir)
		}
	}
}

func FuzzLoad(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{}`),
		[]byte(`null`),
		[]byte(`[]`),
		[]byte(`{"sample_interval_ms": 0, "tray_style": "sparkline", "language": "ja-JP"}`),
		[]byte(`{"sample_interval_ms": -5, "tray_style": null, "language": null, "widgets": null}`),
		[]byte(`{"sample_interval_ms": 100, "tray_style": "ring", "widgets": {"cpu": null, "gpu": {"enabled": true}}}`),
		[]byte(`{"sample_interval_ms": 999999, "widgets": {"disk": {"enabled": true, "x": 99999, "y": -99999, "has_position": true}}}`),
		[]byte(`{"tray_style": 2}`),
		[]byte(`{"auto_start": true, "auto_start": false}`),
	}
	for _, seed := range seeds {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, payload []byte) {
		inDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(inDir, config.FileName), payload, 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		got, err := config.Load(inDir)
		if err != nil {
			if !got.Equal(config.Default()) {
				t.Fatalf("Load error did not return Default(): %+v (err=%v)", got, err)
			}
			return
		}

		norm := got.Clone()
		norm.Normalize()
		if !got.Equal(norm) {
			t.Fatalf("Load returned unnormalized Config: got %+v, norm %+v", got, norm)
		}

		rtDir := t.TempDir()
		if err := config.Save(rtDir, got); err != nil {
			t.Fatalf("Save(got) failed: %v", err)
		}
		firstBytes, err := os.ReadFile(filepath.Join(rtDir, config.FileName))
		if err != nil {
			t.Fatalf("ReadFile(first): %v", err)
		}

		reloaded, err := config.Load(rtDir)
		if err != nil {
			t.Fatalf("Load(roundtrip) failed: %v", err)
		}
		if !reloaded.Equal(got) {
			t.Fatalf("roundtrip mismatch: got %+v, want %+v", reloaded, got)
		}

		if err := config.Save(rtDir, reloaded); err != nil {
			t.Fatalf("second Save failed: %v", err)
		}
		secondBytes, err := os.ReadFile(filepath.Join(rtDir, config.FileName))
		if err != nil {
			t.Fatalf("ReadFile(second): %v", err)
		}
		if !bytes.Equal(firstBytes, secondBytes) {
			t.Fatalf("Save not byte-idempotent:\n%s\nvs\n%s", firstBytes, secondBytes)
		}
	})
}
