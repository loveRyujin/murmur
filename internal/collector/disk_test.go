package collector_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"murmur/internal/collector"
)

type stubDiskProvider struct {
	usageByPath map[string]collector.DiskUsageSample
	usageErrs   map[string]error
	defaultErr  error
	counters    []collector.DiskIOCounter
	ioErr       error
	queriedPath []string
}

func (s *stubDiskProvider) Usage(ctx context.Context, path string) (collector.DiskUsageSample, error) {
	if err := ctx.Err(); err != nil {
		return collector.DiskUsageSample{}, err
	}
	s.queriedPath = append(s.queriedPath, path)
	if err, ok := s.usageErrs[path]; ok {
		return collector.DiskUsageSample{}, err
	}
	if sample, ok := s.usageByPath[path]; ok {
		return sample, nil
	}
	if s.defaultErr != nil {
		return collector.DiskUsageSample{}, s.defaultErr
	}
	return collector.DiskUsageSample{}, errors.New("unexpected volume path: " + path)
}

func (s *stubDiskProvider) IOCounters(ctx context.Context) ([]collector.DiskIOCounter, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.ioErr != nil {
		return s.counters, s.ioErr
	}
	return s.counters, nil
}

func TestDiskProbe_PrimaryVolumeResolution(t *testing.T) {
	t.Parallel()

	const tib = 1024 * 1024 * 1024 * 1024
	sample := collector.DiskUsageSample{
		TotalBytes:  1 * tib,
		UsedBytes:   600 * (tib / 1024),
		FreeBytes:   424 * (tib / 1024),
		UsedPercent: 58.6,
	}

	tests := []struct {
		name        string
		goos        string
		systemDrive string
		usageByPath map[string]collector.DiskUsageSample
		usageErrs   map[string]error
		wantQueried []string
	}{
		{
			name:        "darwin queries APFS data volume first",
			goos:        "darwin",
			systemDrive: "",
			usageByPath: map[string]collector.DiskUsageSample{"/System/Volumes/Data": sample},
			wantQueried: []string{"/System/Volumes/Data"},
		},
		{
			name:        "darwin falls back to root slash when data volume fails",
			goos:        "darwin",
			systemDrive: "",
			usageByPath: map[string]collector.DiskUsageSample{"/": sample},
			usageErrs:   map[string]error{"/System/Volumes/Data": errors.New("data volume unavailable")},
			wantQueried: []string{"/System/Volumes/Data", "/"},
		},
		{
			name:        "linux queries root slash",
			goos:        "linux",
			systemDrive: "",
			usageByPath: map[string]collector.DiskUsageSample{"/": sample},
			wantQueried: []string{"/"},
		},
		{
			name:        "windows normalizes SystemDrive env to drive root with backslash",
			goos:        "windows",
			systemDrive: "d:",
			usageByPath: map[string]collector.DiskUsageSample{`D:\`: sample},
			wantQueried: []string{`D:\`},
		},
		{
			name:        "windows empty SystemDrive defaults to C backslash",
			goos:        "windows",
			systemDrive: "",
			usageByPath: map[string]collector.DiskUsageSample{`C:\`: sample},
			wantQueried: []string{`C:\`},
		},
		{
			name:        "windows falls back from C backslash to C colon when root backslash fails",
			goos:        "windows",
			systemDrive: "C:",
			usageByPath: map[string]collector.DiskUsageSample{"C:": sample},
			usageErrs:   map[string]error{`C:\`: errors.New("root backslash rejected")},
			wantQueried: []string{`C:\`, "C:"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			provider := &stubDiskProvider{
				usageByPath: tc.usageByPath,
				usageErrs:   tc.usageErrs,
			}
			probe := collector.NewDiskProbeWithOS(provider, tc.goos, tc.systemDrive)

			var dst collector.DiskMetrics
			if err := probe.CollectAt(t.Context(), time.Now(), &dst); err != nil {
				t.Fatalf("CollectAt() unexpected error = %v", err)
			}
			if dst.TotalBytes != sample.TotalBytes || dst.UsedBytes != sample.UsedBytes || dst.FreeBytes != sample.FreeBytes {
				t.Fatalf("DiskMetrics capacity = %+v, want %+v", dst, sample)
			}
			if dst.UsedPercent != float32(sample.UsedPercent) {
				t.Fatalf("UsedPercent = %v, want %v", dst.UsedPercent, float32(sample.UsedPercent))
			}
			if len(provider.queriedPath) != len(tc.wantQueried) {
				t.Fatalf("queried paths = %v, want %v", provider.queriedPath, tc.wantQueried)
			}
			for i, want := range tc.wantQueried {
				if provider.queriedPath[i] != want {
					t.Fatalf("queriedPath[%d] = %q, want %q", i, provider.queriedPath[i], want)
				}
			}
		})
	}
}

func TestDiskProbe_DeltaRatesResetAndHotplug(t *testing.T) {
	t.Parallel()

	provider := &stubDiskProvider{
		usageByPath: map[string]collector.DiskUsageSample{
			"/System/Volumes/Data": {
				TotalBytes:  500 << 30,
				UsedBytes:   250 << 30,
				FreeBytes:   250 << 30,
				UsedPercent: 50.0,
			},
		},
		counters: []collector.DiskIOCounter{
			{Name: "disk0", ReadBytes: 100_000, WriteBytes: 200_000},
			{Name: "disk1", ReadBytes: 50_000, WriteBytes: 80_000},
		},
	}

	probe := collector.NewDiskProbeWithOS(provider, "darwin", "")
	ctx := t.Context()
	base := time.Now()
	var dst collector.DiskMetrics

	// Tick 1: initial baseline -> 0 B/s.
	if err := probe.CollectAt(ctx, base, &dst); err != nil {
		t.Fatalf("tick 1 error = %v", err)
	}
	if dst.ReadBytesPerSec != 0 || dst.WriteBytesPerSec != 0 {
		t.Fatalf("tick 1 rates = (%v, %v), want (0, 0)", dst.ReadBytesPerSec, dst.WriteBytesPerSec)
	}

	// Tick 2: aggregate delta across disk0 + disk1 over 0.5s.
	// Read delta = (110_000 - 100_000) + (55_000 - 50_000) = 15_000 -> 30_000 B/s.
	// Write delta = (220_000 - 200_000) + (85_000 - 80_000) = 25_000 -> 50_000 B/s.
	provider.counters = []collector.DiskIOCounter{
		{Name: "disk0", ReadBytes: 110_000, WriteBytes: 220_000},
		{Name: "disk1", ReadBytes: 55_000, WriteBytes: 85_000},
	}
	if err := probe.CollectAt(ctx, base.Add(500*time.Millisecond), &dst); err != nil {
		t.Fatalf("tick 2 error = %v", err)
	}
	if math.Abs(dst.ReadBytesPerSec-30_000) > 1e-6 || math.Abs(dst.WriteBytesPerSec-50_000) > 1e-6 {
		t.Fatalf("tick 2 rates = (%v, %v), want (30000, 50000)", dst.ReadBytesPerSec, dst.WriteBytesPerSec)
	}

	// Tick 3: hot-plugged external disk2 with large lifetime counter must not spike,
	// and counter reset on disk0 & disk1 clamps delta to 0.
	provider.counters = []collector.DiskIOCounter{
		{Name: "disk0", ReadBytes: 1_000, WriteBytes: 2_000}, // reset < prev
		{Name: "disk1", ReadBytes: 500, WriteBytes: 800},     // reset < prev
		{Name: "disk2", ReadBytes: 90_000_000, WriteBytes: 40_000_000},
	}
	if err := probe.CollectAt(ctx, base.Add(1500*time.Millisecond), &dst); err != nil {
		t.Fatalf("tick 3 error = %v", err)
	}
	if dst.ReadBytesPerSec != 0 || dst.WriteBytesPerSec != 0 {
		t.Fatalf("tick 3 reset+hotplug rates = (%v, %v), want (0, 0)", dst.ReadBytesPerSec, dst.WriteBytesPerSec)
	}

	// Tick 4: subsequent tick includes deltas across disk0, disk1, and disk2.
	provider.counters = []collector.DiskIOCounter{
		{Name: "disk0", ReadBytes: 2_000, WriteBytes: 4_000},           // +1000, +2000
		{Name: "disk1", ReadBytes: 1_500, WriteBytes: 1_800},           // +1000, +1000
		{Name: "disk2", ReadBytes: 90_003_000, WriteBytes: 40_005_000}, // +3000, +5000
	}
	if err := probe.CollectAt(ctx, base.Add(2500*time.Millisecond), &dst); err != nil {
		t.Fatalf("tick 4 error = %v", err)
	}
	if math.Abs(dst.ReadBytesPerSec-5_000) > 1e-6 || math.Abs(dst.WriteBytesPerSec-8_000) > 1e-6 {
		t.Fatalf("tick 4 rates = (%v, %v), want (5000, 8000)", dst.ReadBytesPerSec, dst.WriteBytesPerSec)
	}
}

func TestDiskProbe_NonPositiveDeltaReanchoringAndCoalescing(t *testing.T) {
	t.Parallel()

	t.Run("dt<=0 without reset preserves baseline while reset re-anchors read and write counters", func(t *testing.T) {
		t.Parallel()
		provider := &stubDiskProvider{
			usageByPath: map[string]collector.DiskUsageSample{
				"/System/Volumes/Data": {TotalBytes: 1000, UsedBytes: 500, FreeBytes: 500, UsedPercent: 50},
			},
			counters: []collector.DiskIOCounter{
				{Name: "disk0", ReadBytes: 10_000, WriteBytes: 20_000},
				{Name: "disk0", ReadBytes: 5_000, WriteBytes: 4_000}, // duplicate name coalesces to (15_000, 24_000)
			},
		}
		probe := collector.NewDiskProbeWithOS(provider, "darwin", "")
		ctx := t.Context()
		base := time.Now()
		var dst collector.DiskMetrics

		// Tick 1: baseline = (15_000, 24_000) at base.
		if err := probe.CollectAt(ctx, base, &dst); err != nil {
			t.Fatalf("tick 1 error = %v", err)
		}

		// Tick 2: dt == 0 with monotonic counters -> 0 rates and original baseline preserved.
		provider.counters = []collector.DiskIOCounter{
			{Name: "disk0", ReadBytes: 16_000, WriteBytes: 25_000},
		}
		if err := probe.CollectAt(ctx, base, &dst); err != nil {
			t.Fatalf("dt==0 monotonic tick error = %v", err)
		}
		if dst.ReadBytesPerSec != 0 || dst.WriteBytesPerSec != 0 {
			t.Fatalf("dt==0 monotonic rates = (%v, %v), want (0, 0)", dst.ReadBytesPerSec, dst.WriteBytesPerSec)
		}

		// Tick 3: base + 1s computes full delta from preserved Tick 1 baseline (15_000, 24_000).
		provider.counters = []collector.DiskIOCounter{
			{Name: "disk0", ReadBytes: 19_000, WriteBytes: 30_000},
		}
		if err := probe.CollectAt(ctx, base.Add(time.Second), &dst); err != nil {
			t.Fatalf("tick 3 error = %v", err)
		}
		if math.Abs(dst.ReadBytesPerSec-4_000) > 1e-6 || math.Abs(dst.WriteBytesPerSec-6_000) > 1e-6 {
			t.Fatalf("tick 3 rates = (%v, %v), want (4000, 6000)", dst.ReadBytesPerSec, dst.WriteBytesPerSec)
		}

		// Tick 4: dt == 0 with read counter reset -> hasDiskCounterReset re-anchors to (1_000, 30_000).
		provider.counters = []collector.DiskIOCounter{
			{Name: "disk0", ReadBytes: 1_000, WriteBytes: 30_000},
		}
		if err := probe.CollectAt(ctx, base.Add(time.Second), &dst); err != nil {
			t.Fatalf("dt==0 read reset tick error = %v", err)
		}
		if dst.ReadBytesPerSec != 0 || dst.WriteBytesPerSec != 0 {
			t.Fatalf("dt==0 read reset rates = (%v, %v), want (0, 0)", dst.ReadBytesPerSec, dst.WriteBytesPerSec)
		}

		// Tick 5: base + 2s measures delta from re-anchored (1_000, 30_000).
		provider.counters = []collector.DiskIOCounter{
			{Name: "disk0", ReadBytes: 3_500, WriteBytes: 35_000},
		}
		if err := probe.CollectAt(ctx, base.Add(2*time.Second), &dst); err != nil {
			t.Fatalf("tick 5 error = %v", err)
		}
		if math.Abs(dst.ReadBytesPerSec-2_500) > 1e-6 || math.Abs(dst.WriteBytesPerSec-5_000) > 1e-6 {
			t.Fatalf("tick 5 rates = (%v, %v), want (2500, 5000)", dst.ReadBytesPerSec, dst.WriteBytesPerSec)
		}

		// Tick 6: dt < 0 with write counter reset -> re-anchors timestamp and counters.
		tReanchor := base.Add(1500 * time.Millisecond)
		provider.counters = []collector.DiskIOCounter{
			{Name: "disk0", ReadBytes: 3_500, WriteBytes: 200},
		}
		if err := probe.CollectAt(ctx, tReanchor, &dst); err != nil {
			t.Fatalf("dt<0 write reset tick error = %v", err)
		}
		if dst.ReadBytesPerSec != 0 || dst.WriteBytesPerSec != 0 {
			t.Fatalf("dt<0 write reset rates = (%v, %v), want (0, 0)", dst.ReadBytesPerSec, dst.WriteBytesPerSec)
		}

		// Tick 7: tReanchor + 1s measures delta from re-anchored (3_500, 200).
		provider.counters = []collector.DiskIOCounter{
			{Name: "disk0", ReadBytes: 4_500, WriteBytes: 1_200},
		}
		if err := probe.CollectAt(ctx, tReanchor.Add(time.Second), &dst); err != nil {
			t.Fatalf("tick 7 error = %v", err)
		}
		if math.Abs(dst.ReadBytesPerSec-1_000) > 1e-6 || math.Abs(dst.WriteBytesPerSec-1_000) > 1e-6 {
			t.Fatalf("tick 7 rates = (%v, %v), want (1000, 1000)", dst.ReadBytesPerSec, dst.WriteBytesPerSec)
		}
	})
}

func TestDiskProbe_PartialDegradationAndErrors(t *testing.T) {
	t.Parallel()

	errUsage := errors.New("statfs failed")
	errIO := errors.New("iokit counters failed")

	t.Run("IOCounters failure preserves volume usage", func(t *testing.T) {
		t.Parallel()
		probe := collector.NewDiskProbeWithOS(&stubDiskProvider{
			usageByPath: map[string]collector.DiskUsageSample{
				"/": {TotalBytes: 1000, UsedBytes: 750, FreeBytes: 250, UsedPercent: 120.0},
			},
			ioErr: errIO,
		}, "darwin", "")

		var dst collector.DiskMetrics
		err := probe.Collect(t.Context(), &dst)
		if !errors.Is(err, errIO) {
			t.Fatalf("Collect() error = %v, want errors.Is(_, %v)", err, errIO)
		}
		if dst.TotalBytes != 1000 || dst.UsedPercent != 100 {
			t.Fatalf("surviving DiskMetrics = %+v, want TotalBytes=1000 UsedPercent=100", dst)
		}
	})

	t.Run("IOCounters partial error still aggregates surviving drive counters", func(t *testing.T) {
		t.Parallel()
		errLockedDrive := errors.New("drive E: access denied")
		provider := &stubDiskProvider{
			usageByPath: map[string]collector.DiskUsageSample{
				`C:\`: {TotalBytes: 2000, UsedBytes: 1000, FreeBytes: 1000, UsedPercent: 50.0},
			},
			counters: []collector.DiskIOCounter{
				{Name: "C:", ReadBytes: 10_000, WriteBytes: 20_000},
			},
			ioErr: errLockedDrive,
		}
		probe := collector.NewDiskProbeWithOS(provider, "windows", "C:")
		base := time.Now()
		var dst collector.DiskMetrics

		if err := probe.CollectAt(t.Context(), base, &dst); !errors.Is(err, errLockedDrive) {
			t.Fatalf("tick 1 error = %v, want errors.Is(_, %v)", err, errLockedDrive)
		}
		provider.counters = []collector.DiskIOCounter{
			{Name: "C:", ReadBytes: 18_000, WriteBytes: 32_000},
		}
		if err := probe.CollectAt(t.Context(), base.Add(time.Second), &dst); !errors.Is(err, errLockedDrive) {
			t.Fatalf("tick 2 error = %v, want errors.Is(_, %v)", err, errLockedDrive)
		}
		if dst.ReadBytesPerSec != 8_000 || dst.WriteBytesPerSec != 12_000 {
			t.Fatalf("partial IO surviving rates = (%v, %v), want (8000, 12000)",
				dst.ReadBytesPerSec, dst.WriteBytesPerSec)
		}
	})

	t.Run("Usage failure preserves IO delta rates", func(t *testing.T) {
		t.Parallel()
		provider := &stubDiskProvider{
			defaultErr: errUsage,
			counters:   []collector.DiskIOCounter{{Name: "disk0", ReadBytes: 1000, WriteBytes: 2000}},
		}
		probe := collector.NewDiskProbeWithOS(provider, "darwin", "")
		base := time.Now()
		var dst collector.DiskMetrics

		if err := probe.CollectAt(t.Context(), base, &dst); !errors.Is(err, errUsage) {
			t.Fatalf("tick 1 error = %v, want errors.Is(_, %v)", err, errUsage)
		}
		provider.counters = []collector.DiskIOCounter{{Name: "disk0", ReadBytes: 5000, WriteBytes: 8000}}
		if err := probe.CollectAt(t.Context(), base.Add(time.Second), &dst); !errors.Is(err, errUsage) {
			t.Fatalf("tick 2 error = %v, want errors.Is(_, %v)", err, errUsage)
		}
		if dst.ReadBytesPerSec != 4000 || dst.WriteBytesPerSec != 6000 {
			t.Fatalf("surviving IO rates = (%v, %v), want (4000, 6000)", dst.ReadBytesPerSec, dst.WriteBytesPerSec)
		}
	})

	t.Run("canceled context and nil dst", func(t *testing.T) {
		t.Parallel()
		probe := collector.NewDiskProbeWithOS(&stubDiskProvider{}, "darwin", "")
		if err := probe.Collect(t.Context(), nil); err != nil {
			t.Fatalf("Collect(nil dst) error = %v, want nil", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		var dst collector.DiskMetrics
		if err := probe.Collect(ctx, &dst); !errors.Is(err, context.Canceled) {
			t.Fatalf("Collect(canceled ctx) error = %v, want context.Canceled", err)
		}
	})
}

func TestDiskProbe_SteadyStateZeroAllocs(t *testing.T) {
	// Use a zero-allocation fixed-path mock for steady-state probe measurement.
	provider := &fixedDiskProvider{
		usage: collector.DiskUsageSample{
			TotalBytes:  1 << 40,
			UsedBytes:   512 << 30,
			FreeBytes:   512 << 30,
			UsedPercent: 50.0,
		},
		counters: []collector.DiskIOCounter{
			{Name: "disk0", ReadBytes: 100_000, WriteBytes: 200_000},
		},
	}
	probe := collector.NewDiskProbeWithOS(provider, "darwin", "")
	ctx := t.Context()
	now := time.Now()
	var dst collector.DiskMetrics

	if err := probe.CollectAt(ctx, now, &dst); err != nil {
		t.Fatalf("warmup CollectAt() error = %v", err)
	}

	allocs := testing.AllocsPerRun(1000, func() {
		now = now.Add(time.Second)
		provider.counters[0].ReadBytes += 8192
		provider.counters[0].WriteBytes += 4096
		if err := probe.CollectAt(ctx, now, &dst); err != nil {
			t.Fatalf("CollectAt() error = %v", err)
		}
	})
	if allocs != 0 {
		t.Fatalf("steady-state DiskProbe.CollectAt allocs = %v, want 0", allocs)
	}
}

type fixedDiskProvider struct {
	usage    collector.DiskUsageSample
	counters []collector.DiskIOCounter
}

func (f *fixedDiskProvider) Usage(_ context.Context, _ string) (collector.DiskUsageSample, error) {
	return f.usage, nil
}

func (f *fixedDiskProvider) IOCounters(_ context.Context) ([]collector.DiskIOCounter, error) {
	return f.counters, nil
}
