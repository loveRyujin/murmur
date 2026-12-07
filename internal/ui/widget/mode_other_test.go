//go:build !windows

package widget_test

import (
	"testing"

	"github.com/vivaui/viva/app"

	"murmur/internal/ui/widget"
)

func TestDefaultWindowMode_Other(t *testing.T) {
	t.Parallel()

	if got := widget.DefaultWindowMode(); got != app.WindowFrameless {
		t.Fatalf("DefaultWindowMode() = %v, want app.WindowFrameless", got)
	}
}
