package collector

import (
	"context"
	"fmt"
	"time"

	"murmur/internal/platform"
)

const (
	// DefaultBatteryRefreshInterval is the refresh cadence used when a battery
	// is detected on the host.
	DefaultBatteryRefreshInterval = 5 * time.Second

	// DefaultNoBatteryRefreshInterval is the backoff refresh cadence used when
	// no battery is detected (desktop PCs), minimizing overhead while still
	// noticing a newly attached UPS.
	DefaultNoBatteryRefreshInterval = 60 * time.Second
)

// BatteryProvider supplies raw user-mode battery and power telemetry.
type BatteryProvider interface {
	Read(ctx context.Context) (BatteryMetrics, error)
}

type defaultBatteryProvider struct{}

func (defaultBatteryProvider) Read(ctx context.Context) (BatteryMetrics, error) {
	st, err := platform.ReadBatteryStatus(ctx)
	if err != nil {
		return BatteryMetrics{}, err
	}
	return BatteryMetrics{
		Present:          st.Present,
		ACOnline:         st.ACOnline,
		Charging:         st.Charging,
		Discharging:      st.Discharging,
		Percent:          ClampPercent(st.Percent),
		RemainingSeconds: st.RemainingSeconds,
		PowerMilliwatts:  st.PowerMilliwatts,
		HasPowerRate:     st.HasPowerRate,
	}, nil
}

// BatteryProbe collects host battery and power status with adaptive time-based
// throttling: immediate read on first tick, every [DefaultBatteryRefreshInterval]
// (5s) while a battery is present, and backoff to [DefaultNoBatteryRefreshInterval]
// (60s) on desktop hosts without a battery. Between refreshes, cached metrics
// are copied into dst with 0 allocs/op.
//
// BatteryProbe is not safe for concurrent use; [Sampler] serializes all
// subsystem probe calls under its sampling mutex.
type BatteryProbe struct {
	provider          BatteryProvider
	refreshInterval   time.Duration
	noBatteryInterval time.Duration

	hasSample  bool
	lastFailed bool
	lastSample time.Time
	cached     BatteryMetrics
}

// NewBatteryProbe constructs a [BatteryProbe] with default throttle intervals
// (5s when present, 60s when absent). A nil provider defaults to
// [platform.ReadBatteryStatus].
func NewBatteryProbe(provider BatteryProvider) *BatteryProbe {
	return NewBatteryProbeWithIntervals(provider, DefaultBatteryRefreshInterval, DefaultNoBatteryRefreshInterval)
}

// NewBatteryProbeWithIntervals constructs a [BatteryProbe] with custom refresh
// and no-battery backoff intervals. Non-positive intervals fall back to their
// respective defaults.
func NewBatteryProbeWithIntervals(provider BatteryProvider, refresh, noBattery time.Duration) *BatteryProbe {
	if provider == nil {
		provider = defaultBatteryProvider{}
	}
	if refresh <= 0 {
		refresh = DefaultBatteryRefreshInterval
	}
	if noBattery <= 0 {
		noBattery = DefaultNoBatteryRefreshInterval
	}
	return &BatteryProbe{
		provider:          provider,
		refreshInterval:   refresh,
		noBatteryInterval: noBattery,
	}
}

// Collect samples battery metrics at the current wall/monotonic time into dst.
func (p *BatteryProbe) Collect(ctx context.Context, dst *BatteryMetrics) error {
	return p.CollectAt(ctx, time.Now(), dst)
}

// CollectAt samples battery metrics at timestamp now into dst, returning cached
// state with 0 allocs/op when within the active throttle window.
func (p *BatteryProbe) CollectAt(ctx context.Context, now time.Time, dst *BatteryMetrics) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if dst == nil {
		return nil
	}

	if p.hasSample {
		interval := p.refreshInterval
		if !p.cached.Present && !p.lastFailed {
			interval = p.noBatteryInterval
		}
		if elapsed := now.Sub(p.lastSample); elapsed >= 0 && elapsed < interval {
			*dst = p.cached
			return nil
		}
	}

	reading, err := p.provider.Read(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		p.hasSample = true
		p.lastFailed = true
		p.lastSample = now
		*dst = p.cached
		return fmt.Errorf("battery: %w", err)
	}

	reading = normalizeBatteryMetrics(reading)
	p.cached = reading
	p.hasSample = true
	p.lastFailed = false
	p.lastSample = now
	*dst = reading
	return nil
}

func normalizeBatteryMetrics(m BatteryMetrics) BatteryMetrics {
	if !m.Present {
		return BatteryMetrics{Present: false}
	}
	m.Percent = ClampPercent(m.Percent)
	if m.Charging && m.Discharging {
		if m.ACOnline {
			m.Discharging = false
		} else {
			m.Charging = false
		}
	}
	if m.RemainingSeconds < 0 {
		m.RemainingSeconds = -1
	}
	if !m.HasPowerRate || m.PowerMilliwatts <= 0 {
		m.PowerMilliwatts = 0
		m.HasPowerRate = false
	}
	return m
}
