package settings

import (
	"bytes"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"murmur/internal/config"
	"murmur/internal/i18n"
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

func clickNodeCenter(t *testing.T, session *headless.Session, label string) {
	t.Helper()
	hit, err := session.LocateNode(label)
	if err != nil {
		t.Fatalf("LocateNode(%q) failed: %v", label, err)
	}
	cx := hit.Bounds.X + hit.Bounds.Width/2
	cy := hit.Bounds.Y + hit.Bounds.Height/2
	if err := session.Click(cx, cy); err != nil {
		t.Fatalf("Click(%q at %.1f,%.1f) failed: %v", label, cx, cy, err)
	}
}

func TestNewNormalizesAndIsolatesConfig(t *testing.T) {
	t.Parallel()

	// Passing an unnormalized zero-value config must yield canonical defaults
	// (preserving zero-value bool WidgetVisible=false).
	s := New(config.Config{}, Callbacks{})
	got := s.Config()
	want := config.Default()
	want.WidgetVisible = false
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
	if s.iconsLoaded || len(s.iconBitmap.Pix) != 0 {
		t.Fatal("New() eagerly decoded settings icons; want lazy decode on first WindowConfig")
	}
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
	if cfg.MinWidth != theme.SettingsWidth {
		t.Errorf("MinWidth = %d, want %d", cfg.MinWidth, theme.SettingsWidth)
	}
	if cfg.MinHeight != theme.SettingsMinHeight {
		t.Errorf("MinHeight = %d, want %d", cfg.MinHeight, theme.SettingsMinHeight)
	}
	if cfg.WindowMode != app.WindowCustomTitlebar {
		t.Errorf("WindowMode = %v, want %v", cfg.WindowMode, app.WindowCustomTitlebar)
	}
	if cfg.TitlebarHeight != theme.SettingsTitlebarHeight {
		t.Errorf("TitlebarHeight = %v, want %v", cfg.TitlebarHeight, float32(theme.SettingsTitlebarHeight))
	}
	if runtime.GOOS == "darwin" {
		if cfg.Icon.Size != 0 || len(cfg.Icon.RGBA) != 0 {
			t.Errorf("darwin Icon = (Size:%d len(RGBA):%d), want empty (preserve macOS Dock icon)", cfg.Icon.Size, len(cfg.Icon.RGBA))
		}
	} else {
		if cfg.Icon.Size != 256 || len(cfg.Icon.RGBA) != 256*256*4 {
			t.Errorf("Icon = (Size:%d len(RGBA):%d), want (256, %d)", cfg.Icon.Size, len(cfg.Icon.RGBA), 256*256*4)
		}
	}
	if s.iconBitmap.Width == 0 || s.iconBitmap.Height == 0 || len(s.iconBitmap.Pix) == 0 {
		t.Errorf("titlebar iconBitmap = %dx%d (%d bytes), want non-empty bitmap",
			s.iconBitmap.Width, s.iconBitmap.Height, len(s.iconBitmap.Pix))
	}
	if cfg.WindowBorderColor == nil {
		t.Fatal("WindowBorderColor callback was not attached")
	}
	if gotBorder, wantBorder := cfg.WindowBorderColor(), appColor(theme.WindowBorderSolid); gotBorder != wantBorder {
		t.Errorf("WindowBorderColor() = %+v, want %+v", gotBorder, wantBorder)
	}
	if cfg.WindowControls == nil {
		t.Fatal("WindowControls callback was not attached")
	}
	dark := theme.DarkPalette()
	enControls := cfg.WindowControls()
	wantENControls := app.WindowControlsStyle{
		Foreground:      dark.TextSecondary,
		Hover:           dark.CardHoverBackground,
		Pressed:         dark.PressedBg,
		Close:           dark.CloseHoverBg,
		CloseForeground: gfx.RGB(255, 255, 255),
		Minimize:        i18n.EN.WindowMinimize,
		Maximize:        i18n.EN.WindowMaximize,
		Restore:         i18n.EN.WindowRestore,
		CloseName:       i18n.EN.WindowClose,
	}
	if enControls != wantENControls {
		t.Errorf("EN WindowControls() = %+v, want %+v", enControls, wantENControls)
	}
	// Live catalog switch must immediately update WindowControls labels.
	s.SetCatalog(i18n.ZH)
	zhControls := cfg.WindowControls()
	if zhControls.Minimize != i18n.ZH.WindowMinimize ||
		zhControls.Maximize != i18n.ZH.WindowMaximize ||
		zhControls.Restore != i18n.ZH.WindowRestore ||
		zhControls.CloseName != i18n.ZH.WindowClose {
		t.Errorf("ZH WindowControls() labels = (%q, %q, %q, %q), want (%q, %q, %q, %q)",
			zhControls.Minimize, zhControls.Maximize, zhControls.Restore, zhControls.CloseName,
			i18n.ZH.WindowMinimize, i18n.ZH.WindowMaximize, i18n.ZH.WindowRestore, i18n.ZH.WindowClose)
	}
	s.SetCatalog(i18n.EN)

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
	if s.inv != nil {
		t.Error("OnClosed did not clear stored Invalidator reference")
	}

	// External updates after close must remain nil-safe.
	s.SetAutoStart(true)
	s.SetAutoStartSupported(true)
	s.SetConfig(config.Default())

	// Reopening via a second WindowConfig call must produce a clean renderable
	// page that paints the custom titlebar text and non-empty titlebar bitmap.
	canvas := &gfx.Canvas{}
	reopenCfg := s.WindowConfig(nil, nil, nil)
	session, err := headless.Open(reopenCfg, canvas, headless.Options{Strict: true})
	if err != nil {
		t.Fatalf("headless.Open reopened settings failed: %v", err)
	}
	t.Cleanup(session.Close)
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("reopened WindowConfig layout check failed: %v", err)
	}
	if err := session.Expect("text", WindowTitle); err != nil {
		t.Fatalf("custom titlebar title text %q not painted: %v", WindowTitle, err)
	}
	imgs := canvas.Images()
	foundTitlebarIcon := false
	for _, img := range imgs {
		if img.Bitmap.ID == settingsIconBitmapID &&
			img.Bitmap.Width > 0 &&
			img.Bitmap.Height > 0 &&
			len(img.Bitmap.Pix) > 0 {
			foundTitlebarIcon = true
			break
		}
	}
	if !foundTitlebarIcon {
		t.Fatalf("custom titlebar did not paint non-empty icon bitmap (canvas.Images() count = %d)", len(imgs))
	}
}

func TestHeadlessLayoutAndAccessibility(t *testing.T) {
	t.Parallel()

	modes := []struct {
		name string
		opts headless.Options
	}{
		{
			name: "platform text metrics scale 1",
			opts: headless.Options{Strict: true, Scale: 1},
		},
		{
			name: "platform text metrics scale 2",
			opts: headless.Options{Strict: true, Scale: 2},
		},
		{
			name: "platform text metrics scale 3",
			opts: headless.Options{Strict: true, Scale: 3},
		},
		{
			name: "reference text metrics scale 1",
			opts: headless.Options{Strict: true, ReferenceText: true, Scale: 1},
		},
		{
			name: "reference text metrics scale 2",
			opts: headless.Options{Strict: true, ReferenceText: true, Scale: 2},
		},
		{
			name: "reference text metrics scale 3",
			opts: headless.Options{Strict: true, ReferenceText: true, Scale: 3},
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
				"Menu Bar & Tray Icon",
				"Sampling",
				"Desktop Widget",
				"General",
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
				"Show Desktop Widget",
				"Compact Card",
				"Slim Bar",
				"CPU",
				"GPU",
				"Memory",
				"Network",
				"Disk",
				"Lock Desktop Widget (Click-Through)",
				"System",
				"Dark",
				"Light",
				"简体中文",
				"English",
				"Launch at Login",
			} {
				if err := session.Expect("exists", control); err != nil {
					t.Errorf("control %q not reachable: %v", control, err)
				}
			}
			// On default config (no saved widget position), Reset Position is disabled.
			if err := session.Expect("state", "Reset Position", "disabled"); err != nil {
				t.Errorf("expected Reset Position disabled on default config: %v", err)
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

	// Custom interval from config.json should cache its formatted caption and
	// display cleanly without breaking layout.
	custom := s.Config()
	custom.SampleIntervalMS = 750
	s.SetConfig(custom)
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame() failed: %v", err)
	}
	if err := session.Expect("text", "Custom (750ms)"); err != nil {
		t.Fatalf("custom interval caption missing: %v", err)
	}
	if got := s.sampleIntervalCaptionText(); got != "Custom (750ms)" {
		t.Fatalf("cached custom interval caption = %q, want %q", got, "Custom (750ms)")
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("layout dirty with custom interval: %v", err)
	}
}

func TestHeadlessDesktopWidgetControls(t *testing.T) {
	t.Parallel()

	initial := config.Default()
	initial.WidgetPosition = config.WidgetPosition{X: 280, Y: 90, HasPosition: true}
	initial.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: true, X: 120, Y: 240, HasPosition: true}
	initial.Widgets[model.WidgetMemory] = config.WidgetPlacement{Enabled: true, X: 360, Y: 240, HasPosition: true}
	initial.Widgets[model.WidgetNetwork] = config.WidgetPlacement{Enabled: false, X: 120, Y: 400, HasPosition: true}
	initial.Widgets[model.WidgetDisk] = config.WidgetPlacement{Enabled: false, X: 360, Y: 400, HasPosition: true}
	initial.Widgets[model.WidgetGPU] = config.WidgetPlacement{Enabled: false, X: 120, Y: 560, HasPosition: true}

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
	if err := session.CheckStrict(); err != nil {
		t.Fatalf("EN CheckStrict failed: %v", err)
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("EN layout check failed: %v", err)
	}

	// Master visibility switch toggles WidgetVisible OFF then ON.
	if err := session.ClickLabel("Show Desktop Widget"); err != nil {
		t.Fatalf("ClickLabel(Show Desktop Widget) failed: %v", err)
	}
	if s.Config().WidgetVisible || lastCfg.WidgetVisible {
		t.Fatal("WidgetVisible did not toggle to false")
	}
	if err := session.ClickLabel("Show Desktop Widget"); err != nil {
		t.Fatalf("second ClickLabel(Show Desktop Widget) failed: %v", err)
	}
	if !s.Config().WidgetVisible || !lastCfg.WidgetVisible {
		t.Fatal("WidgetVisible did not toggle back to true")
	}

	// Layout choice switches Compact Card <-> Slim Bar.
	if err := session.ClickLabel("Slim Bar"); err != nil {
		t.Fatalf("ClickLabel(Slim Bar) failed: %v", err)
	}
	if s.Config().WidgetLayout != model.WidgetLayoutBar || lastCfg.WidgetLayout != model.WidgetLayoutBar {
		t.Fatalf("WidgetLayout = (%v, %v), want WidgetLayoutBar", s.Config().WidgetLayout, lastCfg.WidgetLayout)
	}
	if err := session.ClickLabel("Compact Card"); err != nil {
		t.Fatalf("ClickLabel(Compact Card) failed: %v", err)
	}
	if s.Config().WidgetLayout != model.WidgetLayoutCard || lastCfg.WidgetLayout != model.WidgetLayoutCard {
		t.Fatalf("WidgetLayout = (%v, %v), want WidgetLayoutCard", s.Config().WidgetLayout, lastCfg.WidgetLayout)
	}

	// Toggle all five widgets independently.
	toggleChecks := []struct {
		label       string
		id          model.WidgetID
		wantEnabled bool
	}{
		{label: "CPU", id: model.WidgetCPU, wantEnabled: false},
		{label: "Memory", id: model.WidgetMemory, wantEnabled: false},
		{label: "Network", id: model.WidgetNetwork, wantEnabled: true},
		{label: "Disk", id: model.WidgetDisk, wantEnabled: true},
		{label: "GPU", id: model.WidgetGPU, wantEnabled: true},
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

	// Toggle Lock Desktop Widget (Click-Through).
	if err := session.ClickLabel("Lock Desktop Widget (Click-Through)"); err != nil {
		t.Fatalf("ClickLabel(Lock) failed: %v", err)
	}
	if !s.Config().WidgetsLocked || !lastCfg.WidgetsLocked {
		t.Fatal("WidgetsLocked did not toggle to true")
	}

	// Reset Position clears saved coordinates while preserving Enabled flags
	// and fires OnChange before OnResetWidgetPositions.
	events = nil
	if err := session.ClickLabel("Reset Position"); err != nil {
		t.Fatalf("ClickLabel(Reset Position) failed: %v", err)
	}
	if len(events) != 2 || events[0] != "change" || events[1] != "reset" {
		t.Fatalf("reset callback order = %v, want [change reset]", events)
	}

	afterReset := s.Config()
	if afterReset.WidgetPosition != (config.WidgetPosition{}) {
		t.Errorf("summary WidgetPosition not cleared: %+v", afterReset.WidgetPosition)
	}
	for _, tc := range toggleChecks {
		p := afterReset.Widgets[tc.id]
		if p.HasPosition || p.X != 0 || p.Y != 0 {
			t.Errorf("widget %s position not cleared: %+v", tc.id, p)
		}
		if p.Enabled != tc.wantEnabled {
			t.Errorf("widget %s Enabled changed across position reset: got %v, want %v", tc.id, p.Enabled, tc.wantEnabled)
		}
	}

	// After clearing all positions, Reset Position becomes disabled and clicking
	// it must not emit spurious OnChange/OnResetWidgetPositions callbacks.
	if err := session.Expect("state", "Reset Position", "disabled"); err != nil {
		t.Fatalf("expected Reset Position disabled after clearing positions: %v", err)
	}
	events = nil
	clickNodeCenter(t, session, "Reset Position")
	if len(events) != 0 {
		t.Fatalf("clicking disabled Reset Position emitted events %v, want none", events)
	}
	// Also verify Reset Position re-enables and works when ONLY WidgetPosition is set (no legacy per-widget positions).
	onlySummaryPos := config.Default()
	onlySummaryPos.WidgetPosition = config.WidgetPosition{X: 400, Y: 120, HasPosition: true}
	s.SetConfig(onlySummaryPos)
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame() after SetConfig failed: %v", err)
	}
	if err := session.Expect("state", "Reset Position", "enabled"); err != nil {
		t.Fatalf("expected Reset Position re-enabled with saved WidgetPosition: %v", err)
	}
	events = nil
	if err := session.ClickLabel("Reset Position"); err != nil {
		t.Fatalf("ClickLabel(Reset Position) with summary WidgetPosition failed: %v", err)
	}
	if len(events) != 2 || events[0] != "change" || events[1] != "reset" {
		t.Fatalf("summary-only reset callback order = %v, want [change reset]", events)
	}
	if got := s.Config().WidgetPosition; got != (config.WidgetPosition{}) {
		t.Fatalf("summary-only reset WidgetPosition = %+v, want zero", got)
	}
	if err := session.Expect("state", "Reset Position", "disabled"); err != nil {
		t.Fatalf("expected Reset Position disabled again after summary-only reset: %v", err)
	}

	// Verify ZH Strict mode + layout clean with all new summary widget controls.
	s.SetCatalog(i18n.ZH)
	if err := session.Frame(); err != nil {
		t.Fatalf("ZH Frame() failed: %v", err)
	}
	if err := session.CheckStrict(); err != nil {
		t.Fatalf("ZH CheckStrict() failed: %v", err)
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("ZH layout check failed: %v", err)
	}
	for _, want := range []string{
		i18n.ZH.SettingsShowWidget,
		i18n.ZH.SettingsWidgetLayoutLabel,
		i18n.ZH.SettingsWidgetMetricsLabel,
		i18n.ZH.WidgetLayoutCardLabel,
		i18n.ZH.WidgetLayoutBarLabel,
	} {
		if err := session.Expect("text", want); err != nil {
			t.Fatalf("ZH missing %q: %v", want, err)
		}
	}
	if err := session.ClickLabel(i18n.ZH.WidgetLayoutBarLabel); err != nil {
		t.Fatalf("ZH ClickLabel(%q) failed: %v", i18n.ZH.WidgetLayoutBarLabel, err)
	}
	if s.Config().WidgetLayout != model.WidgetLayoutBar {
		t.Fatalf("ZH WidgetLayout = %v, want WidgetLayoutBar", s.Config().WidgetLayout)
	}
}

func TestHeadlessAutoStartToggleAndRollback(t *testing.T) {
	t.Parallel()

	for _, refText := range []bool{false, true} {
		name := "NativeText"
		if refText {
			name = "ReferenceText"
		}
		t.Run(name, func(t *testing.T) {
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
			session := openHeadlessSettings(t, s, headless.Options{Strict: true, ReferenceText: refText})

			// Preview notice is shown on non-Windows preview hosts, and persistent
			// live-region status node is already mounted with Value == "".
			if err := session.Expect("text", "Preview mode:"); err != nil {
				t.Fatalf("expected preview notice: %v", err)
			}
			findLiveStatus := func(sess *headless.Session, label string) (gfx.Hit, bool) {
				for _, h := range sess.Snapshot().Hits {
					if h.Role == gfx.RoleStatus && h.Live == gfx.LiveAssertive && h.Label == label && !h.Focusable {
						return h, true
					}
				}
				return gfx.Hit{}, false
			}
			initialLive, ok := findLiveStatus(session, i18n.EN.SettingsAutoStartStatusLabel)
			if !ok || initialLive.Value != "" {
				t.Fatalf("initial persistent live status = (%+v, ok=%v), want RoleStatus+LiveAssertive with empty Value", initialLive, ok)
			}

			// 1. Failing enable attempt rolls back AutoStart, skips OnChange, keeps
			// the switch unchecked visually, renders both summary+recovery and error
			// detail visibly, and updates the SAME persistent live node with identical Bounds.
			toggleErr = errors.New(`platform: write autostart value "Murmur": access is denied by user policy`)
			if err := session.ClickLabel("Launch at Login"); err != nil {
				t.Fatalf("ClickLabel(Launch at Login) failed: %v", err)
			}
			if len(toggleCalls) != 1 || !toggleCalls[0] {
				t.Fatalf("OnToggleAutoStart calls = %v, want [true]", toggleCalls)
			}
			if s.Config().AutoStart {
				t.Fatal("AutoStart should have rolled back to false on enable error")
			}
			if len(changeCalls) != 0 {
				t.Fatalf("OnChange should not fire on failed auto-start enable, got %d calls", len(changeCalls))
			}
			if got := s.AutoStartError(); got != toggleErr.Error() {
				t.Fatalf("AutoStartError() = %q, want %q", got, toggleErr.Error())
			}
			if err := session.Expect("state", "Launch at Login", "unchecked"); err != nil {
				t.Fatalf("Launch at Login switch should remain unchecked after enable rollback: %v", err)
			}
			for _, want := range []string{
				i18n.EN.SettingsAutoStartErrorPrefix,
				i18n.EN.SettingsAutoStartErrorRecovery,
				"access is denied",
			} {
				if err := session.Expect("text", want); err != nil {
					t.Fatalf("inline auto-start error missing %q: %v", want, err)
				}
			}
			if err := session.CheckStrict(); err != nil {
				t.Fatalf("CheckStrict failed while displaying auto-start error: %v", err)
			}
			if err := session.Expect("layout", "clean"); err != nil {
				t.Fatalf("layout dirty while displaying auto-start error: %v", err)
			}
			errLive, ok := findLiveStatus(session, i18n.EN.SettingsAutoStartStatusLabel)
			wantErrVal := i18n.EN.SettingsAutoStartErrorPrefix + ". " + i18n.EN.SettingsAutoStartErrorRecovery + " (" + toggleErr.Error() + ")"
			if !ok || errLive.ID != initialLive.ID || errLive.Bounds != initialLive.Bounds || errLive.Value != wantErrVal {
				t.Fatalf("error live status = (%+v, ok=%v), want same ID %v & Bounds %+v with Value %q",
					errLive, ok, initialLive.ID, initialLive.Bounds, wantErrVal)
			}

			// 2. Subsequent successful enable commits AutoStart, clears error, fires OnChange,
			// and resets the SAME live node Value back to "".
			toggleErr = nil
			if err := session.ClickLabel("Launch at Login"); err != nil {
				t.Fatalf("second ClickLabel(Launch at Login) failed: %v", err)
			}
			if !s.Config().AutoStart {
				t.Fatal("AutoStart should be true after successful enable")
			}
			if len(changeCalls) != 1 || !changeCalls[0].AutoStart {
				t.Fatalf("OnChange calls after enable = %+v, want 1 call with AutoStart=true", changeCalls)
			}
			if got := s.AutoStartError(); got != "" {
				t.Fatalf("AutoStartError() = %q, want empty after recovery", got)
			}
			if err := session.Expect("state", "Launch at Login", "checked"); err != nil {
				t.Fatalf("Launch at Login switch should be checked after enable: %v", err)
			}
			if err := session.Expect("no-text", "access is denied"); err != nil {
				t.Fatalf("stale auto-start error remained visible: %v", err)
			}
			recoveredLive, ok := findLiveStatus(session, i18n.EN.SettingsAutoStartStatusLabel)
			if !ok || recoveredLive.ID != initialLive.ID || recoveredLive.Bounds != initialLive.Bounds || recoveredLive.Value != "" {
				t.Fatalf("recovered live status = (%+v, ok=%v), want same ID %v & Bounds %+v with empty Value",
					recoveredLive, ok, initialLive.ID, initialLive.Bounds)
			}

			// 3. Failing disable attempt rolls back AutoStart to true, skips OnChange,
			// keeps the switch visually checked, and renders the inline error.
			toggleErr = errors.New(`platform: delete autostart value "Murmur": registry key locked`)
			if err := session.ClickLabel("Launch at Login"); err != nil {
				t.Fatalf("disable-fail ClickLabel(Launch at Login) failed: %v", err)
			}
			if len(toggleCalls) != 3 || toggleCalls[2] {
				t.Fatalf("OnToggleAutoStart calls = %v, want [true true false]", toggleCalls)
			}
			if !s.Config().AutoStart {
				t.Fatal("AutoStart should have rolled back to true on disable error")
			}
			if len(changeCalls) != 1 {
				t.Fatalf("OnChange should not fire on failed auto-start disable, got %d calls", len(changeCalls))
			}
			if got := s.AutoStartError(); got != toggleErr.Error() {
				t.Fatalf("AutoStartError() = %q, want %q", got, toggleErr.Error())
			}
			if err := session.Expect("state", "Launch at Login", "checked"); err != nil {
				t.Fatalf("Launch at Login switch should remain checked after disable rollback: %v", err)
			}
			for _, want := range []string{
				i18n.EN.SettingsAutoStartErrorPrefix,
				i18n.EN.SettingsAutoStartErrorRecovery,
				"registry key locked",
			} {
				if err := session.Expect("text", want); err != nil {
					t.Fatalf("inline disable error missing %q: %v", want, err)
				}
			}
			if err := session.CheckStrict(); err != nil {
				t.Fatalf("CheckStrict failed while displaying disable error: %v", err)
			}
			if err := session.Expect("layout", "clean"); err != nil {
				t.Fatalf("layout dirty while displaying disable error: %v", err)
			}
			disableErrLive, ok := findLiveStatus(session, i18n.EN.SettingsAutoStartStatusLabel)
			wantDisableVal := i18n.EN.SettingsAutoStartErrorPrefix + ". " + i18n.EN.SettingsAutoStartErrorRecovery + " (" + toggleErr.Error() + ")"
			if !ok || disableErrLive.ID != initialLive.ID || disableErrLive.Bounds != initialLive.Bounds || disableErrLive.Value != wantDisableVal {
				t.Fatalf("disable error live status = (%+v, ok=%v), want same ID %v & Bounds %+v with Value %q",
					disableErrLive, ok, initialLive.ID, initialLive.Bounds, wantDisableVal)
			}

			// 4. Subsequent successful disable commits AutoStart=false and clears error.
			toggleErr = nil
			if err := session.ClickLabel("Launch at Login"); err != nil {
				t.Fatalf("disable-recovery ClickLabel(Launch at Login) failed: %v", err)
			}
			if s.Config().AutoStart {
				t.Fatal("AutoStart should be false after successful disable")
			}
			if len(changeCalls) != 2 || changeCalls[1].AutoStart {
				t.Fatalf("OnChange calls after disable = %+v, want 2nd call with AutoStart=false", changeCalls)
			}
			if err := session.Expect("state", "Launch at Login", "unchecked"); err != nil {
				t.Fatalf("Launch at Login switch should be unchecked after disable: %v", err)
			}

			// 5. Switching to supported platform notice updates inline helper text cleanly.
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
		})
	}
}

func TestExternalUpdatesInvalidateAndReconcileAutoStart(t *testing.T) {
	t.Parallel()

	s := New(config.Default(), Callbacks{
		OnToggleAutoStart: func(bool) error {
			return errors.New("temporary failure")
		},
	})
	s.SetAutoStartSupported(false)

	inv := new(app.Invalidator)
	wakeCount := 0
	cfg := s.WindowConfig(inv, func() { wakeCount++ }, nil)
	session, err := headless.Open(cfg, nil, headless.Options{Strict: true})
	if err != nil {
		t.Fatalf("headless.Open failed: %v", err)
	}
	t.Cleanup(session.Close)

	// Trigger an error so we also verify SetAutoStart clears stale error banners.
	if err := session.ClickLabel("Launch at Login"); err != nil {
		t.Fatalf("ClickLabel failed: %v", err)
	}
	if s.AutoStartError() == "" {
		t.Fatal("expected AutoStartError before SetAutoStart")
	}

	// SetAutoStart reconciles only AutoStart, clears error, and triggers a wake.
	wakesBefore := wakeCount
	s.SetAutoStart(true)
	if err := session.Settle(10*time.Millisecond, 200*time.Millisecond); err != nil {
		t.Fatalf("Settle after SetAutoStart failed: %v", err)
	}
	if wakeCount <= wakesBefore {
		t.Fatalf("SetAutoStart did not trigger Invalidator wake (before=%d, after=%d)", wakesBefore, wakeCount)
	}
	if !s.Config().AutoStart {
		t.Fatal("SetAutoStart(true) did not update AutoStart")
	}
	if s.Config().TrayStyle != model.StyleBars || s.Config().SampleIntervalMS != config.DefaultSampleIntervalMS {
		t.Fatalf("SetAutoStart unexpectedly altered other fields: %+v", s.Config())
	}
	if s.AutoStartError() != "" {
		t.Fatalf("AutoStartError() = %q after SetAutoStart, want empty", s.AutoStartError())
	}
	if err := session.Expect("state", "Launch at Login", "checked"); err != nil {
		t.Fatalf("Launch at Login switch should reflect SetAutoStart(true): %v", err)
	}

	// SetAutoStartSupported triggers Invalidator wake and updates inline notice.
	wakesBefore = wakeCount
	s.SetAutoStartSupported(true)
	if err := session.Settle(10*time.Millisecond, 200*time.Millisecond); err != nil {
		t.Fatalf("Settle after SetAutoStartSupported failed: %v", err)
	}
	if wakeCount <= wakesBefore {
		t.Fatalf("SetAutoStartSupported did not trigger Invalidator wake (before=%d, after=%d)", wakesBefore, wakeCount)
	}
	if err := session.Expect("text", "User-mode Windows startup"); err != nil {
		t.Fatalf("expected updated supported notice after SetAutoStartSupported: %v", err)
	}

	// SetConfig replaces all fields and triggers Invalidator wake.
	updated := config.Default()
	updated.TrayStyle = model.StyleTextNet
	updated.SampleIntervalMS = 2000
	updated.WidgetsLocked = true
	updated.AutoStart = false
	updated.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: false}
	updated.Widgets[model.WidgetDisk] = config.WidgetPlacement{Enabled: true}

	wakesBefore = wakeCount
	s.SetConfig(updated)
	if err := session.Settle(10*time.Millisecond, 200*time.Millisecond); err != nil {
		t.Fatalf("Settle after SetConfig failed: %v", err)
	}
	if wakeCount <= wakesBefore {
		t.Fatalf("SetConfig did not trigger Invalidator wake (before=%d, after=%d)", wakesBefore, wakeCount)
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
	if err := session.Expect("state", "Lock Desktop Widget (Click-Through)", "checked"); err != nil {
		t.Fatalf("expected Lock switch checked after SetConfig: %v", err)
	}
	if err := session.Expect("state", "Launch at Login", "unchecked"); err != nil {
		t.Fatalf("expected Launch at Login switch unchecked after SetConfig: %v", err)
	}
}

func TestNilCallbacksSafe(t *testing.T) {
	t.Parallel()

	initial := config.Default()
	initial.WidgetPosition = config.WidgetPosition{X: 200, Y: 100, HasPosition: true}
	s := New(initial, Callbacks{})
	session := openHeadlessSettings(t, s, headless.Options{Strict: true})

	for _, label := range []string{
		"Concentric Rings",
		"500ms",
		"Network",
		"Lock Desktop Widget (Click-Through)",
		"Reset Position",
		"Launch at Login",
	} {
		if err := session.ClickLabel(label); err != nil {
			t.Fatalf("ClickLabel(%q) with nil callbacks failed: %v", label, err)
		}
	}
}

func TestSettingsLanguageSelectorAndSetCatalog(t *testing.T) {
	t.Parallel()

	var changes []config.Config
	s := New(config.Default(), Callbacks{
		OnChange: func(cfg config.Config) {
			changes = append(changes, cfg)
		},
	})
	s.SetAutoStartSupported(true)

	session := openHeadlessSettings(t, s, headless.Options{Strict: true})
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("EN layout check failed: %v", err)
	}
	for _, want := range []string{"Language", "System", "简体中文", "English"} {
		if err := session.Expect("text", want); err != nil {
			t.Fatalf("EN missing %q: %v", want, err)
		}
	}

	// Clicking "简体中文" emits OnChange with model.LangZH, and clicking
	// "System (Language)" transitions Language back to model.LangAuto.
	if err := session.ClickLabel("简体中文"); err != nil {
		t.Fatalf("ClickLabel(简体中文) failed: %v", err)
	}
	if len(changes) != 1 || changes[0].Language != model.LangZH {
		t.Fatalf("OnChange after selecting 简体中文 = %+v, want single change with LangZH", changes)
	}
	if err := session.ClickLabel(i18n.EN.SettingsLanguageAutoHit); err != nil {
		t.Fatalf("ClickLabel(System (Language)) failed: %v", err)
	}
	if len(changes) != 2 || changes[1].Language != model.LangAuto || s.Config().Language != model.LangAuto {
		t.Fatalf("OnChange after selecting System (Language) = %+v (cfg=%v), want LangAuto", changes, s.Config().Language)
	}
	// Select 简体中文 again before switching catalog to ZH so we can also test
	// clicking "跟随系统（界面语言）" in ZH.
	if err := session.ClickLabel("简体中文"); err != nil {
		t.Fatalf("second ClickLabel(简体中文) failed: %v", err)
	}
	if len(changes) != 3 || changes[2].Language != model.LangZH {
		t.Fatalf("OnChange after second 简体中文 = %+v, want LangZH", changes)
	}

	// Hot-switching Settings catalog to ZH localizes all sections cleanly.
	s.SetCatalog(i18n.ZH)
	if s.Catalog() != i18n.ZH {
		t.Fatalf("Catalog() = %v, want ZH", s.Catalog().Code)
	}
	if err := session.Frame(); err != nil {
		t.Fatalf("ZH Frame() failed: %v", err)
	}
	if err := session.CheckStrict(); err != nil {
		t.Fatalf("ZH CheckStrict() failed: %v", err)
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("ZH layout check failed: %v", err)
	}
	for _, want := range []string{
		i18n.ZH.SettingsSectionTray,
		i18n.ZH.StyleBars,
		i18n.ZH.StyleRing,
		i18n.ZH.StyleTextLoad,
		i18n.ZH.StyleTextNet,
		i18n.ZH.SettingsSectionSampling,
		i18n.ZH.SettingsSectionWidgets,
		i18n.ZH.SettingsResetPositions,
		i18n.ZH.SettingsShowWidget,
		i18n.ZH.SettingsWidgetLayoutLabel,
		i18n.ZH.SettingsWidgetMetricsLabel,
		i18n.ZH.WidgetLayoutCardLabel,
		i18n.ZH.WidgetLayoutBarLabel,
		i18n.ZH.SettingsLockWidgets,
		i18n.ZH.SettingsSectionGeneral,
		i18n.ZH.SettingsLanguageLabel,
		i18n.ZH.LangAutoLabel,
		i18n.ZH.LangZHLabel,
		i18n.ZH.LangENLabel,
		i18n.ZH.SettingsLaunchAtLogin,
		i18n.ZH.SettingsAutoStartSupported,
	} {
		if err := session.Expect("text", want); err != nil {
			t.Fatalf("ZH missing %q: %v", want, err)
		}
	}

	// Clicking "跟随系统（界面语言）" in ZH transitions Language back to model.LangAuto.
	if err := session.ClickLabel(i18n.ZH.SettingsLanguageAutoHit); err != nil {
		t.Fatalf("ClickLabel(跟随系统（界面语言）) failed: %v", err)
	}
	if len(changes) != 4 || changes[3].Language != model.LangAuto || s.Config().Language != model.LangAuto {
		t.Fatalf("OnChange after selecting ZH Language Auto = %+v (cfg=%v), want LangAuto", changes, s.Config().Language)
	}

	// WindowConfig reflects localized window title.
	zhWinCfg := s.WindowConfig(nil, nil, nil)
	if zhWinCfg.Title != i18n.ZH.SettingsWindowTitle {
		t.Errorf("ZH WindowConfig.Title = %q, want %q", zhWinCfg.Title, i18n.ZH.SettingsWindowTitle)
	}

	// Nil catalog resets safely back to EN.
	s.SetCatalog(nil)
	if s.Catalog() != i18n.EN {
		t.Fatalf("SetCatalog(nil) = %v, want EN", s.Catalog().Code)
	}
}

func TestSettingsNetworkDiskControlsAndDynamicTopology(t *testing.T) {
	t.Parallel()

	var changes []config.Config
	s := New(config.Default(), Callbacks{
		OnChange: func(cfg config.Config) {
			changes = append(changes, cfg)
		},
	})
	s.SetAvailableAdapters([]string{"en0", "en5"})
	s.SetAvailableVolumes([]string{"/", "/Volumes/Work"})
	s.SetAvailableGPUs([]GPUOption{
		{ID: "0x0000000000012345", Name: "NVIDIA GeForce RTX 4070"},
		{ID: "0x000000000000beef", Name: "Intel UHD Graphics 770"},
	})

	session := openHeadlessSettings(t, s, headless.Options{Strict: true})
	if err := session.CheckStrict(); err != nil {
		t.Fatalf("EN CheckStrict failed: %v", err)
	}
	for _, want := range []string{"Network & Disk", "Speed Unit", "Network Adapter", "Primary Volume", "GPU Adapter", "B/s", "bps", "GPU"} {
		if err := session.Expect("text", want); err != nil {
			t.Fatalf("EN missing %q: %v", want, err)
		}
	}

	// Clicking "bps" emits OnChange with model.NetUnitBits.
	if err := session.ClickLabel("bps"); err != nil {
		t.Fatalf("ClickLabel(bps): %v", err)
	}
	if len(changes) != 1 || changes[0].NetUnit != model.NetUnitBits {
		t.Fatalf("OnChange after bps click = %+v, want NetUnitBits", changes)
	}

	// Switch to ZH and verify Network & Disk section passes CheckStrict cleanly.
	s.SetCatalog(i18n.ZH)
	if err := session.Frame(); err != nil {
		t.Fatalf("ZH Frame(): %v", err)
	}
	if err := session.CheckStrict(); err != nil {
		t.Fatalf("ZH CheckStrict failed: %v", err)
	}
	for _, want := range []string{
		i18n.ZH.SettingsSectionNetworkDisk,
		i18n.ZH.SettingsNetUnitLabel,
		i18n.ZH.SettingsNetAdapterLabel,
		i18n.ZH.SettingsPrimaryVolumeLabel,
		i18n.ZH.SettingsGPUAdapterLabel,
		i18n.ZH.MetricGPU,
	} {
		if err := session.Expect("text", want); err != nil {
			t.Fatalf("ZH missing %q: %v", want, err)
		}
	}
}

func TestRGBAToPremultipliedBGRA(t *testing.T) {
	t.Parallel()

	if got := theme.RGBAToPremultipliedBGRA(nil); got != nil {
		t.Fatalf("RGBAToPremultipliedBGRA(nil) = %v, want nil", got)
	}
	if got := theme.RGBAToPremultipliedBGRA([]byte{1, 2, 3}); got != nil {
		t.Fatalf("RGBAToPremultipliedBGRA(short) = %v, want nil", got)
	}

	in := []byte{
		// Opaque pixel: R=255, G=128, B=64, A=255 -> B=64, G=128, R=255, A=255
		255, 128, 64, 255,
		// Fully transparent pixel: R=255, G=128, B=64, A=0 -> B=0, G=0, R=0, A=0
		255, 128, 64, 0,
		// Semi-transparent pixel: R=200, G=100, B=50, A=128
		// B=(50*128+127)/255=25, G=(100*128+127)/255=50, R=(200*128+127)/255=100, A=128
		200, 100, 50, 128,
	}
	want := []byte{
		64, 128, 255, 255,
		0, 0, 0, 0,
		25, 50, 100, 128,
	}

	got := theme.RGBAToPremultipliedBGRA(in)
	if len(got) != len(want) {
		t.Fatalf("len(got) = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("RGBAToPremultipliedBGRA byte[%d] = %d, want %d (full=%v)", i, got[i], want[i], got)
		}
	}
}

func TestWindowConfigCallbacks_ZeroAlloc(t *testing.T) {
	// Intentionally non-parallel: testing.AllocsPerRun requires exclusive execution.
	s := New(config.Default(), Callbacks{})
	cfg := s.WindowConfig(nil, nil, nil)

	var borderSink app.Color
	var controlsSink app.WindowControlsStyle
	allocs := testing.AllocsPerRun(1000, func() {
		borderSink = cfg.WindowBorderColor()
		controlsSink = cfg.WindowControls()
	})
	_, _ = borderSink, controlsSink
	if allocs != 0 {
		t.Fatalf("WindowBorderColor + WindowControls allocs = %v, want 0", allocs)
	}
}

func TestHeadlessConstrainedHeightScrollLayout(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		cat  *i18n.Catalog
	}{
		{name: "EN 480x520", cat: i18n.EN},
		{name: "ZH 480x520", cat: i18n.ZH},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			s := New(config.Default(), Callbacks{})
			s.SetCatalog(tc.cat)
			cfg := s.WindowConfig(nil, nil, nil)
			cfg.Width = theme.SettingsWidth
			cfg.Height = 520

			session, err := headless.Open(cfg, nil, headless.Options{Strict: true})
			if err != nil {
				t.Fatalf("headless.Open constrained 480x520 failed: %v", err)
			}
			t.Cleanup(session.Close)

			if err := session.CheckStrict(); err != nil {
				t.Fatalf("CheckStrict at 480x520 failed: %v", err)
			}
			if err := session.Expect("layout", "clean"); err != nil {
				t.Fatalf("Expect(layout, clean) at 480x520 failed: %v\nTree:\n%v", err, session.Tree(""))
			}
			if err := session.Expect("named"); err != nil {
				t.Fatalf("Expect(named) at 480x520 failed: %v\nTree:\n%v", err, session.Tree(""))
			}
		})
	}
}

func TestSettingsThemeSelectorAndLightMode(t *testing.T) {
	t.Parallel()

	var changes []config.Config
	s := New(config.Default(), Callbacks{
		OnChange: func(cfg config.Config) {
			changes = append(changes, cfg)
		},
	})
	if !s.Dark() {
		t.Fatal("new Settings.Dark() = false, want true")
	}
	if s.SetDark(true) {
		t.Fatal("SetDark(true) when already dark = true, want false")
	}

	session := openHeadlessSettings(t, s, headless.Options{Strict: true})
	if err := session.CheckStrict(); err != nil {
		t.Fatalf("EN CheckStrict failed: %v", err)
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("EN layout check failed: %v", err)
	}
	for _, want := range []string{"Theme", "System", "Dark", "Light", "Language"} {
		if err := session.Expect("text", want); err != nil {
			t.Fatalf("EN missing %q: %v", want, err)
		}
	}

	// Click Light, Dark, and System in EN.
	if err := session.ClickLabel("Light"); err != nil {
		t.Fatalf("ClickLabel(Light) failed: %v", err)
	}
	if len(changes) != 1 || changes[0].Theme != model.ThemeLight || s.Config().Theme != model.ThemeLight {
		t.Fatalf("after clicking Light: changes=%+v cfg.Theme=%v", changes, s.Config().Theme)
	}
	if err := session.ClickLabel("Dark"); err != nil {
		t.Fatalf("ClickLabel(Dark) failed: %v", err)
	}
	if len(changes) != 2 || changes[1].Theme != model.ThemeDark {
		t.Fatalf("after clicking Dark: changes=%+v", changes)
	}
	if err := session.ClickLabel("System"); err != nil {
		t.Fatalf("ClickLabel(System) failed: %v", err)
	}
	if len(changes) != 3 || changes[2].Theme != model.ThemeAuto {
		t.Fatalf("after clicking System: changes=%+v", changes)
	}

	// Switch Settings to light mode and verify WindowConfig, border, controls, and paint.
	if !s.SetDark(false) {
		t.Fatal("SetDark(false) = false, want true")
	}
	if s.Dark() {
		t.Fatal("Settings.Dark() = true after SetDark(false)")
	}
	light := theme.LightPalette()
	lightCfg := s.WindowConfig(nil, nil, nil)
	if wantClear := appColor(light.PanelBackgroundSolid); lightCfg.ClearColor != wantClear {
		t.Errorf("light ClearColor = %+v, want %+v", lightCfg.ClearColor, wantClear)
	}
	if gotBorder, wantBorder := lightCfg.WindowBorderColor(), appColor(light.WindowBorderSolid); gotBorder != wantBorder {
		t.Errorf("light WindowBorderColor() = %+v, want %+v", gotBorder, wantBorder)
	}
	gotControls := lightCfg.WindowControls()
	wantControls := app.WindowControlsStyle{
		Foreground:      light.TextSecondary,
		Hover:           light.CardHoverBackground,
		Pressed:         light.PressedBg,
		Close:           light.CloseHoverBg,
		CloseForeground: gfx.RGB(255, 255, 255),
		Minimize:        i18n.EN.WindowMinimize,
		Maximize:        i18n.EN.WindowMaximize,
		Restore:         i18n.EN.WindowRestore,
		CloseName:       i18n.EN.WindowClose,
	}
	if gotControls != wantControls {
		t.Errorf("light WindowControls() = %+v, want %+v", gotControls, wantControls)
	}

	lightSession, err := headless.Open(lightCfg, nil, headless.Options{Strict: true})
	if err != nil {
		t.Fatalf("headless.Open light settings failed: %v", err)
	}
	t.Cleanup(lightSession.Close)
	if err := lightSession.CheckStrict(); err != nil {
		t.Fatalf("light EN CheckStrict failed: %v", err)
	}
	if err := lightSession.Expect("layout", "clean"); err != nil {
		t.Fatalf("light EN layout check failed: %v", err)
	}

	// Verify ZH localization and Strict uniqueness in light mode too.
	s.SetCatalog(i18n.ZH)
	if err := lightSession.Frame(); err != nil {
		t.Fatalf("light ZH Frame() failed: %v", err)
	}
	if err := lightSession.CheckStrict(); err != nil {
		t.Fatalf("light ZH CheckStrict failed: %v", err)
	}
	if err := lightSession.Expect("layout", "clean"); err != nil {
		t.Fatalf("light ZH layout check failed: %v", err)
	}
	for _, want := range []string{
		i18n.ZH.SettingsThemeLabel,
		i18n.ZH.ThemeAutoLabel,
		i18n.ZH.ThemeDarkLabel,
		i18n.ZH.ThemeLightLabel,
		i18n.ZH.SettingsLanguageLabel,
		i18n.ZH.LangAutoLabel,
	} {
		if err := lightSession.Expect("text", want); err != nil {
			t.Fatalf("light ZH missing %q: %v", want, err)
		}
	}
	if err := lightSession.ClickLabel(i18n.ZH.ThemeLightLabel); err != nil {
		t.Fatalf("ZH ClickLabel(%q) failed: %v", i18n.ZH.ThemeLightLabel, err)
	}
	if s.Config().Theme != model.ThemeLight {
		t.Fatalf("after clicking ZH Light: Theme = %v, want ThemeLight", s.Config().Theme)
	}
}

func TestHeadlessDesktopWidgetSubControlsDisabledGating(t *testing.T) {
	t.Parallel()

	var changes []config.Config
	s := New(config.Default(), Callbacks{
		OnChange: func(cfg config.Config) {
			changes = append(changes, cfg)
		},
	})
	session := openHeadlessSettings(t, s, headless.Options{Strict: true})

	subControls := []string{
		"Position",
		"Compact Card",
		"Slim Bar",
		"CPU",
		"GPU",
		"Memory",
		"Network",
		"Disk",
		"Lock Desktop Widget (Click-Through)",
	}

	// Initially WidgetVisible == true: all Desktop Widget sub-controls are enabled.
	for _, label := range subControls {
		if err := session.Expect("state", label, "enabled"); err != nil {
			t.Fatalf("expected %q enabled while WidgetVisible=true: %v", label, err)
		}
	}

	// Turn off Show Desktop Widget: sub-controls become disabled and ignore clicks.
	if err := session.ClickLabel("Show Desktop Widget"); err != nil {
		t.Fatalf("ClickLabel(Show Desktop Widget off) failed: %v", err)
	}
	if s.Config().WidgetVisible {
		t.Fatal("WidgetVisible did not turn false")
	}
	for _, label := range subControls {
		if err := session.Expect("state", label, "disabled"); err != nil {
			t.Fatalf("expected %q disabled while WidgetVisible=false: %v", label, err)
		}
	}

	changesBeforeDisabledClicks := len(changes)
	for _, label := range []string{"Slim Bar", "CPU", "Lock Desktop Widget (Click-Through)"} {
		clickNodeCenter(t, session, label)
	}
	if len(changes) != changesBeforeDisabledClicks {
		t.Fatalf("clicking disabled Desktop Widget sub-controls emitted %d changes, want 0", len(changes)-changesBeforeDisabledClicks)
	}
	if s.Config().WidgetLayout != model.WidgetLayoutCard || !s.Config().Widgets[model.WidgetCPU].Enabled || s.Config().WidgetsLocked {
		t.Fatalf("disabled sub-controls mutated config: layout=%v cpu=%v locked=%v",
			s.Config().WidgetLayout, s.Config().Widgets[model.WidgetCPU].Enabled, s.Config().WidgetsLocked)
	}
	if err := session.CheckStrict(); err != nil {
		t.Fatalf("EN CheckStrict failed while WidgetVisible=false: %v", err)
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("EN layout dirty while WidgetVisible=false: %v", err)
	}

	// Verify ZH localization also passes CheckStrict and clean layout while sub-controls are disabled.
	s.SetCatalog(i18n.ZH)
	if err := session.Frame(); err != nil {
		t.Fatalf("ZH Frame() while WidgetVisible=false failed: %v", err)
	}
	if err := session.CheckStrict(); err != nil {
		t.Fatalf("ZH CheckStrict failed while WidgetVisible=false: %v", err)
	}
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatalf("ZH layout dirty while WidgetVisible=false: %v", err)
	}
	s.SetCatalog(i18n.EN)
	if err := session.Frame(); err != nil {
		t.Fatalf("EN restore Frame() failed: %v", err)
	}

	// Turn Show Desktop Widget back ON: all sub-controls re-enable and respond again.
	if err := session.ClickLabel("Show Desktop Widget"); err != nil {
		t.Fatalf("ClickLabel(Show Desktop Widget on) failed: %v", err)
	}
	if !s.Config().WidgetVisible {
		t.Fatal("WidgetVisible did not turn back true")
	}
	for _, label := range subControls {
		if err := session.Expect("state", label, "enabled"); err != nil {
			t.Fatalf("expected %q re-enabled while WidgetVisible=true: %v", label, err)
		}
	}
	if err := session.ClickLabel("Slim Bar"); err != nil {
		t.Fatalf("ClickLabel(Slim Bar) after re-enable failed: %v", err)
	}
	if s.Config().WidgetLayout != model.WidgetLayoutBar {
		t.Fatalf("WidgetLayout after re-enable click = %v, want WidgetLayoutBar", s.Config().WidgetLayout)
	}
}

func TestHeadlessGeneralControlsFitDefaultViewportAndTabReachable(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name           string
		cat            *i18n.Catalog
		noticeSubstr   string
		generalLabels  []string
		themeTabTarget string
		langTabTarget  string
		autoStartLabel string
	}{
		{
			name:         "EN 480x740",
			cat:          i18n.EN,
			noticeSubstr: "Preview mode:",
			generalLabels: []string{
				i18n.EN.ThemeAutoLabel,
				i18n.EN.ThemeDarkLabel,
				i18n.EN.ThemeLightLabel,
				i18n.EN.SettingsLanguageAutoHit,
				i18n.EN.LangZHLabel,
				i18n.EN.LangENLabel,
				i18n.EN.SettingsLaunchAtLogin,
			},
			themeTabTarget: i18n.EN.ThemeAutoLabel,
			langTabTarget:  i18n.EN.SettingsLanguageAutoHit,
			autoStartLabel: i18n.EN.SettingsLaunchAtLogin,
		},
		{
			name:         "ZH 480x740",
			cat:          i18n.ZH,
			noticeSubstr: "预览模式",
			generalLabels: []string{
				i18n.ZH.ThemeAutoLabel,
				i18n.ZH.ThemeDarkLabel,
				i18n.ZH.ThemeLightLabel,
				i18n.ZH.SettingsLanguageAutoHit,
				i18n.ZH.LangZHLabel,
				i18n.ZH.LangENLabel,
				i18n.ZH.SettingsLaunchAtLogin,
			},
			themeTabTarget: i18n.ZH.ThemeAutoLabel,
			langTabTarget:  i18n.ZH.SettingsLanguageAutoHit,
			autoStartLabel: i18n.ZH.SettingsLaunchAtLogin,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			for _, refText := range []bool{false, true} {
				s := New(config.Default(), Callbacks{})
				s.SetCatalog(tc.cat)
				s.SetAutoStartSupported(false) // 2-line preview notice exercises worst-case height
				session := openHeadlessSettings(t, s, headless.Options{Strict: true, ReferenceText: refText})

				if err := session.CheckStrict(); err != nil {
					t.Fatalf("CheckStrict (ref=%v) failed: %v", refText, err)
				}
				if err := session.Expect("layout", "clean"); err != nil {
					t.Fatalf("Expect(layout, clean) (ref=%v) failed: %v", refText, err)
				}

				// Every General control must fit inside default 480x740 viewport without scrolling.
				maxY := float32(theme.SettingsHeight)
				for _, label := range tc.generalLabels {
					hit, err := session.Locate(label)
					if err != nil {
						t.Fatalf("Locate(%q) (ref=%v) without scrolling failed: %v", label, refText, err)
					}
					bottom := hit.Bounds.Y + hit.Bounds.Height
					if bottom > maxY {
						t.Errorf("control %q (ref=%v) bottom = %.1f > viewport %.1f (bounds=%+v)", label, refText, bottom, maxY, hit.Bounds)
					}
				}

				// Verify the bottom auto-start notice (including any wrapped 2nd line) fits within Y + H <= 740.
				snap := session.Snapshot()
				foundNotice := false
				for _, txt := range snap.Texts {
					if len(txt.Value) >= len(tc.noticeSubstr) && txt.Value[:len(tc.noticeSubstr)] == tc.noticeSubstr {
						foundNotice = true
					}
					bottom := txt.Bounds.Y + txt.Bounds.Height
					if bottom > maxY {
						t.Errorf("painted text %q (ref=%v) bottom = %.1f > viewport %.1f (bounds=%+v)", txt.Value, refText, bottom, maxY, txt.Bounds)
					}
				}
				if !foundNotice {
					t.Fatalf("auto-start notice (ref=%v) starting with %q not painted", refText, tc.noticeSubstr)
				}

				// Verify keyboard Tab traversal reaches Theme, Language, and Launch at Login without scrolling.
				themeHit, err := session.Locate(tc.themeTabTarget)
				if err != nil {
					t.Fatalf("Locate(%q) (ref=%v) failed: %v", tc.themeTabTarget, refText, err)
				}
				langHit, err := session.Locate(tc.langTabTarget)
				if err != nil {
					t.Fatalf("Locate(%q) (ref=%v) failed: %v", tc.langTabTarget, refText, err)
				}
				autoHit, err := session.Locate(tc.autoStartLabel)
				if err != nil {
					t.Fatalf("Locate(%q) (ref=%v) failed: %v", tc.autoStartLabel, refText, err)
				}
				reachedTheme := false
				reachedLang := false
				reachedAutoStart := false
				for range 40 {
					if err := session.Keys("tab"); err != nil {
						t.Fatalf("Keys(tab) (ref=%v) failed: %v", refText, err)
					}
					focused := session.Snapshot().Focused
					if focused == themeHit.ID {
						reachedTheme = true
					}
					if focused == langHit.ID {
						reachedLang = true
					}
					if focused == autoHit.ID {
						reachedAutoStart = true
						break
					}
				}
				if !reachedTheme || !reachedLang || !reachedAutoStart {
					t.Fatalf("Tab traversal (ref=%v) without scroll reached (theme=%v, lang=%v, autoStart=%v), want all true",
						refText, reachedTheme, reachedLang, reachedAutoStart)
				}
			}
		})
	}
}

func TestHeadlessSegmentedChoiceArrowKeysAndFocus(t *testing.T) {
	t.Parallel()

	var changes []config.Config
	s := New(config.Default(), Callbacks{
		OnChange: func(cfg config.Config) {
			changes = append(changes, cfg)
		},
	})
	session := openHeadlessSettings(t, s, headless.Options{Strict: true})

	// Tab to Theme segmented control (lands on first segment "System").
	themeHit, err := session.Locate(i18n.EN.ThemeAutoLabel)
	if err != nil {
		t.Fatalf("Locate(%q) failed: %v", i18n.EN.ThemeAutoLabel, err)
	}
	focusedTheme := false
	for range 40 {
		if err := session.Keys("tab"); err != nil {
			t.Fatalf("Keys(tab) to Theme failed: %v", err)
		}
		if session.Snapshot().Focused == themeHit.ID {
			focusedTheme = true
			break
		}
	}
	if !focusedTheme {
		t.Fatal("could not reach Theme segmented control via Tab")
	}
	if len(changes) != 0 {
		t.Fatalf("Tabbing onto Theme emitted %d spurious OnChange calls, want 0", len(changes))
	}

	// Arrow Right: System -> Dark -> Light, Arrow Left: Light -> Dark.
	if err := session.Keys("right"); err != nil {
		t.Fatalf("Theme Keys(right)(1) failed: %v", err)
	}
	if s.Config().Theme != model.ThemeDark || len(changes) != 1 || changes[0].Theme != model.ThemeDark {
		t.Fatalf("after Theme KeyRight(1): cfg.Theme=%v changes=%+v, want ThemeDark (1 change)", s.Config().Theme, changes)
	}
	if err := session.Keys("right"); err != nil {
		t.Fatalf("Theme Keys(right)(2) failed: %v", err)
	}
	if s.Config().Theme != model.ThemeLight || len(changes) != 2 || changes[1].Theme != model.ThemeLight {
		t.Fatalf("after Theme KeyRight(2): cfg.Theme=%v changes=%+v, want ThemeLight (2 changes)", s.Config().Theme, changes)
	}
	if err := session.Keys("left"); err != nil {
		t.Fatalf("Theme Keys(left) failed: %v", err)
	}
	if s.Config().Theme != model.ThemeDark || len(changes) != 3 || changes[2].Theme != model.ThemeDark {
		t.Fatalf("after Theme KeyLeft: cfg.Theme=%v changes=%+v, want ThemeDark (3 changes)", s.Config().Theme, changes)
	}

	// External SetConfig while focused must not cause a spurious selection jump on next Frame.
	ext := s.Config()
	ext.Theme = model.ThemeLight
	s.SetConfig(ext)
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame() after external SetConfig failed: %v", err)
	}
	if s.Config().Theme != model.ThemeLight || len(changes) != 3 {
		t.Fatalf("external SetConfig jumped back: cfg.Theme=%v changes=%d, want ThemeLight and 3", s.Config().Theme, len(changes))
	}

	// Tab to Language segmented control ("System (Language)") and navigate with Right/Left arrows.
	langAuto := i18n.EN.SettingsLanguageAutoHit
	if err := session.Keys("tab"); err != nil {
		t.Fatalf("Keys(tab) to Language failed: %v", err)
	}
	if err := session.Expect("state", langAuto, "focused"); err != nil {
		t.Fatalf("expected %q focused after Tab from Theme: %v", langAuto, err)
	}
	if len(changes) != 3 {
		t.Fatalf("Tabbing to Language emitted unexpected changes: %d, want 3", len(changes))
	}

	// Right: System -> 简体中文 -> English, Left: English -> 简体中文.
	if err := session.Keys("right"); err != nil {
		t.Fatalf("Language Keys(right)(1) failed: %v", err)
	}
	if s.Config().Language != model.LangZH || len(changes) != 4 || changes[3].Language != model.LangZH {
		t.Fatalf("after Language KeyRight(1): cfg.Language=%v changes=%+v, want LangZH (4 changes)", s.Config().Language, changes)
	}
	if err := session.Keys("right"); err != nil {
		t.Fatalf("Language Keys(right)(2) failed: %v", err)
	}
	if s.Config().Language != model.LangEN || len(changes) != 5 || changes[4].Language != model.LangEN {
		t.Fatalf("after Language KeyRight(2): cfg.Language=%v changes=%+v, want LangEN (5 changes)", s.Config().Language, changes)
	}
	if err := session.Keys("left"); err != nil {
		t.Fatalf("Language Keys(left) failed: %v", err)
	}
	if s.Config().Language != model.LangZH || len(changes) != 6 || changes[5].Language != model.LangZH {
		t.Fatalf("after Language KeyLeft: cfg.Language=%v changes=%+v, want LangZH (6 changes)", s.Config().Language, changes)
	}
}

func TestHeadlessResetTargetSizeCornerPresetAndAutoStartAlertA11y(t *testing.T) {
	t.Parallel()

	var (
		snappedCorners []model.WidgetCorner
		resetCalls     int
		autoErr        = errors.New("access denied")
	)
	initial := config.Default()
	initial.WidgetPosition = config.WidgetPosition{X: 310, Y: 140, HasPosition: true}

	s := New(initial, Callbacks{
		OnResetWidgetPositions: func() { resetCalls++ },
		OnSnapWidgetCorner:     func(c model.WidgetCorner) { snappedCorners = append(snappedCorners, c) },
		OnToggleAutoStart:      func(bool) error { return autoErr },
	})
	session := openHeadlessSettings(t, s, headless.Options{Strict: true})

	// 1. Reset Position button and Position Select meet WCAG 2.5.8 minimum 24px target height.
	resetHit, err := session.Locate(i18n.EN.SettingsResetPositions)
	if err != nil {
		t.Fatalf("Locate(Reset Position) failed: %v", err)
	}
	if resetHit.Bounds.Height < 24 {
		t.Fatalf("Reset Position height = %.1fpx, want >= 24px (WCAG 2.5.8)", resetHit.Bounds.Height)
	}
	posHit, err := session.Locate(i18n.EN.SettingsWidgetPositionLabel)
	if err != nil {
		t.Fatalf("Locate(Position) failed: %v", err)
	}
	if posHit.Bounds.Height < 24 {
		t.Fatalf("Position select height = %.1fpx, want >= 24px (WCAG 2.5.8)", posHit.Bounds.Height)
	}

	// 2. Position Select starts on Custom (placeholder) for saved arbitrary position,
	// fires OnSnapWidgetCorner when selecting a corner, preserves corner label via
	// SetWidgetPositionForCorner, switches to Custom on free drag, and resets on Default.
	if err := session.ClickLabel(i18n.EN.SettingsWidgetPositionLabel); err != nil {
		t.Fatalf("open Position Select failed: %v", err)
	}
	if err := session.ClickLabel(i18n.EN.WidgetCornerBottomLeft); err != nil {
		t.Fatalf("select Bottom-Left failed: %v", err)
	}
	if len(snappedCorners) != 1 || snappedCorners[0] != model.WidgetCornerBottomLeft {
		t.Fatalf("OnSnapWidgetCorner = %v, want [bottom_left]", snappedCorners)
	}
	s.SetWidgetPositionForCorner(config.WidgetPosition{X: 20, Y: 878, HasPosition: true}, model.WidgetCornerBottomLeft)
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame() after SetWidgetPositionForCorner failed: %v", err)
	}
	if err := session.Expect("text", i18n.EN.WidgetCornerBottomLeft); err != nil {
		t.Fatalf("expected Position select to display Bottom-Left: %v", err)
	}

	// Free drag switches Position select back to Custom placeholder.
	s.SetWidgetPosition(config.WidgetPosition{X: 444, Y: 222, HasPosition: true})
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame() after SetWidgetPosition failed: %v", err)
	}
	if err := session.Expect("text", i18n.EN.WidgetPositionCustom); err != nil {
		t.Fatalf("expected Position select to display Custom after free drag: %v", err)
	}

	// Picking "Default" from Position select resets saved coordinates.
	if err := session.ClickLabel(i18n.EN.SettingsWidgetPositionLabel); err != nil {
		t.Fatalf("reopen Position Select failed: %v", err)
	}
	if err := session.ClickLabel(i18n.EN.WidgetPositionDefault); err != nil {
		t.Fatalf("select Default failed: %v", err)
	}
	if resetCalls != 1 || s.Config().WidgetPosition.HasPosition {
		t.Fatalf("selecting Default: resetCalls=%d HasPosition=%v, want (1, false)", resetCalls, s.Config().WidgetPosition.HasPosition)
	}

	// 3. Auto-Start error alert in a SINGLE live session: persistent RoleStatus
	// + LiveAssertive node exists before error with Value == "", transitions in
	// place with identical ID & Bounds on error (including empty errors.New("")
	// fallback and ZH locale punctuation), and clears back to Value == "" on recovery.
	findStatusHit := func(sess *headless.Session, label string) (gfx.Hit, bool) {
		for _, h := range sess.Snapshot().Hits {
			if h.Role == gfx.RoleStatus && h.Live == gfx.LiveAssertive && h.Label == label && !h.Focusable {
				return h, true
			}
		}
		return gfx.Hit{}, false
	}

	baseStatus, ok := findStatusHit(session, i18n.EN.SettingsAutoStartStatusLabel)
	if !ok || baseStatus.Value != "" {
		t.Fatalf("initial live status node = (%+v, ok=%v), want empty Value", baseStatus, ok)
	}

	if err := session.ClickLabel(i18n.EN.SettingsLaunchAtLogin); err != nil {
		t.Fatalf("ClickLabel(Launch at Login) failed: %v", err)
	}
	if got := s.AutoStartError(); got != "access denied" {
		t.Fatalf("AutoStartError() = %q, want raw %q", got, "access denied")
	}

	wantENAlert := i18n.EN.SettingsAutoStartErrorPrefix + ". " + i18n.EN.SettingsAutoStartErrorRecovery + " (access denied)"
	afterErrStatus, ok := findStatusHit(session, i18n.EN.SettingsAutoStartStatusLabel)
	if !ok || afterErrStatus.ID != baseStatus.ID || afterErrStatus.Bounds != baseStatus.Bounds || afterErrStatus.Value != wantENAlert {
		t.Fatalf("in-place error status = (%+v, ok=%v), want same ID %v & Bounds %+v with Value %q",
			afterErrStatus, ok, baseStatus.ID, baseStatus.Bounds, wantENAlert)
	}

	// Verify EN/ZH localization, visible summary+recovery+detail text, Switch.Invalid,
	// and <= 740px fit (RefText true & false).
	for _, tc := range []struct {
		cat       *i18n.Catalog
		wantAlert string
	}{
		{cat: i18n.EN, wantAlert: wantENAlert},
		{cat: i18n.ZH, wantAlert: i18n.ZH.SettingsAutoStartErrorPrefix + "，" + i18n.ZH.SettingsAutoStartErrorRecovery + "（access denied）"},
	} {
		s.SetCatalog(tc.cat)
		for _, refText := range []bool{false, true} {
			checkSession := openHeadlessSettings(t, s, headless.Options{Strict: true, ReferenceText: refText})
			if err := checkSession.CheckStrict(); err != nil {
				t.Fatalf("error alert CheckStrict(%s, ref=%v) failed: %v", tc.cat.Code, refText, err)
			}
			if err := checkSession.Expect("layout", "clean"); err != nil {
				t.Fatalf("error alert layout clean(%s, ref=%v) failed: %v", tc.cat.Code, refText, err)
			}
			for _, want := range []string{
				tc.cat.SettingsAutoStartErrorPrefix,
				tc.cat.SettingsAutoStartErrorRecovery,
				"access denied",
			} {
				if err := checkSession.Expect("text", want); err != nil {
					t.Errorf("error alert (%s, ref=%v) missing visible text %q: %v", tc.cat.Code, refText, want, err)
				}
			}

			snap := checkSession.Snapshot()
			foundInvalidSwitch := false
			foundAlert := false
			for _, hit := range snap.Hits {
				if hit.Role == gfx.RoleSwitch && hit.Label == tc.cat.SettingsLaunchAtLogin && hit.Invalid {
					foundInvalidSwitch = true
				}
				if hit.Role == gfx.RoleStatus && hit.Live == gfx.LiveAssertive && hit.Label == tc.cat.SettingsAutoStartStatusLabel && hit.Value == tc.wantAlert && !hit.Focusable {
					foundAlert = true
					if bottom := hit.Bounds.Y + hit.Bounds.Height; bottom > float32(theme.SettingsHeight) {
						t.Errorf("error alert (%s, ref=%v) bottom = %.1f > %d", tc.cat.Code, refText, bottom, theme.SettingsHeight)
					}
				}
			}
			if !foundInvalidSwitch {
				t.Errorf("Launch at Login switch (%s, ref=%v) missing Invalid=true", tc.cat.Code, refText)
			}
			if !foundAlert {
				t.Errorf("auto-start error alert (%s, ref=%v) missing RoleStatus+LiveAssertive hit label=%q value=%q", tc.cat.Code, refText, tc.cat.SettingsAutoStartStatusLabel, tc.wantAlert)
			}
			for _, txt := range snap.Texts {
				if bottom := txt.Bounds.Y + txt.Bounds.Height; bottom > float32(theme.SettingsHeight) {
					t.Errorf("text %q (%s, ref=%v) bottom = %.1f > %d", txt.Value, tc.cat.Code, refText, bottom, theme.SettingsHeight)
				}
			}
		}
	}

	// Empty error (errors.New("")) still produces non-empty fallback alert text
	// in both EN & ZH, and recovery clears Value back to "" on the same live node.
	s.SetCatalog(i18n.EN)
	if err := session.Frame(); err != nil {
		t.Fatalf("restore EN Frame() failed: %v", err)
	}
	autoErr = errors.New("")
	if err := session.ClickLabel(i18n.EN.SettingsLaunchAtLogin); err != nil {
		t.Fatalf("empty-error ClickLabel(Launch at Login) failed: %v", err)
	}
	wantEmptyEN := i18n.EN.SettingsAutoStartErrorPrefix + ". " + i18n.EN.SettingsAutoStartErrorRecovery
	emptyStatus, ok := findStatusHit(session, i18n.EN.SettingsAutoStartStatusLabel)
	if !ok || emptyStatus.ID != baseStatus.ID || emptyStatus.Bounds != baseStatus.Bounds || emptyStatus.Value != wantEmptyEN {
		t.Fatalf("empty-error EN status = (%+v, ok=%v), want same ID & Bounds with Value %q", emptyStatus, ok, wantEmptyEN)
	}
	s.SetCatalog(i18n.ZH)
	if err := session.Frame(); err != nil {
		t.Fatalf("empty-error ZH Frame() failed: %v", err)
	}
	wantEmptyZH := i18n.ZH.SettingsAutoStartErrorPrefix + "，" + i18n.ZH.SettingsAutoStartErrorRecovery
	emptyStatusZH, ok := findStatusHit(session, i18n.ZH.SettingsAutoStartStatusLabel)
	if !ok || emptyStatusZH.ID != baseStatus.ID || emptyStatusZH.Bounds != baseStatus.Bounds || emptyStatusZH.Value != wantEmptyZH {
		t.Fatalf("empty-error ZH status = (%+v, ok=%v), want same ID & Bounds with Value %q", emptyStatusZH, ok, wantEmptyZH)
	}
	s.SetCatalog(i18n.EN)
	if err := session.Frame(); err != nil {
		t.Fatalf("EN restore before recovery failed: %v", err)
	}
	autoErr = nil
	if err := session.ClickLabel(i18n.EN.SettingsLaunchAtLogin); err != nil {
		t.Fatalf("recovery ClickLabel(Launch at Login) failed: %v", err)
	}
	clearedStatus, ok := findStatusHit(session, i18n.EN.SettingsAutoStartStatusLabel)
	if !ok || clearedStatus.ID != baseStatus.ID || clearedStatus.Bounds != baseStatus.Bounds || clearedStatus.Value != "" {
		t.Fatalf("recovered status = (%+v, ok=%v), want same ID & Bounds with empty Value", clearedStatus, ok)
	}
}

func TestHeadlessCornerPresetResetsToCustomOnLayoutOrMetricsResize(t *testing.T) {
	t.Parallel()

	var snappedCorners []model.WidgetCorner
	s := New(config.Default(), Callbacks{
		OnSnapWidgetCorner: func(c model.WidgetCorner) { snappedCorners = append(snappedCorners, c) },
	})
	session := openHeadlessSettings(t, s, headless.Options{Strict: true})

	// 1. Snap to Bottom-Right and sync settled corner position.
	if err := session.ClickLabel(i18n.EN.SettingsWidgetPositionLabel); err != nil {
		t.Fatalf("open Position Select failed: %v", err)
	}
	if err := session.ClickLabel(i18n.EN.WidgetCornerBottomRight); err != nil {
		t.Fatalf("select Bottom-Right failed: %v", err)
	}
	if len(snappedCorners) != 1 || snappedCorners[0] != model.WidgetCornerBottomRight {
		t.Fatalf("snappedCorners = %v, want [bottom_right]", snappedCorners)
	}
	s.SetWidgetPositionForCorner(config.WidgetPosition{X: 1656, Y: 878, HasPosition: true}, model.WidgetCornerBottomRight)
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame() failed: %v", err)
	}
	if err := session.Expect("text", i18n.EN.WidgetCornerBottomRight); err != nil {
		t.Fatalf("expected Bottom-Right selected: %v", err)
	}

	// 2. Switching layout Compact Card -> Slim Bar resets Position preset to Custom,
	// letting the user immediately re-select Bottom-Right to re-snap the resized bar.
	if err := session.ClickLabel(i18n.EN.WidgetLayoutBarLabel); err != nil {
		t.Fatalf("ClickLabel(Slim Bar) failed: %v", err)
	}
	if err := session.Expect("text", i18n.EN.WidgetPositionCustom); err != nil {
		t.Fatalf("expected Custom placeholder after layout change: %v", err)
	}
	if err := session.ClickLabel(i18n.EN.SettingsWidgetPositionLabel); err != nil {
		t.Fatalf("reopen Position Select failed: %v", err)
	}
	if err := session.ClickLabel(i18n.EN.WidgetCornerBottomRight); err != nil {
		t.Fatalf("re-select Bottom-Right failed: %v", err)
	}
	if len(snappedCorners) != 2 || snappedCorners[1] != model.WidgetCornerBottomRight {
		t.Fatalf("snappedCorners after re-snap = %v, want [bottom_right bottom_right]", snappedCorners)
	}

	// 3. Toggling a visible metric (Disk) also resets preset to Custom so corner can be re-snapped.
	s.SetWidgetPositionForCorner(config.WidgetPosition{X: 1300, Y: 980, HasPosition: true}, model.WidgetCornerBottomRight)
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame() failed: %v", err)
	}
	if err := session.ClickLabel(i18n.EN.MetricDisk); err != nil {
		t.Fatalf("ClickLabel(Disk) failed: %v", err)
	}
	if err := session.Expect("text", i18n.EN.WidgetPositionCustom); err != nil {
		t.Fatalf("expected Custom placeholder after toggling visible metric: %v", err)
	}
}

func TestHeadlessSegmentedChoiceInitialTabLandsOnSelected(t *testing.T) {
	t.Parallel()

	initial := config.Default()
	initial.Theme = model.ThemeLight
	initial.Language = model.LangEN
	var changes []config.Config
	s := New(initial, Callbacks{
		OnChange: func(cfg config.Config) {
			changes = append(changes, cfg)
		},
	})
	session := openHeadlessSettings(t, s, headless.Options{Strict: true})

	lightHit, err := session.Locate(i18n.EN.ThemeLightLabel)
	if err != nil {
		t.Fatalf("Locate(Light) failed: %v", err)
	}
	enHit, err := session.Locate(i18n.EN.LangENLabel)
	if err != nil {
		t.Fatalf("Locate(English) failed: %v", err)
	}

	// Tab forward until entering Theme segmented choice -> must land directly on Light (not System!).
	landedLight := false
	for range 40 {
		if err := session.Keys("tab"); err != nil {
			t.Fatalf("Keys(tab) failed: %v", err)
		}
		focused := session.Snapshot().Focused
		if focused == lightHit.ID {
			landedLight = true
			break
		}
		if themeAuto, ok := session.AccessByRole(gfx.RoleRadio, i18n.EN.ThemeAutoLabel); ok && themeAuto.Focused {
			t.Fatal("initial Tab into Theme segmented choice landed on System instead of selected Light")
		}
	}
	if !landedLight {
		t.Fatal("Tab never reached selected ThemeLight option")
	}
	if len(changes) != 0 {
		t.Fatalf("initial Tab onto Light emitted %d spurious changes", len(changes))
	}
	// Left arrow immediately steps Light -> Dark cleanly.
	if err := session.Keys("left"); err != nil {
		t.Fatalf("Keys(left) from Light failed: %v", err)
	}
	if s.Config().Theme != model.ThemeDark || len(changes) != 1 {
		t.Fatalf("after Left from Light: Theme=%v changes=%d, want (ThemeDark, 1)", s.Config().Theme, len(changes))
	}

	// Next Tab moves to Language segmented choice -> must land directly on selected English!
	if err := session.Keys("tab"); err != nil {
		t.Fatalf("Keys(tab) to Language failed: %v", err)
	}
	if session.Snapshot().Focused != enHit.ID {
		t.Fatalf("initial Tab into Language segmented choice focused %v, want selected English (%v)", session.Snapshot().Focused, enHit.ID)
	}
	if len(changes) != 1 {
		t.Fatalf("initial Tab onto English emitted spurious change (changes=%d)", len(changes))
	}
	// Left arrow immediately steps English -> 简体中文 cleanly.
	if err := session.Keys("left"); err != nil {
		t.Fatalf("Keys(left) from English failed: %v", err)
	}
	if s.Config().Language != model.LangZH || len(changes) != 2 {
		t.Fatalf("after Left from English: Language=%v changes=%d, want (LangZH, 2)", s.Config().Language, len(changes))
	}
}

func TestSettingsWarmPaintZeroAllocs(t *testing.T) {
	// Intentionally non-parallel: testing.AllocsPerRun requires exclusive execution.
	s := New(config.Default(), Callbacks{
		OnToggleAutoStart: func(bool) error {
			return errors.New("access denied")
		},
	})
	s.handleAutoStartToggle(false)

	drv, err := app.NewDriver(s.WindowConfig(nil, nil, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer drv.Close()

	if err := drv.Paint(); err != nil {
		t.Fatal(err)
	}
	allocs := testing.AllocsPerRun(50, func() {
		if err := drv.Paint(); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("warm Settings paint with active auto-start alert allocated %.2f allocs/op, want 0", allocs)
	}
}

func TestHeadlessTrayPreviewCardsKeyboardAndViewportFit(t *testing.T) {
	t.Parallel()

	initial := config.Default()
	initial.TrayStyle = model.StyleTextLoad
	var changes []config.Config
	s := New(initial, Callbacks{
		OnChange: func(cfg config.Config) {
			changes = append(changes, cfg)
		},
	})
	session := openHeadlessSettings(t, s, headless.Options{Strict: true})

	// Verify all 4 representative 32x32 tray preview bitmaps loaded with distinct IDs.
	for i, bmp := range s.trayPreviews {
		wantID := settingsTrayPreviewBaseID + uint64(i)
		if bmp.Width != 32 || bmp.Height != 32 || len(bmp.Pix) != 32*32*4 || bmp.ID != wantID {
			t.Fatalf("trayPreviews[%d] = (size=%dx%d pix=%d id=0x%x), want 32x32 pix=4096 id=0x%x",
				i, bmp.Width, bmp.Height, len(bmp.Pix), bmp.ID, wantID)
		}
	}

	// Verify all 4 tray style preview cards expose RoleRadio with accurate Checked/Selected state,
	// align flush with settingsPadX (18) on the left and SettingsWidth-settingsPadX (462) on the
	// right (no outer renderGroup nesting), and each card has Width > 100.
	var cardBounds [len(trayStyleChoices)]gfx.Rect
	for i, style := range trayStyleChoices {
		label := i18n.EN.TrayStyleLabel(style)
		node, ok := session.AccessByRole(gfx.RoleRadio, label)
		if !ok {
			t.Fatalf("tray style card %q missing RoleRadio access node", label)
		}
		wantChecked := style == model.StyleTextLoad
		if node.Checked != wantChecked || node.Selected != wantChecked {
			t.Fatalf("tray style card %q Checked=%v Selected=%v, want %v", label, node.Checked, node.Selected, wantChecked)
		}
		hit, err := session.Locate(label)
		if err != nil {
			t.Fatalf("Locate tray style card %q: %v", label, err)
		}
		cardBounds[i] = hit.Bounds
		if hit.Bounds.Width <= 100 {
			t.Fatalf("tray style card %q Width = %.1f, want > 100 (flattened without outer renderGroup)", label, hit.Bounds.Width)
		}
		if i > 0 {
			if hit.Bounds.Y != cardBounds[0].Y || hit.Bounds.Height != cardBounds[0].Height {
				t.Fatalf("tray style card %q Y/H = (%.1f, %.1f), want aligned row (%.1f, %.1f)",
					label, hit.Bounds.Y, hit.Bounds.Height, cardBounds[0].Y, cardBounds[0].Height)
			}
			if hit.Bounds.X <= cardBounds[i-1].X+cardBounds[i-1].Width {
				t.Fatalf("tray style card %q X=%.1f overlaps previous card right=%.1f",
					label, hit.Bounds.X, cardBounds[i-1].X+cardBounds[i-1].Width)
			}
		}
	}
	if left := cardBounds[0].X; left < settingsPadX-0.5 || left > settingsPadX+0.5 {
		t.Fatalf("first tray style card left X = %.1f, want flush with settingsPadX (%.1f)", left, settingsPadX)
	}
	wantRight := float32(theme.SettingsWidth) - settingsPadX
	lastCard := cardBounds[len(cardBounds)-1]
	if right := lastCard.X + lastCard.Width; right < wantRight-0.5 || right > wantRight+0.5 {
		t.Fatalf("last tray style card right X+W = %.1f, want flush with SettingsWidth-settingsPadX (%.1f)", right, wantRight)
	}

	// First Tab enters tray style strip directly on the selected card (CPU / Memory %), not Dual Bars.
	selectedHit, err := session.Locate(i18n.EN.TrayStyleLabel(model.StyleTextLoad))
	if err != nil {
		t.Fatalf("Locate(StyleTextLoad): %v", err)
	}
	if err := session.Keys("tab"); err != nil {
		t.Fatalf("Keys(tab) into tray preview strip: %v", err)
	}
	if session.Snapshot().Focused != selectedHit.ID {
		t.Fatalf("initial Tab focused %v, want selected StyleTextLoad (%v)", session.Snapshot().Focused, selectedHit.ID)
	}
	if len(changes) != 0 {
		t.Fatalf("initial Tab into tray preview strip emitted %d spurious changes", len(changes))
	}

	// Right arrow moves StyleTextLoad -> StyleTextNet; Left arrow moves StyleTextNet -> StyleTextLoad -> StyleRing.
	if err := session.Keys("right"); err != nil {
		t.Fatalf("Keys(right) on tray preview strip: %v", err)
	}
	if s.Config().TrayStyle != model.StyleTextNet || len(changes) != 1 || changes[0].TrayStyle != model.StyleTextNet {
		t.Fatalf("after Right: TrayStyle=%v changes=%d, want (StyleTextNet, 1)", s.Config().TrayStyle, len(changes))
	}
	if err := session.Keys("left"); err != nil {
		t.Fatalf("Keys(left)(1) on tray preview strip: %v", err)
	}
	if err := session.Keys("left"); err != nil {
		t.Fatalf("Keys(left)(2) on tray preview strip: %v", err)
	}
	if s.Config().TrayStyle != model.StyleRing || len(changes) != 3 || changes[2].TrayStyle != model.StyleRing {
		t.Fatalf("after 2x Left: TrayStyle=%v changes=%d, want (StyleRing, 3)", s.Config().TrayStyle, len(changes))
	}

	// External SetConfig while focused must not cause a spurious selection jump on next Frame.
	ext := s.Config()
	ext.TrayStyle = model.StyleBars
	s.SetConfig(ext)
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame() after external SetConfig: %v", err)
	}
	if s.Config().TrayStyle != model.StyleBars || len(changes) != 3 {
		t.Fatalf("external SetConfig jumped back: TrayStyle=%v changes=%d, want (StyleBars, 3)", s.Config().TrayStyle, len(changes))
	}

	// Verify the full 36px autostart-status live region fits Y + H <= 740 in EN & ZH
	// under Dark & Light and ReferenceText false & true.
	for _, dark := range []bool{true, false} {
		for _, cat := range []*i18n.Catalog{i18n.EN, i18n.ZH} {
			for _, refText := range []bool{false, true} {
				vs := New(config.Default(), Callbacks{})
				vs.SetDark(dark)
				vs.SetCatalog(cat)
				vs.SetAutoStartSupported(false)
				vSess := openHeadlessSettings(t, vs, headless.Options{Strict: true, ReferenceText: refText})
				if err := vSess.CheckStrict(); err != nil {
					t.Fatalf("CheckStrict(dark=%v lang=%s ref=%v): %v", dark, cat.Code, refText, err)
				}
				if err := vSess.Expect("layout", "clean"); err != nil {
					t.Fatalf("layout clean(dark=%v lang=%s ref=%v): %v", dark, cat.Code, refText, err)
				}
				liveHit, err := vSess.Locate(cat.SettingsAutoStartStatusLabel)
				if err != nil {
					t.Fatalf("Locate(autostart-status dark=%v lang=%s ref=%v): %v", dark, cat.Code, refText, err)
				}
				bottom := liveHit.Bounds.Y + liveHit.Bounds.Height
				if bottom > float32(theme.SettingsHeight) {
					t.Fatalf("autostart-status live region (dark=%v lang=%s ref=%v) bottom=%.1f > %d (bounds=%+v)",
						dark, cat.Code, refText, bottom, theme.SettingsHeight, liveHit.Bounds)
				}
			}
		}
	}
}

func TestHeadlessTrayStyleLabelsNeverTruncateAndErrorBannerFits(t *testing.T) {
	t.Parallel()

	for _, cat := range []*i18n.Catalog{i18n.EN, i18n.ZH} {
		for _, refText := range []bool{false, true} {
			for _, selectedStyle := range trayStyleChoices {
				cfg := config.Default()
				cfg.TrayStyle = selectedStyle
				s := New(cfg, Callbacks{
					OnToggleAutoStart: func(bool) error {
						return errors.New("access denied")
					},
				})
				s.SetCatalog(cat)
				s.handleAutoStartToggle(false)

				session := openHeadlessSettings(t, s, headless.Options{Strict: true, ReferenceText: refText})
				if err := session.CheckStrict(); err != nil {
					t.Fatalf("CheckStrict(lang=%s ref=%v style=%v): %v", cat.Code, refText, selectedStyle, err)
				}
				if err := session.Expect("layout", "clean"); err != nil {
					t.Fatalf("layout clean(lang=%s ref=%v style=%v): %v", cat.Code, refText, selectedStyle, err)
				}

				snap := session.Snapshot()
				// Every tray style card must render its complete unwrapped label with zero ellipsis truncation.
				for _, style := range trayStyleChoices {
					wantLabel := cat.TrayStyleLabel(style)
					foundFull := false
					for _, lbl := range snap.Labels {
						if lbl.Value == wantLabel {
							foundFull = true
							break
						}
					}
					if !foundFull {
						var drawn []string
						for _, lbl := range snap.Labels {
							if lbl.Value != "" {
								drawn = append(drawn, lbl.Value)
							}
						}
						t.Fatalf("lang=%s ref=%v selected=%v: tray style %q was truncated or missing in drawn labels: %q",
							cat.Code, refText, selectedStyle, wantLabel, drawn)
					}
				}

				// Verify General controls and active auto-start error banner fit within Y + H <= 740.
				maxY := float32(theme.SettingsHeight)
				liveHit, err := session.Locate(cat.SettingsAutoStartStatusLabel)
				if err != nil {
					t.Fatalf("Locate(autostart-status lang=%s ref=%v style=%v): %v", cat.Code, refText, selectedStyle, err)
				}
				if bottom := liveHit.Bounds.Y + liveHit.Bounds.Height; bottom > maxY {
					t.Fatalf("autostart error banner (lang=%s ref=%v style=%v) bottom=%.1f > %.1f",
						cat.Code, refText, selectedStyle, bottom, maxY)
				}
				for _, lbl := range snap.Labels {
					if lbl.Value == "" {
						continue
					}
					if bottom := lbl.Bounds.Y + lbl.Bounds.Height; bottom > maxY {
						t.Fatalf("drawn label %q (lang=%s ref=%v style=%v) bottom=%.1f > %.1f",
							lbl.Value, cat.Code, refText, selectedStyle, bottom, maxY)
					}
				}
			}
		}
	}
}

func TestHeadlessTrayNetPreviewReflectsNetUnit(t *testing.T) {
	t.Parallel()

	s := New(config.Default(), Callbacks{})
	session := openHeadlessSettings(t, s, headless.Options{Strict: true})

	netBytesIdx := len(trayStyleChoices) - 1
	bytesBmp := s.trayPreviews[netBytesIdx]
	bitsBmp := s.trayNetBitsPreview

	wantBitsID := settingsTrayPreviewBaseID + uint64(len(trayStyleChoices))
	if bitsBmp.Width != 32 || bitsBmp.Height != 32 || len(bitsBmp.Pix) != 32*32*4 || bitsBmp.ID != wantBitsID {
		t.Fatalf("trayNetBitsPreview = (size=%dx%d pix=%d id=0x%x), want 32x32 pix=4096 id=0x%x",
			bitsBmp.Width, bitsBmp.Height, len(bitsBmp.Pix), bitsBmp.ID, wantBitsID)
	}
	if bytesBmp.ID == bitsBmp.ID {
		t.Fatalf("StyleTextNet bytes and bits previews share identical ID 0x%x", bytesBmp.ID)
	}
	if bytes.Equal(bytesBmp.Pix, bitsBmp.Pix) {
		t.Fatal("StyleTextNet bytes and bits previews have identical pixels, want distinct unit labels")
	}

	hasBitmapID := func(id uint64) bool {
		for _, lbl := range session.Snapshot().Labels {
			if lbl.BitmapID == id {
				return true
			}
		}
		return false
	}

	// Default NetUnitBytes paints the byte-rate bitmap ID and not the bit-rate ID.
	if !hasBitmapID(bytesBmp.ID) || hasBitmapID(bitsBmp.ID) {
		t.Fatalf("NetUnitBytes painted (bytes=%v bits=%v), want (true, false)",
			hasBitmapID(bytesBmp.ID), hasBitmapID(bitsBmp.ID))
	}

	// Switch to NetUnitBits via the UI control -> paints the bit-rate bitmap ID.
	if err := session.ClickLabel(i18n.EN.NetUnitBits); err != nil {
		t.Fatalf("ClickLabel(bps): %v", err)
	}
	if !hasBitmapID(bitsBmp.ID) || hasBitmapID(bytesBmp.ID) {
		t.Fatalf("NetUnitBits painted (bytes=%v bits=%v), want (false, true)",
			hasBitmapID(bytesBmp.ID), hasBitmapID(bitsBmp.ID))
	}

	// Switch back to NetUnitBytes -> restores byte-rate bitmap ID.
	if err := session.ClickLabel(i18n.EN.NetUnitBytes); err != nil {
		t.Fatalf("ClickLabel(B/s): %v", err)
	}
	if !hasBitmapID(bytesBmp.ID) || hasBitmapID(bitsBmp.ID) {
		t.Fatalf("restored NetUnitBytes painted (bytes=%v bits=%v), want (true, false)",
			hasBitmapID(bytesBmp.ID), hasBitmapID(bitsBmp.ID))
	}
}

func TestHeadlessSampleIntervalKeyboardAndCustomSingleRow(t *testing.T) {
	t.Parallel()

	// 1. Keyboard roving Tab + Left/Right arrow navigation on Sampling Interval segmented control,
	// plus external SetConfig reset without jumping back.
	var changes []config.Config
	s := New(config.Default(), Callbacks{
		OnChange: func(cfg config.Config) {
			changes = append(changes, cfg)
		},
	})
	session := openHeadlessSettings(t, s, headless.Options{Strict: true})

	selectedHit, err := session.Locate("1s")
	if err != nil {
		t.Fatalf("Locate(1s): %v", err)
	}
	reachedSelected := false
	for range 20 {
		if err := session.Keys("tab"); err != nil {
			t.Fatalf("Keys(tab) to Sampling Interval failed: %v", err)
		}
		if session.Snapshot().Focused == selectedHit.ID {
			reachedSelected = true
			break
		}
		if first, ok := session.AccessByRole(gfx.RoleRadio, "500ms"); ok && first.Focused {
			t.Fatal("initial Tab into Sampling Interval landed on 500ms instead of selected 1s")
		}
	}
	if !reachedSelected {
		t.Fatal("Tab traversal never reached selected Sampling Interval segment 1s")
	}
	if len(changes) != 0 {
		t.Fatalf("Tabbing onto Sampling Interval emitted %d spurious OnChange calls, want 0", len(changes))
	}

	// Arrow Right: 1s -> 2s -> 5s.
	arrowSteps := []struct {
		key     string
		wantMS  int
		caption string
	}{
		{key: "right", wantMS: 2000, caption: "2s (0.5 Hz)"},
		{key: "right", wantMS: 5000, caption: "5s (0.2 Hz)"},
		{key: "left", wantMS: 2000, caption: "2s (0.5 Hz)"},
		{key: "left", wantMS: 1000, caption: "1s (1 Hz)"},
		{key: "left", wantMS: 500, caption: "500ms (2 Hz)"},
	}
	for i, step := range arrowSteps {
		if err := session.Keys(step.key); err != nil {
			t.Fatalf("step %d Keys(%s) failed: %v", i, step.key, err)
		}
		if got := s.Config().SampleIntervalMS; got != step.wantMS {
			t.Fatalf("step %d (%s): SampleIntervalMS = %d, want %d", i, step.key, got, step.wantMS)
		}
		if len(changes) != i+1 || changes[i].SampleIntervalMS != step.wantMS {
			t.Fatalf("step %d (%s): OnChange count=%d last=%+v, want %d with %d", i, step.key, len(changes), changes, i+1, step.wantMS)
		}
		if err := session.Expect("text", step.caption); err != nil {
			t.Fatalf("step %d (%s): missing caption %q: %v", i, step.key, step.caption, err)
		}
	}

	// External SetConfig while focused resets sampleIntervalFocusIdx cleanly without jumping back.
	ext := s.Config()
	ext.SampleIntervalMS = 2000
	s.SetConfig(ext)
	if s.sampleIntervalFocusIdx != -1 {
		t.Fatalf("SetConfig did not reset sampleIntervalFocusIdx: got %d, want -1", s.sampleIntervalFocusIdx)
	}
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame() after external SetConfig failed: %v", err)
	}
	if s.Config().SampleIntervalMS != 2000 || len(changes) != len(arrowSteps) {
		t.Fatalf("external SetConfig jumped back: SampleIntervalMS=%d changes=%d, want (2000, %d)",
			s.Config().SampleIntervalMS, len(changes), len(arrowSteps))
	}
	if err := session.Expect("text", "2s (0.5 Hz)"); err != nil {
		t.Fatalf("expected updated caption after external SetConfig: %v", err)
	}

	// 2. Custom sampling interval (750ms) fits cleanly on the single-row Sampling card
	// with zero overlap or truncation in EN & ZH under both ReferenceText: false and true.
	for _, tc := range []struct {
		cat         *i18n.Catalog
		wantCaption string
	}{
		{cat: i18n.EN, wantCaption: "Custom (750ms)"},
		{cat: i18n.ZH, wantCaption: "自定义 (750ms)"},
	} {
		for _, refText := range []bool{false, true} {
			cfg := config.Default()
			cfg.SampleIntervalMS = 750
			cs := New(cfg, Callbacks{})
			cs.SetCatalog(tc.cat)
			cs.SetAutoStartSupported(false)

			cSess := openHeadlessSettings(t, cs, headless.Options{Strict: true, ReferenceText: refText})
			if err := cSess.CheckStrict(); err != nil {
				t.Fatalf("CheckStrict(lang=%s ref=%v): %v", tc.cat.Code, refText, err)
			}
			if err := cSess.Expect("layout", "clean"); err != nil {
				t.Fatalf("layout clean(lang=%s ref=%v): %v", tc.cat.Code, refText, err)
			}

			seg500Hit, err := cSess.Locate("500ms")
			if err != nil {
				t.Fatalf("Locate(500ms lang=%s ref=%v): %v", tc.cat.Code, refText, err)
			}

			snap := cSess.Snapshot()
			var titleBounds, captionBounds gfx.Rect
			foundTitle, foundCaption := false, false
			for _, lbl := range snap.Labels {
				switch lbl.Value {
				case tc.cat.SettingsSectionSampling:
					titleBounds = lbl.Bounds
					foundTitle = true
				case tc.wantCaption:
					captionBounds = lbl.Bounds
					foundCaption = true
				}
			}
			if !foundTitle {
				t.Fatalf("lang=%s ref=%v: Sampling title %q truncated or missing", tc.cat.Code, refText, tc.cat.SettingsSectionSampling)
			}
			if !foundCaption {
				t.Fatalf("lang=%s ref=%v: custom sampling caption %q truncated or missing", tc.cat.Code, refText, tc.wantCaption)
			}
			if titleBounds.X+titleBounds.Width > seg500Hit.Bounds.X {
				t.Fatalf("lang=%s ref=%v: Sampling title right=%.1f overlaps 500ms segment X=%.1f",
					tc.cat.Code, refText, titleBounds.X+titleBounds.Width, seg500Hit.Bounds.X)
			}
			if captionBounds.X+captionBounds.Width > seg500Hit.Bounds.X {
				t.Fatalf("lang=%s ref=%v: custom caption right=%.1f overlaps 500ms segment X=%.1f",
					tc.cat.Code, refText, captionBounds.X+captionBounds.Width, seg500Hit.Bounds.X)
			}
			// Title and caption must stack inside the same single-row card alongside the segmented control.
			if titleBounds.Y >= captionBounds.Y {
				t.Fatalf("lang=%s ref=%v: Sampling title Y=%.1f not above caption Y=%.1f",
					tc.cat.Code, refText, titleBounds.Y, captionBounds.Y)
			}
			if captionBounds.Y+captionBounds.Height < seg500Hit.Bounds.Y || titleBounds.Y > seg500Hit.Bounds.Y+seg500Hit.Bounds.Height {
				t.Fatalf("lang=%s ref=%v: Sampling text (Y=%.1f..%.1f) not aligned on same row as segmented control (Y=%.1f..%.1f)",
					tc.cat.Code, refText, titleBounds.Y, captionBounds.Y+captionBounds.Height, seg500Hit.Bounds.Y, seg500Hit.Bounds.Y+seg500Hit.Bounds.Height)
			}
		}
	}
}

func TestHeadlessNetUnitAndWidgetLayoutKeyboardAndDisabledFocus(t *testing.T) {
	t.Parallel()

	t.Run("arrow navigation and external SetConfig reset", func(t *testing.T) {
		t.Parallel()

		var changes []config.Config
		s := New(config.Default(), Callbacks{
			OnChange: func(cfg config.Config) {
				changes = append(changes, cfg)
			},
		})
		s.SetWidgetPositionForCorner(config.WidgetPosition{X: 1656, Y: 878, HasPosition: true}, model.WidgetCornerBottomRight)
		session := openHeadlessSettings(t, s, headless.Options{Strict: true})

		// Tab to NetUnit segmented control -> lands on selected "B/s".
		bytesHit, err := session.Locate(i18n.EN.NetUnitBytes)
		if err != nil {
			t.Fatalf("Locate(B/s): %v", err)
		}
		reachedNetUnit := false
		for range 30 {
			if err := session.Keys("tab"); err != nil {
				t.Fatalf("Keys(tab) to NetUnit failed: %v", err)
			}
			if session.Snapshot().Focused == bytesHit.ID {
				reachedNetUnit = true
				break
			}
		}
		if !reachedNetUnit {
			t.Fatal("Tab traversal never reached selected NetUnit segment B/s")
		}
		if len(changes) != 0 {
			t.Fatalf("Tabbing onto NetUnit emitted %d spurious OnChange calls, want 0", len(changes))
		}

		// Right: B/s -> bps, Left: bps -> B/s, Right: B/s -> bps.
		if err := session.Keys("right"); err != nil {
			t.Fatalf("NetUnit Keys(right)(1): %v", err)
		}
		if s.Config().NetUnit != model.NetUnitBits || len(changes) != 1 || changes[0].NetUnit != model.NetUnitBits {
			t.Fatalf("after NetUnit Right(1): NetUnit=%v changes=%d, want (NetUnitBits, 1)", s.Config().NetUnit, len(changes))
		}
		if err := session.Keys("left"); err != nil {
			t.Fatalf("NetUnit Keys(left): %v", err)
		}
		if s.Config().NetUnit != model.NetUnitBytes || len(changes) != 2 || changes[1].NetUnit != model.NetUnitBytes {
			t.Fatalf("after NetUnit Left: NetUnit=%v changes=%d, want (NetUnitBytes, 2)", s.Config().NetUnit, len(changes))
		}
		if err := session.Keys("right"); err != nil {
			t.Fatalf("NetUnit Keys(right)(2): %v", err)
		}
		if s.Config().NetUnit != model.NetUnitBits || len(changes) != 3 || changes[2].NetUnit != model.NetUnitBits {
			t.Fatalf("after NetUnit Right(2): NetUnit=%v changes=%d, want (NetUnitBits, 3)", s.Config().NetUnit, len(changes))
		}

		// External SetConfig while focused resets netUnitFocusIdx without jumping back.
		ext := s.Config()
		ext.NetUnit = model.NetUnitBytes
		s.SetConfig(ext)
		if s.netUnitFocusIdx != -1 {
			t.Fatalf("SetConfig did not reset netUnitFocusIdx: got %d, want -1", s.netUnitFocusIdx)
		}
		if err := session.Frame(); err != nil {
			t.Fatalf("Frame() after NetUnit SetConfig: %v", err)
		}
		if s.Config().NetUnit != model.NetUnitBytes || len(changes) != 3 {
			t.Fatalf("external NetUnit SetConfig jumped back: NetUnit=%v changes=%d, want (NetUnitBytes, 3)", s.Config().NetUnit, len(changes))
		}

		// Re-apply corner preset so we verify keyboard WidgetLayout change clears it.
		s.SetWidgetPositionForCorner(config.WidgetPosition{X: 1656, Y: 878, HasPosition: true}, model.WidgetCornerBottomRight)
		if err := session.Frame(); err != nil {
			t.Fatalf("Frame() after SetWidgetPositionForCorner: %v", err)
		}

		// Tab to WidgetLayout segmented control -> lands on selected "Compact Card".
		cardHit, err := session.Locate(i18n.EN.WidgetLayoutCardLabel)
		if err != nil {
			t.Fatalf("Locate(Compact Card): %v", err)
		}
		reachedLayout := false
		for range 30 {
			if err := session.Keys("tab"); err != nil {
				t.Fatalf("Keys(tab) to WidgetLayout failed: %v", err)
			}
			if session.Snapshot().Focused == cardHit.ID {
				reachedLayout = true
				break
			}
		}
		if !reachedLayout {
			t.Fatal("Tab traversal never reached selected WidgetLayout segment Compact Card")
		}
		if len(changes) != 3 {
			t.Fatalf("Tabbing onto WidgetLayout emitted spurious changes: got %d, want 3", len(changes))
		}

		// Right: Compact Card -> Slim Bar (also clears saved corner preset to Custom).
		if err := session.Keys("right"); err != nil {
			t.Fatalf("WidgetLayout Keys(right): %v", err)
		}
		if s.Config().WidgetLayout != model.WidgetLayoutBar || len(changes) != 4 || changes[3].WidgetLayout != model.WidgetLayoutBar {
			t.Fatalf("after WidgetLayout Right: layout=%v changes=%d, want (WidgetLayoutBar, 4)", s.Config().WidgetLayout, len(changes))
		}
		if err := session.Frame(); err != nil {
			t.Fatalf("Frame() after keyboard WidgetLayout switch: %v", err)
		}
		if err := session.Expect("text", i18n.EN.WidgetPositionCustom); err != nil {
			t.Fatalf("expected Custom placeholder after keyboard WidgetLayout switch: %v", err)
		}

		// Left: Slim Bar -> Compact Card.
		if err := session.Keys("left"); err != nil {
			t.Fatalf("WidgetLayout Keys(left): %v", err)
		}
		if s.Config().WidgetLayout != model.WidgetLayoutCard || len(changes) != 5 || changes[4].WidgetLayout != model.WidgetLayoutCard {
			t.Fatalf("after WidgetLayout Left: layout=%v changes=%d, want (WidgetLayoutCard, 5)", s.Config().WidgetLayout, len(changes))
		}

		// External SetConfig while focused resets widgetLayoutFocusIdx without jumping back.
		extLayout := s.Config()
		extLayout.WidgetLayout = model.WidgetLayoutBar
		s.SetConfig(extLayout)
		if s.widgetLayoutFocusIdx != -1 {
			t.Fatalf("SetConfig did not reset widgetLayoutFocusIdx: got %d, want -1", s.widgetLayoutFocusIdx)
		}
		if err := session.Frame(); err != nil {
			t.Fatalf("Frame() after WidgetLayout SetConfig: %v", err)
		}
		if s.Config().WidgetLayout != model.WidgetLayoutBar || len(changes) != 5 {
			t.Fatalf("external WidgetLayout SetConfig jumped back: layout=%v changes=%d, want (WidgetLayoutBar, 5)", s.Config().WidgetLayout, len(changes))
		}
	})

	t.Run("initial roving tab lands on non-first selected segment", func(t *testing.T) {
		t.Parallel()

		initial := config.Default()
		initial.NetUnit = model.NetUnitBits
		initial.WidgetLayout = model.WidgetLayoutBar
		var changes []config.Config
		s := New(initial, Callbacks{
			OnChange: func(cfg config.Config) {
				changes = append(changes, cfg)
			},
		})
		session := openHeadlessSettings(t, s, headless.Options{Strict: true})

		bitsHit, err := session.Locate(i18n.EN.NetUnitBits)
		if err != nil {
			t.Fatalf("Locate(bps): %v", err)
		}
		barHit, err := session.Locate(i18n.EN.WidgetLayoutBarLabel)
		if err != nil {
			t.Fatalf("Locate(Slim Bar): %v", err)
		}

		landedBits := false
		landedBar := false
		for range 40 {
			if err := session.Keys("tab"); err != nil {
				t.Fatalf("Keys(tab): %v", err)
			}
			focused := session.Snapshot().Focused
			if bytesNode, ok := session.AccessByRole(gfx.RoleRadio, i18n.EN.NetUnitBytes); ok && bytesNode.Focused {
				t.Fatal("initial Tab into NetUnit landed on B/s instead of selected bps")
			}
			if cardNode, ok := session.AccessByRole(gfx.RoleRadio, i18n.EN.WidgetLayoutCardLabel); ok && cardNode.Focused {
				t.Fatal("initial Tab into WidgetLayout landed on Compact Card instead of selected Slim Bar")
			}
			if focused == bitsHit.ID {
				landedBits = true
			}
			if focused == barHit.ID {
				landedBar = true
				break
			}
		}
		if !landedBits || !landedBar {
			t.Fatalf("roving Tab reached (bps=%v, Slim Bar=%v), want both true", landedBits, landedBar)
		}
		if len(changes) != 0 {
			t.Fatalf("roving Tab emitted %d spurious OnChange calls, want 0", len(changes))
		}
	})

	t.Run("disabled widget layout ignores clicks and keyboard focus", func(t *testing.T) {
		t.Parallel()

		initial := config.Default()
		initial.WidgetVisible = false
		initial.WidgetLayout = model.WidgetLayoutCard
		var changes []config.Config
		s := New(initial, Callbacks{
			OnChange: func(cfg config.Config) {
				changes = append(changes, cfg)
			},
		})
		session := openHeadlessSettings(t, s, headless.Options{Strict: true})

		for _, label := range []string{i18n.EN.WidgetLayoutCardLabel, i18n.EN.WidgetLayoutBarLabel} {
			if err := session.Expect("state", label, "disabled"); err != nil {
				t.Fatalf("expected %q disabled while WidgetVisible=false: %v", label, err)
			}
			node, ok := session.AccessByRole(gfx.RoleRadio, label)
			if !ok {
				t.Fatalf("missing RoleRadio access node for %q", label)
			}
			if !node.Disabled || node.Focusable {
				t.Fatalf("disabled %q access node = (Disabled:%v Focusable:%v), want (true, false)", label, node.Disabled, node.Focusable)
			}
		}

		cardHit, err := session.LocateNode(i18n.EN.WidgetLayoutCardLabel)
		if err != nil {
			t.Fatalf("LocateNode(Compact Card): %v", err)
		}
		barHit, err := session.LocateNode(i18n.EN.WidgetLayoutBarLabel)
		if err != nil {
			t.Fatalf("LocateNode(Slim Bar): %v", err)
		}

		// Click disabled Slim Bar -> ignored.
		clickNodeCenter(t, session, i18n.EN.WidgetLayoutBarLabel)
		if s.Config().WidgetLayout != model.WidgetLayoutCard || len(changes) != 0 {
			t.Fatalf("clicking disabled Slim Bar mutated state: layout=%v changes=%d", s.Config().WidgetLayout, len(changes))
		}

		// Tab across the entire window -> neither Compact Card nor Slim Bar ever receives focus.
		for range 40 {
			if err := session.Keys("tab"); err != nil {
				t.Fatalf("Keys(tab) while WidgetVisible=false: %v", err)
			}
			focused := session.Snapshot().Focused
			if focused == cardHit.ID || focused == barHit.ID {
				t.Fatalf("disabled WidgetLayout segment received keyboard focus (%v)", focused)
			}
		}
		if s.Config().WidgetLayout != model.WidgetLayoutCard || len(changes) != 0 {
			t.Fatalf("Tab traversal while WidgetVisible=false mutated WidgetLayout: layout=%v changes=%d", s.Config().WidgetLayout, len(changes))
		}

		// Re-enable Show Desktop Widget -> WidgetLayout becomes enabled and responds to arrow keys.
		if err := session.ClickLabel(i18n.EN.SettingsShowWidget); err != nil {
			t.Fatalf("ClickLabel(Show Desktop Widget): %v", err)
		}
		if !s.Config().WidgetVisible || len(changes) != 1 {
			t.Fatalf("Show Desktop Widget did not re-enable: visible=%v changes=%d", s.Config().WidgetVisible, len(changes))
		}
		cardHit, err = session.Locate(i18n.EN.WidgetLayoutCardLabel)
		if err != nil {
			t.Fatalf("Locate(Compact Card) after re-enable: %v", err)
		}
		focusedCard := false
		for range 40 {
			if err := session.Keys("tab"); err != nil {
				t.Fatalf("Keys(tab) after re-enable: %v", err)
			}
			if session.Snapshot().Focused == cardHit.ID {
				focusedCard = true
				break
			}
		}
		if !focusedCard {
			t.Fatal("WidgetLayout Compact Card not reachable by Tab after re-enabling WidgetVisible")
		}
		if err := session.Keys("right"); err != nil {
			t.Fatalf("Keys(right) on re-enabled WidgetLayout: %v", err)
		}
		if s.Config().WidgetLayout != model.WidgetLayoutBar || len(changes) != 2 {
			t.Fatalf("after Right on re-enabled WidgetLayout: layout=%v changes=%d, want (WidgetLayoutBar, 2)", s.Config().WidgetLayout, len(changes))
		}
	})
}

func TestHeadlessSegmentedChoiceDragCancelCommitsOnlyOnRelease(t *testing.T) {
	t.Parallel()

	var changes []config.Config
	s := New(config.Default(), Callbacks{
		OnChange: func(cfg config.Config) {
			changes = append(changes, cfg)
		},
	})
	session := openHeadlessSettings(t, s, headless.Options{Strict: true})

	// 1. Focus NetUnit "B/s", press down on "bps", drag pointer outside, and release -> must NOT commit.
	bytesHit, err := session.Locate(i18n.EN.NetUnitBytes)
	if err != nil {
		t.Fatalf("Locate(B/s): %v", err)
	}
	bitsHit, err := session.Locate(i18n.EN.NetUnitBits)
	if err != nil {
		t.Fatalf("Locate(bps): %v", err)
	}
	focusedBytes := false
	for range 30 {
		if err := session.Keys("tab"); err != nil {
			t.Fatalf("Keys(tab) to B/s: %v", err)
		}
		if session.Snapshot().Focused == bytesHit.ID {
			focusedBytes = true
			break
		}
	}
	if !focusedBytes {
		t.Fatal("could not focus NetUnit B/s via Tab")
	}

	bitsCX := bitsHit.Bounds.X + bitsHit.Bounds.Width/2
	bitsCY := bitsHit.Bounds.Y + bitsHit.Bounds.Height/2
	if err := session.Press(bitsCX, bitsCY); err != nil {
		t.Fatalf("Press(bps): %v", err)
	}
	if s.Config().NetUnit != model.NetUnitBytes || len(changes) != 0 {
		t.Fatalf("mouse-down on bps committed prematurely: NetUnit=%v changes=%d", s.Config().NetUnit, len(changes))
	}
	if err := session.Move(4, 4); err != nil {
		t.Fatalf("Move(4, 4): %v", err)
	}
	if err := session.Release(4, 4); err != nil {
		t.Fatalf("Release(4, 4): %v", err)
	}
	if s.Config().NetUnit != model.NetUnitBytes || len(changes) != 0 {
		t.Fatalf("drag-cancelled click on bps mutated config: NetUnit=%v changes=%d", s.Config().NetUnit, len(changes))
	}

	// Normal click on "bps" commits cleanly on release, and keyboard Left/Right still switches cleanly.
	if err := session.ClickLabel(i18n.EN.NetUnitBits); err != nil {
		t.Fatalf("ClickLabel(bps): %v", err)
	}
	if s.Config().NetUnit != model.NetUnitBits || len(changes) != 1 {
		t.Fatalf("normal click on bps: NetUnit=%v changes=%d, want (NetUnitBits, 1)", s.Config().NetUnit, len(changes))
	}
	if err := session.Keys("left"); err != nil {
		t.Fatalf("NetUnit Keys(left): %v", err)
	}
	if s.Config().NetUnit != model.NetUnitBytes || len(changes) != 2 {
		t.Fatalf("NetUnit Left after click: NetUnit=%v changes=%d, want (NetUnitBytes, 2)", s.Config().NetUnit, len(changes))
	}
	if err := session.Keys("right"); err != nil {
		t.Fatalf("NetUnit Keys(right): %v", err)
	}
	if s.Config().NetUnit != model.NetUnitBits || len(changes) != 3 {
		t.Fatalf("NetUnit Right: NetUnit=%v changes=%d, want (NetUnitBits, 3)", s.Config().NetUnit, len(changes))
	}

	// 2. Focus WidgetLayout "Compact Card", press down on "Slim Bar", drag outside, and release -> must NOT commit.
	cardHit, err := session.Locate(i18n.EN.WidgetLayoutCardLabel)
	if err != nil {
		t.Fatalf("Locate(Compact Card): %v", err)
	}
	barHit, err := session.Locate(i18n.EN.WidgetLayoutBarLabel)
	if err != nil {
		t.Fatalf("Locate(Slim Bar): %v", err)
	}
	focusedCard := false
	for range 30 {
		if err := session.Keys("tab"); err != nil {
			t.Fatalf("Keys(tab) to Compact Card: %v", err)
		}
		if session.Snapshot().Focused == cardHit.ID {
			focusedCard = true
			break
		}
	}
	if !focusedCard {
		t.Fatal("could not focus WidgetLayout Compact Card via Tab")
	}

	barCX := barHit.Bounds.X + barHit.Bounds.Width/2
	barCY := barHit.Bounds.Y + barHit.Bounds.Height/2
	if err := session.Press(barCX, barCY); err != nil {
		t.Fatalf("Press(Slim Bar): %v", err)
	}
	if s.Config().WidgetLayout != model.WidgetLayoutCard || len(changes) != 3 {
		t.Fatalf("mouse-down on Slim Bar committed prematurely: layout=%v changes=%d", s.Config().WidgetLayout, len(changes))
	}
	if err := session.Move(4, 4); err != nil {
		t.Fatalf("Move(4, 4): %v", err)
	}
	if err := session.Release(4, 4); err != nil {
		t.Fatalf("Release(4, 4): %v", err)
	}
	if s.Config().WidgetLayout != model.WidgetLayoutCard || len(changes) != 3 {
		t.Fatalf("drag-cancelled click on Slim Bar mutated config: layout=%v changes=%d", s.Config().WidgetLayout, len(changes))
	}

	// Normal click on "Slim Bar" and keyboard Left/Right arrows still commit cleanly.
	if err := session.ClickLabel(i18n.EN.WidgetLayoutBarLabel); err != nil {
		t.Fatalf("ClickLabel(Slim Bar): %v", err)
	}
	if s.Config().WidgetLayout != model.WidgetLayoutBar || len(changes) != 4 {
		t.Fatalf("normal click on Slim Bar: layout=%v changes=%d, want (WidgetLayoutBar, 4)", s.Config().WidgetLayout, len(changes))
	}
	if err := session.Keys("left"); err != nil {
		t.Fatalf("WidgetLayout Keys(left): %v", err)
	}
	if s.Config().WidgetLayout != model.WidgetLayoutCard || len(changes) != 5 {
		t.Fatalf("WidgetLayout Left after click: layout=%v changes=%d, want (WidgetLayoutCard, 5)", s.Config().WidgetLayout, len(changes))
	}
	if err := session.Keys("right"); err != nil {
		t.Fatalf("WidgetLayout Keys(right): %v", err)
	}
	if s.Config().WidgetLayout != model.WidgetLayoutBar || len(changes) != 6 {
		t.Fatalf("WidgetLayout Right: layout=%v changes=%d, want (WidgetLayoutBar, 6)", s.Config().WidgetLayout, len(changes))
	}
}
