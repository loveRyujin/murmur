//go:build windows

package widget

import "github.com/vivaui/viva/app"

// DefaultWindowMode returns the Viva [app.WindowMode] used for desktop widget
// windows on Windows.
//
// Viva v0.6.10 handles MovesWindow() -> HTCAPTION in wmNCHitTest and creates
// native WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE, SW_SHOWNOACTIVATE, transparent
// DirectComposition windows under [app.WindowNotification]. [platform.DesktopManager.SendToBottom]
// clears the initial WS_EX_TOPMOST flag on first wake so widgets sit cleanly on
// the desktop layer.
func DefaultWindowMode() app.WindowMode {
	return app.WindowNotification
}
