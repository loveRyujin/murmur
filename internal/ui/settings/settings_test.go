package settings

import (
	"errors"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"

	"murmur/internal/config"
	"murmur/internal/model"
	"murmur/internal/ui/theme"
)

func openHeadlessSettings(t *testing.T, s *Settings, opts headless.Options) *headless.Session {
	t.Helper()

	cfg := s.WindowConfig(nil, nil, nil)
	session, err := headless.Open(cfg, nil, opts)
	if err != nil {
		t.Fatalf("headless.Open failed: %v", err)
	}
	t.Cleanup(session.Close)
	return session
}

func TestNewNormalizesAndIsolatesConfig(t *testing.T) {
	t.Parallel()

	// Passing an unnormalized zero-value config must yield canonical defaults.
	s := New(config.Config{}, Callbacks{})
	got := s.Config()
	want := config.Default()
	if !got.Equal(want) {
		t.Fatalf("New(zero).Config() = %+v, want %+v", got, want)
	}

	// Mutating the returned Config's Widgets map must not mutate Settings state.
	got.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: false, X: 999, Y: 888, HasPosition: true}
	if !s.Config().Widgets[model.WidgetCPU].Enabled {
		t.Fatal("mutating Config() map leaked into Settings internal state")
	}

	// Mutating the initial input map after New must not mutate Settings state.
	initial := config.Default()
	s2 := New(initial, Callbacks{})
	initial.Widgets[model.WidgetDisk] = config.WidgetPlacement{Enabled: true}
	if s2.Config().Widgets[model.WidgetDisk].Enabled {
		t.Fatal("mutating initial Config map after New leaked into Settings internal state")
	}
}

func TestWindowConfigProperties(t *testing.T) {
	t.Parallel()

	s := New(config.Default(), Callbacks{})
	inv := new(app.Invalidator)
	wakeCalled := false
	closedCalled := false

	cfg := s.WindowConfig(
		inv,
		func() { wakeCalled = true },
		func() { closedCalled = true },
	)

	if cfg.Title != WindowTitle {
		t.Errorf("Title = %q, want %q", cfg.Title, WindowTitle)
	}
	if cfg.Width != theme.SettingsWidth {
		t.Errorf("Width = %d, want %d", cfg.Width, theme.SettingsWidth)
	}
	if cfg.Height != theme.SettingsHeight {
		t.Errorf("Height = %d, want %d", cfg.Height, theme.SettingsHeight)
	}
	if cfg.WindowMode != app.WindowTitled {
		t.Errorf("WindowMode = %v, want %v", cfg.WindowMode, app.WindowTitled)
	}
	if wantClear := appColor(theme.PanelBackgroundSolid); cfg.ClearColor != wantClear {
		t.Errorf("ClearColor = %+v, want %+v", cfg.ClearColor, wantClear)
	}
	if cfg.Invalidator != inv {
		t.Error("Invalidator was not preserved on WindowConfig")
	}
	if cfg.OnWake == nil {
		t.Fatal("OnWake callback was not attached")
	}
	cfg.OnWake()
	if !wakeCalled {
		t.Error("OnWake did not invoke caller callback")
	}
	if cfg.OnClosed == nil {
		t.Fatal("OnClosed callback was not attached")
	}
	cfg.OnClosed()
	if !closedCalled {
		t.Error("OnClosed did not invoke caller callback")
	}

	// Reopening via a second WindowConfig call must produce a clean renderable page.
	session := openHeadlessSettings(t, s, headless.Options{Strict: true})
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("reopened WindowConfig layout check failed: %v", err)
	}
}

func TestHeadlessLayoutAndAccessibility(t *testing.T) {
	t.Parallel()

	modes := []struct {
		name string
		opts headless.Options
	}{
		{
			name: "platform text metrics",
			opts: headless.Options{Strict: true},
		},
		{
			name: "reference text metrics",
			opts: headless.Options{Strict: true, ReferenceText: true},
		},
	}

	for _, mode := range modes {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()

			s := New(config.Default(), Callbacks{})
			session := openHeadlessSettings(t, s, mode.opts)

			if err := session.CheckStrict(); err != nil {
				t.Fatalf("CheckStrict failed: %v", err)
			}
			if err := session.Expect("layout", "clean"); err != nil {
				t.Fatalf("Expect(layout, clean) failed: %v\nTree:\n%v", err, session.Tree(""))
			}
			if err := session.Expect("named"); err != nil {
				t.Fatalf("Expect(named) failed: %v\nTree:\n%v", err, session.Tree(""))
			}

			for _, wantText := range []string{
				WindowTitle,
				"Tray Icon Style",
				"Sample Interval",
				"Desktop Widgets",
				"Startup",
			} {
				if err := session.Expect("text", wantText); err != nil {
					t.Errorf("missing expected heading %q: %v", wantText, err)
				}
			}

			for _, control := range []string{
				"Dual Bars",
				"Concentric Rings",
				"CPU / Memory %",
				"Network Speed",
				"500ms",
				"1s",
				"2s",
				"5s",
				"CPU",
				"Memory",
				"Network",
				"Disk",
				"Lock Desktop Widgets (Click-Through)",
				"Reset Widget Positions",
				"Launch at Login",
			} {
				if err := session.Expect("exists", control); err != nil {
					t.Errorf("control %q not reachable: %v", control, err)
				}
			}
		})
	}
}

func TestHeadlessTrayStyleSelection(t *testing.T) {
	t.Parallel()

	var changes []config.Config
	s := New(config.Default(), Callbacks{
		OnChange: func(cfg config.Config) {
			changes = append(changes, cfg)
		},
	})
	session := openHeadlessSettings(t, s, headless.Options{Strict: true})

	steps := []struct {
		label string
		want  model.TrayStyle
	}{
		{label: "Concentric Rings", want: model.StyleRing},
		{label: "CPU / Memory %", want: model.StyleTextLoad},
		{label: "Network Speed", want: model.StyleTextNet},
		{label: "Dual Bars", want: model.StyleBars},
	}

	for i, step := range steps {
		if err := session.ClickLabel(step.label); err != nil {
			t.Fatalf("ClickLabel(%q) failed: %v", step.label, err)
		}
		if err := session.Expect("layout", "clean"); err != nil {
			t.Fatalf("layout dirty after clicking %q: %v", step.label, err)
		}
		if got := s.Config().TrayStyle; got != step.want {
			t.Fatalf("step %d (%q): TrayStyle = %v, want %v", i, step.label, got, step.want)
		}
		if len(changes) != i+1 {
			t.Fatalf("step %d (%q): OnChange count = %d, want %d", i, step.label, len(changes), i+1)
		}
		if changes[i].TrayStyle != step.want {
			t.Fatalf("step %d (%q): OnChange TrayStyle = %v, want %v", i, step.label, changes[i].TrayStyle, step.want)
		}
	}
}

func TestHeadlessSampleIntervalSelection(t *testing.T) {
	t.Parallel()

	var changes []config.Config
	s := New(config.Default(), Callbacks{
		OnChange: func(cfg config.Config) {
			changes = append(changes, cfg)
		},
	})
	session := openHeadlessSettings(t, s, headless.Options{Strict: true})

	steps := []struct {
		label   string
		wantMS  int
		caption string
	}{
		{label: "500ms", wantMS: 500, caption: "500ms (2 Hz)"},
		{label: "2s", wantMS: 2000, caption: "2s (0.5 Hz)"},
		{label: "5s", wantMS: 5000, caption: "5s (0.2 Hz)"},
		{label: "1s", wantMS: 1000, caption: "1s (1 Hz)"},
	}

	for i, step := range steps {
		if err := session.ClickLabel(step.label); err != nil {
			t.Fatalf("ClickLabel(%q) failed: %v", step.label, err)
		}
		if got := s.Config().SampleIntervalMS; got != step.wantMS {
			t.Fatalf("after clicking %q: SampleIntervalMS = %d, want %d", step.label, got, step.wantMS)
		}
		if len(changes) != i+1 || changes[i].SampleIntervalMS != step.wantMS {
			t.Fatalf("after clicking %q: OnChange calls = %d, last = %+v", step.label, len(changes), changes)
		}
		if err := session.Expect("text", step.caption); err != nil {
			t.Fatalf("expected caption %q after clicking %q: %v", step.caption, step.label, err)
		}
	}

	// Custom interval from config.json should display clearly without breaking layout.
	custom := s.Config()
	custom.SampleIntervalMS = 750
	s.SetConfig(custom)
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame() failed: %v", err)
	}
	if err := session.Expect("text", "Custom (750ms)"); err != nil {
		t.Fatalf("custom interval caption missing: %v", err)
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("layout dirty with custom interval: %v", err)
	}
}

func TestHeadlessDesktopWidgetControls(t *testing.T) {
	t.Parallel()

	initial := config.Default()
	initial.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: true, X: 120, Y: 240, HasPosition: true}
	initial.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: true, X: 360, Y: 240, HasPosition: true}
	initial.Widgets[model.WidgetNetwork] = config.WidgetPlacement{Enabled: false, X: 120, Y: 400, HasPosition: true}
	initial.Widgets[model.WidgetDisk] = config.WidgetPlacement{Enabled: false, X: 360, Y: 400, HasPosition: true}

	var events []string
	var lastCfg config.Config
	s := New(initial, Callbacks{
		OnChange: func(cfg config.Config) {
			events = append(events, "change")
			lastCfg = cfg
		},
		OnResetWidgetPositions: func() {
			events = append(events, "reset")
		},
	})
	session := openHeadlessSettings(t, s, headless.Options{Strict: true})

	// Toggle all four widgets independently.
	toggleChecks := []struct {
		label       string
		id          model.WidgetID
		wantEnabled bool
	}{
		{label: "CPU", id: model.WidgetCPU, wantEnabled: false},
		{label: "Memory", id: model.WidgetMemory, wantEnabled: false},
		{label: "Network", id: model.WidgetNetwork, wantEnabled: true},
		{label: "Disk", id: model.WidgetDisk, wantEnabled: true},
	}

	for _, tc := range toggleChecks {
		if err := session.ClickLabel(tc.label); err != nil {
			t.Fatalf("ClickLabel(%q) failed: %v", tc.label, err)
		}
		if got := s.Config().Widgets[tc.id].Enabled; got != tc.wantEnabled {
			t.Fatalf("widget %s Enabled = %v, want %v", tc.id, got, tc.wantEnabled)
		}
		if lastCfg.Widgets[tc.id].Enabled != tc.wantEnabled {
			t.Fatalf("OnChange widget %s Enabled = %v, want %v", tc.id, lastCfg.Widgets[tc.id].Enabled, tc.wantEnabled)
		}
	}

	// Toggle Lock Desktop Widgets (Click-Through).
	if err := session.ClickLabel("Lock Desktop Widgets (Click-Through)"); err != nil {
		t.Fatalf("ClickLabel(Lock) failed: %v", err)
	}
	if !s.Config().WidgetsLocked || !lastCfg.WidgetsLocked {
		t.Fatal("WidgetsLocked did not toggle to true")
	}

	// Reset Widget Positions clears saved coordinates while preserving Enabled flags
	// and fires OnChange before OnResetWidgetPositions.
	events = nil
	if err := session.ClickLabel("Reset Widget Positions"); err != nil {
		t.Fatalf("ClickLabel(Reset Widget Positions) failed: %v", err)
	}
	if len(events) != 2 || events[0] != "change" || events[1] != "reset" {
		t.Fatalf("reset callback order = %v, want [change reset]", events)
	}

	afterReset := s.Config()
	for _, tc := range toggleChecks {
		p := afterReset.Widgets[tc.id]
		if p.HasPosition || p.X != 0 || p.Y != 0 {
			t.Errorf("widget %s position not cleared: %+v", tc.id, p)
		}
		if p.Enabled != tc.wantEnabled {
			t.Errorf("widget %s Enabled changed across position reset: got %v, want %v", tc.id, p.Enabled, tc.wantEnabled)
		}
	}
}

func TestHeadlessAutoStartToggleAndRollback(t *testing.T) {
	t.Parallel()

	var (
		toggleCalls []bool
		toggleErr   error
		changeCalls []config.Config
	)

	s := New(config.Default(), Callbacks{
		OnChange: func(cfg config.Config) {
			changeCalls = append(changeCalls, cfg)
		},
		OnToggleAutoStart: func(enabled bool) error {
			toggleCalls = append(toggleCalls, enabled)
			return toggleErr
		},
	})
	s.SetAutoStartSupported(false)
	session := openHeadlessSettings(t, s, headless.Options{Strict: true})

	// Preview notice is shown on non-Windows preview hosts.
	if err := session.Expect("text", "Preview mode:"); err != nil {
		t.Fatalf("expected preview notice: %v", err)
	}

	// 1. Failing enable attempt rolls back AutoStart, skips OnChange, and renders inline error.
	toggleErr = errors.New("platform: write autostart value \"Murmur\": access is denied by user policy")
	if err := session.ClickLabel("Launch at Login"); err != nil {
		t.Fatalf("ClickLabel(Launch at Login) failed: %v", err)
	}
	if len(toggleCalls) != 1 || !toggleCalls[0] {
		t.Fatalf("OnToggleAutoStart calls = %v, want [true]", toggleCalls)
	}
	if s.Config().AutoStart {
		t.Fatal("AutoStart should have rolled back to false on error")
	}
	if len(changeCalls) != 0 {
		t.Fatalf("OnChange should not fire on failed auto-start toggle, got %d calls", len(changeCalls))
	}
	if got := s.AutoStartError(); got != toggleErr.Error() {
		t.Fatalf("AutoStartError() = %q, want %q", got, toggleErr.Error())
	}
	if err := session.Expect("text", "access is denied"); err != nil {
		t.Fatalf("inline auto-start error not rendered: %v", err)
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("layout dirty while displaying auto-start error: %v", err)
	}

	// 2. Subsequent successful toggle commits AutoStart, clears error, and fires OnChange.
	toggleErr = nil
	if err := session.ClickLabel("Launch at Login"); err != nil {
		t.Fatalf("second ClickLabel(Launch at Login) failed: %v", err)
	}
	if !s.Config().AutoStart {
		t.Fatal("AutoStart should be true after successful toggle")
	}
	if len(changeCalls) != 1 || !changeCalls[0].AutoStart {
		t.Fatalf("OnChange calls after recovery = %+v, want 1 call with AutoStart=true", changeCalls)
	}
	if got := s.AutoStartError(); got != "" {
		t.Fatalf("AutoStartError() = %q, want empty after recovery", got)
	}
	if err := session.Expect("no-text", "access is denied"); err != nil {
		t.Fatalf("stale auto-start error remained visible: %v", err)
	}

	// 3. Switching to supported platform notice updates inline helper text cleanly.
	s.SetAutoStartSupported(true)
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame() failed: %v", err)
	}
	if err := session.Expect("text", "User-mode Windows startup"); err != nil {
		t.Fatalf("expected Windows supported notice: %v", err)
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("layout dirty with supported notice: %v", err)
	}
}

func TestSetConfigSyncsExternalUpdates(t *testing.T) {
	t.Parallel()

	s := New(config.Default(), Callbacks{
		OnToggleAutoStart: func(bool) error {
			return errors.New("temporary failure")
		},
	})
	session := openHeadlessSettings(t, s, headless.Options{Strict: true})

	// Trigger an error so we also verify SetConfig clears stale error banners.
	if err := session.ClickLabel("Launch at Login"); err != nil {
		t.Fatalf("ClickLabel failed: %v", err)
	}
	if s.AutoStartError() == "" {
		t.Fatal("expected AutoStartError before SetConfig")
	}

	updated := config.Default()
	updated.TrayStyle = model.StyleTextNet
	updated.SampleIntervalMS = 2000
	updated.WidgetsLocked = true
	updated.AutoStart = true
	updated.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: false}
	updated.Widgets[model.WidgetDisk] = config.WidgetPlacement{Enabled: true}

	s.SetConfig(updated)
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame() failed: %v", err)
	}

	if s.AutoStartError() != "" {
		t.Fatalf("AutoStartError() = %q after SetConfig, want empty", s.AutoStartError())
	}
	if !s.Config().Equal(updated) {
		t.Fatalf("Config() after SetConfig = %+v, want %+v", s.Config(), updated)
	}
	if err := session.Expect("text", "2s (0.5 Hz)"); err != nil {
		t.Fatalf("expected updated interval caption: %v", err)
	}
	if err := session.Expect("state", "CPU", "unchecked"); err != nil {
		t.Fatalf("expected CPU switch unchecked after SetConfig: %v", err)
	}
	if err := session.Expect("state", "Disk", "checked"); err != nil {
		t.Fatalf("expected Disk switch checked after SetConfig: %v", err)
	}
	if err := session.Expect("state", "Lock Desktop Widgets (Click-Through)", "checked"); err != nil {
		t.Fatalf("expected Lock switch checked after SetConfig: %v", err)
	}
	if err := session.Expect("state", "Launch at Login", "checked"); err != nil {
		t.Fatalf("expected Launch at Login switch checked after SetConfig: %v", err)
	}
}

func TestNilCallbacksSafe(t *testing.T) {
	t.Parallel()

	s := New(config.Default(), Callbacks{})
	session := openHeadlessSettings(t, s, headless.Options{Strict: true})

	for _, label := range []string{
		"Concentric Rings",
		"500ms",
		"Network",
		"Lock Desktop Widgets (Click-Through)",
		"Reset Widget Positions",
		"Launch at Login",
	} {
		if err := session.ClickLabel(label); err != nil {
			t.Fatalf("ClickLabel(%q) with nil callbacks failed: %v", label, err)
		}
	}
}
