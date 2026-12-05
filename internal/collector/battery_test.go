package collector_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"murmur/internal/collector"
)

type fakeBatteryProvider struct {
	state collector.BatteryMetrics
	err   error
	calls int
}

func (f *fakeBatteryProvider) Read(ctx context.Context) (collector.BatteryMetrics, error) {
	if err := ctx.Err(); err != nil {
		return collector.BatteryMetrics{}, err
	}
	f.calls++
	if f.err != nil {
		return collector.BatteryMetrics{}, f.err
	}
	return f.state, nil
}

func TestBatteryProbe_ImmediateReadAnd5sCacheThrottle(t *testing.T) {
	t.Parallel()

	prov := &fakeBatteryProvider{
		state: collector.BatteryMetrics{
			Present:          true,
			Discharging:      true,
			Percent:          78.5,
			RemainingSeconds: 4*3600 + 20*60,
			PowerMilliwatts:  14200,
			HasPowerRate:     true,
		},
	}
	probe := collector.NewBatteryProbe(prov)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

	var got collector.BatteryMetrics
	if err := probe.CollectAt(ctx, t0, &got); err != nil {
		t.Fatalf("first CollectAt error = %v", err)
	}
	if prov.calls != 1 {
		t.Fatalf("calls after first tick = %d, want 1", prov.calls)
	}
	if got != prov.state {
		t.Fatalf("first sample = %+v, want %+v", got, prov.state)
	}

	// Mutate provider state; reads within 5s must hit cache without calling provider.
	prov.state.Percent = 77.0
	for _, offset := range []time.Duration{time.Second, 2 * time.Second, 4999 * time.Millisecond} {
		var cached collector.BatteryMetrics
		if err := probe.CollectAt(ctx, t0.Add(offset), &cached); err != nil {
			t.Fatalf("cached CollectAt(%v) error = %v", offset, err)
		}
		if prov.calls != 1 {
			t.Fatalf("calls at +%v = %d, want 1 (cache hit)", offset, prov.calls)
		}
		if cached.Percent != 78.5 {
			t.Fatalf("cached Percent at +%v = %v, want 78.5", offset, cached.Percent)
		}
	}

	// At +5s, probe must refresh and pick up new percent.
	var refreshed collector.BatteryMetrics
	if err := probe.CollectAt(ctx, t0.Add(collector.DefaultBatteryRefreshInterval), &refreshed); err != nil {
		t.Fatalf("refresh CollectAt(+5s) error = %v", err)
	}
	if prov.calls != 2 {
		t.Fatalf("calls at +5s = %d, want 2", prov.calls)
	}
	if refreshed.Percent != 77.0 {
		t.Fatalf("refreshed Percent = %v, want 77.0", refreshed.Percent)
	}
}

func TestBatteryProbe_DesktopBackoff60sAndUPSAttach(t *testing.T) {
	t.Parallel()

	prov := &fakeBatteryProvider{
		state: collector.BatteryMetrics{Present: false},
	}
	probe := collector.NewBatteryProbe(prov)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

	var got collector.BatteryMetrics
	if err := probe.CollectAt(ctx, t0, &got); err != nil {
		t.Fatalf("first CollectAt error = %v", err)
	}
	if prov.calls != 1 || got.Present {
		t.Fatalf("first desktop sample = (calls=%d, present=%v), want (1, false)", prov.calls, got.Present)
	}

	// Attach a UPS; desktop host stays backed off until 60s elapse.
	prov.state = collector.BatteryMetrics{
		Present:          true,
		ACOnline:         true,
		Percent:          100,
		RemainingSeconds: -1,
	}
	for _, offset := range []time.Duration{5 * time.Second, 30 * time.Second, 59 * time.Second} {
		if err := probe.CollectAt(ctx, t0.Add(offset), &got); err != nil {
			t.Fatalf("CollectAt(+%v) error = %v", offset, err)
		}
		if prov.calls != 1 || got.Present {
			t.Fatalf("at +%v: calls=%d present=%v, want (1, false)", offset, prov.calls, got.Present)
		}
	}

	// At +60s, probe re-checks and detects newly connected UPS.
	t60 := t0.Add(collector.DefaultNoBatteryRefreshInterval)
	if err := probe.CollectAt(ctx, t60, &got); err != nil {
		t.Fatalf("CollectAt(+60s) error = %v", err)
	}
	if prov.calls != 2 || !got.Present || got.Percent != 100 {
		t.Fatalf("at +60s: calls=%d got=%+v, want calls=2 Present=true Percent=100", prov.calls, got)
	}

	// Once Present == true, cadence switches back to 5s.
	prov.state.Percent = 98
	if err := probe.CollectAt(ctx, t60.Add(collector.DefaultBatteryRefreshInterval), &got); err != nil {
		t.Fatalf("CollectAt(+65s) error = %v", err)
	}
	if prov.calls != 3 || got.Percent != 98 {
		t.Fatalf("at +65s: calls=%d Percent=%v, want calls=3 Percent=98", prov.calls, got.Percent)
	}
}

func TestBatteryProbe_ErrorResilienceRetainsLastKnownGood(t *testing.T) {
	t.Parallel()

	prov := &fakeBatteryProvider{
		state: collector.BatteryMetrics{
			Present:          true,
			ACOnline:         true,
			Charging:         true,
			Percent:          64,
			RemainingSeconds: 45 * 60,
			PowerMilliwatts:  28500,
			HasPowerRate:     true,
		},
	}
	probe := collector.NewBatteryProbe(prov)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

	var got collector.BatteryMetrics
	if err := probe.CollectAt(ctx, t0, &got); err != nil {
		t.Fatalf("initial CollectAt error = %v", err)
	}

	// Fail on next refresh at +5s: must return error AND preserve last known good state.
	prov.err = errors.New("temporary power API timeout")
	var afterErr collector.BatteryMetrics
	err := probe.CollectAt(ctx, t0.Add(5*time.Second), &afterErr)
	if err == nil {
		t.Fatal("expected error from failing provider")
	}
	if afterErr != prov.state {
		t.Fatalf("state after transient error = %+v, want last known good %+v", afterErr, prov.state)
	}
	if prov.calls != 2 {
		t.Fatalf("calls after error tick = %d, want 2", prov.calls)
	}

	// Within retry backoff (< 5s), returns cached state without hammering failing provider.
	var duringBackoff collector.BatteryMetrics
	if err := probe.CollectAt(ctx, t0.Add(7*time.Second), &duringBackoff); err != nil {
		t.Fatalf("CollectAt during error backoff err = %v, want nil cached", err)
	}
	if prov.calls != 2 || duringBackoff != prov.state {
		t.Fatalf("during backoff: calls=%d got=%+v", prov.calls, duringBackoff)
	}

	// Recovery at +10s succeeds and updates state.
	prov.err = nil
	prov.state.Percent = 66
	var recovered collector.BatteryMetrics
	if err := probe.CollectAt(ctx, t0.Add(10*time.Second), &recovered); err != nil {
		t.Fatalf("recovery CollectAt error = %v", err)
	}
	if prov.calls != 3 || recovered.Percent != 66 {
		t.Fatalf("recovered: calls=%d Percent=%v, want (3, 66)", prov.calls, recovered.Percent)
	}
}

func TestBatteryProbe_NormalizationAndCancel(t *testing.T) {
	t.Parallel()

	prov := &fakeBatteryProvider{
		state: collector.BatteryMetrics{
			Present:          true,
			ACOnline:         true,
			Charging:         true,
			Discharging:      true,
			Percent:          float32(math.NaN()),
			RemainingSeconds: -99,
			PowerMilliwatts:  -500,
			HasPowerRate:     true,
		},
	}
	probe := collector.NewBatteryProbe(prov)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

	// Canceled context must return ctx.Err() without poisoning cache.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	var dst collector.BatteryMetrics
	if err := probe.CollectAt(canceled, t0, &dst); !errors.Is(err, context.Canceled) {
		t.Fatalf("CollectAt(canceled) err = %v, want context.Canceled", err)
	}
	if prov.calls != 0 {
		t.Fatalf("canceled CollectAt called provider %d times, want 0", prov.calls)
	}

	if err := probe.CollectAt(ctx, t0, &dst); err != nil {
		t.Fatalf("CollectAt error = %v", err)
	}
	want := collector.BatteryMetrics{
		Present:          true,
		ACOnline:         true,
		Charging:         true,
		Discharging:      false,
		Percent:          0,
		RemainingSeconds: -1,
		PowerMilliwatts:  0,
		HasPowerRate:     false,
	}
	if dst != want {
		t.Fatalf("normalized BatteryMetrics = %+v, want %+v", dst, want)
	}
}

func TestBatteryProbe_CacheHitZeroAllocs(t *testing.T) {
	prov := &fakeBatteryProvider{
		state: collector.BatteryMetrics{
			Present:          true,
			Discharging:      true,
			Percent:          72,
			RemainingSeconds: 3 * 3600,
			PowerMilliwatts:  12500,
			HasPowerRate:     true,
		},
	}
	probe := collector.NewBatteryProbe(prov)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	var dst collector.BatteryMetrics
	if err := probe.CollectAt(ctx, t0, &dst); err != nil {
		t.Fatalf("warmup CollectAt error = %v", err)
	}

	tHit := t0.Add(time.Second)
	allocs := testing.AllocsPerRun(1000, func() {
		if err := probe.CollectAt(ctx, tHit, &dst); err != nil {
			t.Fatalf("cached CollectAt error = %v", err)
		}
	})
	if allocs != 0 {
		t.Fatalf("BatteryProbe cache-hit allocated %.2f allocs/op, want 0", allocs)
	}
	if prov.calls != 1 {
		t.Fatalf("cache-hit loop called provider %d times, want 1", prov.calls)
	}
}

func TestSampler_CollectOncePopulatesBattery(t *testing.T) {
	t.Parallel()

	rig := newMockRig()
	rig.battery.state = collector.BatteryMetrics{
		Present:          true,
		ACOnline:         false,
		Discharging:      true,
		Percent:          61.5,
		RemainingSeconds: 3*3600 + 15*60,
		PowerMilliwatts:  15300,
		HasPowerRate:     true,
	}

	mb := collector.NewSnapshotMailbox()
	s := collector.NewSampler(rig.newSamplerConfig(mb))

	snap, err := s.CollectOnce(context.Background())
	if err != nil {
		t.Fatalf("CollectOnce error = %v", err)
	}
	if snap.Battery != rig.battery.state {
		t.Fatalf("Snapshot.Battery = %+v, want %+v", snap.Battery, rig.battery.state)
	}

	var consumed collector.Snapshot
	if _, ok := mb.Consume(&consumed); !ok {
		t.Fatal("expected mailbox snapshot")
	}
	if consumed.Battery != rig.battery.state {
		t.Fatalf("consumed Snapshot.Battery = %+v, want %+v", consumed.Battery, rig.battery.state)
	}

	// Second immediate CollectOnce hits BatteryProbe cache (still 1 provider call).
	if _, err := s.CollectOnce(context.Background()); err != nil {
		t.Fatalf("second CollectOnce error = %v", err)
	}
	if rig.battery.calls != 1 {
		t.Fatalf("battery provider calls across 2 immediate ticks = %d, want 1", rig.battery.calls)
	}
}
