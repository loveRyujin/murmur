//go:build windows

package platform

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wsPopup                    uintptr = 0x80000000
	errClassAlreadyExistsWin32         = windows.Errno(1410) // ERROR_CLASS_ALREADY_EXISTS
)

// wndClassExW matches Win32 WNDCLASSEXW in WinUser.h (80 bytes on 64-bit, 48 bytes on 32-bit).
type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

var (
	testKernel32DLL = windows.NewLazySystemDLL("kernel32.dll")

	procGetModuleHandleW = testKernel32DLL.NewProc("GetModuleHandleW")
	procDefWindowProcW   = user32DLL.NewProc("DefWindowProcW")
	procRegisterClassExW = user32DLL.NewProc("RegisterClassExW")
	procUnregisterClassW = user32DLL.NewProc("UnregisterClassW")
	procCreateWindowExW  = user32DLL.NewProc("CreateWindowExW")
	procDestroyWindow    = user32DLL.NewProc("DestroyWindow")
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
	noTopmost := hwndNoTopmost
	if got := int32(uint32(noTopmost)); got != -2 {
		t.Fatalf("int32(hwndNoTopmost) = %d, want -2", got)
	}
	if got := int64(uint64(noTopmost)); got != -2 {
		t.Fatalf("int64(hwndNoTopmost) = %d, want -2", got)
	}

	const wantClearTopmostFlags = swpNoMove | swpNoSize | swpNoRedraw | swpNoOwnerZOrder | swpNoActivate
	if swpClearTopmostFlags != wantClearTopmostFlags {
		t.Fatalf("swpClearTopmostFlags = %#x, want %#x", swpClearTopmostFlags, wantClearTopmostFlags)
	}
	if swpClearTopmostFlags&swpNoRedraw == 0 {
		t.Fatalf("swpClearTopmostFlags (%#x) missing SWP_NOREDRAW", swpClearTopmostFlags)
	}
	if swpClearTopmostFlags&swpNoSendChanging != 0 {
		t.Fatalf("swpClearTopmostFlags (%#x) unexpectedly sets SWP_NOSENDCHANGING", swpClearTopmostFlags)
	}

	const wantBottomFlags = swpNoMove | swpNoSize | swpNoOwnerZOrder | swpNoActivate | swpNoSendChanging
	if swpBottomZFlags != wantBottomFlags {
		t.Fatalf("swpBottomZFlags = %#x, want %#x", swpBottomZFlags, wantBottomFlags)
	}
	if swpFrameFlushFlags&swpFrameChanged == 0 {
		t.Fatalf("swpFrameFlushFlags (%#x) missing SWP_FRAMECHANGED", swpFrameFlushFlags)
	}

	if got := unsafe.Sizeof(winRect{}); got != 16 {
		t.Fatalf("sizeof(winRect) = %d, want 16", got)
	}
	if got := unsafe.Sizeof(monitorInfo{}); got != 40 {
		t.Fatalf("sizeof(monitorInfo) = %d, want 40", got)
	}

	wantWCSize := uintptr(48)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		wantWCSize = 80
	}
	if got := unsafe.Sizeof(wndClassExW{}); got != wantWCSize {
		t.Fatalf("sizeof(wndClassExW) = %d, want %d", got, wantWCSize)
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

// newHiddenPopupFixture registers className using DefWindowProcW (no Go
// callback required) and creates a real hidden top-level WS_POPUP window on a
// locked OS thread. Cleanup runs in LIFO order: DestroyWindow ->
// UnregisterClassW -> UnlockOSThread.
func newHiddenPopupFixture(t *testing.T, className, title string, exStyle uintptr) (WindowHandle, func()) {
	t.Helper()

	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)

	for _, proc := range []*windows.LazyProc{
		procGetModuleHandleW,
		procDefWindowProcW,
		procRegisterClassExW,
		procUnregisterClassW,
		procCreateWindowExW,
		procDestroyWindow,
	} {
		if err := proc.Find(); err != nil {
			t.Fatalf("resolve %s: %v", proc.Name, err)
		}
	}

	classPtr, err := windows.UTF16PtrFromString(className)
	if err != nil {
		t.Fatalf("encode class name %q: %v", className, err)
	}
	titlePtr, err := windows.UTF16PtrFromString(title)
	if err != nil {
		t.Fatalf("encode window title %q: %v", title, err)
	}

	hInstance, _, _ := syscall.SyscallN(procGetModuleHandleW.Addr(), 0)
	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   procDefWindowProcW.Addr(),
		hInstance:     hInstance,
		lpszClassName: classPtr,
	}
	atom, _, regErrno := syscall.SyscallN(procRegisterClassExW.Addr(), uintptr(unsafe.Pointer(&wc)))
	runtime.KeepAlive(classPtr)
	runtime.KeepAlive(&wc)
	if atom == 0 && !errors.Is(regErrno, errClassAlreadyExistsWin32) {
		t.Fatalf("RegisterClassExW(%q) failed: %v", className, regErrno)
	}
	if atom != 0 {
		t.Cleanup(func() {
			_, _, _ = syscall.SyscallN(procUnregisterClassW.Addr(), uintptr(unsafe.Pointer(classPtr)), hInstance)
			runtime.KeepAlive(classPtr)
		})
	}

	hwnd, _, createErrno := syscall.SyscallN(
		procCreateWindowExW.Addr(),
		exStyle,
		uintptr(unsafe.Pointer(classPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		wsPopup,
		0,
		0,
		64,
		64,
		0,
		0,
		hInstance,
		0,
	)
	runtime.KeepAlive(classPtr)
	runtime.KeepAlive(titlePtr)
	if hwnd == 0 {
		t.Fatalf("CreateWindowExW(%q, %q, exStyle=%#x) failed: %v", className, title, exStyle, createErrno)
	}

	var destroyed bool
	destroy := func() {
		if destroyed {
			return
		}
		destroyed = true
		ok, _, errno := syscall.SyscallN(procDestroyWindow.Addr(), hwnd)
		if ok == 0 && windows.IsWindow(windows.HWND(hwnd)) {
			t.Errorf("DestroyWindow(%#x) failed: %v", hwnd, errno)
		}
	}
	t.Cleanup(destroy)

	return WindowHandle(hwnd), destroy
}

func TestWindowsDesktopManager_RealWindowFixture(t *testing.T) {
	pid := os.Getpid()
	mgr := NewDesktopManager()

	t.Run("viva directcomposition widget lookup style round-trip and nrb preservation", func(t *testing.T) {
		title := fmt.Sprintf("MurmurTest_NRB_%d", pid)
		h, _ := newHiddenPopupFixture(t, vivaWindowClass, title, WSExNoRedirectionBitmap|WSExAppWindow)

		if windows.IsWindowVisible(windows.HWND(h)) {
			t.Fatal("fixture window unexpectedly visible")
		}

		found, err := mgr.FindWidgetWindow(title)
		if err != nil {
			t.Fatalf("FindWidgetWindow(%q) err = %v, want nil", title, err)
		}
		if found != h {
			t.Fatalf("FindWidgetWindow(%q) = %#x, want %#x", title, found, h)
		}

		if err := mgr.ApplyWidgetFrameHints(h); err != nil {
			t.Fatalf("ApplyWidgetFrameHints err = %v", err)
		}
		ex, err := getWindowLongPtr(h, gwlExStyle)
		if err != nil {
			t.Fatalf("getWindowLongPtr after ApplyWidgetFrameHints: %v", err)
		}
		const wantFramedMask = WSExNoRedirectionBitmap | WSExToolWindow | WSExNoActivate
		if ex&wantFramedMask != wantFramedMask {
			t.Fatalf("exStyle after ApplyWidgetFrameHints = %#x, missing %#x", ex, wantFramedMask)
		}
		if ex&WSExAppWindow != 0 {
			t.Fatalf("exStyle after ApplyWidgetFrameHints = %#x, WSExAppWindow still set", ex)
		}
		if windows.IsWindowVisible(windows.HWND(h)) {
			t.Fatal("ApplyWidgetFrameHints unexpectedly showed a hidden window")
		}

		// Second call must be idempotent.
		if err := mgr.ApplyWidgetFrameHints(h); err != nil {
			t.Fatalf("second ApplyWidgetFrameHints err = %v", err)
		}

		if err := mgr.SetClickThrough(h, true); err != nil {
			t.Fatalf("SetClickThrough(true) err = %v", err)
		}
		ex, err = getWindowLongPtr(h, gwlExStyle)
		if err != nil {
			t.Fatalf("getWindowLongPtr after SetClickThrough(true): %v", err)
		}
		const wantLockedMask = wantFramedMask | WSExLayered | WSExTransparent
		if ex&wantLockedMask != wantLockedMask {
			t.Fatalf("exStyle after SetClickThrough(true) = %#x, missing %#x", ex, wantLockedMask)
		}

		if err := mgr.SetClickThrough(h, false); err != nil {
			t.Fatalf("SetClickThrough(false) err = %v", err)
		}
		ex, err = getWindowLongPtr(h, gwlExStyle)
		if err != nil {
			t.Fatalf("getWindowLongPtr after SetClickThrough(false): %v", err)
		}
		if ex&(WSExLayered|WSExTransparent) != 0 {
			t.Fatalf("exStyle after SetClickThrough(false) = %#x, click-through bits still set", ex)
		}
		if ex&wantFramedMask != wantFramedMask {
			t.Fatalf("exStyle after SetClickThrough(false) = %#x, lost base/NRB bits %#x", ex, wantFramedMask)
		}

		if err := mgr.SendToBottom(h); err != nil {
			t.Fatalf("SendToBottom err = %v", err)
		}
	})

	t.Run("redirected fallback window enforces layered opaque alpha", func(t *testing.T) {
		title := fmt.Sprintf("MurmurTest_Fallback_%d", pid)
		h, _ := newHiddenPopupFixture(t, vivaWindowClass, title, 0)

		if err := mgr.ApplyWidgetFrameHints(h); err != nil {
			t.Fatalf("ApplyWidgetFrameHints err = %v", err)
		}
		if err := mgr.SetClickThrough(h, true); err != nil {
			t.Fatalf("SetClickThrough(true) on non-NRB window err = %v", err)
		}
		if err := mgr.SetClickThrough(h, true); err != nil {
			t.Fatalf("idempotent SetClickThrough(true) on non-NRB window err = %v", err)
		}
		ex, err := getWindowLongPtr(h, gwlExStyle)
		if err != nil {
			t.Fatalf("getWindowLongPtr: %v", err)
		}
		if ex&(WSExLayered|WSExTransparent) != (WSExLayered | WSExTransparent) {
			t.Fatalf("exStyle = %#x, want layered|transparent set", ex)
		}
		if err := mgr.SetClickThrough(h, false); err != nil {
			t.Fatalf("SetClickThrough(false) err = %v", err)
		}
	})

	t.Run("owner attachment and shell owner semantics", func(t *testing.T) {
		ownerTitle := fmt.Sprintf("MurmurTest_Owner_%d", pid)
		widgetTitle := fmt.Sprintf("MurmurTest_Owned_%d", pid)
		ownerH, _ := newHiddenPopupFixture(t, vivaWindowClass, ownerTitle, 0)
		widgetH, _ := newHiddenPopupFixture(t, vivaWindowClass, widgetTitle, WSExNoRedirectionBitmap)

		if err := setOwnerWindow(widgetH, ownerH, 0); err != nil {
			t.Fatalf("setOwnerWindow err = %v", err)
		}
		gotOwner, err := getWindowLongPtr(widgetH, gwlpHwndParent)
		if err != nil {
			t.Fatalf("getWindowLongPtr(GWLP_HWNDPARENT): %v", err)
		}
		if WindowHandle(gotOwner) != ownerH {
			t.Fatalf("owner = %#x, want %#x", gotOwner, ownerH)
		}
		if err := setOwnerWindow(widgetH, ownerH, gotOwner); err != nil {
			t.Fatalf("idempotent setOwnerWindow err = %v", err)
		}

		shell := WindowHandle(windows.GetShellWindow())
		err = mgr.AttachShellOwner(widgetH)
		if !shell.Valid() || !windows.IsWindow(windows.HWND(shell)) {
			if !errors.Is(err, ErrShellOwnerUnavailable) {
				t.Fatalf("AttachShellOwner without active shell err = %v, want ErrShellOwnerUnavailable", err)
			}
		} else {
			if err != nil {
				t.Fatalf("AttachShellOwner with active shell %#x err = %v", shell, err)
			}
			gotShell, readErr := getWindowLongPtr(widgetH, gwlpHwndParent)
			if readErr != nil {
				t.Fatalf("getWindowLongPtr after AttachShellOwner: %v", readErr)
			}
			if WindowHandle(gotShell) != shell {
				t.Fatalf("shell owner = %#x, want %#x", gotShell, shell)
			}
		}
	})

	t.Run("send to bottom clears WS_EX_TOPMOST on notification-style widget", func(t *testing.T) {
		title := fmt.Sprintf("MurmurTest_Topmost_%d", pid)
		const initialEx = WSExTopmost | WSExToolWindow | WSExNoActivate | WSExNoRedirectionBitmap
		h, _ := newHiddenPopupFixture(t, vivaWindowClass, title, initialEx)

		beforeEx, err := getWindowLongPtr(h, gwlExStyle)
		if err != nil {
			t.Fatalf("getWindowLongPtr before SendToBottom: %v", err)
		}
		if beforeEx&WSExTopmost == 0 {
			t.Fatalf("fixture exStyle = %#x, expected initial WS_EX_TOPMOST set", beforeEx)
		}

		if err := mgr.SendToBottom(h); err != nil {
			t.Fatalf("SendToBottom err = %v", err)
		}

		afterEx, err := getWindowLongPtr(h, gwlExStyle)
		if err != nil {
			t.Fatalf("getWindowLongPtr after SendToBottom: %v", err)
		}
		if afterEx&WSExTopmost != 0 {
			t.Fatalf("exStyle after SendToBottom = %#x, WS_EX_TOPMOST still set", afterEx)
		}
		const wantPreserved = WSExToolWindow | WSExNoActivate | WSExNoRedirectionBitmap
		if afterEx&wantPreserved != wantPreserved {
			t.Fatalf("exStyle after SendToBottom = %#x, lost preserved bits %#x", afterEx, wantPreserved)
		}
	})

	t.Run("destroyed window handle fails deterministically across all operations", func(t *testing.T) {
		title := fmt.Sprintf("MurmurTest_Stale_%d", pid)
		staleH, destroy := newHiddenPopupFixture(t, vivaWindowClass, title, WSExNoRedirectionBitmap)

		found, err := mgr.FindWidgetWindow(title)
		if err != nil || found != staleH {
			t.Fatalf("FindWidgetWindow(%q) = (%#x, %v), want (%#x, nil)", title, found, err, staleH)
		}

		destroy()
		if windows.IsWindow(windows.HWND(staleH)) {
			t.Fatalf("destroyed handle %#x still reported as live window", staleH)
		}

		if _, err := mgr.FindWidgetWindow(title); !errors.Is(err, ErrWindowNotFound) {
			t.Fatalf("FindWidgetWindow(destroyed) err = %v, want ErrWindowNotFound", err)
		}
		if err := mgr.ApplyWidgetFrameHints(staleH); err == nil {
			t.Fatal("ApplyWidgetFrameHints(stale) unexpectedly succeeded")
		}
		if err := mgr.AttachShellOwner(staleH); err == nil {
			t.Fatal("AttachShellOwner(stale) unexpectedly succeeded")
		}
		if err := mgr.SetClickThrough(staleH, true); err == nil {
			t.Fatal("SetClickThrough(stale, true) unexpectedly succeeded")
		}
		if err := mgr.SetClickThrough(staleH, false); err == nil {
			t.Fatal("SetClickThrough(stale, false) unexpectedly succeeded")
		}
		if err := mgr.SendToBottom(staleH); err == nil {
			t.Fatal("SendToBottom(stale) unexpectedly succeeded")
		}
		if err := ensureLayeredOpaqueFallback(staleH); err == nil {
			t.Fatal("ensureLayeredOpaqueFallback(stale) unexpectedly succeeded")
		}
	})
}

func TestWindowsPrimaryWorkArea(t *testing.T) {
	t.Parallel()

	area, ok := PrimaryWorkArea()
	if !ok {
		t.Fatal("PrimaryWorkArea() ok = false, want true on Windows")
	}
	if area.Width <= 0 || area.Height <= 0 {
		t.Fatalf("PrimaryWorkArea() size = %dx%d, want > 0", area.Width, area.Height)
	}
	if area.Scale < 1 {
		t.Fatalf("PrimaryWorkArea() scale = %v, want >= 1", area.Scale)
	}
}
