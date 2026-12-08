package platform

import (
	"bytes"
	"context"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	// MaxTopProcesses is the fixed maximum number of top processes retained per
	// ranking dimension (CPU and memory).
	MaxTopProcesses = 5

	// maxBaselineAge is the maximum elapsed duration between two samples of the
	// same process for which a Windows CPU delta is considered fresh. Longer
	// gaps (for example after the panel was closed for minutes) re-seed the
	// baseline rather than reporting a smeared historical average.
	maxBaselineAge = 10 * time.Second
)

// ProcessInfo holds lightweight per-process CPU, resident memory, and optional
// dedicated GPU VRAM telemetry.
type ProcessInfo struct {
	PID        int32
	Name       string
	CPUPercent float32
	MemBytes   uint64
	VRAMBytes  uint64
}

// TopProcessesSnapshot holds a fixed-size top-K process snapshot across CPU
// utilization, resident memory, and optional dedicated GPU VRAM dimensions.
//
// CPUReady reports whether TopCPU reflects measured CPU activity (always true
// on macOS; on Windows, false on a cold first scan or after a stale baseline
// pause until a fresh delta is available, while TopMem is already populated).
// GPUSupported reports whether host OS per-process GPU VRAM attribution is
// supported (true on Windows WDDM, false on macOS/other).
type TopProcessesSnapshot struct {
	Timestamp    time.Time
	CPUReady     bool
	GPUSupported bool
	TopCPU       [MaxTopProcesses]ProcessInfo
	TopCPUCount  uint8
	TopMem       [MaxTopProcesses]ProcessInfo
	TopMemCount  uint8
	TopGPU       [MaxTopProcesses]ProcessInfo
	TopGPUCount  uint8
}

// ProcessSampler collects on-demand top-process snapshots without elevated
// privileges.
type ProcessSampler interface {
	SampleTopProcesses(ctx context.Context) (TopProcessesSnapshot, error)
}

// GPUProcessFilterSetter is an optional interface implemented by
// [ProcessSampler] backends that can filter per-process dedicated GPU memory
// attribution to a specific GPU adapter identifier ("" = all adapters).
type GPUProcessFilterSetter interface {
	SetGPUAdapterID(id string)
}

// GPUProcessControl is an optional interface implemented by [ProcessSampler]
// backends that can demand-gate per-process GPU VRAM PDH collection so CPU and
// Memory process tabs incur zero GPU PDH overhead.
type GPUProcessControl interface {
	SetGPUProcessEnabled(enabled bool)
}

// SupportsGPUProcessMemory reports whether the host OS supports user-mode
// per-process dedicated GPU VRAM telemetry (true on Windows, false on
// macOS/other).
func SupportsGPUProcessMemory() bool {
	return platformSupportsGPUProcessMemory()
}

// NewProcessSampler returns the platform-native user-mode [ProcessSampler].
func NewProcessSampler() ProcessSampler {
	return newPlatformProcessSampler()
}

type topProcessesSelector struct {
	topCPU      [MaxTopProcesses]ProcessInfo
	topCPUCount uint8
	topMem      [MaxTopProcesses]ProcessInfo
	topMemCount uint8
	topGPU      [MaxTopProcesses]ProcessInfo
	topGPUCount uint8
}

func (s *topProcessesSelector) insert(p ProcessInfo) {
	s.insertCPU(p)
	s.insertMem(p)
}

func (s *topProcessesSelector) insertCPU(p ProcessInfo) {
	if p.Name == "" {
		return
	}
	p.CPUPercent = clampCPUPercent(float64(p.CPUPercent))
	insertTopK(&s.topCPU, &s.topCPUCount, p, betterCPUProcess)
}

func (s *topProcessesSelector) insertMem(p ProcessInfo) {
	if p.Name == "" {
		return
	}
	p.CPUPercent = clampCPUPercent(float64(p.CPUPercent))
	insertTopK(&s.topMem, &s.topMemCount, p, betterMemProcess)
}

func (s *topProcessesSelector) insertGPU(p ProcessInfo) {
	if p.Name == "" || p.VRAMBytes == 0 {
		return
	}
	p.CPUPercent = clampCPUPercent(float64(p.CPUPercent))
	insertTopK(&s.topGPU, &s.topGPUCount, p, betterGPUProcess)
}

func (s *topProcessesSelector) snapshot(ts time.Time, cpuReady bool) TopProcessesSnapshot {
	return s.snapshotWithGPU(ts, cpuReady, false)
}

func (s *topProcessesSelector) snapshotWithGPU(ts time.Time, cpuReady, gpuSupported bool) TopProcessesSnapshot {
	snap := TopProcessesSnapshot{
		Timestamp:    ts,
		CPUReady:     cpuReady,
		GPUSupported: gpuSupported,
		TopMem:       s.topMem,
		TopMemCount:  s.topMemCount,
	}
	if cpuReady {
		snap.TopCPU = s.topCPU
		snap.TopCPUCount = s.topCPUCount
	}
	if gpuSupported {
		snap.TopGPU = s.topGPU
		snap.TopGPUCount = s.topGPUCount
	}
	return snap
}

func selectTopProcesses(procs []ProcessInfo, ts time.Time) TopProcessesSnapshot {
	var sel topProcessesSelector
	for _, p := range procs {
		sel.insert(p)
	}
	return sel.snapshot(ts, true)
}

func insertTopK(
	dst *[MaxTopProcesses]ProcessInfo,
	count *uint8,
	item ProcessInfo,
	better func(a, b ProcessInfo) bool,
) {
	n := int(*count)
	pos := n
	for pos > 0 && better(item, dst[pos-1]) {
		pos--
	}
	if pos >= MaxTopProcesses {
		return
	}
	if n < MaxTopProcesses {
		n++
		*count = uint8(n)
	}
	for i := n - 1; i > pos; i-- {
		dst[i] = dst[i-1]
	}
	dst[pos] = item
}

func betterCPUProcess(a, b ProcessInfo) bool {
	if a.CPUPercent != b.CPUPercent {
		return a.CPUPercent > b.CPUPercent
	}
	return a.PID < b.PID
}

func betterMemProcess(a, b ProcessInfo) bool {
	if a.MemBytes != b.MemBytes {
		return a.MemBytes > b.MemBytes
	}
	return a.PID < b.PID
}

func betterGPUProcess(a, b ProcessInfo) bool {
	if a.VRAMBytes != b.VRAMBytes {
		return a.VRAMBytes > b.VRAMBytes
	}
	return a.PID < b.PID
}

type pdhGPUProcessMemorySample struct {
	InstanceName string
	Bytes        uint64
}

func addPDHGPUProcessVRAM(dst map[uint32]uint64, pid uint32, luid, bytes, targetLUID uint64) {
	if bytes == 0 || pid == 0 || pid > math.MaxInt32 {
		return
	}
	if targetLUID != 0 && luid != targetLUID {
		return
	}
	if math.MaxUint64-dst[pid] < bytes {
		dst[pid] = math.MaxUint64
	} else {
		dst[pid] += bytes
	}
}

// aggregatePDHGPUProcessMemory sums dedicated VRAM usage per PID from raw PDH
// `\GPU Process Memory(*)\Dedicated Usage` samples, optionally filtering to
// targetLUID when non-zero.
func aggregatePDHGPUProcessMemory(
	samples []pdhGPUProcessMemorySample,
	targetLUID uint64,
	dst map[uint32]uint64,
) {
	clear(dst)
	for _, sample := range samples {
		if sample.Bytes == 0 {
			continue
		}
		pid, luid, ok := parsePDHGPUProcessInstance(sample.InstanceName)
		if !ok {
			continue
		}
		addPDHGPUProcessVRAM(dst, pid, luid, sample.Bytes, targetLUID)
	}
}

func selectTopGPUProcesses(pidVRAM map[uint32]uint64, pidNames map[uint32]string, sel *topProcessesSelector) {
	for pid, vram := range pidVRAM {
		if vram == 0 || pid == 0 || pid > math.MaxInt32 {
			continue
		}
		name := pidNames[pid]
		if name == "" {
			continue
		}
		sel.insertGPU(ProcessInfo{
			PID:       int32(pid),
			Name:      name,
			VRAMBytes: vram,
		})
	}
}

func clampCPUPercent(v float64) float32 {
	if math.IsNaN(v) || math.IsInf(v, -1) || v <= 0 {
		return 0
	}
	if math.IsInf(v, 1) || v >= 100 {
		return 100
	}
	return float32(v)
}

// cpuPercentFromDelta computes normalized total-machine CPU utilization in
// [0, 100] from two cumulative 100-nanosecond CPU time counters.
//
// It returns (0, false) when elapsed is non-positive, exceeds maxBaselineAge,
// or curCPU100ns wrapped below prevCPU100ns.
func cpuPercentFromDelta(prevCPU100ns, curCPU100ns uint64, elapsed time.Duration, numCPU int) (float32, bool) {
	if elapsed <= 0 || elapsed > maxBaselineAge || curCPU100ns < prevCPU100ns {
		return 0, false
	}
	elapsed100ns := float64(elapsed.Nanoseconds()) / 100.0
	if elapsed100ns <= 0 {
		return 0, false
	}
	cpus := max(numCPU, 1)
	delta := float64(curCPU100ns - prevCPU100ns)
	pct := (delta / (elapsed100ns * float64(cpus))) * 100.0
	return clampCPUPercent(pct), true
}

type processCPUKey struct {
	pid          uint32
	creationTime uint64
}

type processCPUSample struct {
	cpu100ns  uint64
	sampledAt time.Time
	seenGen   uint64
}

// processDeltaTracker maintains per-(PID, creationTime) cumulative CPU time
// baselines across scans, computing fresh CPU% deltas while rejecting stale
// baselines and PID reuse.
type processDeltaTracker struct {
	prev map[processCPUKey]processCPUSample
	gen  uint64
}

func newProcessDeltaTracker() processDeltaTracker {
	return processDeltaTracker{
		prev: make(map[processCPUKey]processCPUSample, 128),
	}
}

func (t *processDeltaTracker) beginScan() uint64 {
	if t.prev == nil {
		t.prev = make(map[processCPUKey]processCPUSample, 128)
	}
	t.gen++
	return t.gen
}

func (t *processDeltaTracker) record(
	pid uint32,
	creationTime uint64,
	total100ns uint64,
	now time.Time,
	gen uint64,
	numCPU int,
) (float32, bool) {
	key := processCPUKey{
		pid:          pid,
		creationTime: creationTime,
	}
	var (
		pct     float32
		hasFreq bool
	)
	if prev, exists := t.prev[key]; exists {
		pct, hasFreq = cpuPercentFromDelta(prev.cpu100ns, total100ns, now.Sub(prev.sampledAt), numCPU)
	}
	t.prev[key] = processCPUSample{
		cpu100ns:  total100ns,
		sampledAt: now,
		seenGen:   gen,
	}
	return pct, hasFreq
}

func (t *processDeltaTracker) prune(gen uint64) {
	for key, sample := range t.prev {
		if sample.seenGen != gen {
			delete(t.prev, key)
		}
	}
}

func (t *processDeltaTracker) reset() {
	clear(t.prev)
}

func cleanProcessName(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimRight(s, "/\\")
	if s == "" {
		return ""
	}
	if idx := strings.LastIndexAny(s, "/\\"); idx >= 0 {
		s = s[idx+1:]
	}
	return strings.TrimSpace(s)
}

// parseDarwinPSOutput parses output of `ps -axo pid=,pcpu=,rss=,comm=`.
// Raw `ps` pcpu values are per-core (e.g. 300% for 3 busy threads) and are
// normalized by dividing by max(numCPU, 1) before clamping to [0, 100] and
// ranking so total-machine percentages match Windows Task Manager semantics.
func parseDarwinPSOutput(raw []byte, ts time.Time, numCPU int) TopProcessesSnapshot {
	cpus := float64(max(numCPU, 1))
	var sel topProcessesSelector
	for line := range bytes.SplitSeq(raw, []byte{'\n'}) {
		s := strings.TrimSpace(string(line))
		if s == "" {
			continue
		}
		pidStr, rest, ok := cutWhitespaceField(s)
		if !ok {
			continue
		}
		pcpuStr, rest, ok := cutWhitespaceField(rest)
		if !ok {
			continue
		}
		rssStr, commRaw, ok := cutWhitespaceField(rest)
		if !ok {
			continue
		}

		pid64, err := strconv.ParseInt(pidStr, 10, 32)
		if err != nil || pid64 <= 0 {
			continue
		}
		pcpu, err := strconv.ParseFloat(pcpuStr, 64)
		if err != nil {
			continue
		}
		rssKiB, err := strconv.ParseUint(rssStr, 10, 64)
		if err != nil {
			continue
		}

		name := cleanProcessName(commRaw)
		if name == "" {
			continue
		}

		var memBytes uint64
		if rssKiB > math.MaxUint64/1024 {
			memBytes = math.MaxUint64
		} else {
			memBytes = rssKiB * 1024
		}

		sel.insert(ProcessInfo{
			PID:        int32(pid64),
			Name:       name,
			CPUPercent: clampCPUPercent(pcpu / cpus),
			MemBytes:   memBytes,
		})
	}
	return sel.snapshot(ts, true)
}

func cutWhitespaceField(s string) (field, rest string, ok bool) {
	s = strings.TrimLeft(s, " \t")
	if s == "" {
		return "", "", false
	}
	idx := strings.IndexAny(s, " \t")
	if idx < 0 {
		return s, "", false
	}
	field = s[:idx]
	rest = strings.TrimLeft(s[idx+1:], " \t")
	if rest == "" {
		return field, "", false
	}
	return field, rest, true
}
