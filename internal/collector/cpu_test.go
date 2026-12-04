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
}

func (s *stubCPUProvider) Percent(ctx context.Context, perCPU bool) ([]float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if perCPU {
		if s.perCoreErr != nil {
			return nil, s.perCoreErr
		}
		return s.perCore, nil
	}
	if s.totalErr != nil {
		return nil, s.totalErr
	}
	return s.total, nil
}

func (s *stubCPUProvider) LogicalCores(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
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
	for i := range oversizedCores {
		oversizedCores[i] = float64(i % 100)
		if i < collector.MaxLogicalCores {
			wantOversizedPrefix[i] = float32(i % 100)
		}
	}

	tests := []struct {
		name             string
		provider         *stubCPUProvider
		wantTotal        float32
		wantCores        []float32
		wantCoreCount    uint16
		wantLogicalCores uint16
		wantErrTargets   []error
	}{
		{
			name: "normal multi-core reading",
			provider: &stubCPUProvider{
				total:        []float64{37.5},
				perCore:      []float64{10.0, 25.5, 54.5, 60.0},
				logicalCores: 4,
			},
			wantTotal:        37.5,
			wantCores:        []float32{10.0, 25.5, 54.5, 60.0},
			wantCoreCount:    4,
			wantLogicalCores: 4,
		},
		{
			name: "clamps out-of-range and non-finite percentages",
			provider: &stubCPUProvider{
				total:        []float64{142.8},
				perCore:      []float64{-12.0, math.NaN(), math.Inf(1), math.Inf(-1), 50.25},
				logicalCores: 5,
			},
			wantTotal:        100,
			wantCores:        []float32{0, 0, 100, 0, 50.25},
			wantCoreCount:    5,
			wantLogicalCores: 5,
		},
		{
			name: "caps PerCore at MaxLogicalCores and preserves LogicalCoreCount",
			provider: &stubCPUProvider{
				total:        []float64{48.0},
				perCore:      oversizedCores,
				logicalCores: collector.MaxLogicalCores + 32,
			},
			wantTotal:        48.0,
			wantCores:        wantOversizedPrefix,
			wantCoreCount:    collector.MaxLogicalCores,
			wantLogicalCores: collector.MaxLogicalCores + 32,
		},
		{
			name: "partial failure when per-core fails preserves total and logical count",
			provider: &stubCPUProvider{
				total:        []float64{64.0},
				perCoreErr:   errPerCoreBoom,
				logicalCores: 16,
			},
			wantTotal:        64.0,
			wantCores:        nil,
			wantCoreCount:    0,
			wantLogicalCores: 16,
			wantErrTargets:   []error{errPerCoreBoom},
		},
		{
			name: "partial failure when total fails derives mean from per-core",
			provider: &stubCPUProvider{
				totalErr:     errTotalBoom,
				perCore:      []float64{20.0, 40.0, 60.0, 80.0},
				logicalCores: 4,
			},
			wantTotal:        50.0,
			wantCores:        []float32{20.0, 40.0, 60.0, 80.0},
			wantCoreCount:    4,
			wantLogicalCores: 4,
			wantErrTargets:   []error{errTotalBoom},
		},
		{
			name: "partial failure when logical count fails falls back to per-core length",
			provider: &stubCPUProvider{
				total:    []float64{22.0},
				perCore:  []float64{10.0, 34.0},
				coresErr: errCountBoom,
			},
			wantTotal:        22.0,
			wantCores:        []float32{10.0, 34.0},
			wantCoreCount:    2,
			wantLogicalCores: 2,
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

			if dst.TotalPercent != tc.wantTotal {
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
		})
	}
}

func TestCPUProbe_ContextCanceledAndNilDst(t *testing.T) {
	t.Parallel()

	probe := collector.NewCPUProbe(&stubCPUProvider{
		total:        []float64{50.0},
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
		total:        []float64{42.5},
		perCore:      []float64{10, 20, 30, 40, 50, 60, 70, 80},
		logicalCores: 8,
	}
	probe := collector.NewCPUProbe(provider)
	ctx := t.Context()
	var dst collector.CPUMetrics

	allocs := testing.AllocsPerRun(1000, func() {
		if err := probe.Collect(ctx, &dst); err != nil {
			t.Fatalf("Collect() error = %v", err)
		}
	})
	if allocs != 0 {
		t.Fatalf("steady-state CPUProbe.Collect allocs = %v, want 0", allocs)
	}
}
