//go:build !windows

package collector

import (
	"context"
	"time"

	gopsutilhost "github.com/shirou/gopsutil/v4/host"
)

func hostUptime(ctx context.Context) (time.Duration, error) {
	secs, err := gopsutilhost.UptimeWithContext(ctx)
	if err != nil {
		return 0, err
	}
	return uptimeFromSeconds(secs), nil
}
