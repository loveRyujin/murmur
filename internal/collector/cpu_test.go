package collector_test

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"

	"murmur/internal/collector"
)

type stubCPUProvider struct {
	total        []float64
	perCore      []float64
	logicalCores int
	totalErr     error
	perCoreErr   error
	coresErr     error
	totalCalls   int
	perCoreCalls int
	logicalCalls int
}

func (s *stubCPUProvider) Percent(ctx context.Context, perCPU bool) ([]float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if perCPU {
		s.perCoreCalls++
		if s.perCoreErr != nil {
			return nil, s.perCoreErr
		}
		return s.perCore, nil
	}
	s.totalCalls++
	if s.totalErr != nil {
		return nil, s.totalErr
	}
	return s.total, nil
}

func (s *stubCPUProvider) LogicalCores(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s.logicalCalls++
	if s.coresErr != nil {
		return 0, s.coresErr
	}
	return s.logicalCores, nil
}

func TestCPUProbe_Collect(t *testing.T) {
	t.Parallel()

	errTotalBoom := errors.New("total query failed")
	errPerCoreBoom := errors.New("per-core query failed")
	errCountBoom := errors.New("logical count query failed")

	oversizedCores := make([]float64, collector.MaxLogicalCores+32)
	wantOversizedPrefix := make([]float32, collector.MaxLogicalCores)
	var oversizedSum float64
	for i := range oversizedCores {
		val := float64(i % 100)
		oversizedCores[i] = val
		oversizedSum += val
		if i < collector.MaxLogicalCores {
			wantOversizedPrefix[i] = float32(val)
		}
	}
	wantOversizedMean := float32(oversizedSum / float64(len(oversizedCores)))

	tests := []struct {
		name             string
		provider         *stubCPUProvider
		wantTotal        float32
		wantCores        []float32
		wantCoreCount    uint16
		wantLogicalCores uint16
		wantTotalCalls   int
		wantErrTargets   []error
	}{
		{
			name: "normal multi-core reading derives TotalPercent in single per-core pass",
			provider: &stubCPUProvider{
				total:        []float64{99.0}, // must not be queried when perCore is non-empty
				perCore:      []float64{10.0, 25.5, 54.5, 60.0},
				logicalCores: 4,
			},
			wantTotal:        37.5,
			wantCores:        []float32{10.0, 25.5, 54.5, 60.0},
			wantCoreCount:    4,
			wantLogicalCores: 4,
			wantTotalCalls:   0,
		},
		{
			name: "clamps out-of-range and non-finite per-core percentages before averaging",
			provider: &stubCPUProvider{
				perCore:      []float64{-12.0, math.NaN(), math.Inf(1), math.Inf(-1), 50.25},
				logicalCores: 5,
			},
			wantTotal:        float32((100.0 + 50.25) / 5.0),
			wantCores:        []float32{0, 0, 100, 0, 50.25},
			wantCoreCount:    5,
			wantLogicalCores: 5,
			wantTotalCalls:   0,
		},
		{
			name: "empty per-core slice falls back to Percent(false) total",
			provider: &stubCPUProvider{
				total:        []float64{142.8},
				perCore:      nil,
				logicalCores: 8,
			},
			wantTotal:        100,
			wantCores:        nil,
			wantCoreCount:    0,
			wantLogicalCores: 8,
			wantTotalCalls:   1,
		},
		{
			name: "caps PerCore at MaxLogicalCores and preserves full LogicalCoreCount and mean",
			provider: &stubCPUProvider{
				perCore:      oversizedCores,
				logicalCores: collector.MaxLogicalCores + 32,
			},
			wantTotal:        wantOversizedMean,
			wantCores:        wantOversizedPrefix,
			wantCoreCount:    collector.MaxLogicalCores,
			wantLogicalCores: collector.MaxLogicalCores + 32,
			wantTotalCalls:   0,
		},
		{
			name: "partial failure when per-core fails falls back to Percent(false) and logical count",
			provider: &stubCPUProvider{
				total:        []float64{64.0},
				perCoreErr:   errPerCoreBoom,
				logicalCores: 16,
			},
			wantTotal:        64.0,
			wantCores:        nil,
			wantCoreCount:    0,
			wantLogicalCores: 16,
			wantTotalCalls:   1,
			wantErrTargets:   []error{errPerCoreBoom},
		},
		{
			name: "partial failure when logical count fails falls back to per-core length",
			provider: &stubCPUProvider{
				perCore:  []float64{10.0, 34.0},
				coresErr: errCountBoom,
			},
			wantTotal:        22.0,
			wantCores:        []float32{10.0, 34.0},
			wantCoreCount:    2,
			wantLogicalCores: 2,
			wantTotalCalls:   0,
			wantErrTargets:   []error{errCountBoom},
		},
		{
			name: "all sub-queries fail joins errors and clears stale destination",
			provider: &stubCPUProvider{
				totalErr:   errTotalBoom,
				perCoreErr: errPerCoreBoom,
				coresErr:   errCountBoom,
			},
			wantTotal:        0,
			wantCores:        nil,
			wantCoreCount:    0,
			wantLogicalCores: 0,
			wantTotalCalls:   1,
			wantErrTargets:   []error{errTotalBoom, errPerCoreBoom, errCountBoom},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			probe := collector.NewCPUProbe(tc.provider)
			// Pre-populate dst with stale readings to verify clean overwrite/clear.
			var dst collector.CPUMetrics
			dst.TotalPercent = 99.0
			dst.SetCores([]float32{91, 92, 93, 94, 95, 96})

			err := probe.Collect(t.Context(), &dst)
			if len(tc.wantErrTargets) == 0 && err != nil {
				t.Fatalf("Collect() unexpected error = %v", err)
			}
			for _, target := range tc.wantErrTargets {
				if !errors.Is(err, target) {
					t.Fatalf("Collect() error = %v, want errors.Is(_, %v)", err, target)
				}
			}

			if math.Abs(float64(dst.TotalPercent-tc.wantTotal)) > 1e-4 {
				t.Fatalf("TotalPercent = %v, want %v", dst.TotalPercent, tc.wantTotal)
			}
			if dst.CoreCount != tc.wantCoreCount {
				t.Fatalf("CoreCount = %d, want %d", dst.CoreCount, tc.wantCoreCount)
			}
			if dst.LogicalCoreCount != tc.wantLogicalCores {
				t.Fatalf("LogicalCoreCount = %d, want %d", dst.LogicalCoreCount, tc.wantLogicalCores)
			}
			if !slices.Equal(dst.Cores(), tc.wantCores) {
				t.Fatalf("Cores() = %v, want %v", dst.Cores(), tc.wantCores)
			}
			if tc.provider.totalCalls != tc.wantTotalCalls {
				t.Fatalf("Percent(false) calls = %d, want %d", tc.provider.totalCalls, tc.wantTotalCalls)
			}
		})
	}
}

func TestCPUProbe_CachesLogicalCoresAndRefreshesOnTopologyChange(t *testing.T) {
	t.Parallel()

	provider := &stubCPUProvider{
		perCore:      []float64{20, 40, 60, 80},
		logicalCores: 4,
	}
	probe := collector.NewCPUProbe(provider)
	ctx := t.Context()
	var dst collector.CPUMetrics

	for range 5 {
		if err := probe.Collect(ctx, &dst); err != nil {
			t.Fatalf("Collect() error = %v", err)
		}
	}
	if provider.logicalCalls != 1 {
		t.Fatalf("LogicalCores() calls across 5 steady ticks = %d, want 1", provider.logicalCalls)
	}
	if provider.totalCalls != 0 {
		t.Fatalf("Percent(false) calls = %d, want 0", provider.totalCalls)
	}

	// Simulate CPU hot-add changing len(perCore) from 4 to 8 -> refreshes LogicalCores.
	provider.perCore = []float64{10, 20, 30, 40, 50, 60, 70, 80}
	provider.logicalCores = 8
	if err := probe.Collect(ctx, &dst); err != nil {
		t.Fatalf("Collect() after hot-add error = %v", err)
	}
	if provider.logicalCalls != 2 {
		t.Fatalf("LogicalCores() calls after core-count change = %d, want 2", provider.logicalCalls)
	}
	if dst.LogicalCoreCount != 8 {
		t.Fatalf("LogicalCoreCount = %d, want 8", dst.LogicalCoreCount)
	}

	// If LogicalCores fails on a subsequent topology change, keep fresh per-core count
	// instead of regressing to the stale cached value, and retry on the next tick.
	errCountDown := errors.New("logical cores query failed")
	provider.perCore = []float64{10, 20, 30, 40, 50, 60}
	provider.coresErr = errCountDown
	if err := probe.Collect(ctx, &dst); !errors.Is(err, errCountDown) {
		t.Fatalf("Collect() on hot-remove count error = %v, want errors.Is(_, %v)", err, errCountDown)
	}
	if dst.LogicalCoreCount != 6 {
		t.Fatalf("LogicalCoreCount during failed refresh = %d, want 6", dst.LogicalCoreCount)
	}

	provider.coresErr = nil
	provider.logicalCores = 6
	if err := probe.Collect(ctx, &dst); err != nil {
		t.Fatalf("Collect() recovery error = %v", err)
	}
	if provider.logicalCalls != 4 {
		t.Fatalf("LogicalCores() calls after recovery = %d, want 4", provider.logicalCalls)
	}
	if dst.LogicalCoreCount != 6 {
		t.Fatalf("LogicalCoreCount after recovery = %d, want 6", dst.LogicalCoreCount)
	}
}

func TestCPUProbe_ContextCanceledAndNilDst(t *testing.T) {
	t.Parallel()

	probe := collector.NewCPUProbe(&stubCPUProvider{
		perCore:      []float64{50.0},
		logicalCores: 1,
	})

	if err := probe.Collect(t.Context(), nil); err != nil {
		t.Fatalf("Collect(nil dst) error = %v, want nil", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	var dst collector.CPUMetrics
	if err := probe.Collect(ctx, &dst); !errors.Is(err, context.Canceled) {
		t.Fatalf("Collect(canceled ctx) error = %v, want context.Canceled", err)
	}
}

func TestCPUProbe_SteadyStateZeroAllocs(t *testing.T) {
	provider := &stubCPUProvider{
		perCore:      []float64{10, 20, 30, 40, 50, 60, 70, 80},
		logicalCores: 8,
	}
	probe := collector.NewCPUProbe(provider)
	ctx := t.Context()
	var dst collector.CPUMetrics

	// Warm up tick 1 to populate cachedLogicalCores.
	if err := probe.Collect(ctx, &dst); err != nil {
		t.Fatalf("warmup Collect() error = %v", err)
	}

	allocs := testing.AllocsPerRun(1000, func() {
		if err := probe.Collect(ctx, &dst); err != nil {
			t.Fatalf("Collect() error = %v", err)
		}
	})
	if allocs != 0 {
		t.Fatalf("steady-state CPUProbe.Collect allocs = %v, want 0", allocs)
	}
}
