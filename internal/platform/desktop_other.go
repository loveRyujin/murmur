//go:build !windows && !darwin

package platform

import "sync"

const fallbackPreviewHandleBase WindowHandle = 0x20000

// DesktopManager provides a safe no-op [WidgetWindowManager] fallback on
// non-Windows, non-macOS targets so cross-builds and headless test suites
// succeed cleanly everywhere.
//
// Its zero value is ready to use. Do not copy a DesktopManager after first use.
type DesktopManager struct {
	mu      sync.Mutex
	nextSeq WindowHandle
	byClass map[string]WindowHandle
}

// FindWindowByClass validates className and returns a deterministic synthetic
// [WindowHandle].
func (m *DesktopManager) FindWindowByClass(className string) (WindowHandle, error) {
	if err := validateClassName(className); err != nil {
		return 0, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.byClass == nil {
		m.byClass = make(map[string]WindowHandle, 4)
	}
	if h, ok := m.byClass[className]; ok {
		return h, nil
	}
	m.nextSeq++
	h := fallbackPreviewHandleBase + m.nextSeq
	m.byClass[className] = h
	return h, nil
}

// ApplyWidgetFrameHints validates h and succeeds as a no-op.
func (m *DesktopManager) ApplyWidgetFrameHints(h WindowHandle) error {
	if !h.Valid() {
		return ErrInvalidWindowHandle
	}
	return nil
}

// SetClickThrough validates h and succeeds as a no-op.
func (m *DesktopManager) SetClickThrough(h WindowHandle, _ bool) error {
	if !h.Valid() {
		return ErrInvalidWindowHandle
	}
	return nil
}

// SendToBottom validates h and succeeds as a no-op.
func (m *DesktopManager) SendToBottom(h WindowHandle) error {
	if !h.Valid() {
		return ErrInvalidWindowHandle
	}
	return nil
}
