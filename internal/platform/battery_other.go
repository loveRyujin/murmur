//go:build !windows && !darwin

package platform

import "context"

func platformReadBatteryStatus(_ context.Context) (BatteryStatus, error) {
	return BatteryStatus{Present: false}, nil
}
