package collector

import (
	"context"
	"errors"
	"fmt"

	"github.com/shirou/gopsutil/v4/mem"
)

// maxPlausibleSwapBytes bounds valid swap/pagefile capacity (1 PiB) so uint64
// underflow in Windows commitLimit - physicalTotal is rejected cleanly instead
// of reporting exabyte swap totals.
const maxPlausibleSwapBytes = uint64(1) << 50

// errCorruptSwapCounters indicates implausible or underflowed OS swap figures.
var errCorruptSwapCounters = errors.New("corrupt swap counter values")

// VirtualMemorySample carries physical RAM capacity and utilization figures
// returned by a [MemoryProvider].
type VirtualMemorySample struct {
	TotalBytes     uint64
	UsedBytes      uint64
	AvailableBytes uint64
	UsedPercent    float64
}

// SwapMemorySample carries swap/pagefile capacity and utilization figures
// returned by a [MemoryProvider].
type SwapMemorySample struct {
	TotalBytes  uint64
	UsedBytes   uint64
	UsedPercent float64
}

// MemoryProvider supplies raw physical RAM and swap statistics.
type MemoryProvider interface {
	VirtualMemory(ctx context.Context) (VirtualMemorySample, error)
	SwapMemory(ctx context.Context) (SwapMemorySample, error)
}

type defaultMemoryProvider struct{}

func (defaultMemoryProvider) VirtualMemory(ctx context.Context) (VirtualMemorySample, error) {
	stat, err := mem.VirtualMemoryWithContext(ctx)
	if err != nil {
		return VirtualMemorySample{}, err
	}
	if stat == nil {
		return VirtualMemorySample{}, errors.New("nil virtual memory stat")
	}
	return VirtualMemorySample{
		TotalBytes:     stat.Total,
		UsedBytes:      stat.Used,
		AvailableBytes: stat.Available,
		UsedPercent:    stat.UsedPercent,
	}, nil
}

func (defaultMemoryProvider) SwapMemory(ctx context.Context) (SwapMemorySample, error) {
	stat, err := mem.SwapMemoryWithContext(ctx)
	if err != nil {
		return SwapMemorySample{}, err
	}
	if stat == nil {
		return SwapMemorySample{}, errors.New("nil swap memory stat")
	}
	return SwapMemorySample{
		TotalBytes:  stat.Total,
		UsedBytes:   stat.Used,
		UsedPercent: stat.UsedPercent,
	}, nil
}

// MemoryProbe samples physical RAM and swap usage into [MemoryMetrics].
type MemoryProbe struct {
	provider MemoryProvider
}

// NewMemoryProbe returns a [MemoryProbe] backed by provider, or the default
// pure-Go gopsutil/v4 implementation when provider is nil.
func NewMemoryProbe(provider MemoryProvider) *MemoryProbe {
	if provider == nil {
		provider = defaultMemoryProvider{}
	}
	return &MemoryProbe{provider: provider}
}

// Collect populates *dst with physical RAM and swap usage statistics. Virtual
// and swap sub-probes are queried independently so a failure in one still
// populates surviving metrics from the other while returning the joined error.
func (p *MemoryProbe) Collect(ctx context.Context, dst *MemoryMetrics) error {
	if dst == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	provider := p.provider
	if provider == nil {
		provider = defaultMemoryProvider{}
	}

	var out MemoryMetrics
	var vmErr, swapErr error

	vm, err := provider.VirtualMemory(ctx)
	if err != nil {
		vmErr = fmt.Errorf("virtual memory: %w", err)
	} else {
		out.TotalBytes = vm.TotalBytes
		out.UsedBytes = vm.UsedBytes
		out.AvailableBytes = vm.AvailableBytes
		out.UsedPercent = ClampPercent(float32(vm.UsedPercent))
	}

	sw, err := provider.SwapMemory(ctx)
	switch {
	case err != nil:
		swapErr = fmt.Errorf("swap memory: %w", err)
	case sw.TotalBytes > maxPlausibleSwapBytes || sw.UsedBytes > sw.TotalBytes:
		swapErr = fmt.Errorf("swap memory: %w", errCorruptSwapCounters)
	default:
		out.SwapTotalBytes = sw.TotalBytes
		out.SwapUsedBytes = sw.UsedBytes
		out.SwapPercent = ClampPercent(float32(sw.UsedPercent))
	}

	*dst = out
	if vmErr == nil && swapErr == nil {
		return nil
	}
	return errors.Join(vmErr, swapErr)
}
