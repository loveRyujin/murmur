package collector

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"murmur/internal/platform"
)

// Compile-time checks ensuring collector GPU array caps and engine kind enum
// values stay aligned with platform.
const (
	_ = uint(MaxGPUs - platform.MaxGPUs)
	_ = uint(platform.MaxGPUs - MaxGPUs)
	_ = uint(MaxGPUEngines - platform.MaxGPUEngines)
	_ = uint(platform.MaxGPUEngines - MaxGPUEngines)
)

// GPUProbe collects multi-GPU utilization and video memory telemetry via
// [platform.GPUReader], supporting auto-selection (preferring discrete /
// largest dedicated VRAM), manual adapter pinning, and platform demand-gating.
//
// [GPUProbe.SetPinnedGPU], [GPUProbe.SetActive], and [GPUProbe.Close] are safe
// for concurrent calls from any goroutine. [GPUProbe.Collect] is serialized by
// [Sampler] under its sampling mutex.
type GPUProbe struct {
	reader      platform.GPUReader
	demandGated bool

	active atomic.Bool

	cfgMu     sync.RWMutex
	pinnedGPU string

	readerMu  sync.Mutex
	closeOnce sync.Once
	closeErr  error
	closed    atomic.Bool

	hasSample bool
	cached    GPUMetrics
}

// NewGPUProbe constructs a [GPUProbe] backed by reader and the host platform's
// demand-gating policy (demand-gated on macOS where ioreg spawns a subprocess;
// always-warm on Windows where DXGI/PDH is fast and in-process). A nil reader
// defaults to [platform.NewGPUReader].
func NewGPUProbe(reader platform.GPUReader) *GPUProbe {
	return NewGPUProbeWithDemandGating(reader, platform.GPUDemandGated())
}

// NewGPUProbeWithDemandGating constructs a [GPUProbe] with an explicit
// demand-gating flag for deterministic testing.
func NewGPUProbeWithDemandGating(reader platform.GPUReader, demandGated bool) *GPUProbe {
	if reader == nil {
		reader = platform.NewGPUReader()
	}
	return &GPUProbe{
		reader:      reader,
		demandGated: demandGated,
	}
}

// SetPinnedGPU sets the preferred GPU adapter identifier ("" = Auto, preferring
// discrete / largest dedicated VRAM). Safe for concurrent calls.
func (p *GPUProbe) SetPinnedGPU(id string) {
	trimmed := strings.TrimSpace(id)
	p.cfgMu.Lock()
	p.pinnedGPU = trimmed
	p.cfgMu.Unlock()
}

// PinnedGPU returns the current pinned GPU identifier ("" = Auto).
func (p *GPUProbe) PinnedGPU() string {
	p.cfgMu.RLock()
	id := p.pinnedGPU
	p.cfgMu.RUnlock()
	return id
}

// SetActive toggles whether a GPU consumer surface (details panel, GPU widget,
// or preferences) is currently visible. On demand-gated hosts (macOS), setting
// active=false skips spawning ioreg until a GPU surface is shown again. When
// the underlying reader implements [platform.GPUActiveSetter] (such as Windows
// NVML Optimus sleep gating), the active state is forwarded immediately.
func (p *GPUProbe) SetActive(enabled bool) {
	p.active.Store(enabled)
	if setter, ok := p.reader.(platform.GPUActiveSetter); ok {
		setter.SetActive(enabled)
	}
}

// Active reports the current demand-gating active flag.
func (p *GPUProbe) Active() bool {
	return p.active.Load()
}

// Close releases the underlying [platform.GPUReader] OS handles cleanly. Safe
// to call multiple times and safe concurrently with [GPUProbe.Collect].
func (p *GPUProbe) Close() error {
	p.closeOnce.Do(func() {
		p.closed.Store(true)
		p.readerMu.Lock()
		defer p.readerMu.Unlock()
		if p.reader != nil {
			p.closeErr = p.reader.Close()
		}
	})
	return p.closeErr
}

// Collect samples GPU adapters into dst without steady-state heap allocations.
func (p *GPUProbe) Collect(ctx context.Context, dst *GPUMetrics) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if dst == nil {
		return nil
	}
	if p.closed.Load() {
		*dst = GPUMetrics{}
		return nil
	}

	p.readerMu.Lock()
	defer p.readerMu.Unlock()
	if p.closed.Load() {
		*dst = GPUMetrics{}
		return nil
	}

	pinned := p.PinnedGPU()

	if p.demandGated && !p.active.Load() {
		if p.hasSample {
			cached := p.cached
			cached.ActiveIndex = selectActiveGPUIndex(&cached, pinned)
			*dst = cached
		} else {
			*dst = GPUMetrics{}
		}
		return nil
	}

	raw, err := p.reader.Sample(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if p.hasSample {
			cached := p.cached
			cached.ActiveIndex = selectActiveGPUIndex(&cached, pinned)
			*dst = cached
		} else {
			*dst = GPUMetrics{}
		}
		return fmt.Errorf("gpu: %w", err)
	}

	fillGPUMetrics(dst, raw, pinned)
	p.cached = *dst
	p.hasSample = true
	return nil
}

func fillGPUMetrics(dst *GPUMetrics, raw []platform.GPUAdapterStatus, pinned string) {
	var count int
	for i := range raw {
		src := raw[i]
		if !src.Valid {
			continue
		}
		if count >= MaxGPUs {
			break
		}
		var (
			engines     [MaxGPUEngines]GPUEngineUsage
			engineCount = min(int(src.EngineCount), MaxGPUEngines)
		)
		for j := range engineCount {
			engines[j] = GPUEngineUsage{
				Kind:        mapPlatformGPUEngineKind(src.Engines[j].Kind),
				UtilPercent: ClampPercent(src.Engines[j].UtilPercent),
			}
		}
		dst.Adapters[count] = GPUAdapterMetrics{
			ID:              src.ID,
			Name:            src.Name,
			UtilPercent:     ClampPercent(src.UtilPercent),
			VRAMUsedBytes:   src.VRAMUsedBytes,
			VRAMTotalBytes:  src.VRAMTotalBytes,
			SharedUsedBytes: src.SharedUsedBytes,
			CoreCount:       src.CoreCount,
			Engines:         engines,
			EngineCount:     uint8(engineCount),
			IsDiscrete:      src.IsDiscrete,
			Valid:           true,
		}
		count++
	}

	prevCount := min(int(dst.Count), MaxGPUs)
	if prevCount > count {
		clear(dst.Adapters[count:prevCount])
	}

	dst.Count = uint8(count)
	dst.Available = count > 0
	if count == 0 {
		dst.ActiveIndex = 0
		return
	}
	dst.ActiveIndex = selectActiveGPUIndex(dst, pinned)
}

func selectActiveGPUIndex(m *GPUMetrics, pinned string) uint8 {
	n := min(int(m.Count), MaxGPUs)
	if n == 0 {
		return 0
	}
	if pinned != "" {
		// Exact stable ID match takes priority.
		for i := range n {
			if m.Adapters[i].ID == pinned {
				return uint8(i)
			}
		}
		// Fallback to exact adapter name match if configured by display name.
		for i := range n {
			if m.Adapters[i].Name == pinned {
				return uint8(i)
			}
		}
	}

	// Auto selection (and fallback when a pinned eGPU is disconnected):
	// prefer discrete adapters, then largest dedicated VRAM, then largest active VRAM usage.
	best := 0
	for i := 1; i < n; i++ {
		if gpuAdapterPreferred(m.Adapters[i], m.Adapters[best]) {
			best = i
		}
	}
	return uint8(best)
}

func gpuAdapterPreferred(candidate, current GPUAdapterMetrics) bool {
	if candidate.IsDiscrete != current.IsDiscrete {
		return candidate.IsDiscrete
	}
	if candidate.VRAMTotalBytes != current.VRAMTotalBytes {
		return candidate.VRAMTotalBytes > current.VRAMTotalBytes
	}
	if candidate.VRAMUsedBytes != current.VRAMUsedBytes {
		return candidate.VRAMUsedBytes > current.VRAMUsedBytes
	}
	return false
}

func mapPlatformGPUEngineKind(k platform.GPUEngineKind) GPUEngineKind {
	switch k {
	case platform.GPUEngine3D:
		return GPUEngine3D
	case platform.GPUEngineCompute:
		return GPUEngineCompute
	case platform.GPUEngineDecode:
		return GPUEngineDecode
	case platform.GPUEngineCopy:
		return GPUEngineCopy
	case platform.GPUEngineRenderer:
		return GPUEngineRenderer
	case platform.GPUEngineTiler:
		return GPUEngineTiler
	default:
		return GPUEngineUnknown
	}
}
