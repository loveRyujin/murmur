package platform

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
)

const (
	// MaxGPUs caps the number of ranked hardware GPU adapters returned by
	// [GPUReader.Sample].
	MaxGPUs = 4

	// discreteVRAMThreshold is the dedicated VRAM floor (512 MiB) used to
	// classify non-software discrete adapters alongside vendor heuristics.
	discreteVRAMThreshold uint64 = 512 << 20

	dxgiAdapterFlagSoftware uint32 = 0x2

	pciVendorMicrosoft uint32 = 0x1414
	pciDeviceBasicRend uint32 = 0x008C
	pciVendorNVIDIA    uint32 = 0x10DE
)

// GPUAdapterStatus holds a normalized, user-mode telemetry sample for a single
// hardware GPU adapter.
type GPUAdapterStatus struct {
	ID              string  // stable adapter identifier (Windows: LUID hex; macOS: registry ID)
	Name            string  // human-readable adapter model name
	UtilPercent     float32 // aggregate utilization clamped to [0, 100]
	VRAMUsedBytes   uint64  // dedicated VRAM in use (or active unified GPU memory on Apple Silicon)
	VRAMTotalBytes  uint64  // total dedicated VRAM (0 on unified-memory GPUs)
	SharedUsedBytes uint64  // non-local/shared system memory used by the GPU
	IsDiscrete      bool    // true for discrete GPUs; false for integrated/unified GPUs
	Valid           bool    // true when this entry holds a valid reading
}

// GPUReader samples one or more hardware GPU adapters in user mode without
// requiring administrator privileges or vendor-specific SDK DLLs.
//
// Callers MUST call [GPUReader.Close] when finished so OS handles (such as
// Windows DXGI COM interfaces and PDH queries) are released cleanly.
type GPUReader interface {
	Sample(ctx context.Context) ([]GPUAdapterStatus, error)
	Close() error
}

// NewGPUReader constructs the host OS [GPUReader] implementation.
func NewGPUReader() GPUReader {
	return newPlatformGPUReader()
}

// GPUDemandGated reports whether host GPU sampling spawns a subprocess (true on
// macOS where IOAccelerator is queried via /usr/sbin/ioreg) and should be
// demand-gated when no GPU surface is visible.
func GPUDemandGated() bool {
	return platformGPUDemandGated()
}

// clampGPUPercent clamps pct into [0, 100], mapping NaN and non-positive values
// to +0.
func clampGPUPercent(pct float32) float32 {
	if math.IsNaN(float64(pct)) || pct <= 0 {
		return 0
	}
	if pct >= 100 {
		return 100
	}
	return pct
}

// isSoftwareDXGIAdapter reports whether a DXGI adapter is a software renderer
// (DXGI_ADAPTER_FLAG_SOFTWARE or Microsoft Basic Render Driver) that should be
// excluded from user-facing GPU telemetry.
func isSoftwareDXGIAdapter(flags, vendorID, deviceID uint32) bool {
	if flags&dxgiAdapterFlagSoftware != 0 {
		return true
	}
	return vendorID == pciVendorMicrosoft && deviceID == pciDeviceBasicRend
}

// isDiscreteDXGIAdapter classifies a non-software DXGI adapter as discrete when
// it belongs to a discrete-only vendor (NVIDIA) or reports at least 512 MiB of
// dedicated video memory (covering NVIDIA, AMD Radeon dGPU, and Intel Arc).
func isDiscreteDXGIAdapter(vendorID uint32, dedicatedVRAM uint64) bool {
	if vendorID == pciVendorNVIDIA {
		return true
	}
	return dedicatedVRAM >= discreteVRAMThreshold
}

// packLUID packs a Windows LUID (HighPart, LowPart) into a single uint64 key
// matching the canonical high-then-low order used in PDH GPU Engine instance
// names (`luid_0xHHHHHHHH_0xLLLLLLLL`).
func packLUID(high int32, low uint32) uint64 {
	return (uint64(uint32(high)) << 32) | uint64(low)
}

// formatLUID formats a packed 64-bit Windows LUID as a stable 16-digit
// lowercase hex identifier prefixed with "0x".
func formatLUID(luid uint64) string {
	const hexDigits = "0123456789abcdef"
	var buf [18]byte
	buf[0] = '0'
	buf[1] = 'x'
	for i := range 16 {
		shift := uint((15 - i) * 4)
		buf[2+i] = hexDigits[(luid>>shift)&0xF]
	}
	return string(buf[:])
}

// parsePDHGPUEngineLUID parses a Windows PDH `\GPU Engine(*)\Utilization Percentage`
// instance name (e.g. `pid_1234_luid_0x00000000_0x00012345_phys_0_eng_0_engtype_3D`)
// and returns the packed 64-bit adapter LUID `(uint64(high) << 32) | uint64(low)`.
//
// Implemented via pure-Go byte scanning with zero regexp dependency and zero
// heap allocations.
func parsePDHGPUEngineLUID(instanceName string) (uint64, bool) {
	luid, _, ok := parsePDHGPUEngineInstance(instanceName)
	return luid, ok
}

// parsePDHGPUEngineInstance extracts both the packed 64-bit adapter LUID and
// engine type suffix (e.g. "3D", "Compute_0", "Copy", "VideoDecode") from a
// Windows PDH GPU Engine counter instance name without allocating.
func parsePDHGPUEngineInstance(instanceName string) (uint64, string, bool) {
	const token = "luid_"
	s := instanceName
	for len(s) > 0 {
		idx := strings.Index(s, token)
		if idx < 0 {
			return 0, "", false
		}
		// Require a clean token boundary before "luid_" (start of string or '_').
		if idx > 0 && s[idx-1] != '_' {
			s = s[idx+len(token):]
			continue
		}
		rest := s[idx+len(token):]
		high, afterHigh, ok := parseHex32Segment(rest)
		if !ok || len(afterHigh) == 0 || afterHigh[0] != '_' {
			s = rest
			continue
		}
		low, afterLow, ok := parseHex32Segment(afterHigh[1:])
		if !ok {
			s = rest
			continue
		}
		if len(afterLow) > 0 && afterLow[0] != '_' {
			s = rest
			continue
		}

		engType := extractPDHEngineType(afterLow)
		return (uint64(high) << 32) | uint64(low), engType, true
	}
	return 0, "", false
}

// parseHex32Segment parses a leading `0xHHHHHHHH` (or `0X...`) hex segment of
// 1..8 hex digits and returns the parsed uint32 and remaining unread suffix.
func parseHex32Segment(s string) (uint32, string, bool) {
	if len(s) < 3 || s[0] != '0' || (s[1] != 'x' && s[1] != 'X') {
		return 0, "", false
	}
	i := 2
	var val uint32
	digits := 0
	for i < len(s) {
		c := s[i]
		var d uint32
		switch {
		case c >= '0' && c <= '9':
			d = uint32(c - '0')
		case c >= 'a' && c <= 'f':
			d = uint32(c-'a') + 10
		case c >= 'A' && c <= 'F':
			d = uint32(c-'A') + 10
		default:
			if digits == 0 {
				return 0, "", false
			}
			return val, s[i:], true
		}
		digits++
		if digits > 8 {
			return 0, "", false
		}
		val = (val << 4) | d
		i++
	}
	if digits == 0 {
		return 0, "", false
	}
	return val, "", true
}

func extractPDHEngineType(afterLUID string) string {
	const prefix = "_engtype_"
	_, eng, ok := strings.Cut(afterLUID, prefix)
	if !ok {
		return ""
	}
	return eng
}

type pdhEngineKey struct {
	luid    uint64
	engType string
}

type pdhGPUEngineSample struct {
	InstanceName string
	Value        float64
}

// aggregatePDHGPUEngineSamples aggregates raw PDH GPU Engine utilization samples
// into a single utilization percentage per adapter LUID matching Windows Task
// Manager: sum utilization across PIDs sharing the same (LUID, engtype), then
// take the maximum across engine types on each LUID, clamped to [0, 100].
func aggregatePDHGPUEngineSamples(
	samples []pdhGPUEngineSample,
	engineTotals map[pdhEngineKey]float64,
	luidMax map[uint64]float32,
) {
	clear(engineTotals)
	clear(luidMax)

	for _, sample := range samples {
		if math.IsNaN(sample.Value) || math.IsInf(sample.Value, 0) || sample.Value <= 0 {
			continue
		}
		luid, engType, ok := parsePDHGPUEngineInstance(sample.InstanceName)
		if !ok {
			continue
		}
		key := pdhEngineKey{luid: luid, engType: engType}
		engineTotals[key] += sample.Value
	}

	for key, sum := range engineTotals {
		pct := clampGPUPercent(float32(sum))
		if cur, exists := luidMax[key.luid]; !exists || pct > cur {
			luidMax[key.luid] = pct
		}
	}
}

// rankGPUAdapters normalizes, sorts, and caps hardware GPU adapters to
// [MaxGPUs]. Discrete GPUs sort before integrated/unified GPUs, followed by
// larger dedicated VRAM, then deterministic Name and ID ordering.
func rankGPUAdapters(adapters []GPUAdapterStatus) []GPUAdapterStatus {
	if len(adapters) == 0 {
		return nil
	}
	out := make([]GPUAdapterStatus, 0, min(len(adapters), MaxGPUs))
	for _, a := range adapters {
		if !a.Valid {
			continue
		}
		a.Name = strings.TrimSpace(a.Name)
		a.ID = strings.TrimSpace(a.ID)
		if a.ID == "" {
			if a.Name != "" {
				a.ID = a.Name
			} else {
				a.ID = "gpu-" + strconv.Itoa(len(out))
			}
		}
		if a.Name == "" {
			a.Name = a.ID
		}
		a.UtilPercent = clampGPUPercent(a.UtilPercent)
		out = append(out, a)
	}
	if len(out) == 0 {
		return nil
	}

	slices.SortFunc(out, func(a, b GPUAdapterStatus) int {
		if a.IsDiscrete != b.IsDiscrete {
			if a.IsDiscrete {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(b.VRAMTotalBytes, a.VRAMTotalBytes); c != 0 {
			return c
		}
		if c := cmp.Compare(b.VRAMUsedBytes, a.VRAMUsedBytes); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})

	if len(out) > MaxGPUs {
		out = out[:MaxGPUs]
	}
	return out
}
