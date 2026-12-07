//go:build windows

package platform

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// vivaWindowClass is the single Win32 WNDCLASSEXW name Viva registers for all
// application windows (see viva@v0.6.10 internal/platform/windows/window_windows.go).
// Re-verify this constant when upgrading github.com/vivaui/viva.
const vivaWindowClass = "VivaNativeWindow"

// Win32 window-manager constants from WinUser.h.
const (
	// Negative GetWindowLongPtrW / SetWindowLongPtrW indices represented via
	// two's-complement bitwise inversion (~19 == -20, ~7 == -8) so they remain
	// valid uintptr constants across 64-bit (amd64/arm64) and 32-bit targets.
	gwlExStyle     uintptr = ^uintptr(19) // GWL_EXSTYLE (-20)
	gwlpHwndParent uintptr = ^uintptr(7)  // GWLP_HWNDPARENT (-8)

	// SetWindowPos z-order targets for clearing topmost and desktop-bottom placement.
	hwndBottom    uintptr = 1           // HWND_BOTTOM (1)
	hwndNoTopmost uintptr = ^uintptr(1) // HWND_NOTOPMOST (-2)

	// SetWindowPos flags.
	swpNoSize         uintptr = 0x0001 // SWP_NOSIZE
	swpNoMove         uintptr = 0x0002 // SWP_NOMOVE
	swpNoZOrder       uintptr = 0x0004 // SWP_NOZORDER
	swpNoRedraw       uintptr = 0x0008 // SWP_NOREDRAW
	swpNoActivate     uintptr = 0x0010 // SWP_NOACTIVATE
	swpFrameChanged   uintptr = 0x0020 // SWP_FRAMECHANGED
	swpNoOwnerZOrder  uintptr = 0x0200 // SWP_NOOWNERZORDER
	swpNoSendChanging uintptr = 0x0400 // SWP_NOSENDCHANGING

	swpFrameFlushFlags = swpNoMove | swpNoSize | swpNoZOrder | swpNoOwnerZOrder | swpNoActivate | swpFrameChanged

	// swpClearTopmostFlags clears WS_EX_TOPMOST via SetWindowPos(HWND_NOTOPMOST)
	// during Z-order processing prior to HWND_BOTTOM; SWP_NOREDRAW avoids
	// triggering a nested synchronous WM_PAINT while Viva is inside OnWake.
	swpClearTopmostFlags = swpNoMove | swpNoSize | swpNoRedraw | swpNoOwnerZOrder | swpNoActivate

	// swpBottomZFlags includes SWP_NOOWNERZORDER so lowering an owned widget
	// never reorders Explorer's Progman owner, and SWP_NOSENDCHANGING to skip
	// redundant WM_WINDOWPOSCHANGING negotiation on pure Z-order placement.
	swpBottomZFlags = swpNoMove | swpNoSize | swpNoOwnerZOrder | swpNoActivate | swpNoSendChanging

	// SetLayeredWindowAttributes flags for non-DirectComposition fallback windows.
	lwaAlpha uintptr = 0x00000002 // LWA_ALPHA

	// Upper bound on FindWindowExW iterations so concurrent Z-order churn in
	// external processes cannot cause an unbounded loop.
	maxWindowScanIterations = 4096
)

var (
	user32DLL = windows.NewLazySystemDLL("user32.dll")

	procFindWindowExW              = user32DLL.NewProc("FindWindowExW")
	procGetWindowLongPtrW          = user32DLL.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW          = user32DLL.NewProc("SetWindowLongPtrW")
	procGetWindowLongW             = user32DLL.NewProc("GetWindowLongW")
	procSetWindowLongW             = user32DLL.NewProc("SetWindowLongW")
	procSetWindowPos               = user32DLL.NewProc("SetWindowPos")
	procShowWindow                 = user32DLL.NewProc("ShowWindow")
	procSetLayeredWindowAttributes = user32DLL.NewProc("SetLayeredWindowAttributes")
)

// DesktopManager implements [WidgetWindowManager] on Windows using pure-Go
// user32.dll calls (CGO_ENABLED=0) compatible with Windows 11 24H2 DWM
// DirectComposition Acrylic and Mica backdrops.
//
// Its zero value is ready to use.
type DesktopManager struct{}

// FindWidgetWindow locates a top-level Viva HWND belonging to the current
// process (os.Getpid()) whose window title (lpWindowName) matches title
// exactly. It first searches Viva's registered Win32 class ("VivaNativeWindow")
// and falls back to a class-agnostic exact-title + PID scan so minor upstream
// Viva class-name changes remain compatible.
func (m *DesktopManager) FindWidgetWindow(title string) (WindowHandle, error) {
	if err := validateWindowTitle(title); err != nil {
		return 0, err
	}
	titlePtr, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInvalidWindowTitle, err)
	}
	vivaClassPtr, err := windows.UTF16PtrFromString(vivaWindowClass)
	if err != nil {
		return 0, fmt.Errorf("platform: encode viva class: %w", err)
	}
	if err := procFindWindowExW.Find(); err != nil {
		return 0, fmt.Errorf("platform: resolve findwindowexw: %w", err)
	}

	currentPID := uint32(os.Getpid())
	if h, ok := findProcessWindowByClassAndTitle(vivaClassPtr, titlePtr, currentPID); ok {
		return h, nil
	}
	if h, ok := findProcessWindowByClassAndTitle(nil, titlePtr, currentPID); ok {
		return h, nil
	}

	return 0, fmt.Errorf("%w: title %q (pid %d)", ErrWindowNotFound, title, currentPID)
}

func findProcessWindowByClassAndTitle(classPtr, titlePtr *uint16, currentPID uint32) (WindowHandle, bool) {
	var childAfter uintptr
	for range maxWindowScanIterations {
		hwnd, _, _ := syscall.SyscallN(
			procFindWindowExW.Addr(),
			0,
			childAfter,
			uintptr(unsafe.Pointer(classPtr)),
			uintptr(unsafe.Pointer(titlePtr)),
		)
		runtime.KeepAlive(classPtr)
		runtime.KeepAlive(titlePtr)
		if hwnd == 0 {
			return 0, false
		}

		var pid uint32
		tid, _ := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
		if tid != 0 && pid == currentPID {
			return WindowHandle(hwnd), true
		}
		childAfter = hwnd
	}
	return 0, false
}

// ApplyWidgetFrameHints suppresses taskbar and Alt+Tab visibility via
// WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE (clearing WS_EX_APPWINDOW).
//
// Because Viva shows WindowFrameless windows before the first OnWake callback
// fires, Explorer has already created a taskbar button if WS_EX_TOOLWINDOW was
// absent at show time. When GWL_EXSTYLE changes on a currently visible window,
// ApplyWidgetFrameHints hides the window (SW_HIDE), applies the new style +
// SWP_FRAMECHANGED, and re-shows it via SW_SHOWNOACTIVATE so Explorer removes
// the taskbar button immediately without stealing focus.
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
	if nextExStyle == exStyle {
		return nil
	}
	return applyExStyleWithVisibilityRefresh(h, nextExStyle)
}

// AttachShellOwner sets h's owner (GWLP_HWNDPARENT) to the active Explorer
// desktop shell window (GetShellWindow()) so Win+D ("Show Desktop") leaves the
// widget visible while keeping h a top-level window for DWM Acrylic/Mica.
//
// Returns [ErrShellOwnerUnavailable] when GetShellWindow() is zero or invalid,
// and propagates any Win32 SetWindowLongPtrW failure (such as UIPI denial).
func (m *DesktopManager) AttachShellOwner(h WindowHandle) error {
	if !h.Valid() {
		return ErrInvalidWindowHandle
	}

	// Read current owner first so an invalid/destroyed h fails deterministically
	// even in headless environments where Explorer is not running.
	currentOwner, err := getWindowLongPtr(h, gwlpHwndParent)
	if err != nil {
		return fmt.Errorf("platform: get window owner: %w", err)
	}

	shell := WindowHandle(windows.GetShellWindow())
	if !shell.Valid() || !windows.IsWindow(windows.HWND(shell)) {
		return ErrShellOwnerUnavailable
	}
	if shell == h {
		return fmt.Errorf("%w: target window is shell owner", ErrInvalidWindowHandle)
	}

	return setOwnerWindow(h, shell, currentOwner)
}

func setOwnerWindow(h, owner WindowHandle, currentOwner uintptr) error {
	if currentOwner == uintptr(owner) {
		return nil
	}
	if _, err := setWindowLongPtr(h, gwlpHwndParent, uintptr(owner)); err != nil {
		return fmt.Errorf("platform: attach shell owner: %w", err)
	}
	return nil
}

// SetClickThrough toggles cross-process mouse click-through on h by updating
// GWL_EXSTYLE via [ApplyClickThroughExStyle] and flushing SWP_FRAMECHANGED.
// When enabling click-through on a window without WS_EX_NOREDIRECTIONBITMAP,
// opaque LWA_ALPHA=255 is always enforced and verified even if WS_EX_LAYERED
// was already set prior to a Viva composition fallback.
func (m *DesktopManager) SetClickThrough(h WindowHandle, enabled bool) error {
	if !h.Valid() {
		return ErrInvalidWindowHandle
	}

	exStyle, err := getWindowLongPtr(h, gwlExStyle)
	if err != nil {
		return fmt.Errorf("platform: get window exstyle: %w", err)
	}

	nextExStyle := ApplyClickThroughExStyle(exStyle, enabled)
	styleChanged := nextExStyle != exStyle
	if styleChanged {
		if _, err := setWindowLongPtr(h, gwlExStyle, nextExStyle); err != nil {
			return fmt.Errorf("platform: set click-through exstyle: %w", err)
		}
	}

	if enabled && nextExStyle&WSExNoRedirectionBitmap == 0 {
		if err := ensureLayeredOpaqueFallback(h); err != nil {
			return fmt.Errorf("platform: set layered opaque alpha: %w", err)
		}
	}

	if styleChanged {
		if err := flushWindowFrame(h); err != nil {
			return fmt.Errorf("platform: flush click-through frame: %w", err)
		}
	}
	return nil
}

// SendToBottom places h at HWND_BOTTOM in the top-level Z-order without moving,
// resizing, reordering its owner, or activating it, preserving Windows 11 24H2
// DWM backdrops. If h currently carries WS_EX_TOPMOST (as set on Viva
// WindowNotification windows), SendToBottom clears topmost via HWND_NOTOPMOST
// first so Win32 allows h to drop into the non-topmost Z-order band.
func (m *DesktopManager) SendToBottom(h WindowHandle) error {
	if !h.Valid() {
		return ErrInvalidWindowHandle
	}
	exStyle, err := getWindowLongPtr(h, gwlExStyle)
	if err != nil {
		return fmt.Errorf("platform: get window exstyle: %w", err)
	}
	if err := procSetWindowPos.Find(); err != nil {
		return fmt.Errorf("platform: resolve setwindowpos: %w", err)
	}

	if exStyle&WSExTopmost != 0 {
		ok, _, errno := syscall.SyscallN(
			procSetWindowPos.Addr(),
			uintptr(h),
			hwndNoTopmost,
			0,
			0,
			0,
			0,
			swpClearTopmostFlags,
		)
		if ok == 0 {
			if errno != 0 {
				return fmt.Errorf("platform: clear window topmost: %w", errno)
			}
			return errors.New("platform: clear window topmost failed")
		}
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

func windowLongProcs() (getProc, setProc *windows.LazyProc) {
	if unsafe.Sizeof(uintptr(0)) == 8 {
		return procGetWindowLongPtrW, procSetWindowLongPtrW
	}
	return procGetWindowLongW, procSetWindowLongW
}

// getWindowLongPtr reads a pointer-sized window attribute per the Win32
// GetWindowLongPtrW contract. Go's syscall.SyscallN (runtime asmstdcall) zeroes
// TEB.LastErrorValue immediately before invoking the Win32 procedure and reads
// it back on the same OS thread, so failure is signaled iff val == 0 && errno != 0.
func getWindowLongPtr(h WindowHandle, index uintptr) (uintptr, error) {
	getProc, _ := windowLongProcs()
	if err := getProc.Find(); err != nil {
		return 0, err
	}
	val, _, errno := syscall.SyscallN(getProc.Addr(), uintptr(h), index)
	if val == 0 && errno != 0 {
		return 0, errno
	}
	return val, nil
}

// setWindowLongPtr writes a pointer-sized window attribute per the Win32
// SetWindowLongPtrW contract: relying on syscall.SyscallN's atomic TEB
// LastErrorValue reset, an error is reported iff prev == 0 && errno != 0.
func setWindowLongPtr(h WindowHandle, index, newVal uintptr) (uintptr, error) {
	_, setProc := windowLongProcs()
	if err := setProc.Find(); err != nil {
		return 0, err
	}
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

func applyExStyleWithVisibilityRefresh(h WindowHandle, nextExStyle uintptr) error {
	if windows.IsWindowVisible(windows.HWND(h)) {
		showWindow(h, windows.SW_HIDE)
		defer showWindow(h, windows.SW_SHOWNOACTIVATE)
	}
	if _, err := setWindowLongPtr(h, gwlExStyle, nextExStyle); err != nil {
		return fmt.Errorf("platform: set toolwindow exstyle: %w", err)
	}
	if err := flushWindowFrame(h); err != nil {
		return fmt.Errorf("platform: flush toolwindow frame: %w", err)
	}
	return nil
}

// showWindow dispatches Win32 ShowWindow. Note that ShowWindow's BOOL return
// value reports the window's previous visibility state rather than call failure.
func showWindow(h WindowHandle, cmdShow uintptr) {
	if procShowWindow.Find() != nil {
		return
	}
	_, _, _ = syscall.SyscallN(procShowWindow.Addr(), uintptr(h), cmdShow)
}

func ensureLayeredOpaqueFallback(h WindowHandle) error {
	if err := procSetLayeredWindowAttributes.Find(); err != nil {
		return err
	}
	ok, _, errno := syscall.SyscallN(
		procSetLayeredWindowAttributes.Addr(),
		uintptr(h),
		0,
		255,
		lwaAlpha,
	)
	if ok == 0 {
		if errno != 0 {
			return errno
		}
		return errors.New("setlayeredwindowattributes returned zero")
	}
	return nil
}
