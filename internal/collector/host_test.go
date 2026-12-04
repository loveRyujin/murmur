//go:build !windows

package collector

import (
	"math"
	"testing"
	"time"
)

func TestUptimeFromSeconds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		secs uint64
		want time.Duration
	}{
		{
			name: "zero seconds",
			secs: 0,
			want: 0,
		},
		{
			name: "multi-day seconds",
			secs: 3*86400 + 4*3600 + 12*60 + 5,
			want: 3*24*time.Hour + 4*time.Hour + 12*time.Minute + 5*time.Second,
		},
		{
			name: "overflow seconds clamped",
			secs: math.MaxUint64,
			want: time.Duration(maxUptimeSeconds) * time.Second,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := uptimeFromSeconds(tt.secs); got != tt.want {
				t.Errorf("uptimeFromSeconds(%d) = %v, want %v", tt.secs, got, tt.want)
			}
		})
	}
}
