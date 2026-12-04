package collector

import (
	"math"
	"testing"
	"time"
)

func TestUptimeConversions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		got  time.Duration
		want time.Duration
	}{
		{
			name: "zero seconds",
			got:  uptimeFromSeconds(0),
			want: 0,
		},
		{
			name: "multi-day seconds",
			got:  uptimeFromSeconds(3*86400 + 4*3600 + 12*60 + 5),
			want: 3*24*time.Hour + 4*time.Hour + 12*time.Minute + 5*time.Second,
		},
		{
			name: "overflow seconds clamped",
			got:  uptimeFromSeconds(math.MaxUint64),
			want: time.Duration(maxUptimeSeconds) * time.Second,
		},
		{
			name: "sub-second millis truncated to whole seconds",
			got:  uptimeFromMillis(999),
			want: 0,
		},
		{
			name: "exact millis converted to whole seconds",
			got:  uptimeFromMillis(3_661_987),
			want: time.Hour + time.Minute + time.Second,
		},
		{
			name: "overflow millis clamped",
			got:  uptimeFromMillis(math.MaxUint64),
			want: time.Duration(maxUptimeSeconds) * time.Second,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if tt.got != tt.want {
				t.Errorf("got %v, want %v", tt.got, tt.want)
			}
		})
	}
}
