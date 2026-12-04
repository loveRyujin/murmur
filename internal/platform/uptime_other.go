//go:build !windows

package platform

import (
	"context"
	"time"
)

func platformHostUptime(_ context.Context) (time.Duration, error) {
	return 0, ErrHostUptimeUnsupported
}
