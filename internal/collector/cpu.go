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
// while reusing a preallocated float32 conversion buffer across ticks.
//
// CPUProbe maintains mutable scratch storage and is intended for serialized use
// by a single [Sampler]. Do not copy a CPUProbe after first use.
type CPUProbe struct {
	noCopy   noCopy
	provider CPUProvider
	scratch  []float32
}

// NewCPUProbe returns a [CPUProbe] backed by provider, or the default pure-Go
// gopsutil/v4 implementation when provider is nil.
func NewCPUProbe(provider CPUProvider) *CPUProbe {
	if provider == nil {
		provider = defaultCPUProvider{}
	}
	return &CPUProbe{
		provider: provider,
		scratch:  make([]float32, 0, MaxLogicalCores),
	}
}

// Collect populates *dst with clamped aggregate and per-core CPU utilization
// and logical core count. If a sub-query fails, surviving readings are still
// recorded and all errors are joined.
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
	var hasTotal bool

	totals, err := provider.Percent(ctx, false)
	if err != nil {
		totalErr = fmt.Errorf("cpu total percent: %w", err)
		dst.TotalPercent = 0
	} else if len(totals) > 0 {
		dst.TotalPercent = ClampPercent(float32(totals[0]))
		hasTotal = true
	} else {
		dst.TotalPercent = 0
	}

	perCore, err := provider.Percent(ctx, true)
	if err != nil {
		coreErr = fmt.Errorf("cpu per-core percent: %w", err)
		dst.SetCores(nil)
	} else {
		n := len(perCore)
		p.scratch = slices.Grow(p.scratch[:0], n)[:n]
		for i, v := range perCore {
			p.scratch[i] = float32(v)
		}
		dst.SetCores(p.scratch)

		if !hasTotal && n > 0 {
			var sum float64
			for _, v := range dst.Cores() {
				sum += float64(v)
			}
			// When n > MaxLogicalCores, include remaining clamped cores in the fallback mean.
			for _, v := range p.scratch[len(dst.Cores()):] {
				sum += float64(ClampPercent(v))
			}
			dst.TotalPercent = ClampPercent(float32(sum / float64(n)))
		}
	}

	logicalCount, err := provider.LogicalCores(ctx)
	if err != nil {
		countErr = fmt.Errorf("cpu logical core count: %w", err)
	} else if logicalCount > 0 {
		dst.LogicalCoreCount = uint16(min(logicalCount, math.MaxUint16))
	}

	if totalErr == nil && coreErr == nil && countErr == nil {
		return nil
	}
	return errors.Join(totalErr, coreErr, countErr)
}
