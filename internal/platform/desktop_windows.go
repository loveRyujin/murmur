//go:build windows

package platform

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Win32 window-manager constants from WinUser.h.
const (
	// Negative GetWindowLongPtrW / SetWindowLongPtrW indices represented via
	// two's-complement bitwise inversion (~19 == -20, ~7 == -8) so they remain
	// valid uintptr constants across 64-bit (amd64/arm64) and 32-bit targets.
	gwlExStyle     uintptr = ^uintptr(19) // GWL_EXSTYLE (-20)
	gwlpHwndParent uintptr = ^uintptr(7)  // GWLP_HWNDPARENT (-8)

	// SetWindowPos z-order target for desktop-bottom placement.
	hwndBottom uintptr = 1 // HWND_BOTTOM (1)

	// SetWindowPos flags.
	swpNoSize         uintptr = 0x0001 // SWP_NOSIZE
	swpNoMove         uintptr = 0x0002 // SWP_NOMOVE
	swpNoZOrder       uintptr = 0x0004 // SWP_NOZORDER
	swpNoActivate     uintptr = 0x0010 // SWP_NOACTIVATE
	swpFrameChanged   uintptr = 0x0020 // SWP_FRAMECHANGED
	swpNoOwnerZOrder  uintptr = 0x0200 // SWP_NOOWNERZORDER
	swpNoSendChanging uintptr = 0x0400 // SWP_NOSENDCHANGING

	swpFrameFlushFlags = swpNoMove | swpNoSize | swpNoZOrder | swpNoOwnerZOrder | swpNoActivate | swpFrameChanged
	swpBottomZFlags    = swpNoMove | swpNoSize | swpNoActivate | swpNoSendChanging

	// SetLayeredWindowAttributes flags for non-DirectComposition fallback windows.
	lwaAlpha uintptr = 0x00000002 // LWA_ALPHA

	// Upper bound on FindWindowExW iterations so concurrent Z-order churn in
	// external processes cannot cause an unbounded loop.
	maxWindowScanIterations = 4096
)

var (
	user32DLL   = windows.NewLazySystemDLL("user32.dll")
	kernel32DLL = windows.NewLazySystemDLL("kernel32.dll")

	procFindWindowExW              = user32DLL.NewProc("FindWindowExW")
	procGetWindowLongPtrW          = user32DLL.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW          = user32DLL.NewProc("SetWindowLongPtrW")
	procGetWindowLongW             = user32DLL.NewProc("GetWindowLongW")
	procSetWindowLongW             = user32DLL.NewProc("SetWindowLongW")
	procSetWindowPos               = user32DLL.NewProc("SetWindowPos")
	procSetLayeredWindowAttributes = user32DLL.NewProc("SetLayeredWindowAttributes")
	procIsWindow                   = user32DLL.NewProc("IsWindow")

	procSetLastError = kernel32DLL.NewProc("SetLastError")
)

// DesktopManager implements [WidgetWindowManager] on Windows using pure-Go
// user32.dll calls (CGO_ENABLED=0) compatible with Windows 11 24H2 DWM
// DirectComposition Acrylic and Mica backdrops.
//
// Its zero value is ready to use.
type DesktopManager struct{}

var _ WidgetWindowManager = (*DesktopManager)(nil)

// NewDesktopManager returns a ready-to-use [DesktopManager].
func NewDesktopManager() *DesktopManager {
	return &DesktopManager{}
}

// FindWindowByClass locates a top-level HWND belonging to the current process
// (os.Getpid()) whose registered Win32 window class matches className.
func (m *DesktopManager) FindWindowByClass(className string) (WindowHandle, error) {
	if err := validateClassNameWin(className); err != nil {
		return 0, err
	}
	classPtr, err := windows.UTF16PtrFromString(className)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInvalidClassName, err)
	}
	if err := procFindWindowExW.Find(); err != nil {
		return 0, fmt.Errorf("platform: resolve findwindowexw: %w", err)
	}

	currentPID := uint32(os.Getpid())
	var childAfter uintptr
	for range maxWindowScanIterations {
		hwnd, _, _ := syscall.SyscallN(
			procFindWindowExW.Addr(),
			0,
			childAfter,
			uintptr(unsafe.Pointer(classPtr)),
			0,
		)
		runtime.KeepAlive(classPtr)
		if hwnd == 0 {
			break
		}

		var pid uint32
		tid, _ := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
		if tid != 0 && pid == currentPID {
			return WindowHandle(hwnd), nil
		}
		childAfter = hwnd
	}

	return 0, fmt.Errorf("%w: class %q (pid %d)", ErrWindowNotFound, className, currentPID)
}

// ApplyWidgetFrameHints suppresses taskbar and Alt+Tab visibility via
// WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE (clearing WS_EX_APPWINDOW) and associates
// the top-level widget's owner (GWLP_HWNDPARENT) with the Explorer shell host
// window when available so Win+D ("Show Desktop") does not minimize it.
//
// Windows 11 24H2 DWM note: this method deliberately NEVER calls SetParent to
// Progman or WorkerW. Reparenting converts a popup into a child window and
// disables Direct3D 11 + DirectComposition system Acrylic/Mica backdrops.
func (m *DesktopManager) ApplyWidgetFrameHints(h WindowHandle) error {
	if !h.Valid() {
		return ErrInvalidWindowHandle
	}

	exStyle, err := getWindowLongPtr(h, gwlExStyle)
	if err != nil {
		return fmt.Errorf("platform: get window exstyle: %w", err)
	}

	nextExStyle := ApplyToolWindowExStyle(exStyle)
	if nextExStyle != exStyle {
		if _, err := setWindowLongPtr(h, gwlExStyle, nextExStyle); err != nil {
			return fmt.Errorf("platform: set toolwindow exstyle: %w", err)
		}
		if err := flushWindowFrame(h); err != nil {
			return fmt.Errorf("platform: flush toolwindow frame: %w", err)
		}
	}

	// Best-effort shell owner association: keeps the widget above the desktop
	// wallpaper (Progman) and resistant to Win+D minimize while remaining a true
	// top-level window for DWM Acrylic/Mica.
	shell := uintptr(windows.GetShellWindow())
	if shell != 0 && shell != uintptr(h) && isWindow(shell) {
		currentOwner, err := getWindowLongPtr(h, gwlpHwndParent)
		if err != nil {
			return fmt.Errorf("platform: get window owner: %w", err)
		}
		if currentOwner != shell {
			if _, err := setWindowLongPtr(h, gwlpHwndParent, shell); err != nil && !isWindow(uintptr(h)) {
				return fmt.Errorf("platform: set shell owner: %w", err)
			}
		}
	}

	return nil
}

// SetClickThrough toggles cross-process mouse click-through on h by updating
// GWL_EXSTYLE via [ApplyClickThroughExStyle] and flushing SWP_FRAMECHANGED.
// Redundant calls where the target bitmask is already active are skipped.
func (m *DesktopManager) SetClickThrough(h WindowHandle, enabled bool) error {
	if !h.Valid() {
		return ErrInvalidWindowHandle
	}

	exStyle, err := getWindowLongPtr(h, gwlExStyle)
	if err != nil {
		return fmt.Errorf("platform: get window exstyle: %w", err)
	}

	nextExStyle := ApplyClickThroughExStyle(exStyle, enabled)
	if nextExStyle == exStyle {
		return nil
	}

	if _, err := setWindowLongPtr(h, gwlExStyle, nextExStyle); err != nil {
		return fmt.Errorf("platform: set click-through exstyle: %w", err)
	}

	// DirectComposition windows (WS_EX_NOREDIRECTIONBITMAP) own their alpha
	// surface directly and reject SetLayeredWindowAttributes. Classic fallback
	// swapchains lack WS_EX_NOREDIRECTIONBITMAP and default to alpha=0 when
	// WS_EX_LAYERED is added dynamically unless LWA_ALPHA=255 is set.
	if enabled && nextExStyle&WSExNoRedirectionBitmap == 0 {
		ensureLayeredOpaqueFallback(h)
	}

	if err := flushWindowFrame(h); err != nil {
		return fmt.Errorf("platform: flush click-through frame: %w", err)
	}
	return nil
}

// SendToBottom places h at HWND_BOTTOM in the top-level Z-order without moving,
// resizing, or activating it, preserving Windows 11 24H2 DWM backdrops.
func (m *DesktopManager) SendToBottom(h WindowHandle) error {
	if !h.Valid() {
		return ErrInvalidWindowHandle
	}
	if err := procSetWindowPos.Find(); err != nil {
		return fmt.Errorf("platform: resolve setwindowpos: %w", err)
	}

	ok, _, errno := syscall.SyscallN(
		procSetWindowPos.Addr(),
		uintptr(h),
		hwndBottom,
		0,
		0,
		0,
		0,
		swpBottomZFlags,
	)
	if ok == 0 {
		if errno != 0 {
			return fmt.Errorf("platform: send window to bottom: %w", errno)
		}
		return errors.New("platform: send window to bottom failed")
	}
	return nil
}

func validateClassNameWin(className string) error {
	if strings.TrimSpace(className) == "" {
		return fmt.Errorf("%w: empty class name", ErrInvalidClassName)
	}
	if strings.IndexByte(className, 0) >= 0 {
		return fmt.Errorf("%w: contains nul byte", ErrInvalidClassName)
	}
	return nil
}

func windowLongProcs() (getProc, setProc *windows.LazyProc) {
	if unsafe.Sizeof(uintptr(0)) == 8 {
		return procGetWindowLongPtrW, procSetWindowLongPtrW
	}
	return procGetWindowLongW, procSetWindowLongW
}

// getWindowLongPtr reads a pointer-sized window attribute per the Win32
// GetWindowLongPtrW contract: because a return value of 0 is ambiguous when the
// stored attribute is 0, SetLastError(0) is called on a pinned OS thread after
// procedure resolution so failure is signaled iff val == 0 && errno != 0.
func getWindowLongPtr(h WindowHandle, index uintptr) (uintptr, error) {
	getProc, _ := windowLongProcs()
	if err := getProc.Find(); err != nil {
		return 0, err
	}
	if err := procSetLastError.Find(); err != nil {
		return 0, err
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	_, _, _ = syscall.SyscallN(procSetLastError.Addr(), 0)
	val, _, errno := syscall.SyscallN(getProc.Addr(), uintptr(h), index)
	if val == 0 && errno != 0 {
		return 0, errno
	}
	return val, nil
}

// setWindowLongPtr writes a pointer-sized window attribute per the Win32
// SetWindowLongPtrW contract: SetLastError(0) is executed on a pinned OS thread
// after procedure resolution, and an error is reported iff prev == 0 && errno != 0.
func setWindowLongPtr(h WindowHandle, index, newVal uintptr) (uintptr, error) {
	_, setProc := windowLongProcs()
	if err := setProc.Find(); err != nil {
		return 0, err
	}
	if err := procSetLastError.Find(); err != nil {
		return 0, err
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	_, _, _ = syscall.SyscallN(procSetLastError.Addr(), 0)
	prev, _, errno := syscall.SyscallN(setProc.Addr(), uintptr(h), index, newVal)
	if prev == 0 && errno != 0 {
		return 0, errno
	}
	return prev, nil
}

func flushWindowFrame(h WindowHandle) error {
	if err := procSetWindowPos.Find(); err != nil {
		return err
	}
	ok, _, errno := syscall.SyscallN(
		procSetWindowPos.Addr(),
		uintptr(h),
		0,
		0,
		0,
		0,
		0,
		swpFrameFlushFlags,
	)
	if ok == 0 {
		if errno != 0 {
			return errno
		}
		return errors.New("setwindowpos frame flush returned zero")
	}
	return nil
}

func ensureLayeredOpaqueFallback(h WindowHandle) {
	if procSetLayeredWindowAttributes.Find() != nil {
		return
	}
	_, _, _ = syscall.SyscallN(
		procSetLayeredWindowAttributes.Addr(),
		uintptr(h),
		0,
		255,
		lwaAlpha,
	)
}

func isWindow(hwnd uintptr) bool {
	if hwnd == 0 || procIsWindow.Find() != nil {
		return false
	}
	ok, _, _ := syscall.SyscallN(procIsWindow.Addr(), hwnd)
	return ok != 0
}
