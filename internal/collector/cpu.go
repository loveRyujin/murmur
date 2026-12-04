package collector

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"

	gopsutilcpu "github.com/shirou/gopsutil/v4/cpu"
)

// CPUProvider supplies raw host CPU utilization percentages and logical
// processor counts.
type CPUProvider interface {
	// Percent returns overall utilization (single-element slice when perCPU is
	// false) or per-logical-core utilization percentages when perCPU is true.
	Percent(ctx context.Context, perCPU bool) ([]float64, error)

	// LogicalCores returns the host's total logical processor count.
	LogicalCores(ctx context.Context) (int, error)
}

type defaultCPUProvider struct{}

func (defaultCPUProvider) Percent(ctx context.Context, perCPU bool) ([]float64, error) {
	return gopsutilcpu.PercentWithContext(ctx, 0, perCPU)
}

func (defaultCPUProvider) LogicalCores(ctx context.Context) (int, error) {
	return gopsutilcpu.CountsWithContext(ctx, true)
}

// CPUProbe samples aggregate and per-core CPU utilization into [CPUMetrics]
// using a single per-core snapshot per tick and reusing a preallocated float32
// conversion buffer.
//
// Note: the default gopsutil/v4 provider computes interval=0 percentages
// against package-global previous CPU times, so a process should run a single
// host-backed [CPUProbe] / [Sampler]. Do not copy a CPUProbe after first use.
type CPUProbe struct {
	noCopy             noCopy
	provider           CPUProvider
	scratch            []float32
	lastPerCoreLen     int
	cachedLogicalCores uint16
	hasLogicalCores    bool
}

// NewCPUProbe returns a [CPUProbe] backed by provider, or the default pure-Go
// gopsutil/v4 implementation when provider is nil.
func NewCPUProbe(provider CPUProvider) *CPUProbe {
	if provider == nil {
		provider = defaultCPUProvider{}
	}
	return &CPUProbe{
		provider:       provider,
		scratch:        make([]float32, 0, MaxLogicalCores),
		lastPerCoreLen: -1,
	}
}

// Collect populates *dst with clamped aggregate and per-core CPU utilization
// and logical core count. Aggregate TotalPercent is derived from the single
// per-core reading when non-empty (halving OS CPU-time syscalls), falling back
// to Percent(ctx, false) only when per-core readings are empty or unavailable.
// LogicalCores is cached across ticks and refreshed if len(perCore) changes.
func (p *CPUProbe) Collect(ctx context.Context, dst *CPUMetrics) error {
	if dst == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	provider := p.provider
	if provider == nil {
		provider = defaultCPUProvider{}
	}

	var totalErr, coreErr, countErr error

	perCore, err := provider.Percent(ctx, true)
	if err != nil {
		coreErr = fmt.Errorf("cpu per-core percent: %w", err)
		dst.SetCores(nil)

		totals, fallbackErr := provider.Percent(ctx, false)
		if fallbackErr != nil {
			totalErr = fmt.Errorf("cpu total percent: %w", fallbackErr)
			dst.TotalPercent = 0
		} else if len(totals) > 0 {
			dst.TotalPercent = ClampPercent(float32(totals[0]))
		} else {
			dst.TotalPercent = 0
		}
	} else {
		n := len(perCore)
		p.scratch = slices.Grow(p.scratch[:0], n)[:n]
		var sum float64
		for i, v := range perCore {
			clamped := ClampPercent(float32(v))
			p.scratch[i] = clamped
			sum += float64(clamped)
		}
		dst.SetCores(p.scratch)

		if n > 0 {
			dst.TotalPercent = ClampPercent(float32(sum / float64(n)))
		} else {
			totals, fallbackErr := provider.Percent(ctx, false)
			if fallbackErr != nil {
				totalErr = fmt.Errorf("cpu total percent: %w", fallbackErr)
				dst.TotalPercent = 0
			} else if len(totals) > 0 {
				dst.TotalPercent = ClampPercent(float32(totals[0]))
			} else {
				dst.TotalPercent = 0
			}
		}
	}

	needLogicalRefresh := !p.hasLogicalCores || (coreErr == nil && len(perCore) != p.lastPerCoreLen)
	if needLogicalRefresh {
		logicalCount, err := provider.LogicalCores(ctx)
		if err != nil {
			countErr = fmt.Errorf("cpu logical core count: %w", err)
		} else {
			if coreErr == nil {
				p.lastPerCoreLen = len(perCore)
			}
			switch {
			case logicalCount > 0:
				p.cachedLogicalCores = uint16(min(logicalCount, math.MaxUint16))
				p.hasLogicalCores = true
			case coreErr == nil && len(perCore) > 0:
				p.cachedLogicalCores = uint16(min(len(perCore), math.MaxUint16))
				p.hasLogicalCores = true
			}
		}
	}

	if countErr == nil && p.hasLogicalCores && p.cachedLogicalCores > 0 {
		dst.LogicalCoreCount = p.cachedLogicalCores
	}

	if totalErr == nil && coreErr == nil && countErr == nil {
		return nil
	}
	return errors.Join(totalErr, coreErr, countErr)
}
