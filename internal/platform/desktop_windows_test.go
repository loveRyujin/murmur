//go:build windows

package platform

import (
	"errors"
	"testing"
)

func TestWin32ConstantsTwosComplement(t *testing.T) {
	t.Parallel()

	exIdx := gwlExStyle
	ownerIdx := gwlpHwndParent

	if got := int32(uint32(exIdx)); got != -20 {
		t.Fatalf("int32(gwlExStyle) = %d, want -20", got)
	}
	if got := int64(uint64(exIdx)); got != -20 {
		t.Fatalf("int64(gwlExStyle) = %d, want -20", got)
	}
	if got := int32(uint32(ownerIdx)); got != -8 {
		t.Fatalf("int32(gwlpHwndParent) = %d, want -8", got)
	}
	if got := int64(uint64(ownerIdx)); got != -8 {
		t.Fatalf("int64(gwlpHwndParent) = %d, want -8", got)
	}
	if hwndBottom != 1 {
		t.Fatalf("hwndBottom = %d, want 1", hwndBottom)
	}

	const wantBottomFlags = swpNoMove | swpNoSize | swpNoOwnerZOrder | swpNoActivate | swpNoSendChanging
	if swpBottomZFlags != wantBottomFlags {
		t.Fatalf("swpBottomZFlags = %#x, want %#x", swpBottomZFlags, wantBottomFlags)
	}
	if swpFrameFlushFlags&swpFrameChanged == 0 {
		t.Fatalf("swpFrameFlushFlags (%#x) missing SWP_FRAMECHANGED", swpFrameFlushFlags)
	}
}

func TestWindowsDesktopManagerValidationAndLookupMiss(t *testing.T) {
	t.Parallel()

	mgr := NewDesktopManager()

	if _, err := mgr.FindWidgetWindow(""); !errors.Is(err, ErrInvalidWindowTitle) {
		t.Fatalf("FindWidgetWindow(\"\") err = %v, want ErrInvalidWindowTitle", err)
	}
	if _, err := mgr.FindWidgetWindow("MurmurNonExistentWidgetTitle_T1E"); !errors.Is(err, ErrWindowNotFound) {
		t.Fatalf("FindWidgetWindow(non-existent) err = %v, want ErrWindowNotFound", err)
	}

	if err := mgr.ApplyWidgetFrameHints(0); !errors.Is(err, ErrInvalidWindowHandle) {
		t.Fatalf("ApplyWidgetFrameHints(0) err = %v, want ErrInvalidWindowHandle", err)
	}
	if err := mgr.AttachShellOwner(0); !errors.Is(err, ErrInvalidWindowHandle) {
		t.Fatalf("AttachShellOwner(0) err = %v, want ErrInvalidWindowHandle", err)
	}
	if err := mgr.SetClickThrough(0, true); !errors.Is(err, ErrInvalidWindowHandle) {
		t.Fatalf("SetClickThrough(0, true) err = %v, want ErrInvalidWindowHandle", err)
	}
	if err := mgr.SendToBottom(0); !errors.Is(err, ErrInvalidWindowHandle) {
		t.Fatalf("SendToBottom(0) err = %v, want ErrInvalidWindowHandle", err)
	}
}
