//go:build windows

package platform

import (
	"context"
	"fmt"
	"math/bits"
	"time"

	"golang.org/x/sys/windows"
)

var (
	kernel32DLL        = windows.NewLazySystemDLL("kernel32.dll")
	procGetTickCount64 = kernel32DLL.NewProc("GetTickCount64")
)

func platformHostUptime(_ context.Context) (time.Duration, error) {
	if err := procGetTickCount64.Find(); err != nil {
		return 0, fmt.Errorf("platform: resolve kernel32!GetTickCount64: %w", err)
	}
	r1, r2, _ := procGetTickCount64.Call()
	if bits.UintSize == 32 {
		return uptimeFromMillis(uint64(r2)<<32 | uint64(r1)), nil
	}
	return uptimeFromMillis(uint64(r1)), nil
}
