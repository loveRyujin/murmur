package tray_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"murmur/internal/collector"
	"murmur/internal/i18n"
	"murmur/internal/model"
	"murmur/internal/tray"
)

type fakeStatusItemSink struct {
	setIconCalls     int
	setTooltipCalls  int
	refreshMenuCalls int
	removeCalls      int

	lastIconSize  int
	lastIconLen   int
	lastIconCopy  []byte
	capturePixels bool
	lastTooltip   string
	setIconErr    error
}

var _ tray.StatusItemSink = (*fakeStatusItemSink)(nil)

func (f *fakeStatusItemSink) SetIcon(icon app.StatusIcon) error {
	f.setIconCalls++
	f.lastIconSize = icon.Size
	f.lastIconLen = len(icon.RGBA)
	if f.capturePixels {
		f.lastIconCopy = append(f.lastIconCopy[:0], icon.RGBA...)
	}
	return f.setIconErr
}

func (f *fakeStatusItemSink) SetTooltip(tooltip string) {
	f.setTooltipCalls++
	f.lastTooltip = tooltip
}

func (f *fakeStatusItemSink) RefreshMenu() {
	f.refreshMenuCalls++
}

func (f *fakeStatusItemSink) Remove() {
	f.removeCalls++
}

func sampleSnapshot(cpu, mem float32, up, down float64) collector.Snapshot {
	return collector.Snapshot{
		CPU:    collector.CPUMetrics{TotalPercent: cpu},
		Memory: collector.MemoryMetrics{UsedPercent: mem},
		Network: collector.NetworkMetrics{
			UploadBytesPerSec:   up,
			DownloadBytesPerSec: down,
		},
	}
}

func TestController_StatusItemConfig(t *testing.T) {
	t.Parallel()

	snap := sampleSnapshot(42, 68, 420*tray.BytesPerKB, 2.4*tray.BytesPerMB)
	wantTooltip := "Murmur — CPU 42% · MEM 68% · ↑420K ↓2.4M"

	tests := []struct {
		name         string
		ctorStyle    model.TrayStyle
		initialStyle model.TrayStyle
		wantStyle    model.TrayStyle
	}{
		{
			name:         "explicit bars style",
			ctorStyle:    model.StyleRing,
			initialStyle: model.StyleBars,
			wantStyle:    model.StyleBars,
		},
		{
			name:         "explicit ring style",
			ctorStyle:    model.StyleBars,
			initialStyle: model.StyleRing,
			wantStyle:    model.StyleRing,
		},
		{
			name:         "explicit text load style",
			ctorStyle:    model.StyleBars,
			initialStyle: model.StyleTextLoad,
			wantStyle:    model.StyleTextLoad,
		},
		{
			name:         "explicit text net style",
			ctorStyle:    model.StyleBars,
			initialStyle: model.StyleTextNet,
			wantStyle:    model.StyleTextNet,
		},
		{
			name:         "invalid initialStyle falls back to valid controller style",
			ctorStyle:    model.StyleRing,
			initialStyle: model.TrayStyle(99),
			wantStyle:    model.StyleRing,
		},
		{
			name:         "invalid ctor and initial style default to bars",
			ctorStyle:    model.TrayStyle(0),
			initialStyle: model.TrayStyle(0),
			wantStyle:    model.StyleBars,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := tray.NewController(nil, tt.ctorStyle, false, tray.Callbacks{})
			cfg := ctrl.StatusItemConfig(tt.initialStyle, snap)

			if ctrl.Style() != tt.wantStyle {
				t.Fatalf("ctrl.Style() = %v, want %v", ctrl.Style(), tt.wantStyle)
			}
			if cfg.Icon.Size != tray.IconSize {
				t.Fatalf("cfg.Icon.Size = %d, want %d", cfg.Icon.Size, tray.IconSize)
			}
			if len(cfg.Icon.RGBA) != tray.IconSize*tray.IconSize*4 {
				t.Fatalf("len(cfg.Icon.RGBA) = %d, want %d", len(cfg.Icon.RGBA), tray.IconSize*tray.IconSize*4)
			}
			if cfg.Icon.Template {
				t.Fatal("cfg.Icon.Template = true, want false for colored status icons")
			}
			if cfg.Tooltip != wantTooltip {
				t.Fatalf("cfg.Tooltip = %q, want %q", cfg.Tooltip, wantTooltip)
			}
			if ctrl.Tooltip() != wantTooltip {
				t.Fatalf("ctrl.Tooltip() = %q, want %q", ctrl.Tooltip(), wantTooltip)
			}
			if cfg.OnClick == nil {
				t.Fatal("cfg.OnClick is nil, want handler")
			}
			if cfg.Menu == nil {
				t.Fatal("cfg.Menu is nil, want dynamic menu builder")
			}

			// Verify Icon.RGBA matches a reference Painter render for wantStyle.
			ref := tray.NewPainter()
			wantRGBA, _, err := ref.RenderStraightRGBA(tt.wantStyle, snap)
			if err != nil {
				t.Fatalf("reference RenderStraightRGBA error: %v", err)
			}
			if !bytes.Equal(cfg.Icon.RGBA, wantRGBA) {
				t.Fatalf("cfg.Icon.RGBA does not match Painter.RenderStraightRGBA(%v)", tt.wantStyle)
			}

			// Verify cfg.Icon.RGBA does not alias the controller's Painter buffer
			// across subsequent updates.
			initialCopy := bytes.Clone(cfg.Icon.RGBA)
			updated, err := ctrl.Update(sampleSnapshot(95, 95, 50*tray.BytesPerMB, 100*tray.BytesPerMB))
			if err != nil || !updated {
				t.Fatalf("Update after StatusItemConfig = (%v, %v), want (true, nil)", updated, err)
			}
			if !bytes.Equal(cfg.Icon.RGBA, initialCopy) {
				t.Fatal("cfg.Icon.RGBA was mutated by subsequent Update; expected independent copy")
			}
		})
	}
}

func TestController_OnClickPanelDismissedGuard(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		click          app.StatusClick
		closed         bool
		nilCallback    bool
		wantToggleCall int
	}{
		{
			name:           "primary click invokes OnTogglePanel",
			click:          app.StatusClick{Button: gfx.PointerButtonPrimary, PanelDismissed: false},
			wantToggleCall: 1,
		},
		{
			name:           "PanelDismissed true suppresses immediate reopen",
			click:          app.StatusClick{Button: gfx.PointerButtonPrimary, PanelDismissed: true},
			wantToggleCall: 0,
		},
		{
			name:           "click after Close is ignored",
			click:          app.StatusClick{Button: gfx.PointerButtonPrimary, PanelDismissed: false},
			closed:         true,
			wantToggleCall: 0,
		},
		{
			name:           "nil OnTogglePanel callback does not panic",
			click:          app.StatusClick{Button: gfx.PointerButtonPrimary, PanelDismissed: false},
			nilCallback:    true,
			wantToggleCall: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var toggleCalls int
			var gotAnchor app.StatusAnchor
			var cb tray.Callbacks
			if !tt.nilCallback {
				cb.OnTogglePanel = func(anchor app.StatusAnchor) {
					toggleCalls++
					gotAnchor = anchor
				}
			}

			ctrl := tray.NewController(nil, model.StyleBars, false, cb)
			cfg := ctrl.StatusItemConfig(model.StyleBars, sampleSnapshot(10, 20, 0, 0))
			if tt.closed {
				ctrl.Close()
			}

			cfg.OnClick(tt.click)

			if toggleCalls != tt.wantToggleCall {
				t.Fatalf("OnTogglePanel calls = %d, want %d", toggleCalls, tt.wantToggleCall)
			}
			if toggleCalls > 0 && gotAnchor != tt.click.Anchor {
				t.Fatalf("OnTogglePanel received anchor %+v, want %+v", gotAnchor, tt.click.Anchor)
			}
		})
	}
}

func TestController_UpdateDirtyShortCircuitAndErrorRecovery(t *testing.T) {
	t.Parallel()

	snapA := sampleSnapshot(42, 68, 0, 0)
	snapASameQuant := sampleSnapshot(42.1, 68.2, 0, 0)
	snapB := sampleSnapshot(88, 72, 1.5*tray.BytesPerMB, 12*tray.BytesPerMB)

	t.Run("unchanged snapshot skips SetIcon and SetTooltip", func(t *testing.T) {
		t.Parallel()

		sink := &fakeStatusItemSink{capturePixels: true}
		ctrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{})
		_ = ctrl.StatusItemConfig(model.StyleBars, snapA)
		ctrl.Attach(sink)

		// Matching initial snapshot immediately hits cache.
		updated, err := ctrl.Update(snapA)
		if err != nil || updated {
			t.Fatalf("Update(snapA) = (%v, %v), want (false, nil)", updated, err)
		}
		if sink.setIconCalls != 0 || sink.setTooltipCalls != 0 {
			t.Fatalf("unchanged tick invoked sink: icon=%d tooltip=%d, want 0/0",
				sink.setIconCalls, sink.setTooltipCalls)
		}

		// Sub-percent jitter with identical quantized frame also skips IPC.
		updated, err = ctrl.Update(snapASameQuant)
		if err != nil || updated {
			t.Fatalf("Update(snapASameQuant) = (%v, %v), want (false, nil)", updated, err)
		}
		if sink.setIconCalls != 0 || sink.setTooltipCalls != 0 {
			t.Fatalf("jitter tick invoked sink: icon=%d tooltip=%d, want 0/0",
				sink.setIconCalls, sink.setTooltipCalls)
		}

		// Visual change pushes SetIcon and updated Tooltip.
		updated, err = ctrl.Update(snapB)
		if err != nil || !updated {
			t.Fatalf("Update(snapB) = (%v, %v), want (true, nil)", updated, err)
		}
		if sink.setIconCalls != 1 || sink.setTooltipCalls != 1 {
			t.Fatalf("dirty tick sink calls: icon=%d tooltip=%d, want 1/1",
				sink.setIconCalls, sink.setTooltipCalls)
		}
		if sink.lastIconSize != tray.IconSize || sink.lastIconLen != tray.IconSize*tray.IconSize*4 {
			t.Fatalf("SetIcon received size=%d len=%d, want %d/%d",
				sink.lastIconSize, sink.lastIconLen, tray.IconSize, tray.IconSize*tray.IconSize*4)
		}
		wantTipB := "Murmur — CPU 88% · MEM 72% · ↑1.5M ↓12M"
		if sink.lastTooltip != wantTipB {
			t.Fatalf("SetTooltip = %q, want %q", sink.lastTooltip, wantTipB)
		}

		// Repeating snapB short-circuits again.
		updated, err = ctrl.Update(snapB)
		if err != nil || updated {
			t.Fatalf("repeat Update(snapB) = (%v, %v), want (false, nil)", updated, err)
		}
		if sink.setIconCalls != 1 || sink.setTooltipCalls != 1 {
			t.Fatalf("repeat snapB invoked sink: icon=%d tooltip=%d, want 1/1",
				sink.setIconCalls, sink.setTooltipCalls)
		}
	})

	t.Run("SetIcon error resets cache so next tick retries", func(t *testing.T) {
		t.Parallel()

		boom := errors.New("tray ipc unavailable")
		sink := &fakeStatusItemSink{setIconErr: boom}
		ctrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{})
		_ = ctrl.StatusItemConfig(model.StyleBars, snapA)
		ctrl.Attach(sink)

		updated, err := ctrl.Update(snapB)
		if updated || !errors.Is(err, boom) {
			t.Fatalf("Update with SetIcon failure = (%v, %v), want (false, wrapping %v)", updated, err, boom)
		}
		if sink.setTooltipCalls != 0 {
			t.Fatalf("SetTooltip called %d times on SetIcon error, want 0", sink.setTooltipCalls)
		}

		// Clear error and send the exact same snapB; controller must retry SetIcon.
		sink.setIconErr = nil
		updated, err = ctrl.Update(snapB)
		if err != nil || !updated {
			t.Fatalf("retry Update(snapB) = (%v, %v), want (true, nil)", updated, err)
		}
		if sink.setIconCalls != 2 || sink.setTooltipCalls != 1 {
			t.Fatalf("after retry sink calls: icon=%d tooltip=%d, want 2/1",
				sink.setIconCalls, sink.setTooltipCalls)
		}
	})

	t.Run("StyleTextNet updates tooltip when CPU rises with zero network traffic", func(t *testing.T) {
		t.Parallel()

		lowCPU := sampleSnapshot(5, 30, 0, 0)
		highCPU := sampleSnapshot(95, 30, 0, 0)

		sink := &fakeStatusItemSink{}
		ctrl := tray.NewController(nil, model.StyleTextNet, false, tray.Callbacks{})
		_ = ctrl.StatusItemConfig(model.StyleTextNet, lowCPU)
		ctrl.Attach(sink)

		// Network stayed 0/0 so icon pixels are identical, but CPU jumped 5% -> 95%.
		updated, err := ctrl.Update(highCPU)
		if err != nil || !updated {
			t.Fatalf("Update(highCPU) in StyleTextNet = (%v, %v), want (true, nil)", updated, err)
		}
		if sink.setIconCalls != 0 {
			t.Fatalf("SetIcon calls = %d, want 0 when StyleTextNet icon pixels are unchanged", sink.setIconCalls)
		}
		if sink.setTooltipCalls != 1 {
			t.Fatalf("SetTooltip calls = %d, want 1 when CPU changed from 5%% to 95%%", sink.setTooltipCalls)
		}
		wantTip := "Murmur — CPU 95% · MEM 30% · ↑0K ↓0K"
		if sink.lastTooltip != wantTip || ctrl.Tooltip() != wantTip {
			t.Fatalf("tooltip = (%q, %q), want %q", sink.lastTooltip, ctrl.Tooltip(), wantTip)
		}

		// Repeating the same 95% snapshot skips both SetIcon and SetTooltip.
		updated, err = ctrl.Update(highCPU)
		if err != nil || updated {
			t.Fatalf("repeat Update(highCPU) = (%v, %v), want (false, nil)", updated, err)
		}
		if sink.setIconCalls != 0 || sink.setTooltipCalls != 1 {
			t.Fatalf("repeat highCPU sink calls: icon=%d tooltip=%d, want 0/1",
				sink.setIconCalls, sink.setTooltipCalls)
		}
	})

	t.Run("StyleBars updates tooltip when network changes with steady CPU and memory", func(t *testing.T) {
		t.Parallel()

		idleNet := sampleSnapshot(42, 68, 0, 0)
		busyNet := sampleSnapshot(42, 68, 1.5*tray.BytesPerMB, 25*tray.BytesPerMB)

		sink := &fakeStatusItemSink{}
		ctrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{})
		_ = ctrl.StatusItemConfig(model.StyleBars, idleNet)
		ctrl.Attach(sink)

		updated, err := ctrl.Update(busyNet)
		if err != nil || !updated {
			t.Fatalf("Update(busyNet) in StyleBars = (%v, %v), want (true, nil)", updated, err)
		}
		if sink.setIconCalls != 0 {
			t.Fatalf("SetIcon calls = %d, want 0 when StyleBars pixels are unchanged", sink.setIconCalls)
		}
		if sink.setTooltipCalls != 1 {
			t.Fatalf("SetTooltip calls = %d, want 1 when network speed changed", sink.setTooltipCalls)
		}
		wantTip := "Murmur — CPU 42% · MEM 68% · ↑1.5M ↓25M"
		if sink.lastTooltip != wantTip {
			t.Fatalf("SetTooltip = %q, want %q", sink.lastTooltip, wantTip)
		}
	})
	t.Run("Attach flushes pending updates received before sink binding", func(t *testing.T) {
		t.Parallel()

		t.Run("Update before Attach flushes latest icon and tooltip", func(t *testing.T) {
			t.Parallel()

			sink := &fakeStatusItemSink{capturePixels: true}
			ctrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{})
			_ = ctrl.StatusItemConfig(model.StyleBars, snapA)

			updated, err := ctrl.Update(snapB)
			if err != nil || !updated {
				t.Fatalf("pre-Attach Update(snapB) = (%v, %v), want (true, nil)", updated, err)
			}

			ctrl.Attach(sink)
			if sink.setIconCalls != 1 || sink.setTooltipCalls != 1 {
				t.Fatalf("Attach flush sink calls: icon=%d tooltip=%d, want 1/1",
					sink.setIconCalls, sink.setTooltipCalls)
			}
			wantTipB := "Murmur — CPU 88% · MEM 72% · ↑1.5M ↓12M"
			if sink.lastTooltip != wantTipB {
				t.Fatalf("Attach flushed tooltip = %q, want %q", sink.lastTooltip, wantTipB)
			}

			ref := tray.NewPainter()
			wantRGBA, _, err := ref.RenderStraightRGBA(model.StyleBars, snapB)
			if err != nil {
				t.Fatalf("reference RenderStraightRGBA error: %v", err)
			}
			if !bytes.Equal(sink.lastIconCopy, wantRGBA) {
				t.Fatal("Attach flushed icon pixels do not match Painter for snapB")
			}

			// Subsequent matching Update must short-circuit without duplicating IPC.
			updated, err = ctrl.Update(snapB)
			if err != nil || updated {
				t.Fatalf("post-Attach repeat Update(snapB) = (%v, %v), want (false, nil)", updated, err)
			}
			if sink.setIconCalls != 1 || sink.setTooltipCalls != 1 {
				t.Fatalf("post-Attach repeat touched sink: icon=%d tooltip=%d, want 1/1",
					sink.setIconCalls, sink.setTooltipCalls)
			}
		})

		t.Run("tooltip-only Update before Attach flushes only SetTooltip", func(t *testing.T) {
			t.Parallel()

			lowCPU := sampleSnapshot(5, 30, 0, 0)
			highCPU := sampleSnapshot(95, 30, 0, 0)

			sink := &fakeStatusItemSink{}
			ctrl := tray.NewController(nil, model.StyleTextNet, false, tray.Callbacks{})
			_ = ctrl.StatusItemConfig(model.StyleTextNet, lowCPU)

			updated, err := ctrl.Update(highCPU)
			if err != nil || !updated {
				t.Fatalf("pre-Attach tooltip-only Update = (%v, %v), want (true, nil)", updated, err)
			}

			ctrl.Attach(sink)
			if sink.setIconCalls != 0 || sink.setTooltipCalls != 1 {
				t.Fatalf("Attach flush sink calls: icon=%d tooltip=%d, want 0/1",
					sink.setIconCalls, sink.setTooltipCalls)
			}
			wantTip := "Murmur — CPU 95% · MEM 30% · ↑0K ↓0K"
			if sink.lastTooltip != wantTip {
				t.Fatalf("Attach flushed tooltip = %q, want %q", sink.lastTooltip, wantTip)
			}
		})

		t.Run("SetStyle and SetWidgetsLocked before Attach flush icon and menu refresh", func(t *testing.T) {
			t.Parallel()

			sink := &fakeStatusItemSink{capturePixels: true}
			ctrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{})
			_ = ctrl.StatusItemConfig(model.StyleBars, snapA)

			if err := ctrl.SetStyle(model.StyleRing); err != nil {
				t.Fatalf("pre-Attach SetStyle(StyleRing) error: %v", err)
			}
			ctrl.SetWidgetsLocked(true)

			ctrl.Attach(sink)
			if sink.setIconCalls != 1 || sink.setTooltipCalls != 0 || sink.refreshMenuCalls != 1 {
				t.Fatalf("Attach flush sink calls: icon=%d tooltip=%d refresh=%d, want 1/0/1",
					sink.setIconCalls, sink.setTooltipCalls, sink.refreshMenuCalls)
			}

			ref := tray.NewPainter()
			wantRGBA, _, err := ref.RenderStraightRGBA(model.StyleRing, snapA)
			if err != nil {
				t.Fatalf("reference RenderStraightRGBA error: %v", err)
			}
			if !bytes.Equal(sink.lastIconCopy, wantRGBA) {
				t.Fatal("Attach flushed icon pixels do not match StyleRing for snapA")
			}
		})

		t.Run("Attach without intervening updates issues zero redundant calls", func(t *testing.T) {
			t.Parallel()

			sink := &fakeStatusItemSink{}
			ctrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{})
			_ = ctrl.StatusItemConfig(model.StyleBars, snapA)

			ctrl.Attach(sink)
			if sink.setIconCalls != 0 || sink.setTooltipCalls != 0 || sink.refreshMenuCalls != 0 {
				t.Fatalf("clean Attach caused redundant calls: icon=%d tooltip=%d refresh=%d",
					sink.setIconCalls, sink.setTooltipCalls, sink.refreshMenuCalls)
			}
		})

		t.Run("Attach retries failed icon flush on subsequent Update", func(t *testing.T) {
			t.Parallel()

			sink := &fakeStatusItemSink{setIconErr: errors.New("not ready")}
			ctrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{})
			_ = ctrl.StatusItemConfig(model.StyleBars, snapA)
			_, _ = ctrl.Update(snapB)

			ctrl.Attach(sink)
			if sink.setIconCalls != 1 || sink.setTooltipCalls != 1 {
				t.Fatalf("Attach with SetIcon error: icon=%d tooltip=%d, want 1/1",
					sink.setIconCalls, sink.setTooltipCalls)
			}

			sink.setIconErr = nil
			updated, err := ctrl.Update(snapB)
			if err != nil || !updated {
				t.Fatalf("post-Attach retry Update(snapB) = (%v, %v), want (true, nil)", updated, err)
			}
			if sink.setIconCalls != 2 || sink.setTooltipCalls != 1 {
				t.Fatalf("after retry: icon=%d tooltip=%d, want 2/1",
					sink.setIconCalls, sink.setTooltipCalls)
			}
		})
	})
}

func TestController_CloseIdempotency(t *testing.T) {
	t.Parallel()

	sink := &fakeStatusItemSink{}
	ctrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{})
	_ = ctrl.StatusItemConfig(model.StyleBars, sampleSnapshot(25, 40, 0, 0))
	ctrl.Attach(sink)

	ctrl.Close()
	ctrl.Close()
	ctrl.Close()

	if sink.removeCalls != 1 {
		t.Fatalf("Remove() called %d times across repeated Close(), want 1", sink.removeCalls)
	}

	// Update and Attach after Close must be safe no-ops.
	updated, err := ctrl.Update(sampleSnapshot(90, 90, 10*tray.BytesPerMB, 20*tray.BytesPerMB))
	if err != nil || updated {
		t.Fatalf("Update after Close = (%v, %v), want (false, nil)", updated, err)
	}
	if sink.setIconCalls != 0 || sink.setTooltipCalls != 0 {
		t.Fatalf("Update after Close touched sink: icon=%d tooltip=%d", sink.setIconCalls, sink.setTooltipCalls)
	}

	secondSink := &fakeStatusItemSink{}
	ctrl.Attach(secondSink)
	ctrl.Close()
	if secondSink.removeCalls != 0 {
		t.Fatalf("Attach after Close should be ignored, got Remove()=%d", secondSink.removeCalls)
	}
}

func findMenuItemByTitle(t *testing.T, items []app.MenuItem, title string) app.MenuItem {
	t.Helper()
	for _, item := range items {
		if !item.Separator && item.Title == title {
			return item
		}
	}
	t.Fatalf("menu item %q not found in %+v", title, items)
	return app.MenuItem{}
}

func TestStyleLabel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		style model.TrayStyle
		want  string
	}{
		{name: "bars", style: model.StyleBars, want: "Dual Bars"},
		{name: "ring", style: model.StyleRing, want: "Concentric Rings"},
		{name: "text_load", style: model.StyleTextLoad, want: "CPU / Memory %"},
		{name: "text_net", style: model.StyleTextNet, want: "Network Speed"},
		{name: "invalid zero", style: model.TrayStyle(0), want: ""},
		{name: "invalid out of range", style: model.TrayStyle(99), want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tray.StyleLabel(tt.style); got != tt.want {
				t.Fatalf("StyleLabel(%v) = %q, want %q", tt.style, got, tt.want)
			}
		})
	}
}

func TestController_MenuStructureAndCheckedStates(t *testing.T) {
	t.Parallel()

	type expectedEntry struct {
		title     string
		separator bool
	}

	wantLayout := []expectedEntry{
		{title: "Show Details Panel"},
		{separator: true},
		{title: "Dual Bars"},
		{title: "Concentric Rings"},
		{title: "CPU / Memory %"},
		{title: "Network Speed"},
		{separator: true},
		{title: "Lock Desktop Widgets"},
		{title: "Preferences..."},
		{separator: true},
		{title: "Quit Murmur"},
	}

	tests := []struct {
		name           string
		style          model.TrayStyle
		widgetsLocked  bool
		wantCheckedLbl string
	}{
		{name: "bars unlocked", style: model.StyleBars, widgetsLocked: false, wantCheckedLbl: "Dual Bars"},
		{name: "ring locked", style: model.StyleRing, widgetsLocked: true, wantCheckedLbl: "Concentric Rings"},
		{name: "text_load unlocked", style: model.StyleTextLoad, widgetsLocked: false, wantCheckedLbl: "CPU / Memory %"},
		{name: "text_net locked", style: model.StyleTextNet, widgetsLocked: true, wantCheckedLbl: "Network Speed"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := tray.NewController(nil, tt.style, tt.widgetsLocked, tray.Callbacks{})
			cfg := ctrl.StatusItemConfig(tt.style, sampleSnapshot(35, 55, 0, 0))
			items := cfg.Menu()

			if len(items) != len(wantLayout) {
				t.Fatalf("len(Menu()) = %d, want %d", len(items), len(wantLayout))
			}

			seenIDs := make(map[string]struct{}, len(items))
			checkedStyleCount := 0
			for i, want := range wantLayout {
				got := items[i]
				if got.Separator != want.separator {
					t.Fatalf("item[%d].Separator = %v, want %v", i, got.Separator, want.separator)
				}
				if want.separator {
					continue
				}
				if got.Title != want.title {
					t.Fatalf("item[%d].Title = %q, want %q", i, got.Title, want.title)
				}
				if got.ID == "" {
					t.Fatalf("item[%d] (%q) has empty ID", i, got.Title)
				}
				if _, dup := seenIDs[got.ID]; dup {
					t.Fatalf("duplicate menu item ID %q", got.ID)
				}
				seenIDs[got.ID] = struct{}{}
				if got.OnSelect == nil {
					t.Fatalf("item[%d] (%q) has nil OnSelect", i, got.Title)
				}

				switch got.Title {
				case "Dual Bars", "Concentric Rings", "CPU / Memory %", "Network Speed":
					wantChecked := got.Title == tt.wantCheckedLbl
					if got.Checked != wantChecked {
						t.Fatalf("style item %q Checked = %v, want %v", got.Title, got.Checked, wantChecked)
					}
					if got.Checked {
						checkedStyleCount++
					}
				case "Lock Desktop Widgets":
					if got.Checked != tt.widgetsLocked {
						t.Fatalf("Lock Desktop Widgets Checked = %v, want %v", got.Checked, tt.widgetsLocked)
					}
				default:
					if got.Checked {
						t.Fatalf("item %q Checked = true, want false", got.Title)
					}
				}
			}
			if checkedStyleCount != 1 {
				t.Fatalf("checked style items = %d, want 1", checkedStyleCount)
			}
		})
	}
}

func TestController_MenuActions(t *testing.T) {
	t.Parallel()

	snap := sampleSnapshot(42, 68, 420*tray.BytesPerKB, 2.4*tray.BytesPerMB)

	t.Run("style selection updates icon, refreshes menu, and invokes OnStyleChange", func(t *testing.T) {
		t.Parallel()

		var styleEvents []model.TrayStyle
		sink := &fakeStatusItemSink{capturePixels: true}
		ctrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{
			OnStyleChange: func(s model.TrayStyle) {
				styleEvents = append(styleEvents, s)
			},
		})
		cfg := ctrl.StatusItemConfig(model.StyleBars, snap)
		ctrl.Attach(sink)

		// Clicking the already-active style is a no-op.
		findMenuItemByTitle(t, cfg.Menu(), "Dual Bars").OnSelect()
		if len(styleEvents) != 0 || sink.setIconCalls != 0 || sink.refreshMenuCalls != 0 {
			t.Fatalf("clicking active style caused side effects: events=%v icon=%d refresh=%d",
				styleEvents, sink.setIconCalls, sink.refreshMenuCalls)
		}

		// Cycle through every style via menu selection.
		transitions := []struct {
			title string
			style model.TrayStyle
		}{
			{title: "Concentric Rings", style: model.StyleRing},
			{title: "CPU / Memory %", style: model.StyleTextLoad},
			{title: "Network Speed", style: model.StyleTextNet},
			{title: "Dual Bars", style: model.StyleBars},
		}

		refPainter := tray.NewPainter()
		for i, tr := range transitions {
			findMenuItemByTitle(t, cfg.Menu(), tr.title).OnSelect()

			if ctrl.Style() != tr.style {
				t.Fatalf("step %d: ctrl.Style() = %v, want %v", i, ctrl.Style(), tr.style)
			}
			if sink.setIconCalls != i+1 {
				t.Fatalf("step %d: SetIcon calls = %d, want %d", i, sink.setIconCalls, i+1)
			}
			if sink.refreshMenuCalls != i+1 {
				t.Fatalf("step %d: RefreshMenu calls = %d, want %d", i, sink.refreshMenuCalls, i+1)
			}
			if sink.setTooltipCalls != 0 {
				t.Fatalf("step %d: SetTooltip calls = %d, want 0 (snapshot text unchanged)", i, sink.setTooltipCalls)
			}

			wantRGBA, _, err := refPainter.RenderStraightRGBA(tr.style, snap)
			if err != nil {
				t.Fatalf("reference RenderStraightRGBA(%v) error: %v", tr.style, err)
			}
			if !bytes.Equal(sink.lastIconCopy, wantRGBA) {
				t.Fatalf("step %d: pushed icon pixels do not match Painter for %v", i, tr.style)
			}

			// Re-opening the menu immediately reflects the new Checked state.
			if !findMenuItemByTitle(t, cfg.Menu(), tr.title).Checked {
				t.Fatalf("step %d: menu item %q not checked after selection", i, tr.title)
			}
		}

		wantEvents := []model.TrayStyle{
			model.StyleRing,
			model.StyleTextLoad,
			model.StyleTextNet,
			model.StyleBars,
		}
		if len(styleEvents) != len(wantEvents) {
			t.Fatalf("OnStyleChange events = %v, want %v", styleEvents, wantEvents)
		}
		for i, want := range wantEvents {
			if styleEvents[i] != want {
				t.Fatalf("styleEvents[%d] = %v, want %v", i, styleEvents[i], want)
			}
		}
	})

	t.Run("panel toggle, lock toggle, preferences, and quit actions", func(t *testing.T) {
		t.Parallel()

		var (
			panelCalls    int
			panelAnchor   app.StatusAnchor
			lockEvents    []bool
			settingsCalls int
			quitCalls     int
		)

		sink := &fakeStatusItemSink{}
		ctrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{
			OnTogglePanel: func(anchor app.StatusAnchor) {
				panelCalls++
				panelAnchor = anchor
			},
			OnToggleLock: func(locked bool) {
				lockEvents = append(lockEvents, locked)
			},
			OnOpenSettings: func() {
				settingsCalls++
			},
			OnQuit: func() {
				quitCalls++
			},
		})
		cfg := ctrl.StatusItemConfig(model.StyleBars, snap)
		ctrl.Attach(sink)

		// Show Details Panel triggers OnTogglePanel with zero StatusAnchor.
		findMenuItemByTitle(t, cfg.Menu(), "Show Details Panel").OnSelect()
		if panelCalls != 1 || panelAnchor != (app.StatusAnchor{}) {
			t.Fatalf("Show Details Panel: calls=%d anchor=%+v, want 1 and zero anchor", panelCalls, panelAnchor)
		}

		// Lock Desktop Widgets toggles false -> true -> false.
		findMenuItemByTitle(t, cfg.Menu(), "Lock Desktop Widgets").OnSelect()
		if !ctrl.WidgetsLocked() || !findMenuItemByTitle(t, cfg.Menu(), "Lock Desktop Widgets").Checked {
			t.Fatal("Lock Desktop Widgets did not transition to locked=true")
		}
		if sink.refreshMenuCalls != 1 {
			t.Fatalf("RefreshMenu calls after first lock toggle = %d, want 1", sink.refreshMenuCalls)
		}

		findMenuItemByTitle(t, cfg.Menu(), "Lock Desktop Widgets").OnSelect()
		if ctrl.WidgetsLocked() || findMenuItemByTitle(t, cfg.Menu(), "Lock Desktop Widgets").Checked {
			t.Fatal("Lock Desktop Widgets did not transition back to locked=false")
		}
		if sink.refreshMenuCalls != 2 {
			t.Fatalf("RefreshMenu calls after second lock toggle = %d, want 2", sink.refreshMenuCalls)
		}
		if len(lockEvents) != 2 || !lockEvents[0] || lockEvents[1] {
			t.Fatalf("OnToggleLock events = %v, want [true false]", lockEvents)
		}

		// Preferences...
		findMenuItemByTitle(t, cfg.Menu(), "Preferences...").OnSelect()
		if settingsCalls != 1 {
			t.Fatalf("OnOpenSettings calls = %d, want 1", settingsCalls)
		}

		// Quit Murmur
		findMenuItemByTitle(t, cfg.Menu(), "Quit Murmur").OnSelect()
		if quitCalls != 1 {
			t.Fatalf("OnQuit calls = %d, want 1", quitCalls)
		}
	})

	t.Run("menu actions are no-ops after Close and safe with nil callbacks", func(t *testing.T) {
		t.Parallel()

		// Nil callbacks must not panic.
		nilCtrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{})
		nilCfg := nilCtrl.StatusItemConfig(model.StyleBars, snap)
		for _, item := range nilCfg.Menu() {
			if !item.Separator {
				item.OnSelect()
			}
		}

		// After Close(), retained menu closures must not fire callbacks or touch sink.
		var callbackCalls int
		sink := &fakeStatusItemSink{}
		ctrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{
			OnTogglePanel:  func(app.StatusAnchor) { callbackCalls++ },
			OnStyleChange:  func(model.TrayStyle) { callbackCalls++ },
			OnToggleLock:   func(bool) { callbackCalls++ },
			OnOpenSettings: func() { callbackCalls++ },
			OnQuit:         func() { callbackCalls++ },
		})
		cfg := ctrl.StatusItemConfig(model.StyleBars, snap)
		ctrl.Attach(sink)
		staleMenu := cfg.Menu()

		ctrl.Close()
		for _, item := range staleMenu {
			if !item.Separator {
				item.OnSelect()
			}
		}

		if callbackCalls != 0 {
			t.Fatalf("stale menu actions fired %d callbacks after Close, want 0", callbackCalls)
		}
		if sink.setIconCalls != 0 || sink.refreshMenuCalls != 0 {
			t.Fatalf("stale menu actions touched sink after Close: icon=%d refresh=%d",
				sink.setIconCalls, sink.refreshMenuCalls)
		}
	})
}

func TestController_SetStyleAndSetWidgetsLocked(t *testing.T) {
	t.Parallel()

	snap := sampleSnapshot(60, 75, 100*tray.BytesPerKB, 5*tray.BytesPerMB)

	t.Run("SetStyle forces immediate SetIcon without firing OnStyleChange", func(t *testing.T) {
		t.Parallel()

		var styleCallbackCalls int
		sink := &fakeStatusItemSink{capturePixels: true}
		ctrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{
			OnStyleChange: func(model.TrayStyle) { styleCallbackCalls++ },
		})
		_ = ctrl.StatusItemConfig(model.StyleBars, snap)
		ctrl.Attach(sink)

		if err := ctrl.SetStyle(model.StyleTextLoad); err != nil {
			t.Fatalf("SetStyle(StyleTextLoad) error = %v", err)
		}
		if ctrl.Style() != model.StyleTextLoad {
			t.Fatalf("ctrl.Style() = %v, want StyleTextLoad", ctrl.Style())
		}
		if sink.setIconCalls != 1 || sink.refreshMenuCalls != 1 {
			t.Fatalf("SetStyle sink calls: icon=%d refresh=%d, want 1/1", sink.setIconCalls, sink.refreshMenuCalls)
		}
		if styleCallbackCalls != 0 {
			t.Fatalf("programmatic SetStyle invoked OnStyleChange %d times, want 0", styleCallbackCalls)
		}

		// Calling SetStyle again with the same style is an idempotent no-op.
		if err := ctrl.SetStyle(model.StyleTextLoad); err != nil {
			t.Fatalf("repeat SetStyle error = %v", err)
		}
		if sink.setIconCalls != 1 || sink.refreshMenuCalls != 1 {
			t.Fatalf("repeat SetStyle caused extra sink calls: icon=%d refresh=%d", sink.setIconCalls, sink.refreshMenuCalls)
		}

		// Invalid style returns ErrUnsupportedTrayStyle without mutating state.
		err := ctrl.SetStyle(model.TrayStyle(0))
		if !errors.Is(err, tray.ErrUnsupportedTrayStyle) || !errors.Is(err, model.ErrInvalidTrayStyle) {
			t.Fatalf("SetStyle(0) err = %v, want wrapping ErrUnsupportedTrayStyle/ErrInvalidTrayStyle", err)
		}
		if ctrl.Style() != model.StyleTextLoad {
			t.Fatalf("ctrl.Style() mutated on invalid SetStyle: got %v", ctrl.Style())
		}
	})

	t.Run("SetStyle error resets painter so subsequent Update retries", func(t *testing.T) {
		t.Parallel()

		boom := errors.New("icon upload failed")
		sink := &fakeStatusItemSink{setIconErr: boom}
		ctrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{})
		_ = ctrl.StatusItemConfig(model.StyleBars, snap)
		ctrl.Attach(sink)

		err := ctrl.SetStyle(model.StyleRing)
		if !errors.Is(err, boom) {
			t.Fatalf("SetStyle(StyleRing) err = %v, want wrapping %v", err, boom)
		}
		if sink.refreshMenuCalls != 1 {
			t.Fatalf("RefreshMenu calls on SetStyle icon error = %d, want 1", sink.refreshMenuCalls)
		}

		sink.setIconErr = nil
		updated, err := ctrl.Update(snap)
		if err != nil || !updated {
			t.Fatalf("Update after failed SetStyle = (%v, %v), want (true, nil)", updated, err)
		}
		if sink.setIconCalls != 2 {
			t.Fatalf("SetIcon calls after recovery = %d, want 2", sink.setIconCalls)
		}
	})

	t.Run("SetWidgetsLocked refreshes menu only on change without firing OnToggleLock", func(t *testing.T) {
		t.Parallel()

		var lockCallbackCalls int
		sink := &fakeStatusItemSink{}
		ctrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{
			OnToggleLock: func(bool) { lockCallbackCalls++ },
		})
		ctrl.Attach(sink)

		ctrl.SetWidgetsLocked(false)
		if sink.refreshMenuCalls != 0 {
			t.Fatalf("unchanged SetWidgetsLocked(false) called RefreshMenu %d times, want 0", sink.refreshMenuCalls)
		}

		ctrl.SetWidgetsLocked(true)
		if !ctrl.WidgetsLocked() || sink.refreshMenuCalls != 1 {
			t.Fatalf("SetWidgetsLocked(true): locked=%v refresh=%d, want true/1", ctrl.WidgetsLocked(), sink.refreshMenuCalls)
		}
		if lockCallbackCalls != 0 {
			t.Fatalf("programmatic SetWidgetsLocked fired OnToggleLock %d times, want 0", lockCallbackCalls)
		}
	})
}

func TestController_UpdateUnchangedZeroAllocs(t *testing.T) {
	snap := sampleSnapshot(42, 68, 420*tray.BytesPerKB, 2.4*tray.BytesPerMB)

	for _, style := range model.AllTrayStyles() {
		t.Run(style.String(), func(t *testing.T) {
			sink := &fakeStatusItemSink{}
			ctrl := tray.NewController(nil, style, false, tray.Callbacks{})
			_ = ctrl.StatusItemConfig(style, snap)
			ctrl.Attach(sink)

			allocs := testing.AllocsPerRun(500, func() {
				updated, err := ctrl.Update(snap)
				if err != nil || updated {
					t.Fatalf("unchanged Update(%v) = (%v, %v), want (false, nil)", style, updated, err)
				}
			})
			if allocs != 0 {
				t.Fatalf("unchanged Update(%v) allocs/op = %v, want 0", style, allocs)
			}
			if sink.setIconCalls != 0 || sink.setTooltipCalls != 0 {
				t.Fatalf("unchanged Update(%v) invoked sink: icon=%d tooltip=%d",
					style, sink.setIconCalls, sink.setTooltipCalls)
			}
		})
	}
}

func TestController_SetCatalogHotSwitch(t *testing.T) {
	t.Parallel()

	snap := sampleSnapshot(42, 68, 420*tray.BytesPerKB, 2.4*tray.BytesPerMB)
	sink := &fakeStatusItemSink{}
	ctrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{})
	_ = ctrl.StatusItemConfig(model.StyleBars, snap)
	ctrl.Attach(sink)

	if ctrl.Catalog() != i18n.EN {
		t.Fatalf("default Catalog() = %v, want EN", ctrl.Catalog().Code)
	}

	// Setting identical catalog is a no-op.
	ctrl.SetCatalog(i18n.EN)
	if sink.refreshMenuCalls != 0 || sink.setTooltipCalls != 0 {
		t.Fatalf("redundant SetCatalog(EN) triggered refresh=%d tooltip=%d", sink.refreshMenuCalls, sink.setTooltipCalls)
	}

	// Hot-switch to ZH updates tooltip and refreshes menu immediately.
	ctrl.SetCatalog(i18n.ZH)
	if ctrl.Catalog() != i18n.ZH {
		t.Fatalf("Catalog() = %v, want ZH", ctrl.Catalog().Code)
	}
	if sink.refreshMenuCalls != 1 {
		t.Fatalf("SetCatalog(ZH) refreshMenuCalls = %d, want 1", sink.refreshMenuCalls)
	}
	wantZHTooltip := "Murmur — CPU 42% · 内存 68% · ↑420K ↓2.4M"
	if ctrl.Tooltip() != wantZHTooltip || sink.lastTooltip != wantZHTooltip {
		t.Fatalf("ZH tooltip = (%q, sink=%q), want %q", ctrl.Tooltip(), sink.lastTooltip, wantZHTooltip)
	}

	menu := ctrl.BuildMenu()
	titlesByID := make(map[string]string, len(menu))
	for _, item := range menu {
		if item.ID != "" {
			titlesByID[item.ID] = item.Title
		}
	}
	wantTitles := map[string]string{
		"panel.toggle":    i18n.ZH.MenuShowPanel,
		"style.bars":      i18n.ZH.StyleBars,
		"style.ring":      i18n.ZH.StyleRing,
		"style.text_load": i18n.ZH.StyleTextLoad,
		"style.text_net":  i18n.ZH.StyleTextNet,
		"widgets.lock":    i18n.ZH.MenuLockWidgets,
		"settings.open":   i18n.ZH.MenuPreferences,
		"app.quit":        i18n.ZH.MenuQuit,
	}
	for id, want := range wantTitles {
		if got := titlesByID[id]; got != want {
			t.Errorf("menu[%q].Title = %q, want %q", id, got, want)
		}
	}

	// Nil catalog falls back safely to EN and refreshes menu + tooltip.
	ctrl.SetCatalog(nil)
	if ctrl.Catalog() != i18n.EN {
		t.Fatalf("SetCatalog(nil) Catalog() = %v, want EN", ctrl.Catalog().Code)
	}
	if sink.refreshMenuCalls != 2 {
		t.Fatalf("SetCatalog(nil) refreshMenuCalls = %d, want 2", sink.refreshMenuCalls)
	}
	wantENTooltip := "Murmur — CPU 42% · MEM 68% · ↑420K ↓2.4M"
	if ctrl.Tooltip() != wantENTooltip || sink.lastTooltip != wantENTooltip {
		t.Fatalf("EN tooltip after nil reset = (%q, sink=%q), want %q", ctrl.Tooltip(), sink.lastTooltip, wantENTooltip)
	}
}

func TestController_UpdateUnchangedZeroAllocsZH(t *testing.T) {
	snap := sampleSnapshot(42, 68, 420*tray.BytesPerKB, 2.4*tray.BytesPerMB)
	sink := &fakeStatusItemSink{}
	ctrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{})
	ctrl.SetCatalog(i18n.ZH)
	_ = ctrl.StatusItemConfig(model.StyleBars, snap)
	ctrl.Attach(sink)

	allocs := testing.AllocsPerRun(500, func() {
		updated, err := ctrl.Update(snap)
		if err != nil || updated {
			t.Fatalf("unchanged ZH Update = (%v, %v), want (false, nil)", updated, err)
		}
	})
	if allocs != 0 {
		t.Fatalf("unchanged ZH Update allocs/op = %v, want 0", allocs)
	}
}

func TestController_OversizedUTF8TooltipTruncationZeroAllocs(t *testing.T) {
	snap := sampleSnapshot(42, 68, 420*tray.BytesPerKB, 2.4*tray.BytesPerMB)

	// Build a catalog whose multi-byte Chinese AppName crosses the 128-byte
	// tooltip buffer boundary at every UTF-8 rune offset (0, 1, 2 bytes).
	for _, prefix := range []string{"", "a", "ab"} {
		t.Run("offset_"+prefix, func(t *testing.T) {
			longCat := *i18n.ZH
			longCat.AppName = prefix + strings.Repeat("微澜系统状态", 12)

			sink := &fakeStatusItemSink{}
			ctrl := tray.NewController(nil, model.StyleBars, false, tray.Callbacks{})
			ctrl.SetCatalog(&longCat)
			cfg := ctrl.StatusItemConfig(model.StyleBars, snap)
			ctrl.Attach(sink)

			if !utf8.ValidString(cfg.Tooltip) {
				t.Fatalf("initial truncated tooltip is invalid UTF-8: %q", cfg.Tooltip)
			}
			if len(cfg.Tooltip) == 0 || len(cfg.Tooltip) > 128 {
				t.Fatalf("len(truncated tooltip) = %d, want in [1, 128]", len(cfg.Tooltip))
			}

			// Steady-state unchanged updates must recognize the truncated bytes
			// as identical with 0 allocations and 0 redundant SetTooltip calls.
			allocs := testing.AllocsPerRun(500, func() {
				updated, err := ctrl.Update(snap)
				if err != nil || updated {
					t.Fatalf("unchanged oversized Update = (%v, %v), want (false, nil)", updated, err)
				}
			})
			if allocs != 0 {
				t.Fatalf("unchanged oversized Update allocs/op = %v, want 0", allocs)
			}
			if sink.setTooltipCalls != 0 {
				t.Fatalf("unchanged oversized Update called SetTooltip %d times, want 0", sink.setTooltipCalls)
			}
		})
	}
}

func TestController_SetNetUnitUpdatesIconTooltipAndZeroAllocs(t *testing.T) {
	snap := sampleSnapshot(42, 68, 250_000, 12_000_000) // 2.0 Mbps up, 96.0 Mbps down
	sink := &fakeStatusItemSink{capturePixels: true}
	ctrl := tray.NewController(nil, model.StyleTextNet, false, tray.Callbacks{})
	cfg := ctrl.StatusItemConfig(model.StyleTextNet, snap)
	ctrl.Attach(sink)

	if ctrl.NetUnit() != model.NetUnitBytes {
		t.Fatalf("initial NetUnit() = %v, want NetUnitBytes", ctrl.NetUnit())
	}
	initialIcon := bytes.Clone(cfg.Icon.RGBA)
	if !strings.Contains(cfg.Tooltip, "↑244K ↓11M") {
		t.Fatalf("initial B/s tooltip = %q, want B/s compact rates", cfg.Tooltip)
	}

	// Switch to bps -> immediately pushes updated icon AND bps tooltip.
	ctrl.SetNetUnit(model.NetUnitBits)
	if ctrl.NetUnit() != model.NetUnitBits {
		t.Fatalf("NetUnit() = %v, want NetUnitBits", ctrl.NetUnit())
	}
	if sink.setIconCalls != 1 {
		t.Fatalf("SetNetUnit(bits) setIconCalls = %d, want 1", sink.setIconCalls)
	}
	if bytes.Equal(sink.lastIconCopy, initialIcon) {
		t.Fatal("SetNetUnit(bits) did not update StyleTextNet icon pixels")
	}
	wantBitsTooltip := "Murmur — CPU 42% · MEM 68% · ↑2.0 Mbps ↓96.0 Mbps"
	if ctrl.Tooltip() != wantBitsTooltip || sink.lastTooltip != wantBitsTooltip {
		t.Fatalf("bps tooltip = (%q, sink=%q), want %q", ctrl.Tooltip(), sink.lastTooltip, wantBitsTooltip)
	}
	if sink.setTooltipCalls != 1 {
		t.Fatalf("SetNetUnit(bits) setTooltipCalls = %d, want 1", sink.setTooltipCalls)
	}

	// Steady-state unchanged updates in bps mode must be 0 allocs with 0 IPC calls.
	allocs := testing.AllocsPerRun(500, func() {
		updated, err := ctrl.Update(snap)
		if err != nil || updated {
			t.Fatalf("unchanged bps Update = (%v, %v), want (false, nil)", updated, err)
		}
	})
	if allocs != 0 {
		t.Fatalf("unchanged bps Update allocs/op = %v, want 0", allocs)
	}
	if sink.setIconCalls != 1 || sink.setTooltipCalls != 1 {
		t.Fatalf("unchanged bps Update triggered extra IPC: icon=%d tooltip=%d", sink.setIconCalls, sink.setTooltipCalls)
	}

	// Invalid NetUnit falls back cleanly to B/s.
	ctrl.SetNetUnit(0)
	if ctrl.NetUnit() != model.NetUnitBytes {
		t.Fatalf("SetNetUnit(0) = %v, want NetUnitBytes", ctrl.NetUnit())
	}
	if !strings.Contains(ctrl.Tooltip(), "↑244K ↓11M") {
		t.Fatalf("restored B/s tooltip = %q, want B/s compact rates", ctrl.Tooltip())
	}
}
