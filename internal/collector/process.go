package collector

import (
	"context"
	"time"

	"murmur/internal/platform"
)

const (
	// MaxTopProcesses is the fixed capacity of top-CPU and top-memory process
	// lists retained per [ProcessSnapshot].
	MaxTopProcesses = platform.MaxTopProcesses

	// DefaultProcessSampleInterval is the on-demand process refresh cadence
	// while the detail panel is actively displaying a process-aware tab.
	DefaultProcessSampleInterval = 2 * time.Second

	// DefaultProcessSampleTimeout bounds any individual top-process scan so a
	// slow OS process enumeration cannot hang indefinitely.
	DefaultProcessSampleTimeout = 1500 * time.Millisecond
)

// ProcessProvider supplies on-demand top-process snapshots.
type ProcessProvider interface {
	SampleTopProcesses(ctx context.Context) (platform.TopProcessesSnapshot, error)
}

// ProcessEntry describes a single process entry in a [ProcessSnapshot].
type ProcessEntry struct {
	PID        int32
	Name       string
	CPUPercent float32
	MemBytes   uint64
}

// ProcessSnapshot is a fixed-size value-type snapshot of the top CPU and top
// resident-memory processes, suitable for zero-allocation handoff through
// [ProcessMailbox].
type ProcessSnapshot struct {
	Timestamp   time.Time
	CPUReady    bool
	Unavailable bool
	TopCPU      [MaxTopProcesses]ProcessEntry
	TopCPUCount uint8
	TopMem      [MaxTopProcesses]ProcessEntry
	TopMemCount uint8
}

// TopCPUSlice returns the populated prefix of TopCPU.
func (s *ProcessSnapshot) TopCPUSlice() []ProcessEntry {
	if s == nil {
		return nil
	}
	n := min(int(s.TopCPUCount), MaxTopProcesses)
	return s.TopCPU[:n]
}

// TopMemSlice returns the populated prefix of TopMem.
func (s *ProcessSnapshot) TopMemSlice() []ProcessEntry {
	if s == nil {
		return nil
	}
	n := min(int(s.TopMemCount), MaxTopProcesses)
	return s.TopMem[:n]
}

func fillProcessSnapshot(dst *ProcessSnapshot, src platform.TopProcessesSnapshot) {
	*dst = ProcessSnapshot{
		Timestamp:   src.Timestamp,
		CPUReady:    src.CPUReady,
		Unavailable: false,
		TopCPUCount: min(src.TopCPUCount, MaxTopProcesses),
		TopMemCount: min(src.TopMemCount, MaxTopProcesses),
	}
	for i := range int(dst.TopCPUCount) {
		p := src.TopCPU[i]
		dst.TopCPU[i] = ProcessEntry{
			PID:        p.PID,
			Name:       p.Name,
			CPUPercent: p.CPUPercent,
			MemBytes:   p.MemBytes,
		}
	}
	for i := range int(dst.TopMemCount) {
		p := src.TopMem[i]
		dst.TopMem[i] = ProcessEntry{
			PID:        p.PID,
			Name:       p.Name,
			CPUPercent: p.CPUPercent,
			MemBytes:   p.MemBytes,
		}
	}
}
