//go:build windows

package platform

import (
	"testing"
	"unsafe"
)

func TestHighContrastWLayout(t *testing.T) {
	t.Parallel()

	// HIGHCONTRASTW is {UINT cbSize; DWORD dwFlags; LPWSTR lpszDefaultScheme}:
	// 12 bytes on 32-bit, 16 bytes on 64-bit.
	wantSize := 2*unsafe.Sizeof(uint32(0)) + unsafe.Sizeof((*uint16)(nil))
	if got := unsafe.Sizeof(highContrastW{}); got != wantSize {
		t.Fatalf("unsafe.Sizeof(highContrastW{}) = %d, want %d", got, wantSize)
	}
}
