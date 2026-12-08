package app

import (
	"errors"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"murmur/internal/tray"
	"murmur/internal/ui/widget"
)

var (
	// ErrNilApplication indicates a nil [*vivaapp.Application] was passed to
	// [VivaRuntime].
	ErrNilApplication = errors.New("app: Viva application is nil")

	// ErrNilRuntime indicates a nil [Runtime] was passed to [Coordinator.Start].
	ErrNilRuntime = errors.New("app: runtime is nil")

	// ErrAlreadyStarted indicates [Coordinator.Start] was called more than once.
	ErrAlreadyStarted = errors.New("app: coordinator already started")
)

// Window abstracts a retained Viva [*vivaapp.Window] for lifecycle management
// and deterministic testing without spawning OS windows.
type Window interface {
	Close()
	Closed() bool
	Hide()
	Show()
	Frame() (gfx.Rect, bool)
}

var _ Window = (*vivaapp.Window)(nil)

// Runtime abstracts the subset of Viva's [*vivaapp.Application] required by
// [Coordinator], enabling full integration testing with deterministic fakes.
type Runtime interface {
	OpenWindow(cfg vivaapp.Config, canvas *gfx.Canvas) (Window, error)
	OpenPageWindow(cfg vivaapp.Config, page ui.PageConfig) (Window, error)
	AddStatusItem(cfg vivaapp.StatusItemConfig) (tray.StatusItemSink, error)
	// Wake triggers inv.Invalidate() so Viva wakes the owning window's OnWake
	// callback on the UI thread without allocating or queuing closures.
	Wake(inv *vivaapp.Invalidator)
	Post(fn func())
	Quit()
}

// appearanceWatcher is optionally implemented by a [Runtime] capable of
// observing live OS appearance / High Contrast transitions on the UI thread.
type appearanceWatcher interface {
	WatchSystemAppearance(changed func()) (stop func())
}

// appearanceProvider is optionally implemented by a [Runtime] capable of
// querying host OS light/dark appearance and pinning native window/control
// appearance on the UI thread.
type appearanceProvider interface {
	SystemAppearance() vivaapp.Appearance
	SetNativeAppearance(vivaapp.Appearance)
}

// VivaRuntime adapts a live [*vivaapp.Application] to [Runtime].
type VivaRuntime struct {
	App *vivaapp.Application
}

var (
	_ Runtime            = (*VivaRuntime)(nil)
	_ appearanceWatcher  = (*VivaRuntime)(nil)
	_ appearanceProvider = (*VivaRuntime)(nil)
)

// NewVivaRuntime wraps a live [*vivaapp.Application] in a [VivaRuntime].
func NewVivaRuntime(application *vivaapp.Application) *VivaRuntime {
	return &VivaRuntime{App: application}
}

// OpenWindow opens a native Viva window backed by cfg and optional canvas.
func (r *VivaRuntime) OpenWindow(cfg vivaapp.Config, canvas *gfx.Canvas) (Window, error) {
	if r == nil || r.App == nil {
		return nil, ErrNilApplication
	}
	win, err := r.App.OpenWindow(cfg, canvas)
	if err != nil || win == nil {
		return nil, err
	}
	return win, nil
}

// OpenPageWindow opens a retained Viva UI page window via [ui.OpenWindow].
func (r *VivaRuntime) OpenPageWindow(cfg vivaapp.Config, page ui.PageConfig) (Window, error) {
	if r == nil || r.App == nil {
		return nil, ErrNilApplication
	}
	win, err := ui.OpenWindow(r.App, cfg, page)
	if err != nil || win == nil {
		return nil, err
	}
	return win, nil
}

// AddStatusItem creates a native taskbar/menu-bar status item on r.App.
func (r *VivaRuntime) AddStatusItem(cfg vivaapp.StatusItemConfig) (tray.StatusItemSink, error) {
	if r == nil || r.App == nil {
		return nil, ErrNilApplication
	}
	item, err := r.App.AddStatusItem(cfg)
	if err != nil || item == nil {
		return nil, err
	}
	return item, nil
}

// Wake calls inv.Invalidate() to schedule a zero-allocation OnWake callback on
// Viva's UI thread for the window owning inv.
func (r *VivaRuntime) Wake(inv *vivaapp.Invalidator) {
	if r == nil || r.App == nil || inv == nil {
		return
	}
	inv.Invalidate()
}

// Post schedules fn to execute on Viva's main event-loop thread.
func (r *VivaRuntime) Post(fn func()) {
	if r == nil || r.App == nil || fn == nil {
		return
	}
	r.App.Post(fn)
}

// Quit requests that Viva close all windows and exit the native event loop.
func (r *VivaRuntime) Quit() {
	if r == nil || r.App == nil {
		return
	}
	r.App.Quit()
}

// WatchSystemAppearance registers changed to run on Viva's event-loop thread
// whenever OS appearance or High Contrast settings change, returning an
// idempotent stop callback.
func (r *VivaRuntime) WatchSystemAppearance(changed func()) (stop func()) {
	if r == nil || r.App == nil || changed == nil {
		return func() {}
	}
	return vivaapp.WatchSystemAppearance(changed)
}

// SystemAppearance reports the host OS appearance preference (light, dark, or
// unknown), returning [vivaapp.AppearanceUnknown] when r or r.App is nil.
func (r *VivaRuntime) SystemAppearance() vivaapp.Appearance {
	if r == nil || r.App == nil {
		return vivaapp.AppearanceUnknown
	}
	return vivaapp.SystemAppearance()
}

// SetNativeAppearance pins native OS window buttons, menus, and dialogs to
// appearance (or restores system-following behavior for
// [vivaapp.AppearanceUnknown]).
func (r *VivaRuntime) SetNativeAppearance(appearance vivaapp.Appearance) {
	if r == nil || r.App == nil {
		return
	}
	vivaapp.SetNativeAppearance(appearance)
}

type runtimeWidgetOpener struct {
	rt Runtime
}

var _ widget.WindowOpener = runtimeWidgetOpener{}

func (o runtimeWidgetOpener) OpenWindow(cfg vivaapp.Config, page ui.PageConfig) (widget.WindowHandle, error) {
	if o.rt == nil {
		return nil, ErrNilRuntime
	}
	win, err := o.rt.OpenPageWindow(cfg, page)
	if err != nil || win == nil {
		return nil, err
	}
	return win, nil
}
