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

	t.Run("invalid class names return ErrInvalidClassName", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name      string
			className string
		}{
			{name: "empty string", className: ""},
			{name: "spaces only", className: "   "},
			{name: "tabs and newline", className: "\t\n"},
			{name: "embedded nul byte", className: "MurmurWidget_CPU\x00extra"},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				mgr := platform.NewDesktopManager()
				h, err := mgr.FindWindowByClass(tc.className)
				if !errors.Is(err, platform.ErrInvalidClassName) {
					t.Fatalf("FindWindowByClass(%q) err = %v, want ErrInvalidClassName", tc.className, err)
				}
				if h.Valid() {
					t.Fatalf("FindWindowByClass(%q) handle = %#x, want invalid 0", tc.className, h)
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
