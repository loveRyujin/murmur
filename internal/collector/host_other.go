//go:build !windows

package collector

import (
	"context"
	"math"
	"time"

	gopsutilhost "github.com/shirou/gopsutil/v4/host"
)

const maxUptimeSeconds = uint64(math.MaxInt64 / int64(time.Second))

func hostUptime(ctx context.Context) (time.Duration, error) {
	secs, err := gopsutilhost.UptimeWithContext(ctx)
	if err != nil {
		return 0, err
	}
	return uptimeFromSeconds(secs), nil
}

func uptimeFromSeconds(secs uint64) time.Duration {
	if secs > maxUptimeSeconds {
		secs = maxUptimeSeconds
	}
	return time.Duration(secs) * time.Second
}
