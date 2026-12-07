//go:build windows

package widget_test

import (
	"testing"

	"github.com/vivaui/viva/app"

	"murmur/internal/ui/widget"
)

func TestDefaultWindowMode_Windows(t *testing.T) {
	t.Parallel()

	if got := widget.DefaultWindowMode(); got != app.WindowNotification {
		t.Fatalf("DefaultWindowMode() = %v, want app.WindowNotification", got)
	}
}
