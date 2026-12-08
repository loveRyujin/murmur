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

// MaxDiskVolumes caps the inline local disk volume array stored in
// [DiskMetrics] so [Snapshot] remains a fixed-size value type with zero
// per-tick slice allocations.
const MaxDiskVolumes = 8

// MaxNetworkAdapters caps the inline selectable network adapter list stored in
// [NetworkMetrics] so [Snapshot] remains a fixed-size value type with zero
// per-tick slice allocations.
const MaxNetworkAdapters = 8

// MaxGPUs caps the inline hardware GPU adapter array stored in [GPUMetrics] so
// [Snapshot] remains a fixed-size value type with zero per-tick slice
// allocations.
const MaxGPUs = 4

// MaxGPUEngines caps the inline per-engine GPU utilization array stored in
// [GPUAdapterMetrics] so [Snapshot] remains a fixed-size value type with zero
// per-tick slice allocations.
const MaxGPUEngines = 4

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
	Battery   BatteryMetrics
	GPU       GPUMetrics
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

// NetworkMetrics holds throughput rates, cumulative counters, active LAN
// identity, selectable non-loopback adapters, and pinned-adapter offline state.
//
// InterfaceName and AvailableAdapters entries are immutable Go strings once
// published; probes MUST NOT back them with unsafe.String over reusable mutable
// byte buffers.
type NetworkMetrics struct {
	UploadBytesPerSec   float64
	DownloadBytesPerSec float64
	TotalSentBytes      uint64
	TotalRecvBytes      uint64
	LocalIP             netip.Addr
	InterfaceName       string
	AvailableAdapters   [MaxNetworkAdapters]string
	AdapterCount        uint8
	PinnedOffline       bool
}

// Adapters returns a zero-allocation slice view over the selectable network
// adapter names in n, clamped safely to [0, MaxNetworkAdapters].
func (n *NetworkMetrics) Adapters() []string {
	count := min(int(n.AdapterCount), len(n.AvailableAdapters))
	return n.AvailableAdapters[:count]
}

// DiskVolume holds capacity telemetry for a single mounted local filesystem.
//
// Mount and Label are immutable Go strings once published.
type DiskVolume struct {
	Mount       string
	Label       string
	TotalBytes  uint64
	UsedBytes   uint64
	FreeBytes   uint64
	UsedPercent float32
}

// DiskMetrics holds primary volume capacity, detected local volumes (up to
// [MaxDiskVolumes]), and aggregate physical disk I/O throughput rates.
//
// TotalBytes, UsedBytes, FreeBytes, and UsedPercent mirror the active primary
// volume (Volumes[PrimaryIndex] when VolumeCount > 0) so overview tiles and the
// desktop Disk widget stay synchronized seamlessly.
type DiskMetrics struct {
	ReadBytesPerSec  float64
	WriteBytesPerSec float64
	TotalBytes       uint64
	UsedBytes        uint64
	FreeBytes        uint64
	UsedPercent      float32
	Volumes          [MaxDiskVolumes]DiskVolume
	VolumeCount      uint8
	PrimaryIndex     uint8
	PrimaryMount     string
	PinnedFallback   bool
}

// ActiveVolumes returns a zero-allocation slice view over the detected local
// disk volumes in d, clamped safely to [0, MaxDiskVolumes].
func (d *DiskMetrics) ActiveVolumes() []DiskVolume {
	n := min(int(d.VolumeCount), len(d.Volumes))
	return d.Volumes[:n]
}

// BatteryMetrics holds user-mode host battery and external power telemetry.
//
// Zero value indicates no battery is present (typical on desktop hosts).
type BatteryMetrics struct {
	Present          bool    // false = no battery (desktop PC)
	ACOnline         bool    // external AC power connected
	Charging         bool    // actively charging
	Discharging      bool    // actively discharging
	Percent          float32 // charge percentage clamped to [0, 100]
	RemainingSeconds int32   // estimated remaining time in seconds; < 0 means unknown
	PowerMilliwatts  int32   // positive magnitude in mW; 0 when unavailable
	HasPowerRate     bool    // true when PowerMilliwatts holds a valid reading
}

// GPUEngineKind identifies a logical GPU execution engine category reported by
// the host OS (Windows WDDM PDH buckets or macOS IOAccelerator Renderer/Tiler).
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

// GPUEngineUsage holds utilization telemetry for a single GPU execution engine.
type GPUEngineUsage struct {
	Kind        GPUEngineKind
	UtilPercent float32
}

// GPUAdapterMetrics holds user-mode utilization, engine breakdown, core count,
// and memory telemetry for a single hardware GPU adapter.
//
// ID and Name are immutable Go strings once published.
type GPUAdapterMetrics struct {
	ID              string                        // stable adapter ID (Windows: LUID hex; macOS: registry ID)
	Name            string                        // adapter display name (e.g. "NVIDIA GeForce RTX 4070", "Apple M5 Pro")
	UtilPercent     float32                       // utilization clamped to [0, 100]
	VRAMUsedBytes   uint64                        // dedicated VRAM in use (or active unified GPU memory on Apple Silicon)
	VRAMTotalBytes  uint64                        // total dedicated VRAM (0 on unified-memory GPUs)
	SharedUsedBytes uint64                        // non-local/shared system memory used by the GPU
	CoreCount       uint32                        // GPU core / CUDA core count when available (0 when unavailable)
	Engines         [MaxGPUEngines]GPUEngineUsage // per-engine utilization breakdown
	EngineCount     uint8                         // populated prefix length in Engines
	IsDiscrete      bool                          // true for discrete GPUs; false for integrated/unified GPUs
	Valid           bool                          // true when this adapter entry holds valid data
}

// ActiveEngines returns a zero-allocation slice view over the populated engine
// utilization breakdown entries in a, clamped safely to [0, MaxGPUEngines].
func (a *GPUAdapterMetrics) ActiveEngines() []GPUEngineUsage {
	if a == nil {
		return nil
	}
	n := min(int(a.EngineCount), len(a.Engines))
	return a.Engines[:n]
}

// GPUMetrics holds up to [MaxGPUs] detected hardware GPU adapters together with
// the active adapter index chosen by auto-selection or user pinning.
type GPUMetrics struct {
	Adapters    [MaxGPUs]GPUAdapterMetrics
	Count       uint8
	ActiveIndex uint8
	Available   bool
}

// ActiveAdapters returns a zero-allocation slice view over the detected GPU
// adapters in g, clamped safely to [0, MaxGPUs].
func (g *GPUMetrics) ActiveAdapters() []GPUAdapterMetrics {
	n := min(int(g.Count), len(g.Adapters))
	return g.Adapters[:n]
}

// Active returns the currently selected [GPUAdapterMetrics] and true when at
// least one valid hardware GPU is available, or a zero value and false
// otherwise.
func (g *GPUMetrics) Active() (GPUAdapterMetrics, bool) {
	if !g.Available || g.Count == 0 {
		return GPUAdapterMetrics{}, false
	}
	n := min(int(g.Count), len(g.Adapters))
	if n == 0 {
		return GPUAdapterMetrics{}, false
	}
	idx := int(g.ActiveIndex)
	if idx >= n {
		idx = 0
	}
	a := g.Adapters[idx]
	if !a.Valid {
		return GPUAdapterMetrics{}, false
	}
	return a, true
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
