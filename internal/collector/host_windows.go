//go:build windows

package collector

import (
	"context"
	"time"

	"murmur/internal/platform"
)

// hostUptime delegates Windows uptime collection to internal/platform
// (kernel32!GetTickCount64) instead of importing github.com/shirou/gopsutil/v4/host
// (which transitively pulls in gopsutil/v4/process and regexp/syntax on Windows).
func hostUptime(ctx context.Context) (time.Duration, error) {
	return platform.HostUptime(ctx)
}
