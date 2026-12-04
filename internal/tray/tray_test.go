package tray_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"murmur/internal/collector"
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
