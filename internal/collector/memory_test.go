package collector_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"murmur/internal/collector"
)

type stubMemoryProvider struct {
	vm      collector.VirtualMemorySample
	swap    collector.SwapMemorySample
	vmErr   error
	swapErr error
}

func (s *stubMemoryProvider) VirtualMemory(ctx context.Context) (collector.VirtualMemorySample, error) {
	if err := ctx.Err(); err != nil {
		return collector.VirtualMemorySample{}, err
	}
	if s.vmErr != nil {
		return collector.VirtualMemorySample{}, s.vmErr
	}
	return s.vm, nil
}

func (s *stubMemoryProvider) SwapMemory(ctx context.Context) (collector.SwapMemorySample, error) {
	if err := ctx.Err(); err != nil {
		return collector.SwapMemorySample{}, err
	}
	if s.swapErr != nil {
		return collector.SwapMemorySample{}, s.swapErr
	}
	return s.swap, nil
}

func TestMemoryProbe_Collect(t *testing.T) {
	t.Parallel()

	errVMBoom := errors.New("virtual memory unavailable")
	errSwapBoom := errors.New("swap pdh counter unavailable")

	const gib = 1024 * 1024 * 1024

	tests := []struct {
		name           string
		provider       *stubMemoryProvider
		want           collector.MemoryMetrics
		wantErr        bool
		wantErrTargets []error
	}{
		{
			name: "normal virtual and swap readings",
			provider: &stubMemoryProvider{
				vm: collector.VirtualMemorySample{
					TotalBytes:     32 * gib,
					UsedBytes:      14 * gib,
					AvailableBytes: 18 * gib,
					UsedPercent:    43.75,
				},
				swap: collector.SwapMemorySample{
					TotalBytes:  8 * gib,
					UsedBytes:   2 * gib,
					UsedPercent: 25.0,
				},
			},
			want: collector.MemoryMetrics{
				TotalBytes:     32 * gib,
				UsedBytes:      14 * gib,
				AvailableBytes: 18 * gib,
				SwapTotalBytes: 8 * gib,
				SwapUsedBytes:  2 * gib,
				UsedPercent:    43.75,
				SwapPercent:    25.0,
			},
		},
		{
			name: "clamps non-finite and out-of-bounds percentages",
			provider: &stubMemoryProvider{
				vm: collector.VirtualMemorySample{
					TotalBytes:     16 * gib,
					UsedBytes:      16 * gib,
					AvailableBytes: 0,
					UsedPercent:    108.5,
				},
				swap: collector.SwapMemorySample{
					TotalBytes:  0,
					UsedBytes:   0,
					UsedPercent: math.NaN(),
				},
			},
			want: collector.MemoryMetrics{
				TotalBytes:     16 * gib,
				UsedBytes:      16 * gib,
				AvailableBytes: 0,
				SwapTotalBytes: 0,
				SwapUsedBytes:  0,
				UsedPercent:    100,
				SwapPercent:    0,
			},
		},
		{
			name: "swap failure preserves virtual memory metrics",
			provider: &stubMemoryProvider{
				vm: collector.VirtualMemorySample{
					TotalBytes:     64 * gib,
					UsedBytes:      24 * gib,
					AvailableBytes: 40 * gib,
					UsedPercent:    37.5,
				},
				swapErr: errSwapBoom,
			},
			want: collector.MemoryMetrics{
				TotalBytes:     64 * gib,
				UsedBytes:      24 * gib,
				AvailableBytes: 40 * gib,
				UsedPercent:    37.5,
			},
			wantErrTargets: []error{errSwapBoom},
		},
		{
			name: "virtual failure preserves swap metrics",
			provider: &stubMemoryProvider{
				vmErr: errVMBoom,
				swap: collector.SwapMemorySample{
					TotalBytes:  4 * gib,
					UsedBytes:   1 * gib,
					UsedPercent: 25.0,
				},
			},
			want: collector.MemoryMetrics{
				SwapTotalBytes: 4 * gib,
				SwapUsedBytes:  1 * gib,
				SwapPercent:    25.0,
			},
			wantErrTargets: []error{errVMBoom},
		},
		{
			name: "corrupt underflowed swap total is rejected while preserving virtual memory",
			provider: &stubMemoryProvider{
				vm: collector.VirtualMemorySample{
					TotalBytes:     32 * gib,
					UsedBytes:      16 * gib,
					AvailableBytes: 16 * gib,
					UsedPercent:    50.0,
				},
				swap: collector.SwapMemorySample{
					TotalBytes:  ^uint64(0),
					UsedBytes:   4 * gib,
					UsedPercent: 10.0,
				},
			},
			want: collector.MemoryMetrics{
				TotalBytes:     32 * gib,
				UsedBytes:      16 * gib,
				AvailableBytes: 16 * gib,
				UsedPercent:    50.0,
			},
			wantErr: true,
		},
		{
			name: "corrupt swap used exceeding total is rejected while preserving virtual memory",
			provider: &stubMemoryProvider{
				vm: collector.VirtualMemorySample{
					TotalBytes:     32 * gib,
					UsedBytes:      12 * gib,
					AvailableBytes: 20 * gib,
					UsedPercent:    37.5,
				},
				swap: collector.SwapMemorySample{
					TotalBytes:  4 * gib,
					UsedBytes:   8 * gib,
					UsedPercent: 200.0,
				},
			},
			want: collector.MemoryMetrics{
				TotalBytes:     32 * gib,
				UsedBytes:      12 * gib,
				AvailableBytes: 20 * gib,
				UsedPercent:    37.5,
			},
			wantErr: true,
		},
		{
			name: "both sub-probes fail zeroes destination and joins errors",
			provider: &stubMemoryProvider{
				vmErr:   errVMBoom,
				swapErr: errSwapBoom,
			},
			want:           collector.MemoryMetrics{},
			wantErrTargets: []error{errVMBoom, errSwapBoom},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			probe := collector.NewMemoryProbe(tc.provider)
			dst := collector.MemoryMetrics{
				TotalBytes:     999,
				UsedBytes:      888,
				AvailableBytes: 111,
				SwapTotalBytes: 777,
				SwapUsedBytes:  666,
				UsedPercent:    88.8,
				SwapPercent:    77.7,
			}

			err := probe.Collect(t.Context(), &dst)
			if !tc.wantErr && len(tc.wantErrTargets) == 0 && err != nil {
				t.Fatalf("Collect() unexpected error = %v", err)
			}
			if tc.wantErr && err == nil {
				t.Fatal("Collect() error = nil, want non-nil error")
			}
			for _, target := range tc.wantErrTargets {
				if !errors.Is(err, target) {
					t.Fatalf("Collect() error = %v, want errors.Is(_, %v)", err, target)
				}
			}

			if dst != tc.want {
				t.Fatalf("MemoryMetrics = %+v, want %+v", dst, tc.want)
			}
		})
	}
}

func TestMemoryProbe_ContextCanceledAndNilDst(t *testing.T) {
	t.Parallel()

	probe := collector.NewMemoryProbe(&stubMemoryProvider{})
	if err := probe.Collect(t.Context(), nil); err != nil {
		t.Fatalf("Collect(nil dst) error = %v, want nil", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	var dst collector.MemoryMetrics
	if err := probe.Collect(ctx, &dst); !errors.Is(err, context.Canceled) {
		t.Fatalf("Collect(canceled ctx) error = %v, want context.Canceled", err)
	}
}

func TestMemoryProbe_SteadyStateZeroAllocs(t *testing.T) {
	provider := &stubMemoryProvider{
		vm: collector.VirtualMemorySample{
			TotalBytes:     32 << 30,
			UsedBytes:      16 << 30,
			AvailableBytes: 16 << 30,
			UsedPercent:    50.0,
		},
		swap: collector.SwapMemorySample{
			TotalBytes:  8 << 30,
			UsedBytes:   1 << 30,
			UsedPercent: 12.5,
		},
	}
	probe := collector.NewMemoryProbe(provider)
	ctx := t.Context()
	var dst collector.MemoryMetrics

	allocs := testing.AllocsPerRun(1000, func() {
		if err := probe.Collect(ctx, &dst); err != nil {
			t.Fatalf("Collect() error = %v", err)
		}
	})
	if allocs != 0 {
		t.Fatalf("steady-state MemoryProbe.Collect allocs = %v, want 0", allocs)
	}
}
