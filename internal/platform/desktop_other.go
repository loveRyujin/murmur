//go:build !windows && !darwin

package platform

import (
	"fmt"
	"sync"
)

const fallbackPreviewHandleBase WindowHandle = 0x20000

// DesktopManager provides a safe no-op [WidgetWindowManager] fallback on
// non-Windows, non-macOS targets so cross-builds and headless test suites
// succeed cleanly everywhere.
//
// Its zero value is ready to use. Do not copy a DesktopManager after first use.
type DesktopManager struct {
	mu      sync.Mutex
	nextSeq WindowHandle
	byTitle map[string]WindowHandle
	known   map[WindowHandle]struct{}
}

// FindWidgetWindow validates title and returns a deterministic synthetic
// [WindowHandle].
func (m *DesktopManager) FindWidgetWindow(title string) (WindowHandle, error) {
	if err := validateWindowTitle(title); err != nil {
		return 0, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.byTitle == nil {
		m.byTitle = make(map[string]WindowHandle, 4)
	}
	if m.known == nil {
		m.known = make(map[WindowHandle]struct{}, 4)
	}
	if h, ok := m.byTitle[title]; ok {
		return h, nil
	}
	m.nextSeq++
	h := fallbackPreviewHandleBase + m.nextSeq
	m.byTitle[title] = h
	m.known[h] = struct{}{}
	return h, nil
}

// ApplyWidgetFrameHints validates h and succeeds as a no-op.
func (m *DesktopManager) ApplyWidgetFrameHints(h WindowHandle) error {
	return m.validateKnownHandle(h)
}

// AttachShellOwner validates h and succeeds as a no-op.
func (m *DesktopManager) AttachShellOwner(h WindowHandle) error {
	return m.validateKnownHandle(h)
}

// SetClickThrough validates h and succeeds as a no-op.
func (m *DesktopManager) SetClickThrough(h WindowHandle, _ bool) error {
	return m.validateKnownHandle(h)
}

// SendToBottom validates h and succeeds as a no-op.
func (m *DesktopManager) SendToBottom(h WindowHandle) error {
	return m.validateKnownHandle(h)
}

func (m *DesktopManager) validateKnownHandle(h WindowHandle) error {
	if !h.Valid() {
		return ErrInvalidWindowHandle
	}
	m.mu.Lock()
	_, ok := m.known[h]
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("%w: unregistered fallback handle %#x", ErrInvalidWindowHandle, h)
	}
	return nil
}
