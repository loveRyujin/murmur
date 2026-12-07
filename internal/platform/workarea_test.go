package platform_test

import (
	"runtime"
	"testing"

	"murmur/internal/platform"
)

func TestPrimaryWorkArea(t *testing.T) {
	t.Parallel()

	area, ok := platform.PrimaryWorkArea()
	if runtime.GOOS == "windows" {
		if !ok {
			t.Fatal("PrimaryWorkArea() ok = false on windows, want true")
		}
		if area.Width <= 0 || area.Height <= 0 || area.Scale < 1 {
			t.Fatalf("PrimaryWorkArea() = %+v, want positive size and scale >= 1", area)
		}
		return
	}

	if ok || area != (platform.WorkArea{}) {
		t.Fatalf("PrimaryWorkArea() on %s = (%+v, %v), want (zero, false)", runtime.GOOS, area, ok)
	}
}
