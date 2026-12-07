//go:build !windows

package widget

import "github.com/vivaui/viva/app"

// DefaultWindowMode returns the Viva [app.WindowMode] used for desktop widget
// windows on non-Windows platforms (macOS preview and headless Linux).
func DefaultWindowMode() app.WindowMode {
	return app.WindowFrameless
}
