// Package app wires Murmur's background metrics sampler, UI-thread metric
// history store, async coalescing configuration persistence, tray controller,
// details panel, desktop widgets, and preferences window into a single
// application coordinator.
package app

import (
	"murmur/internal/collector"
	"murmur/internal/ui/panel"
	"murmur/internal/ui/widget"
)

// noCopy prevents accidental value copies of single-threaded types after
// initialization; go vet's copylocks analyzer flags copies statically.
type noCopy struct{}

func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}

// MetricsStore owns Murmur's UI-thread latest [collector.Snapshot] and
// fixed-capacity rolling [collector.RingBuffer] histories for CPU utilization
// and network throughput.
//
// UI thread discipline: MetricsStore is NOT safe for concurrent use. Own,
// mutate, and read it exclusively on Viva's UI main thread. Its zero value is
// ready to use. Do not copy a MetricsStore after first use.
type MetricsStore struct {
	noCopy noCopy

	cpu       collector.RingBuffer
	gpu       collector.RingBuffer
	mem       collector.RingBuffer
	netDown   collector.RingBuffer
	netUp     collector.RingBuffer
	diskRead  collector.RingBuffer
	diskWrite collector.RingBuffer

	latest  collector.Snapshot
	hasSnap bool
	count   uint64
}

// NewMetricsStore returns an empty, ready-to-use UI-thread [MetricsStore].
func NewMetricsStore() *MetricsStore {
	return &MetricsStore{}
}

// Ingest records snap as the latest reading and pushes normalized CPU and
// network throughput samples into the fixed-capacity rolling ring buffers
// without heap allocations. Passing nil is a no-op.
func (s *MetricsStore) Ingest(snap *collector.Snapshot) {
	if snap == nil {
		return
	}
	s.latest = *snap
	s.hasSnap = true
	s.count++

	s.cpu.Push(collector.ClampPercent(snap.CPU.TotalPercent))
	var gpuPct float32
	if activeGPU, ok := snap.GPU.Active(); ok {
		gpuPct = collector.ClampPercent(activeGPU.UtilPercent)
	}
	s.gpu.Push(gpuPct)
	s.mem.Push(collector.ClampPercent(snap.Memory.UsedPercent))
	s.netDown.Push(float32(collector.ClampRate(snap.Network.DownloadBytesPerSec)))
	s.netUp.Push(float32(collector.ClampRate(snap.Network.UploadBytesPerSec)))
	s.diskRead.Push(float32(collector.ClampRate(snap.Disk.ReadBytesPerSec)))
	s.diskWrite.Push(float32(collector.ClampRate(snap.Disk.WriteBytesPerSec)))
}

// Latest returns a pointer to the store-owned latest [collector.Snapshot] and
// true, or (nil, false) if no snapshot has been ingested yet. Callers on the UI
// thread must treat the returned snapshot as read-only and must not retain the
// pointer across subsequent [MetricsStore.Ingest] calls.
func (s *MetricsStore) Latest() (*collector.Snapshot, bool) {
	if !s.hasSnap {
		return nil, false
	}
	return &s.latest, true
}

// SampleCount returns the total number of snapshots ingested into s.
func (s *MetricsStore) SampleCount() uint64 {
	return s.count
}

// CPUHistory returns the 60-point rolling CPU utilization buffer.
func (s *MetricsStore) CPUHistory() *collector.RingBuffer {
	return &s.cpu
}

// GPUHistory returns the 60-point rolling active GPU utilization buffer.
func (s *MetricsStore) GPUHistory() *collector.RingBuffer {
	return &s.gpu
}

// MemoryHistory returns the 60-point rolling memory utilization buffer.
func (s *MetricsStore) MemoryHistory() *collector.RingBuffer {
	return &s.mem
}

// NetDownHistory returns the 60-point rolling network download throughput buffer
// (bytes per second).
func (s *MetricsStore) NetDownHistory() *collector.RingBuffer {
	return &s.netDown
}

// NetUpHistory returns the 60-point rolling network upload throughput buffer
// (bytes per second).
func (s *MetricsStore) NetUpHistory() *collector.RingBuffer {
	return &s.netUp
}

// DiskReadHistory returns the 60-point rolling disk read throughput buffer
// (bytes per second).
func (s *MetricsStore) DiskReadHistory() *collector.RingBuffer {
	return &s.diskRead
}

// DiskWriteHistory returns the 60-point rolling disk write throughput buffer
// (bytes per second).
func (s *MetricsStore) DiskWriteHistory() *collector.RingBuffer {
	return &s.diskWrite
}

// HistoryViews bundles the store's rolling ring buffers for zero-allocation
// handoff to [widget.Manager.Apply].
func (s *MetricsStore) HistoryViews() widget.HistoryViews {
	return widget.HistoryViews{
		CPU:      &s.cpu,
		GPU:      &s.gpu,
		Download: &s.netDown,
		Upload:   &s.netUp,
	}
}

// PanelHistoryViews bundles all seven rolling ring buffers for zero-allocation
// handoff to [panel.Panel.ApplyHistories].
func (s *MetricsStore) PanelHistoryViews() panel.HistoryViews {
	return panel.HistoryViews{
		CPU:       &s.cpu,
		GPU:       &s.gpu,
		Memory:    &s.mem,
		Download:  &s.netDown,
		Upload:    &s.netUp,
		DiskRead:  &s.diskRead,
		DiskWrite: &s.diskWrite,
	}
}
