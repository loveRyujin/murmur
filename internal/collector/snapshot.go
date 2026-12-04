// Package collector provides pure-Go, user-mode system metrics contracts,
// zero-allocation history buffers, and background sampling primitives.
package collector

import (
	"math"
	"net/netip"
	"time"
)

// MaxLogicalCores caps the inline per-core CPU utilization array stored in
// [CPUMetrics] so [Snapshot] remains a fixed-size value type without per-tick
// slice allocations or shared backing-array data races across goroutines.
// Hosts with more than 128 hardware threads retain their true thread count in
// [CPUMetrics.LogicalCoreCount] while [CPUMetrics.Cores] exposes the first 128.
const MaxLogicalCores = 128

// Snapshot is a point-in-time system status reading produced by the background
// sampler and consumed on the Viva UI main thread.
//
// Snapshot is a pure value struct (~720 bytes) with no mutable slice, map, or
// pointer fields, so value copies never alias per-core backing storage. Fields
// are exported for ergonomic reads; treat a Snapshot as immutable by convention
// once published.
//
// Important zero-allocation note: capturing a Snapshot inside a closure passed
// to Viva's app.Invalidator.Post(func()) escapes both the closure and the ~720 B
// Snapshot to the heap on every tick. Steady-state 1 Hz sampling MUST instead
// hand snapshots to the UI thread via [SnapshotMailbox] paired with
// Invalidator.Invalidate() and Config.OnWake to maintain 0 allocs/tick.
type Snapshot struct {
	Timestamp time.Time
	Uptime    time.Duration
	Memory    MemoryMetrics
	Network   NetworkMetrics
	Disk      DiskMetrics
	CPU       CPUMetrics
}

// CPUMetrics holds aggregate and per-logical-core CPU utilization percentages
// in the range [0, 100].
//
// CoreCount is the number of populated entries in PerCore (capped at
// [MaxLogicalCores]), whereas LogicalCoreCount records the host's total logical
// processor count (up to math.MaxUint16) even on >128-thread systems.
type CPUMetrics struct {
	PerCore          [MaxLogicalCores]float32
	TotalPercent     float32
	CoreCount        uint16
	LogicalCoreCount uint16
}

// Cores returns a slice view over the active logical core percentages in c,
// clamped safely to [0, MaxLogicalCores].
func (c *CPUMetrics) Cores() []float32 {
	n := min(int(c.CoreCount), len(c.PerCore))
	return c.PerCore[:n]
}

// SetCores copies up to [MaxLogicalCores] utilization values into c, clamping
// each entry to [0, 100] without allocating, and records the full logical core
// count in [CPUMetrics.LogicalCoreCount].
func (c *CPUMetrics) SetCores(percents []float32) {
	n := min(len(percents), len(c.PerCore))
	for i := range n {
		c.PerCore[i] = ClampPercent(percents[i])
	}
	prev := min(int(c.CoreCount), len(c.PerCore))
	if prev > n {
		clear(c.PerCore[n:prev])
	}
	c.CoreCount = uint16(n)
	c.LogicalCoreCount = uint16(min(len(percents), math.MaxUint16))
}

// MemoryMetrics holds physical RAM and swap usage statistics.
type MemoryMetrics struct {
	TotalBytes     uint64
	UsedBytes      uint64
	AvailableBytes uint64
	SwapTotalBytes uint64
	SwapUsedBytes  uint64
	UsedPercent    float32
	SwapPercent    float32
}

// NetworkMetrics holds throughput rates, cumulative counters, and active LAN
// identity for the primary non-loopback network interface.
//
// InterfaceName is an immutable Go string once published; probes MUST NOT back
// it with unsafe.String over a reusable mutable byte buffer.
type NetworkMetrics struct {
	UploadBytesPerSec   float64
	DownloadBytesPerSec float64
	TotalSentBytes      uint64
	TotalRecvBytes      uint64
	LocalIP             netip.Addr
	InterfaceName       string
}

// DiskMetrics holds primary volume capacity and aggregate physical disk I/O
// throughput rates.
type DiskMetrics struct {
	ReadBytesPerSec  float64
	WriteBytesPerSec float64
	TotalBytes       uint64
	UsedBytes        uint64
	FreeBytes        uint64
	UsedPercent      float32
}

// ClampPercent normalizes a percentage reading into [0, 100], mapping NaN,
// negative infinity, and negative zero to +0 and positive infinity to 100.
func ClampPercent(v float32) float32 {
	f := float64(v)
	if math.IsNaN(f) || v <= 0 {
		return 0
	}
	if v >= 100 {
		return 100
	}
	return v
}

// ClampRate normalizes a byte-per-second throughput rate into [0, +Inf),
// mapping NaN, ±Inf, and non-positive values to +0.
func ClampRate(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	return v
}
