//go:build darwin

package platform

import "sync"

// darwinPreviewHandleBase offsets synthetic macOS preview handles away from
// zero and small integer literals so they remain visually identifiable in logs
// and tests.
const darwinPreviewHandleBase WindowHandle = 0x10000

// previewWindowState records simulated desktop widget attributes during native
// macOS development previews.
type previewWindowState struct {
	className      string
	exStyle        uintptr
	hasFrameHints  bool
	isClickThrough bool
	isBottomZOrder bool
}

// DesktopManager implements [WidgetWindowManager] on macOS as a race-safe
// preview adapter. It tracks synthetic window handles and simulated extended
// style transitions in memory so full desktop widget workflows run natively on
// macOS without Win32 dependencies.
//
// Its zero value is ready to use. Do not copy a DesktopManager after first use.
type DesktopManager struct {
	mu      sync.Mutex
	nextSeq WindowHandle
	byClass map[string]WindowHandle
	windows map[WindowHandle]previewWindowState
}

// FindWindowByClass returns a deterministic synthetic [WindowHandle] for
// className within this [DesktopManager], creating one on first lookup so macOS
// widget previews exercise the full lifecycle.
func (m *DesktopManager) FindWindowByClass(className string) (WindowHandle, error) {
	if err := validateClassName(className); err != nil {
		return 0, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.ensureMapsLocked()
	if h, ok := m.byClass[className]; ok {
		return h, nil
	}

	m.nextSeq++
	h := darwinPreviewHandleBase + m.nextSeq
	m.byClass[className] = h
	m.windows[h] = previewWindowState{
		className: className,
		exStyle:   WSExNoRedirectionBitmap,
	}
	return h, nil
}

// ApplyWidgetFrameHints records taskbar/Alt+Tab suppression and applies
// [ApplyToolWindowExStyle] to h's simulated extended style.
func (m *DesktopManager) ApplyWidgetFrameHints(h WindowHandle) error {
	if !h.Valid() {
		return ErrInvalidWindowHandle
	}

	m.mu.Lock()
	m.ensureMapsLocked()
	st := m.windows[h]
	st.exStyle = ApplyToolWindowExStyle(st.exStyle)
	st.hasFrameHints = true
	m.windows[h] = st
	m.mu.Unlock()
	return nil
}

// SetClickThrough records click-through state and updates h's simulated
// extended style via [ApplyClickThroughExStyle].
func (m *DesktopManager) SetClickThrough(h WindowHandle, enabled bool) error {
	if !h.Valid() {
		return ErrInvalidWindowHandle
	}

	m.mu.Lock()
	m.ensureMapsLocked()
	st := m.windows[h]
	st.exStyle = ApplyClickThroughExStyle(st.exStyle, enabled)
	st.isClickThrough = enabled
	m.windows[h] = st
	m.mu.Unlock()
	return nil
}

// SendToBottom records desktop-bottom Z-order placement for h.
func (m *DesktopManager) SendToBottom(h WindowHandle) error {
	if !h.Valid() {
		return ErrInvalidWindowHandle
	}

	m.mu.Lock()
	m.ensureMapsLocked()
	st := m.windows[h]
	st.isBottomZOrder = true
	m.windows[h] = st
	m.mu.Unlock()
	return nil
}

func (m *DesktopManager) ensureMapsLocked() {
	if m.byClass == nil {
		m.byClass = make(map[string]WindowHandle, 4)
	}
	if m.windows == nil {
		m.windows = make(map[WindowHandle]previewWindowState, 4)
	}
}

func (m *DesktopManager) previewState(h WindowHandle) (previewWindowState, bool) {
	m.mu.Lock()
	st, ok := m.windows[h]
	m.mu.Unlock()
	return st, ok
}
