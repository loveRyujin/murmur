package platform

// Win32 extended window style flags (GWL_EXSTYLE) from WinUser.h.
//
// These constants and pure bitmask helpers live in a platform-agnostic file so
// all style-transition invariants can be unit-tested deterministically on macOS,
// Linux, and Windows alike.
const (
	// WSExTopmost corresponds to Win32 WS_EX_TOPMOST (0x00000008).
	// Places a window above all non-topmost windows; Viva sets this on
	// WindowNotification windows, so [DesktopManager.SendToBottom] clears it
	// via HWND_NOTOPMOST before lowering desktop widgets to HWND_BOTTOM.
	WSExTopmost uintptr = 0x00000008

	// WSExTransparent corresponds to Win32 WS_EX_TRANSPARENT (0x00000020).
	// When paired with [WSExLayered] on a top-level window, Win32 skips the
	// window during cross-process mouse hit-testing.
	WSExTransparent uintptr = 0x00000020

	// WSExToolWindow corresponds to Win32 WS_EX_TOOLWINDOW (0x00000080).
	// Hides the window's taskbar button and omits it from the Alt+Tab switcher.
	WSExToolWindow uintptr = 0x00000080

	// WSExAppWindow corresponds to Win32 WS_EX_APPWINDOW (0x00040000).
	// Forces a visible top-level window onto the taskbar; must be cleared when
	// applying [WSExToolWindow] so taskbar suppression cannot be overridden.
	WSExAppWindow uintptr = 0x00040000

	// WSExLayered corresponds to Win32 WS_EX_LAYERED (0x00080000).
	// Required alongside [WSExTransparent] for cross-process mouse click-through
	// on top-level Win32 windows.
	WSExLayered uintptr = 0x00080000

	// WSExNoRedirectionBitmap corresponds to Win32 WS_EX_NOREDIRECTIONBITMAP
	// (0x00200000). Viva sets this flag on DirectComposition windows (such as
	// WindowFrameless transparent desktop widgets and WindowPanel Acrylic
	// popups) so DWM composites the DXGI swapchain directly with per-pixel
	// alpha without allocating an opaque GDI redirection bitmap.
	WSExNoRedirectionBitmap uintptr = 0x00200000

	// WSExNoActivate corresponds to Win32 WS_EX_NOACTIVATE (0x08000000).
	// Prevents a top-level widget window from stealing foreground activation on
	// mouse interaction.
	WSExNoActivate uintptr = 0x08000000
)

// ApplyToolWindowExStyle returns exStyle updated for a non-activating desktop
// tool widget: it sets [WSExToolWindow] and [WSExNoActivate], clears
// [WSExAppWindow], and preserves all other extended style bits (including
// [WSExNoRedirectionBitmap] and click-through flags).
func ApplyToolWindowExStyle(exStyle uintptr) uintptr {
	return (exStyle | WSExToolWindow | WSExNoActivate) &^ WSExAppWindow
}

// ApplyClickThroughExStyle returns exStyle updated to enable or disable
// cross-process mouse click-through on a top-level Viva widget window.
//
// DWM, DirectComposition, and Viva interaction details:
//   - Why enabling sets both [WSExLayered] and [WSExTransparent]: on Win32,
//     [WSExTransparent] alone only affects same-thread sibling hit-testing and
//     paint order. A top-level window passes mouse clicks through to other
//     processes (such as Explorer's desktop icons or background apps) only when
//     both [WSExLayered] and [WSExTransparent] are present in GWL_EXSTYLE.
//   - DirectComposition vs. redirected fallback swapchains: Viva creates
//     transparent WindowFrameless desktop widgets (and Acrylic WindowPanel
//     popups) with [WSExNoRedirectionBitmap] (presenting via
//     CreateSwapChainForComposition + IDCompositionTarget) and never sets
//     [WSExLayered] itself. Adding [WSExLayered] | [WSExTransparent] preserves
//     [WSExNoRedirectionBitmap] and DirectComposition per-pixel alpha (as well
//     as DWMWA_SYSTEMBACKDROP_TYPE on Acrylic panel windows) on Windows 11
//     22H2/24H2. When [WSExNoRedirectionBitmap] is absent (including after
//     Viva's restoreWindowRedirection fallback), SetClickThrough also applies
//     SetLayeredWindowAttributes(LWA_ALPHA=255) so the redirected surface
//     renders at full opacity; if composition falls back while already locked,
//     callers should re-apply SetClickThrough(h, true).
//   - Why disabling clears both [WSExTransparent] and [WSExLayered]: because
//     Viva never relies on [WSExLayered] for rendering or alpha composition,
//     clearing both bits restores the exact native Viva extended style, cleanly
//     resumes normal WM_NCHITTEST client hit-testing for widget dragging, and
//     avoids leaving legacy layered redirection enabled on fallback swapchains.
func ApplyClickThroughExStyle(exStyle uintptr, clickThrough bool) uintptr {
	if clickThrough {
		return exStyle | WSExLayered | WSExTransparent
	}
	return exStyle &^ (WSExLayered | WSExTransparent)
}
