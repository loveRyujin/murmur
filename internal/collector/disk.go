package collector

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	gopsutildisk "github.com/shirou/gopsutil/v4/disk"
)

// DiskUsageSample carries filesystem capacity figures returned by a
// [DiskProvider].
type DiskUsageSample struct {
	TotalBytes  uint64
	UsedBytes   uint64
	FreeBytes   uint64
	UsedPercent float64
}

// DiskIOCounter holds cumulative byte counters for a physical block/storage
// device.
type DiskIOCounter struct {
	Name       string
	ReadBytes  uint64
	WriteBytes uint64
}

// DiskProvider supplies filesystem capacity statistics and physical disk I/O
// counters.
type DiskProvider interface {
	Usage(ctx context.Context, path string) (DiskUsageSample, error)
	IOCounters(ctx context.Context) ([]DiskIOCounter, error)
}

type defaultDiskProvider struct {
	counters []DiskIOCounter
}

func (*defaultDiskProvider) Usage(ctx context.Context, path string) (DiskUsageSample, error) {
	stat, err := gopsutildisk.UsageWithContext(ctx, path)
	if err != nil {
		return DiskUsageSample{}, err
	}
	if stat == nil {
		return DiskUsageSample{}, errors.New("nil disk usage stat")
	}
	return DiskUsageSample{
		TotalBytes:  stat.Total,
		UsedBytes:   stat.Used,
		FreeBytes:   stat.Free,
		UsedPercent: stat.UsedPercent,
	}, nil
}

func (d *defaultDiskProvider) IOCounters(ctx context.Context) ([]DiskIOCounter, error) {
	stats, err := gopsutildisk.IOCountersWithContext(ctx)
	clear(d.counters)
	d.counters = slices.Grow(d.counters[:0], len(stats))
	for name, st := range stats {
		if st.Name != "" {
			name = st.Name
		}
		d.counters = append(d.counters, DiskIOCounter{
			Name:       name,
			ReadBytes:  st.ReadBytes,
			WriteBytes: st.WriteBytes,
		})
	}
	if err != nil {
		return d.counters, err
	}
	return d.counters, nil
}

type diskIOState struct {
	name       string
	readBytes  uint64
	writeBytes uint64
}

// DiskProbe samples primary volume capacity and aggregate physical disk I/O
// throughput deltas over monotonic elapsed intervals.
//
// DiskProbe maintains mutable previous-tick counters and is intended for
// serialized use by a single [Sampler]. Do not copy a DiskProbe after first
// use.
type DiskProbe struct {
	noCopy       noCopy
	provider     DiskProvider
	lastTime     time.Time
	primaryPath  string
	fallbackPath string
	prevIO       []diskIOState
	currIO       []diskIOState
	hasPrevIO    bool
}

// NewDiskProbe returns a [DiskProbe] configured for the current host OS and
// backed by provider (or the default pure-Go gopsutil/v4 implementation when
// provider is nil).
func NewDiskProbe(provider DiskProvider) *DiskProbe {
	return NewDiskProbeWithOS(provider, runtime.GOOS, os.Getenv("SystemDrive"))
}

// NewDiskProbeWithOS returns a [DiskProbe] with volume root resolution bound to
// goos and systemDrive (for deterministic cross-platform unit testing).
func NewDiskProbeWithOS(provider DiskProvider, goos, systemDrive string) *DiskProbe {
	if provider == nil {
		provider = &defaultDiskProvider{}
	}
	primary, fallback := resolvePrimaryVolumePaths(goos, systemDrive)
	return &DiskProbe{
		provider:     provider,
		primaryPath:  primary,
		fallbackPath: fallback,
		prevIO:       make([]diskIOState, 0, 4),
		currIO:       make([]diskIOState, 0, 4),
	}
}

// Collect samples primary volume usage and physical disk throughput, capturing
// the monotonic sample timestamp immediately after reading disk I/O counters.
func (p *DiskProbe) Collect(ctx context.Context, dst *DiskMetrics) error {
	return p.collect(ctx, time.Time{}, false, dst)
}

// CollectAt samples primary volume usage and computes aggregate physical disk
// read/write rates using now for deterministic monotonic elapsed-time
// calculation.
func (p *DiskProbe) CollectAt(ctx context.Context, now time.Time, dst *DiskMetrics) error {
	return p.collect(ctx, now, true, dst)
}

func (p *DiskProbe) collect(ctx context.Context, explicitNow time.Time, hasExplicitNow bool, dst *DiskMetrics) error {
	if dst == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	if p.provider == nil {
		p.provider = &defaultDiskProvider{}
	}
	provider := p.provider

	primary := p.primaryPath
	fallback := p.fallbackPath
	if primary == "" {
		primary, fallback = resolvePrimaryVolumePaths(runtime.GOOS, os.Getenv("SystemDrive"))
	}

	var out DiskMetrics
	var usageErr, ioErr error

	usage, err := provider.Usage(ctx, primary)
	if err != nil && fallback != "" && fallback != primary {
		if fallbackUsage, fallbackErr := provider.Usage(ctx, fallback); fallbackErr == nil {
			usage = fallbackUsage
			err = nil
		}
	}
	if err != nil {
		usageErr = fmt.Errorf("disk usage (%s): %w", primary, err)
	} else {
		out.TotalBytes = usage.TotalBytes
		out.UsedBytes = usage.UsedBytes
		out.FreeBytes = usage.FreeBytes
		out.UsedPercent = ClampPercent(float32(usage.UsedPercent))
	}

	counters, err := provider.IOCounters(ctx)
	now := explicitNow
	if !hasExplicitNow {
		now = time.Now()
	}
	if err != nil {
		ioErr = fmt.Errorf("disk io counters: %w", err)
	}
	if err == nil || len(counters) > 0 {
		p.coalesceIOCounters(counters)
		if !p.hasPrevIO {
			p.prevIO, p.currIO = p.currIO, p.prevIO
			p.lastTime = now
			p.hasPrevIO = true
		} else {
			dt := now.Sub(p.lastTime).Seconds()
			if dt > 0 {
				var readDelta, writeDelta uint64
				for i := range p.currIO {
					cur := &p.currIO[i]
					prev, ok := findDiskIOState(p.prevIO, cur.name)
					if !ok {
						// Newly attached drive: record baseline without spiking rate.
						continue
					}
					if cur.readBytes >= prev.readBytes {
						readDelta += cur.readBytes - prev.readBytes
					}
					if cur.writeBytes >= prev.writeBytes {
						writeDelta += cur.writeBytes - prev.writeBytes
					}
				}
				out.ReadBytesPerSec = ClampRate(float64(readDelta) / dt)
				out.WriteBytesPerSec = ClampRate(float64(writeDelta) / dt)
				p.prevIO, p.currIO = p.currIO, p.prevIO
				p.lastTime = now
			} else if hasDiskCounterReset(p.prevIO, p.currIO) {
				p.prevIO, p.currIO = p.currIO, p.prevIO
				p.lastTime = now
			}
		}
	}

	*dst = out
	if usageErr == nil && ioErr == nil {
		return nil
	}
	return errors.Join(usageErr, ioErr)
}

func (p *DiskProbe) coalesceIOCounters(counters []DiskIOCounter) {
	clear(p.currIO)
	p.currIO = slices.Grow(p.currIO[:0], len(counters))
	for i := range counters {
		c := &counters[i]
		merged := false
		for j := range p.currIO {
			if p.currIO[j].name == c.Name {
				p.currIO[j].readBytes += c.ReadBytes
				p.currIO[j].writeBytes += c.WriteBytes
				merged = true
				break
			}
		}
		if !merged {
			name := p.internDiskName(c.Name)
			p.currIO = append(p.currIO, diskIOState{
				name:       name,
				readBytes:  c.ReadBytes,
				writeBytes: c.WriteBytes,
			})
		}
	}
}

func (p *DiskProbe) internDiskName(name string) string {
	for i := range p.prevIO {
		if p.prevIO[i].name == name {
			return p.prevIO[i].name
		}
	}
	return strings.Clone(name)
}

func findDiskIOState(states []diskIOState, name string) (diskIOState, bool) {
	for i := range states {
		if states[i].name == name {
			return states[i], true
		}
	}
	return diskIOState{}, false
}

func hasDiskCounterReset(prev, curr []diskIOState) bool {
	for i := range curr {
		if p, ok := findDiskIOState(prev, curr[i].name); ok {
			if curr[i].readBytes < p.readBytes || curr[i].writeBytes < p.writeBytes {
				return true
			}
		}
	}
	return false
}

func resolvePrimaryVolumePaths(goos, systemDrive string) (primary, fallback string) {
	switch goos {
	case "darwin":
		return "/System/Volumes/Data", "/"
	case "windows":
		trimmed := strings.TrimSpace(systemDrive)
		if len(trimmed) >= 2 && isDriveLetter(trimmed[0]) && trimmed[1] == ':' {
			drive := strings.ToUpper(trimmed[:1]) + ":"
			return drive + `\`, drive
		}
		return `C:\`, "C:"
	default:
		return "/", ""
	}
}

func isDriveLetter(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}
