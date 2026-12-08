package app

import (
	"errors"
	"testing"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

func TestVivaRuntimeNilApplicationGuards(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		rt   *VivaRuntime
	}{
		{name: "nil receiver", rt: nil},
		{name: "nil Application", rt: NewVivaRuntime(nil)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			win, err := tc.rt.OpenWindow(vivaapp.Config{}, nil)
			if !errors.Is(err, ErrNilApplication) {
				t.Errorf("OpenWindow err = %v, want %v", err, ErrNilApplication)
			}
			if win != nil {
				t.Errorf("OpenWindow returned non-nil interface %#v on error", win)
			}

			pageWin, err := tc.rt.OpenPageWindow(vivaapp.Config{}, ui.PageConfig{})
			if !errors.Is(err, ErrNilApplication) {
				t.Errorf("OpenPageWindow err = %v, want %v", err, ErrNilApplication)
			}
			if pageWin != nil {
				t.Errorf("OpenPageWindow returned non-nil interface %#v on error", pageWin)
			}

			item, err := tc.rt.AddStatusItem(vivaapp.StatusItemConfig{})
			if !errors.Is(err, ErrNilApplication) {
				t.Errorf("AddStatusItem err = %v, want %v", err, ErrNilApplication)
			}
			if item != nil {
				t.Errorf("AddStatusItem returned non-nil interface %#v on error", item)
			}

			// Non-error void methods must remain nil-safe.
			tc.rt.Wake(nil)
			tc.rt.Wake(new(vivaapp.Invalidator))
			tc.rt.Post(nil)
			tc.rt.Post(func() { t.Fatal("Post callback must not execute on nil Application") })
			tc.rt.Quit()
			if got := tc.rt.SystemAppearance(); got != vivaapp.AppearanceUnknown {
				t.Errorf("SystemAppearance() = %v, want AppearanceUnknown", got)
			}
			tc.rt.SetNativeAppearance(vivaapp.AppearanceLight)
			tc.rt.SetNativeAppearance(vivaapp.AppearanceUnknown)
		})
	}
}

func TestVivaRuntimeTypedNilGuardsWithUnstartedApp(t *testing.T) {
	t.Parallel()

	// An unstarted zero-value *vivaapp.Application returns (*vivaapp.Window)(nil)
	// and (*vivaapp.StatusItem)(nil) alongside errors; VivaRuntime must return
	// untyped nil interfaces so callers checking win == nil never hit typed-nil bugs.
	rt := NewVivaRuntime(&vivaapp.Application{})

	if win, err := rt.OpenWindow(vivaapp.Config{}, nil); err == nil || win != nil {
		t.Errorf("OpenWindow(unstarted) = (%#v, %v), want (nil, non-nil err)", win, err)
	}
	if win, err := rt.OpenPageWindow(vivaapp.Config{}, ui.PageConfig{View: func(ui.C) {}}); err == nil || win != nil {
		t.Errorf("OpenPageWindow(unstarted) = (%#v, %v), want (nil, non-nil err)", win, err)
	}
	if item, err := rt.AddStatusItem(vivaapp.StatusItemConfig{}); err == nil || item != nil {
		t.Errorf("AddStatusItem(unstarted) = (%#v, %v), want (nil, non-nil err)", item, err)
	}
	// Wake with nil or unbound Invalidator is a safe no-op.
	rt.Wake(nil)
	rt.Wake(new(vivaapp.Invalidator))
}

func TestRuntimeWidgetOpenerNilRuntime(t *testing.T) {
	t.Parallel()

	win, err := (runtimeWidgetOpener{}).OpenWindow(vivaapp.Config{}, ui.PageConfig{})
	if !errors.Is(err, ErrNilRuntime) {
		t.Fatalf("OpenWindow err = %v, want %v", err, ErrNilRuntime)
	}
	if win != nil {
		t.Fatalf("OpenWindow returned non-nil handle %#v on error", win)
	}
}
