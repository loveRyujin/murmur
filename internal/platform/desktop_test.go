package platform_test

import (
	"errors"
	"testing"

	"murmur/internal/platform"
)

func TestWindowHandle_Valid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		handle   platform.WindowHandle
		expected bool
	}{
		{name: "zero handle is invalid", handle: 0, expected: false},
		{name: "unit handle is valid", handle: 1, expected: true},
		{name: "synthetic preview handle is valid", handle: 0x10001, expected: true},
		{name: "max uintptr handle is valid", handle: ^platform.WindowHandle(0), expected: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.handle.Valid(); got != tt.expected {
				t.Fatalf("WindowHandle(%#x).Valid() = %v, want %v", tt.handle, got, tt.expected)
			}
		})
	}
}

func TestDesktopManager_InvalidInputs(t *testing.T) {
	t.Parallel()

	t.Run("invalid window titles return ErrInvalidWindowTitle", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name  string
			title string
		}{
			{name: "empty string", title: ""},
			{name: "spaces only", title: "   "},
			{name: "tabs and newline", title: "\t\n"},
			{name: "embedded nul byte", title: "MurmurWidget_CPU\x00extra"},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				mgr := platform.NewDesktopManager()
				h, err := mgr.FindWidgetWindow(tc.title)
				if !errors.Is(err, platform.ErrInvalidWindowTitle) {
					t.Fatalf("FindWidgetWindow(%q) err = %v, want ErrInvalidWindowTitle", tc.title, err)
				}
				if h.Valid() {
					t.Fatalf("FindWidgetWindow(%q) handle = %#x, want invalid 0", tc.title, h)
				}
			})
		}
	})

	t.Run("zero window handle returns ErrInvalidWindowHandle across all operations", func(t *testing.T) {
		t.Parallel()

		var zeroMgr platform.DesktopManager
		managers := []struct {
			name string
			mgr  platform.WidgetWindowManager
		}{
			{name: "constructed manager", mgr: platform.NewDesktopManager()},
			{name: "zero-value manager", mgr: &zeroMgr},
		}

		for _, item := range managers {
			t.Run(item.name, func(t *testing.T) {
				var invalid platform.WindowHandle
				if err := item.mgr.ApplyWidgetFrameHints(invalid); !errors.Is(err, platform.ErrInvalidWindowHandle) {
					t.Fatalf("ApplyWidgetFrameHints(0) err = %v, want ErrInvalidWindowHandle", err)
				}
				if err := item.mgr.AttachShellOwner(invalid); !errors.Is(err, platform.ErrInvalidWindowHandle) {
					t.Fatalf("AttachShellOwner(0) err = %v, want ErrInvalidWindowHandle", err)
				}
				if err := item.mgr.SetClickThrough(invalid, true); !errors.Is(err, platform.ErrInvalidWindowHandle) {
					t.Fatalf("SetClickThrough(0, true) err = %v, want ErrInvalidWindowHandle", err)
				}
				if err := item.mgr.SetClickThrough(invalid, false); !errors.Is(err, platform.ErrInvalidWindowHandle) {
					t.Fatalf("SetClickThrough(0, false) err = %v, want ErrInvalidWindowHandle", err)
				}
				if err := item.mgr.SendToBottom(invalid); !errors.Is(err, platform.ErrInvalidWindowHandle) {
					t.Fatalf("SendToBottom(0) err = %v, want ErrInvalidWindowHandle", err)
				}
			})
		}
	})
}
