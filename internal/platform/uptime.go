package platform

import (
	"context"
	"errors"
	"math"
	"time"
)

const maxUptimeSeconds = uint64(math.MaxInt64 / int64(time.Second))

// ErrHostUptimeUnsupported indicates that native OS uptime querying is not
// implemented in package platform for the active build target (non-Windows
// targets fall back to gopsutil/v4/host in internal/collector).
var ErrHostUptimeUnsupported = errors.New("platform: native host uptime unsupported on this OS")

// HostUptime returns the host operating system's monotonic uptime truncated to
// whole seconds. On Windows it queries kernel32!GetTickCount64 directly in
// user mode; on non-Windows targets it returns [ErrHostUptimeUnsupported].
func HostUptime(ctx context.Context) (time.Duration, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
	}
	return platformHostUptime(ctx)
}

func uptimeFromSeconds(secs uint64) time.Duration {
	if secs > maxUptimeSeconds {
		secs = maxUptimeSeconds
	}
	return time.Duration(secs) * time.Second
}

func uptimeFromMillis(ms uint64) time.Duration {
	return uptimeFromSeconds(ms / 1000)
}
