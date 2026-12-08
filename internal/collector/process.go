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
	VRAMBytes  uint64
}

// ProcessSnapshot is a fixed-size value-type snapshot of the top CPU,
// resident-memory, and optional dedicated GPU VRAM processes, suitable for
// zero-allocation handoff through [ProcessMailbox].
type ProcessSnapshot struct {
	Timestamp    time.Time
	CPUReady     bool
	Unavailable  bool
	GPUSupported bool
	TopCPU       [MaxTopProcesses]ProcessEntry
	TopCPUCount  uint8
	TopMem       [MaxTopProcesses]ProcessEntry
	TopMemCount  uint8
	TopGPU       [MaxTopProcesses]ProcessEntry
	TopGPUCount  uint8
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

// TopGPUSlice returns the populated prefix of TopGPU.
func (s *ProcessSnapshot) TopGPUSlice() []ProcessEntry {
	if s == nil {
		return nil
	}
	n := min(int(s.TopGPUCount), MaxTopProcesses)
	return s.TopGPU[:n]
}

func fillProcessSnapshot(dst *ProcessSnapshot, src platform.TopProcessesSnapshot) {
	*dst = ProcessSnapshot{
		Timestamp:    src.Timestamp,
		CPUReady:     src.CPUReady,
		Unavailable:  false,
		GPUSupported: src.GPUSupported,
		TopCPUCount:  min(src.TopCPUCount, MaxTopProcesses),
		TopMemCount:  min(src.TopMemCount, MaxTopProcesses),
		TopGPUCount:  min(src.TopGPUCount, MaxTopProcesses),
	}
	for i := range int(dst.TopCPUCount) {
		p := src.TopCPU[i]
		dst.TopCPU[i] = ProcessEntry{
			PID:        p.PID,
			Name:       p.Name,
			CPUPercent: p.CPUPercent,
			MemBytes:   p.MemBytes,
			VRAMBytes:  p.VRAMBytes,
		}
	}
	for i := range int(dst.TopMemCount) {
		p := src.TopMem[i]
		dst.TopMem[i] = ProcessEntry{
			PID:        p.PID,
			Name:       p.Name,
			CPUPercent: p.CPUPercent,
			MemBytes:   p.MemBytes,
			VRAMBytes:  p.VRAMBytes,
		}
	}
	for i := range int(dst.TopGPUCount) {
		p := src.TopGPU[i]
		dst.TopGPU[i] = ProcessEntry{
			PID:        p.PID,
			Name:       p.Name,
			CPUPercent: p.CPUPercent,
			MemBytes:   p.MemBytes,
			VRAMBytes:  p.VRAMBytes,
		}
	}
}
