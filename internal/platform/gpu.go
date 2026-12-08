package platform

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

const (
	// MaxGPUs caps the number of ranked hardware GPU adapters returned by
	// [GPUReader.Sample].
	MaxGPUs = 4

	// MaxGPUEngines caps the number of per-engine utilization breakdown slots
	// reported for a single GPU adapter.
	MaxGPUEngines = 4

	// discreteVRAMThreshold is the dedicated VRAM floor (512 MiB) used to
	// classify non-software discrete adapters alongside vendor heuristics.
	discreteVRAMThreshold uint64 = 512 << 20

	dxgiAdapterFlagSoftware uint32 = 0x2

	pciVendorMicrosoft uint32 = 0x1414
	pciDeviceBasicRend uint32 = 0x008C
	pciVendorNVIDIA    uint32 = 0x10DE
)

// GPUEngineKind identifies a logical GPU execution engine category reported by
// the host OS (WDDM PDH engine buckets on Windows, IOAccelerator Renderer/Tiler
// on macOS).
type GPUEngineKind uint8

const (
	GPUEngineUnknown GPUEngineKind = iota
	GPUEngine3D
	GPUEngineCompute
	GPUEngineDecode
	GPUEngineCopy
	GPUEngineRenderer
	GPUEngineTiler
)

// GPUEngineUsage holds utilization telemetry for a single GPU engine category.
type GPUEngineUsage struct {
	Kind        GPUEngineKind
	UtilPercent float32
}

// GPUAdapterStatus holds a normalized, user-mode telemetry sample for a single
// hardware GPU adapter.
type GPUAdapterStatus struct {
	ID              string                        // stable adapter identifier (Windows: LUID hex; macOS: registry ID)
	Name            string                        // human-readable adapter model name
	UtilPercent     float32                       // aggregate utilization clamped to [0, 100]
	VRAMUsedBytes   uint64                        // dedicated VRAM in use (or active unified GPU memory on Apple Silicon)
	VRAMTotalBytes  uint64                        // total dedicated VRAM (0 on unified-memory GPUs)
	SharedUsedBytes uint64                        // non-local/shared system memory used by the GPU
	CoreCount       uint32                        // GPU core / CUDA core count when available (0 when unavailable)
	Engines         [MaxGPUEngines]GPUEngineUsage // per-engine utilization breakdown
	EngineCount     uint8                         // populated prefix length in Engines
	IsDiscrete      bool                          // true for discrete GPUs; false for integrated/unified GPUs
	Valid           bool                          // true when this entry holds a valid reading
}

// GPUReader samples one or more hardware GPU adapters in user mode without
// requiring administrator privileges or vendor-specific SDK DLLs.
//
// Callers MUST call [GPUReader.Close] when finished so OS handles (such as
// Windows DXGI COM interfaces, PDH queries, and optional NVML handles) are
// released cleanly.
type GPUReader interface {
	Sample(ctx context.Context) ([]GPUAdapterStatus, error)
	Close() error
}

// GPUActiveSetter is an optional interface implemented by [GPUReader] backends
// that adjust sampling behavior based on whether a GPU UI surface is currently
// visible (for example, keeping Optimus discrete GPUs asleep on Windows when
// idle and no GPU surface is open).
//
// Callers invoke SetActive concurrently from the UI thread without holding
// [GPUProbe]'s reader mutex; implementations MUST be lock-free and
// concurrency-safe (for example backed by [sync/atomic.Bool]).
type GPUActiveSetter interface {
	SetActive(active bool)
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
// or `\GPU Adapter Memory(*)\Dedicated Usage` instance name (e.g.
// `pid_1234_luid_0x00000000_0x00012345_phys_0_eng_0_engtype_3D` or
// `luid_0x00000000_0x00012345_phys_0`) and returns the packed 64-bit adapter
// LUID `(uint64(high) << 32) | uint64(low)`.
//
// Implemented via pure-Go byte scanning with zero regexp dependency and zero
// heap allocations.
func parsePDHGPUEngineLUID(instanceName string) (uint64, bool) {
	luid, _, ok := parsePDHGPULUIDAndRest(instanceName)
	return luid, ok
}

// parsePDHGPUEngineInstance extracts both the packed 64-bit adapter LUID and
// engine type suffix (e.g. "3D", "Compute_0", "Copy", "VideoDecode") from a
// Windows PDH GPU Engine counter instance name without allocating.
func parsePDHGPUEngineInstance(instanceName string) (uint64, string, bool) {
	luid, afterLow, ok := parsePDHGPULUIDAndRest(instanceName)
	if !ok {
		return 0, "", false
	}
	return luid, extractPDHEngineType(afterLow), true
}

// parseLUIDString parses a formatted 64-bit Windows LUID string such as
// `"0x0000000000012345"` without heap allocations.
func parseLUIDString(id string) (uint64, bool) {
	s := strings.TrimSpace(id)
	if len(s) < 3 || s[0] != '0' || (s[1] != 'x' && s[1] != 'X') {
		return 0, false
	}
	hexPart := s[2:]
	if len(hexPart) == 0 || len(hexPart) > 16 {
		return 0, false
	}
	var val uint64
	for i := range len(hexPart) {
		c := hexPart[i]
		var d uint64
		switch {
		case c >= '0' && c <= '9':
			d = uint64(c - '0')
		case c >= 'a' && c <= 'f':
			d = uint64(c-'a') + 10
		case c >= 'A' && c <= 'F':
			d = uint64(c-'A') + 10
		default:
			return 0, false
		}
		val = (val << 4) | d
	}
	return val, true
}

// classifyPDHEngineType maps a Windows PDH `_engtype_<TYPE>` suffix into one
// of the canonical [GPUEngineKind] buckets using zero-allocation ASCII scanning.
func classifyPDHEngineType(engType string) GPUEngineKind {
	switch {
	case asciiEqualFold(engType, "3D"),
		asciiHasPrefixFold(engType, "3D_"),
		asciiEqualFold(engType, "HighPriority3D"),
		asciiHasPrefixFold(engType, "HighPriority3D_"),
		asciiHasPrefixFold(engType, "Graphics"):
		return GPUEngine3D
	case asciiHasPrefixFold(engType, "Compute"),
		asciiHasPrefixFold(engType, "Cuda"):
		return GPUEngineCompute
	case asciiHasPrefixFold(engType, "VideoDecode"),
		asciiHasPrefixFold(engType, "VideoEncode"),
		asciiHasPrefixFold(engType, "VideoCodec"),
		asciiHasPrefixFold(engType, "VideoProcessing"):
		return GPUEngineDecode
	case asciiHasPrefixFold(engType, "Copy"):
		return GPUEngineCopy
	default:
		return GPUEngineUnknown
	}
}

// classifyPDHEngineTypeUTF16 maps a UTF-16 Windows PDH `_engtype_<TYPE>`
// suffix into a canonical [GPUEngineKind] bucket without allocating.
func classifyPDHEngineTypeUTF16(u16 []uint16) GPUEngineKind {
	switch {
	case utf16EqualFoldASCII(u16, "3D"),
		utf16HasPrefixFoldASCII(u16, "3D_"),
		utf16EqualFoldASCII(u16, "HighPriority3D"),
		utf16HasPrefixFoldASCII(u16, "HighPriority3D_"),
		utf16HasPrefixFoldASCII(u16, "Graphics"):
		return GPUEngine3D
	case utf16HasPrefixFoldASCII(u16, "Compute"),
		utf16HasPrefixFoldASCII(u16, "Cuda"):
		return GPUEngineCompute
	case utf16HasPrefixFoldASCII(u16, "VideoDecode"),
		utf16HasPrefixFoldASCII(u16, "VideoEncode"),
		utf16HasPrefixFoldASCII(u16, "VideoCodec"),
		utf16HasPrefixFoldASCII(u16, "VideoProcessing"):
		return GPUEngineDecode
	case utf16HasPrefixFoldASCII(u16, "Copy"):
		return GPUEngineCopy
	default:
		return GPUEngineUnknown
	}
}

func asciiLower(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func asciiEqualFold(s, target string) bool {
	if len(s) != len(target) {
		return false
	}
	for i := range len(s) {
		if asciiLower(s[i]) != asciiLower(target[i]) {
			return false
		}
	}
	return true
}

func asciiHasPrefixFold(s, prefix string) bool {
	if len(s) < len(prefix) {
		return false
	}
	for i := range len(prefix) {
		if asciiLower(s[i]) != asciiLower(prefix[i]) {
			return false
		}
	}
	return true
}

func utf16EqualFoldASCII(u16 []uint16, target string) bool {
	if len(u16) != len(target) {
		return false
	}
	for i := range len(target) {
		c := u16[i]
		if c > 0x7F || asciiLower(byte(c)) != asciiLower(target[i]) {
			return false
		}
	}
	return true
}

func utf16HasPrefixFoldASCII(u16 []uint16, prefix string) bool {
	if len(u16) < len(prefix) {
		return false
	}
	for i := range len(prefix) {
		c := u16[i]
		if c > 0x7F || asciiLower(byte(c)) != asciiLower(prefix[i]) {
			return false
		}
	}
	return true
}

func windowsGPUEngineSlot(kind GPUEngineKind) (int, bool) {
	switch kind {
	case GPUEngine3D:
		return 0, true
	case GPUEngineCompute:
		return 1, true
	case GPUEngineDecode:
		return 2, true
	case GPUEngineCopy:
		return 3, true
	default:
		return 0, false
	}
}

// parsePDHGPUProcessInstance parses a Windows PDH `\GPU Process Memory(*)`
// instance name (e.g. `pid_1234_luid_0x00000000_0x00012345_phys_0`) into its
// process ID and packed 64-bit adapter LUID with zero heap allocations and
// zero regexp dependency.
func parsePDHGPUProcessInstance(instanceName string) (pid uint32, luid uint64, ok bool) {
	const prefix = "pid_"
	if !strings.HasPrefix(instanceName, prefix) {
		return 0, 0, false
	}
	pidVal, afterPID, ok := parseUint32DecimalSegment(instanceName[len(prefix):])
	if !ok || pidVal == 0 || len(afterPID) == 0 || afterPID[0] != '_' {
		return 0, 0, false
	}
	luidVal, _, ok := parsePDHGPULUIDAndRest(afterPID)
	if !ok {
		return 0, 0, false
	}
	return pidVal, luidVal, true
}

// parsePDHGPUProcessInstanceUTF16 parses a NUL-trimmed UTF-16 Windows PDH
// `\GPU Process Memory(*)` instance name directly without allocating a Go
// string and returns the process ID and packed 64-bit adapter LUID.
func parsePDHGPUProcessInstanceUTF16(u16 []uint16) (pid uint32, luid uint64, ok bool) {
	const prefix = "pid_"
	if len(u16) <= len(prefix) || !utf16EqualsASCII(u16[:len(prefix)], prefix) {
		return 0, 0, false
	}
	pidVal, afterPID, ok := parseUint32DecimalSegmentUTF16(u16[len(prefix):])
	if !ok || pidVal == 0 || len(afterPID) == 0 || afterPID[0] != '_' {
		return 0, 0, false
	}
	luidVal, _, ok := parsePDHGPULUIDAndRestUTF16(afterPID)
	if !ok {
		return 0, 0, false
	}
	return pidVal, luidVal, true
}

// parsePDHGPUEngineKey parses a Windows PDH GPU Engine instance name into a
// physical engine node key without allocating. When both `_phys_<P>` and
// `_eng_<E>` are present, it keys by `(luid, phys, eng, kind)` (with empty
// `engType`) so separate physical queues sharing an `engtype` (e.g.
// `eng_1_engtype_Copy` and `eng_2_engtype_Copy`) do not sum together. Otherwise
// it falls back to `(luid, engType, kind)`.
func parsePDHGPUEngineKey(instanceName string) (pdhEngineKey, bool) {
	luid, afterLow, ok := parsePDHGPULUIDAndRest(instanceName)
	if !ok {
		return pdhEngineKey{}, false
	}
	engType := extractPDHEngineType(afterLow)
	kind := classifyPDHEngineType(engType)
	phys, hasPhys := parsePDHDecimalTag(afterLow, "_phys_")
	eng, hasEng := parsePDHDecimalTag(afterLow, "_eng_")
	if hasPhys && hasEng {
		return pdhEngineKey{
			luid:    luid,
			phys:    phys,
			eng:     eng,
			hasNode: true,
			kind:    kind,
		}, true
	}
	return pdhEngineKey{
		luid:    luid,
		engType: engType,
		kind:    kind,
	}, true
}

func parsePDHGPULUIDAndRest(instanceName string) (uint64, string, bool) {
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
		return (uint64(high) << 32) | uint64(low), afterLow, true
	}
	return 0, "", false
}

func parsePDHDecimalTag(s, tag string) (uint32, bool) {
	for len(s) > 0 {
		_, rest, ok := strings.Cut(s, tag)
		if !ok {
			return 0, false
		}
		val, after, ok := parseUint32DecimalSegment(rest)
		if ok && (len(after) == 0 || after[0] == '_') {
			return val, true
		}
		s = rest
	}
	return 0, false
}

func parseUint32DecimalSegment(s string) (uint32, string, bool) {
	var val uint64
	i := 0
	for i < len(s) {
		c := s[i]
		if c < '0' || c > '9' {
			break
		}
		val = val*10 + uint64(c-'0')
		if val > math.MaxUint32 {
			return 0, "", false
		}
		i++
	}
	if i == 0 {
		return 0, "", false
	}
	return uint32(val), s[i:], true
}

// parsePDHGPUEngineLUIDUTF16 parses a NUL-trimmed UTF-16 Windows PDH GPU
// counter instance name directly without allocating a Go string and returns
// the packed 64-bit adapter LUID `(uint64(high) << 32) | uint64(low)`.
func parsePDHGPUEngineLUIDUTF16(u16 []uint16) (uint64, bool) {
	luid, _, ok := parsePDHGPULUIDAndRestUTF16(u16)
	return luid, ok
}

// parsePDHGPUEngineKeyUTF16 parses a NUL-trimmed UTF-16 Windows PDH GPU Engine
// instance name into a physical engine node key directly without allocating.
// When both `_phys_<P>` and `_eng_<E>` are present, it keys by
// `(luid, phys, eng, kind)` with 0 heap allocations. When `_phys_`/`_eng_` are
// absent and `_engtype_` is present, it falls back cleanly to `(luid, engType, kind)`.
func parsePDHGPUEngineKeyUTF16(u16 []uint16) (pdhEngineKey, bool) {
	luid, afterLow, ok := parsePDHGPULUIDAndRestUTF16(u16)
	if !ok {
		return pdhEngineKey{}, false
	}
	engTail := extractPDHEngineTypeRawUTF16(afterLow)
	kind := classifyPDHEngineTypeUTF16(engTail)
	phys, hasPhys := parsePDHDecimalTagUTF16(afterLow, "_phys_")
	eng, hasEng := parsePDHDecimalTagUTF16(afterLow, "_eng_")
	if hasPhys && hasEng {
		return pdhEngineKey{
			luid:    luid,
			phys:    phys,
			eng:     eng,
			hasNode: true,
			kind:    kind,
		}, true
	}
	return pdhEngineKey{
		luid:    luid,
		engType: internPDHEngineTypeUTF16(engTail),
		kind:    kind,
	}, true
}

func parsePDHGPULUIDAndRestUTF16(u16 []uint16) (uint64, []uint16, bool) {
	const token = "luid_"
	s := u16
	for len(s) > 0 {
		idx := indexASCIIInUTF16(s, token)
		if idx < 0 {
			return 0, nil, false
		}
		if idx > 0 && s[idx-1] != '_' {
			s = s[idx+len(token):]
			continue
		}
		rest := s[idx+len(token):]
		high, afterHigh, ok := parseHex32SegmentUTF16(rest)
		if !ok || len(afterHigh) == 0 || afterHigh[0] != '_' {
			s = rest
			continue
		}
		low, afterLow, ok := parseHex32SegmentUTF16(afterHigh[1:])
		if !ok {
			s = rest
			continue
		}
		if len(afterLow) > 0 && afterLow[0] != '_' {
			s = rest
			continue
		}
		return (uint64(high) << 32) | uint64(low), afterLow, true
	}
	return 0, nil, false
}

func indexASCIIInUTF16(u16 []uint16, needle string) int {
	n := len(needle)
	if n == 0 {
		return 0
	}
	limit := len(u16) - n
	if limit < 0 {
		return -1
	}
	first := uint16(needle[0])
	for i := 0; i <= limit; i++ {
		if u16[i] != first {
			continue
		}
		matched := true
		for j := 1; j < n; j++ {
			if u16[i+j] != uint16(needle[j]) {
				matched = false
				break
			}
		}
		if matched {
			return i
		}
	}
	return -1
}

func parseHex32SegmentUTF16(u16 []uint16) (uint32, []uint16, bool) {
	if len(u16) < 3 || u16[0] != '0' || (u16[1] != 'x' && u16[1] != 'X') {
		return 0, nil, false
	}
	i := 2
	var val uint32
	digits := 0
	for i < len(u16) {
		c := u16[i]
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
				return 0, nil, false
			}
			return val, u16[i:], true
		}
		digits++
		if digits > 8 {
			return 0, nil, false
		}
		val = (val << 4) | d
		i++
	}
	if digits == 0 {
		return 0, nil, false
	}
	return val, nil, true
}

func parsePDHDecimalTagUTF16(u16 []uint16, tag string) (uint32, bool) {
	s := u16
	for len(s) > 0 {
		idx := indexASCIIInUTF16(s, tag)
		if idx < 0 {
			return 0, false
		}
		rest := s[idx+len(tag):]
		val, after, ok := parseUint32DecimalSegmentUTF16(rest)
		if ok && (len(after) == 0 || after[0] == '_') {
			return val, true
		}
		s = rest
	}
	return 0, false
}

func parseUint32DecimalSegmentUTF16(u16 []uint16) (uint32, []uint16, bool) {
	var val uint64
	i := 0
	for i < len(u16) {
		c := u16[i]
		if c < '0' || c > '9' {
			break
		}
		val = val*10 + uint64(c-'0')
		if val > math.MaxUint32 {
			return 0, nil, false
		}
		i++
	}
	if i == 0 {
		return 0, nil, false
	}
	return uint32(val), u16[i:], true
}

func extractPDHEngineTypeRawUTF16(afterLUID []uint16) []uint16 {
	const prefix = "_engtype_"
	idx := indexASCIIInUTF16(afterLUID, prefix)
	if idx < 0 {
		return nil
	}
	return afterLUID[idx+len(prefix):]
}

func internPDHEngineTypeUTF16(tail []uint16) string {
	if len(tail) == 0 {
		return ""
	}
	// Fast-path common WDDM engine type names without allocating.
	for _, known := range [...]string{
		"3D",
		"Copy",
		"Compute",
		"Compute_0",
		"Compute_1",
		"VideoDecode",
		"VideoEncode",
		"VideoCodec",
		"VideoProcessing",
		"HighPriority3D",
		"LegacyOverlay",
		"GDI Render",
	} {
		if utf16EqualsASCII(tail, known) {
			return known
		}
	}
	return string(utf16.Decode(tail))
}

func utf16EqualsASCII(u16 []uint16, s string) bool {
	if len(u16) != len(s) {
		return false
	}
	for i := range len(s) {
		if u16[i] != uint16(s[i]) {
			return false
		}
	}
	return true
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
	phys    uint32
	eng     uint32
	hasNode bool
	engType string
	kind    GPUEngineKind
}

type pdhGPUEngineSample struct {
	InstanceName string
	Value        float64
}

func accumulatePDHEngineSample(engineTotals map[pdhEngineKey]float64, key pdhEngineKey, val float64) {
	if math.IsNaN(val) || math.IsInf(val, 0) || val <= 0 {
		return
	}
	engineTotals[key] += val
}

func finalizePDHEngineStats(
	engineTotals map[pdhEngineKey]float64,
	luidMax map[uint64]float32,
	luidEngines map[uint64][MaxGPUEngines]float32,
) {
	for key, sum := range engineTotals {
		pct := clampGPUPercent(float32(sum))
		if cur, exists := luidMax[key.luid]; !exists || pct > cur {
			luidMax[key.luid] = pct
		}
		if luidEngines != nil {
			if slot, ok := windowsGPUEngineSlot(key.kind); ok {
				engines := luidEngines[key.luid]
				if pct > engines[slot] {
					engines[slot] = pct
					luidEngines[key.luid] = engines
				}
			}
		}
	}
}

// aggregatePDHGPUEngineSamples aggregates raw PDH GPU Engine utilization samples
// into a single utilization percentage per adapter LUID (and optional per-engine
// buckets in luidEngines) matching Windows Task Manager: sum utilization across
// PIDs sharing the same physical engine node `(luid, phys, eng)` (falling back
// to `(luid, engtype)` when node indices are absent), clamp each node to
// [0, 100], and take the maximum across nodes per adapter LUID and per canonical
// engine category.
func aggregatePDHGPUEngineSamples(
	samples []pdhGPUEngineSample,
	engineTotals map[pdhEngineKey]float64,
	luidMax map[uint64]float32,
	luidEngines map[uint64][MaxGPUEngines]float32,
) {
	clear(engineTotals)
	clear(luidMax)
	clear(luidEngines)

	for _, sample := range samples {
		key, ok := parsePDHGPUEngineKey(sample.InstanceName)
		if !ok {
			continue
		}
		accumulatePDHEngineSample(engineTotals, key, sample.Value)
	}

	finalizePDHEngineStats(engineTotals, luidMax, luidEngines)
}

type pdhGPUMemorySample struct {
	InstanceName string
	Bytes        uint64
}

// aggregatePDHGPUAdapterMemory aggregates raw PDH `\GPU Adapter Memory(*)`
// samples by adapter LUID, summing across `phys_<N>` instances per LUID and
// recording presence (including 0-byte readings) in present.
func aggregatePDHGPUAdapterMemory(
	samples []pdhGPUMemorySample,
	dst map[uint64]uint64,
	present map[uint64]bool,
) {
	clear(dst)
	clear(present)

	for _, s := range samples {
		luid, ok := parsePDHGPUEngineLUID(s.InstanceName)
		if !ok {
			continue
		}
		if present != nil {
			present[luid] = true
		}
		if dst != nil {
			if math.MaxUint64-dst[luid] < s.Bytes {
				dst[luid] = math.MaxUint64
			} else {
				dst[luid] += s.Bytes
			}
		}
	}
}

type dxgiPCIIdentity struct {
	VendorID uint32
	DeviceID uint32
	SubSysID uint32
	Name     string
}

type nvmlDeviceIdentity struct {
	PCIDeviceID    uint32 // (DeviceID << 16) | VendorID
	PCISubSystemID uint32
	Name           string
}

// matchNVMLDevices pairs DXGI adapters against NVML device handles, returning
// a slice of length len(dxgi) holding the matched NVML index or -1. Each NVML
// device index is used at most once and non-NVIDIA DXGI adapters are skipped.
func matchNVMLDevices(dxgi []dxgiPCIIdentity, nvmlDevs []nvmlDeviceIdentity) []int {
	matches := make([]int, len(dxgi))
	for i := range matches {
		matches[i] = -1
	}
	if len(dxgi) == 0 || len(nvmlDevs) == 0 {
		return matches
	}

	nvidiaCount := 0
	lastNVIDIAIdx := -1
	for i, d := range dxgi {
		if d.VendorID == pciVendorNVIDIA {
			nvidiaCount++
			lastNVIDIAIdx = i
		}
	}
	if nvidiaCount == 0 {
		return matches
	}
	if nvidiaCount == 1 && len(nvmlDevs) == 1 {
		matches[lastNVIDIAIdx] = 0
		return matches
	}

	used := make([]bool, len(nvmlDevs))

	// Pass 1: exact PCIDeviceID and PCISubSystemID match (in order).
	for i, d := range dxgi {
		if d.VendorID != pciVendorNVIDIA || matches[i] >= 0 {
			continue
		}
		wantPCI := (d.DeviceID << 16) | d.VendorID
		for j, dev := range nvmlDevs {
			if used[j] {
				continue
			}
			if dev.PCIDeviceID == wantPCI && dev.PCISubSystemID == d.SubSysID {
				matches[i] = j
				used[j] = true
				break
			}
		}
	}

	// Pass 2: exact PCIDeviceID match.
	for i, d := range dxgi {
		if d.VendorID != pciVendorNVIDIA || matches[i] >= 0 {
			continue
		}
		wantPCI := (d.DeviceID << 16) | d.VendorID
		for j, dev := range nvmlDevs {
			if used[j] {
				continue
			}
			if dev.PCIDeviceID == wantPCI {
				matches[i] = j
				used[j] = true
				break
			}
		}
	}

	// Pass 3: case-insensitive trimmed Name equality. Leave any still-unmatched
	// adapters as -1 (for example TCC or vGPU configurations) rather than blindly
	// guessing by index order and mis-attributing telemetry to the wrong GPU.
	for i, d := range dxgi {
		if d.VendorID != pciVendorNVIDIA || matches[i] >= 0 {
			continue
		}
		wantName := strings.TrimSpace(d.Name)
		if wantName == "" {
			continue
		}
		for j, dev := range nvmlDevs {
			if used[j] {
				continue
			}
			if strings.EqualFold(wantName, strings.TrimSpace(dev.Name)) {
				matches[i] = j
				used[j] = true
				break
			}
		}
	}

	return matches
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
