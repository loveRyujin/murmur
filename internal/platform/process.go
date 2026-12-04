package platform

import (
	"bytes"
	"context"
	"math"
	"strconv"
	"strings"
	"time"
)

// MaxTopProcesses is the fixed maximum number of top processes retained per
// ranking dimension (CPU and memory).
const MaxTopProcesses = 5

// ProcessInfo holds lightweight per-process CPU and resident memory telemetry.
type ProcessInfo struct {
	PID        int32
	Name       string
	CPUPercent float32
	MemBytes   uint64
}

// TopProcessesSnapshot holds a fixed-size top-K process snapshot across both
// CPU utilization and resident memory dimensions.
type TopProcessesSnapshot struct {
	Timestamp   time.Time
	TopCPU      [MaxTopProcesses]ProcessInfo
	TopCPUCount uint8
	TopMem      [MaxTopProcesses]ProcessInfo
	TopMemCount uint8
}

// ProcessSampler collects on-demand top-process snapshots without elevated
// privileges.
type ProcessSampler interface {
	SampleTopProcesses(ctx context.Context) (TopProcessesSnapshot, error)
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
}

func (s *topProcessesSelector) insert(p ProcessInfo) {
	if p.Name == "" {
		return
	}
	p.CPUPercent = clampCPUPercent(float64(p.CPUPercent))
	insertTopK(&s.topCPU, &s.topCPUCount, p, betterCPUProcess)
	insertTopK(&s.topMem, &s.topMemCount, p, betterMemProcess)
}

func (s *topProcessesSelector) snapshot(ts time.Time) TopProcessesSnapshot {
	return TopProcessesSnapshot{
		Timestamp:   ts,
		TopCPU:      s.topCPU,
		TopCPUCount: s.topCPUCount,
		TopMem:      s.topMem,
		TopMemCount: s.topMemCount,
	}
}

func selectTopProcesses(procs []ProcessInfo, ts time.Time) TopProcessesSnapshot {
	var sel topProcessesSelector
	for _, p := range procs {
		sel.insert(p)
	}
	return sel.snapshot(ts)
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

func clampCPUPercent(v float64) float32 {
	if math.IsNaN(v) || math.IsInf(v, -1) || v <= 0 {
		return 0
	}
	if math.IsInf(v, 1) || v >= 100 {
		return 100
	}
	return float32(v)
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
// Because `comm=` may contain spaces (for example macOS app bundle helpers),
// only the first three whitespace-delimited fields are split and the remainder
// of the line is preserved as the executable path before basename extraction.
func parseDarwinPSOutput(raw []byte, ts time.Time) TopProcessesSnapshot {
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
			CPUPercent: clampCPUPercent(pcpu),
			MemBytes:   memBytes,
		})
	}
	return sel.snapshot(ts)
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
