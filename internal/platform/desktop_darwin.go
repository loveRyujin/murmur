//go:build darwin

package platform

import (
	"fmt"
	"sync"
)

// darwinPreviewHandleBase offsets synthetic macOS preview handles away from
// zero and small integer literals so they remain visually identifiable in logs
// and tests.
const darwinPreviewHandleBase WindowHandle = 0x10000

// previewWindowState records simulated desktop widget attributes during native
// macOS development previews.
type previewWindowState struct {
	title          string
	exStyle        uintptr
	hasFrameHints  bool
	hasShellOwner  bool
	isClickThrough bool
	isBottomZOrder bool
}

// DesktopManager implements [WidgetWindowManager] on macOS as a race-safe
// preview adapter. It tracks synthetic window handles keyed by unique widget
// title and records simulated extended style transitions in memory so desktop
// widget lifecycles run natively during macOS development previews.
//
// Note: macOS preview handles track logical widget state without mutating native
// Cocoa NSWindow levels or mouse-event hit-testing.
//
// Note: macOS preview handles track logical widget state without mutating native
// Cocoa NSWindow levels or mouse-event hit-testing.
//
// Its zero value is ready to use. Do not copy a DesktopManager after first use.
type DesktopManager struct {
	mu      sync.Mutex
	nextSeq WindowHandle
	byTitle map[string]WindowHandle
	windows map[WindowHandle]previewWindowState
}

// FindWidgetWindow returns a deterministic synthetic [WindowHandle] for title
// within this [DesktopManager], creating one on first lookup so macOS widget
// previews exercise the full lifecycle.
func (m *DesktopManager) FindWidgetWindow(title string) (WindowHandle, error) {
	if err := validateWindowTitle(title); err != nil {
		return 0, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.byTitle == nil {
		m.byTitle = make(map[string]WindowHandle, 4)
	}
	if m.windows == nil {
		m.windows = make(map[WindowHandle]previewWindowState, 4)
	}
	if h, ok := m.byTitle[title]; ok {
		return h, nil
	}

	m.nextSeq++
	h := darwinPreviewHandleBase + m.nextSeq
	m.byTitle[title] = h
	m.windows[h] = previewWindowState{
		title:   title,
		exStyle: WSExNoRedirectionBitmap,
	}
	return h, nil
}

// ApplyWidgetFrameHints records taskbar/Alt+Tab suppression and applies
// [ApplyToolWindowExStyle] to h's simulated extended style. Returns
// [ErrInvalidWindowHandle] if h is zero or was not issued by [DesktopManager.FindWidgetWindow].
func (m *DesktopManager) ApplyWidgetFrameHints(h WindowHandle) error {
	if !h.Valid() {
		return ErrInvalidWindowHandle
	}

	m.mu.Lock()
	st, ok := m.windows[h]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("%w: unregistered preview handle %#x", ErrInvalidWindowHandle, h)
	}
	st.exStyle = ApplyToolWindowExStyle(st.exStyle)
	st.hasFrameHints = true
	m.windows[h] = st
	m.mu.Unlock()
	return nil
}

// AttachShellOwner records shell-owner association for h during macOS previews.
// Returns [ErrInvalidWindowHandle] if h is zero or was not issued by
// [DesktopManager.FindWidgetWindow].
func (m *DesktopManager) AttachShellOwner(h WindowHandle) error {
	if !h.Valid() {
		return ErrInvalidWindowHandle
	}

	m.mu.Lock()
	st, ok := m.windows[h]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("%w: unregistered preview handle %#x", ErrInvalidWindowHandle, h)
	}
	st.hasShellOwner = true
	m.windows[h] = st
	m.mu.Unlock()
	return nil
}

// SetClickThrough records click-through state and updates h's simulated
// extended style via [ApplyClickThroughExStyle]. Returns [ErrInvalidWindowHandle]
// if h is zero or was not issued by [DesktopManager.FindWidgetWindow].
func (m *DesktopManager) SetClickThrough(h WindowHandle, enabled bool) error {
	if !h.Valid() {
		return ErrInvalidWindowHandle
	}

	m.mu.Lock()
	st, ok := m.windows[h]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("%w: unregistered preview handle %#x", ErrInvalidWindowHandle, h)
	}
	st.exStyle = ApplyClickThroughExStyle(st.exStyle, enabled)
	st.isClickThrough = enabled
	m.windows[h] = st
	m.mu.Unlock()
	return nil
}

// SendToBottom records desktop-bottom Z-order placement for h. Returns
// [ErrInvalidWindowHandle] if h is zero or was not issued by
// [DesktopManager.FindWidgetWindow].
func (m *DesktopManager) SendToBottom(h WindowHandle) error {
	if !h.Valid() {
		return ErrInvalidWindowHandle
	}

	m.mu.Lock()
	st, ok := m.windows[h]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("%w: unregistered preview handle %#x", ErrInvalidWindowHandle, h)
	}
	st.isBottomZOrder = true
	m.windows[h] = st
	m.mu.Unlock()
	return nil
}

func (m *DesktopManager) previewState(h WindowHandle) (previewWindowState, bool) {
	m.mu.Lock()
	st, ok := m.windows[h]
	m.mu.Unlock()
	return st, ok
}
