//go:build windows

package collector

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

// hostUptime queries Windows system uptime directly via kernel32!GetTickCount64
// instead of importing github.com/shirou/gopsutil/v4/host (which transitively
// pulls in gopsutil/v4/process and regexp/syntax on Windows).
func hostUptime(ctx context.Context) (time.Duration, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := procGetTickCount64.Find(); err != nil {
		return 0, fmt.Errorf("resolve kernel32!GetTickCount64: %w", err)
	}
	r1, r2, _ := procGetTickCount64.Call()
	if bits.UintSize == 32 {
		return uptimeFromMillis(uint64(r2)<<32 | uint64(r1)), nil
	}
	return uptimeFromMillis(uint64(r1)), nil
}
