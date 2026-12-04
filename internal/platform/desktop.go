// Package platform isolates operating-system window management patches behind
// pure-Go, CGO-free build-tagged adapters.
//
// In Murmur's architecture, Viva owns window creation and Direct3D 11 / Metal
// rendering, while this package patches frameless desktop widget windows with
// native shell hints: hiding taskbar and Alt+Tab entries, toggling mouse
// click-through hit-testing, and keeping widgets at the bottom of the desktop
// Z-order without breaking Windows 11 24H2 DirectComposition Acrylic/Mica
// backdrops.
//
// All [WidgetWindowManager] operations must be invoked on the Viva UI main
// thread (for example inside app.Config.OnWake or an Invalidator.Post callback).
package platform

import (
	"errors"
	"fmt"
	"strings"
)

var (
	// ErrInvalidWindowHandle indicates a zero, uninitialized, or unrecognized
	// [WindowHandle].
	ErrInvalidWindowHandle = errors.New("platform: invalid window handle")

	// ErrInvalidWindowTitle indicates an empty, whitespace-only, or
	// NUL-containing widget window title.
	ErrInvalidWindowTitle = errors.New("platform: invalid window title")

	// ErrWindowNotFound indicates no top-level widget window with the requested
	// title belongs to the current process.
	ErrWindowNotFound = errors.New("platform: window not found")
)

// WindowHandle is an opaque, platform-native top-level window handle (an HWND
// on Windows, or a synthetic preview handle on non-Windows platforms).
//
// The zero value is invalid.
type WindowHandle uintptr

// Valid reports whether h holds a non-zero window handle.
func (h WindowHandle) Valid() bool {
	return h != 0
}

// WidgetWindowManager patches frameless Viva desktop widget windows with
// platform-specific shell integration hints.
type WidgetWindowManager interface {
	// FindWidgetWindow locates a top-level Viva window belonging to the current
	// process (os.Getpid()) whose window title matches title exactly (for
	// example, app.Config{Title: "MurmurWidget_CPU"}).
	//
	// Each desktop widget must be opened with a distinct Config.Title because
	// Viva v0.6.10 registers a single shared Win32 class ("VivaNativeWindow")
	// for all windows in the process.
	FindWidgetWindow(title string) (WindowHandle, error)

	// ApplyWidgetFrameHints hides h from the taskbar and Alt+Tab switcher. On
	// Windows, if h is already visible when its extended style changes, the
	// window is briefly hidden and re-shown without activation so Explorer
	// removes any taskbar button immediately.
	ApplyWidgetFrameHints(h WindowHandle) error

	// SetClickThrough toggles mouse hit-test pass-through on h. When enabled is
	// true, mouse events pass 100% through to underlying desktop icons or
	// application windows; when false, normal interactive hit-testing and
	// dragging are restored.
	SetClickThrough(h WindowHandle, enabled bool) error

	// SendToBottom places h at the bottom of the normal top-level Z-order
	// without stealing focus or reparenting the window as a child of Progman
	// (preserving Windows 11 24H2 DWM Acrylic/Mica backdrops).
	//
	// SendToBottom is a one-shot Z-order adjustment rather than a persistent OS
	// pin; callers should re-invoke it after initial show, drag completion, or
	// unlocking click-through.
	SendToBottom(h WindowHandle) error
}

var _ WidgetWindowManager = (*DesktopManager)(nil)

// NewDesktopManager returns a ready-to-use platform [DesktopManager].
func NewDesktopManager() *DesktopManager {
	return &DesktopManager{}
}

// validateWindowTitle ensures title is non-empty and free of embedded NUL bytes
// before passing it to OS window lookup routines.
func validateWindowTitle(title string) error {
	if strings.TrimSpace(title) == "" {
		return fmt.Errorf("%w: empty window title", ErrInvalidWindowTitle)
	}
	if strings.IndexByte(title, 0) >= 0 {
		return fmt.Errorf("%w: contains nul byte", ErrInvalidWindowTitle)
	}
	return nil
}
