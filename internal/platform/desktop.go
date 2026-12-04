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
// All [WidgetWindowManager] operations should be invoked on the Viva UI main
// thread (for example inside app.Config.OnWake or an Invalidator.Post callback).
package platform

import (
	"errors"
	"fmt"
	"strings"
)

var (
	// ErrInvalidWindowHandle indicates a zero or uninitialized [WindowHandle].
	ErrInvalidWindowHandle = errors.New("platform: invalid window handle")

	// ErrInvalidClassName indicates an empty, whitespace-only, or NUL-containing
	// window class name.
	ErrInvalidClassName = errors.New("platform: invalid window class name")

	// ErrWindowNotFound indicates no top-level window with the requested class
	// name belongs to the current process.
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
	// FindWindowByClass locates a top-level window belonging to the current
	// process (os.Getpid()) whose window class name matches className
	// (for example, "MurmurWidget_CPU").
	FindWindowByClass(className string) (WindowHandle, error)

	// ApplyWidgetFrameHints hides h from the taskbar and Alt+Tab switcher and
	// associates it with the desktop shell owner where supported so "Show
	// Desktop" (Win+D) does not minimize the widget.
	ApplyWidgetFrameHints(h WindowHandle) error

	// SetClickThrough toggles mouse hit-test pass-through on h. When enabled is
	// true, mouse events pass 100% through to underlying desktop icons or
	// application windows; when false, normal interactive hit-testing and
	// dragging are restored.
	SetClickThrough(h WindowHandle, enabled bool) error

	// SendToBottom places h at the bottom of the normal top-level Z-order
	// without stealing focus or reparenting the window as a child of Progman
	// (preserving Windows 11 24H2 DWM Acrylic/Mica backdrops).
	SendToBottom(h WindowHandle) error
}

var _ WidgetWindowManager = (*DesktopManager)(nil)

// NewDesktopManager returns a ready-to-use platform [DesktopManager].
func NewDesktopManager() *DesktopManager {
	return &DesktopManager{}
}

// validateClassName ensures className is non-empty and free of embedded NUL
// bytes before passing it to OS window lookup routines.
func validateClassName(className string) error {
	if strings.TrimSpace(className) == "" {
		return fmt.Errorf("%w: empty class name", ErrInvalidClassName)
	}
	if strings.IndexByte(className, 0) >= 0 {
		return fmt.Errorf("%w: contains nul byte", ErrInvalidClassName)
	}
	return nil
}
