package collector

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	gopsutildisk "github.com/shirou/gopsutil/v4/disk"
)

// DefaultVolumeRefreshTicks is the default number of sampling ticks between
// full multi-volume partition and capacity refreshes during steady-state
// operation. Physical disk I/O throughput continues sampling every tick (1 Hz).
const DefaultVolumeRefreshTicks = 10

// DiskPartition describes a mounted filesystem returned by [DiskProvider].
type DiskPartition struct {
	Device     string
	Mountpoint string
	Fstype     string
	Opts       []string
}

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

// DiskProvider supplies mounted partition metadata, filesystem capacity
// statistics, and physical disk I/O counters.
type DiskProvider interface {
	Partitions(ctx context.Context) ([]DiskPartition, error)
	Usage(ctx context.Context, path string) (DiskUsageSample, error)
	IOCounters(ctx context.Context) ([]DiskIOCounter, error)
}

type defaultDiskProvider struct {
	partitions []DiskPartition
	optsPool   []string
	counters   []DiskIOCounter
}

func (d *defaultDiskProvider) Partitions(ctx context.Context) ([]DiskPartition, error) {
	stats, err := gopsutildisk.PartitionsWithContext(ctx, false)
	if err != nil {
		return nil, err
	}

	totalOpts := 0
	for i := range stats {
		totalOpts += len(stats[i].Opts)
	}
	clear(d.optsPool)
	d.optsPool = slices.Grow(d.optsPool[:0], totalOpts)
	clear(d.partitions)
	d.partitions = slices.Grow(d.partitions[:0], len(stats))

	for i := range stats {
		st := &stats[i]
		start := len(d.optsPool)
		d.optsPool = append(d.optsPool, st.Opts...)
		end := len(d.optsPool)

		d.partitions = append(d.partitions, DiskPartition{
			Device:     st.Device,
			Mountpoint: st.Mountpoint,
			Fstype:     st.Fstype,
			Opts:       d.optsPool[start:end:end],
		})
	}
	return d.partitions, nil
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

type volumeCandidate struct {
	queryPath         string
	fallbackQueryPath string
	displayMount      string
	label             string
	isRoot            bool
}

// DiskProbe samples local mounted volume capacities (refreshed every
// [DefaultVolumeRefreshTicks] ticks) and aggregate physical disk I/O throughput
// deltas at 1 Hz over monotonic elapsed intervals.
//
// DiskProbe maintains mutable previous-tick counters and is intended for
// serialized [DiskProbe.Collect] / [DiskProbe.CollectAt] use by a single
// [Sampler]. [DiskProbe.SetPrimaryVolume] and [DiskProbe.PrimaryVolume] are
// safe for concurrent calls from the UI thread. Do not copy a DiskProbe after
// first use.
type DiskProbe struct {
	noCopy       noCopy
	provider     DiskProvider
	goos         string
	lastTime     time.Time
	primaryPath  string
	fallbackPath string
	displayRoot  string

	volumeTTL       int
	volumeCountdown int
	hasVolumes      bool
	cachedVolumes   [MaxDiskVolumes]DiskVolume
	cachedVolCount  uint8
	prevVolumes     [MaxDiskVolumes]DiskVolume
	prevVolCount    uint8
	candidates      []volumeCandidate

	pinnedMu    sync.Mutex
	pinnedMount string
	pinnedDirty bool

	prevIO    []diskIOState
	currIO    []diskIOState
	hasPrevIO bool
}

// NewDiskProbe returns a [DiskProbe] configured for the current host OS and
// backed by provider (or the default pure-Go gopsutil/v4 implementation when
// provider is nil).
func NewDiskProbe(provider DiskProvider) *DiskProbe {
	return NewDiskProbeWithOS(provider, runtime.GOOS, os.Getenv("SystemDrive"))
}

// NewDiskProbeWithOS returns a [DiskProbe] with volume root resolution bound to
// goos and systemDrive (for deterministic cross-platform unit testing), using
// [DefaultVolumeRefreshTicks].
func NewDiskProbeWithOS(provider DiskProvider, goos, systemDrive string) *DiskProbe {
	return NewDiskProbeWithVolumeTTL(provider, goos, systemDrive, DefaultVolumeRefreshTicks)
}

// NewDiskProbeWithVolumeTTL returns a [DiskProbe] that re-queries mounted
// volumes and capacities every refreshTicks steady-state samples (clamped to
// >= 1).
func NewDiskProbeWithVolumeTTL(provider DiskProvider, goos, systemDrive string, refreshTicks int) *DiskProbe {
	if provider == nil {
		provider = &defaultDiskProvider{}
	}
	primary, fallback := resolvePrimaryVolumePaths(goos, systemDrive)
	return &DiskProbe{
		provider:     provider,
		goos:         goos,
		primaryPath:  primary,
		fallbackPath: fallback,
		displayRoot:  resolveDisplayRoot(goos, primary),
		volumeTTL:    max(refreshTicks, 1),
		candidates:   make([]volumeCandidate, 0, MaxDiskVolumes),
		prevIO:       make([]diskIOState, 0, 4),
		currIO:       make([]diskIOState, 0, 4),
	}
}

// PrimaryVolume returns the currently pinned primary volume mount path, or ""
// when automatic OS-primary selection is active. Safe for concurrent calls.
func (p *DiskProbe) PrimaryVolume() string {
	p.pinnedMu.Lock()
	mount := p.pinnedMount
	p.pinnedMu.Unlock()
	return mount
}

// SetPrimaryVolume pins a specific local volume mount path as the primary
// volume mirrored into [DiskMetrics] (or "" to restore automatic OS-primary
// selection). Safe for concurrent calls from any goroutine; changes take effect
// immediately on the next collection tick.
func (p *DiskProbe) SetPrimaryVolume(mount string) {
	trimmed := strings.TrimSpace(mount)
	p.pinnedMu.Lock()
	if p.pinnedMount != trimmed {
		p.pinnedMount = trimmed
		p.pinnedDirty = true
	}
	p.pinnedMu.Unlock()
}

// Collect samples local volume usage and physical disk throughput, capturing
// the monotonic sample timestamp immediately after reading disk I/O counters.
func (p *DiskProbe) Collect(ctx context.Context, dst *DiskMetrics) error {
	return p.collect(ctx, time.Time{}, false, dst)
}

// CollectAt samples local volume usage and computes aggregate physical disk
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

	if p.goos == "" {
		p.goos = runtime.GOOS
	}
	if p.primaryPath == "" {
		p.primaryPath, p.fallbackPath = resolvePrimaryVolumePaths(p.goos, os.Getenv("SystemDrive"))
		p.displayRoot = resolveDisplayRoot(p.goos, p.primaryPath)
	}
	ttl := p.volumeTTL
	if ttl <= 0 {
		ttl = DefaultVolumeRefreshTicks
	}

	p.pinnedMu.Lock()
	pinned := p.pinnedMount
	pinnedChanged := p.pinnedDirty
	p.pinnedDirty = false
	p.pinnedMu.Unlock()

	var out DiskMetrics
	var usageErr, ioErr error

	if !p.hasVolumes || p.volumeCountdown <= 0 || pinnedChanged {
		if err := p.refreshVolumes(ctx, provider, ttl); err != nil {
			usageErr = err
		}
	} else {
		p.volumeCountdown--
	}

	if p.hasVolumes && p.cachedVolCount > 0 {
		out.Volumes = p.cachedVolumes
		out.VolumeCount = p.cachedVolCount

		primaryIdx := uint8(0)
		pinnedFallback := false
		if pinned != "" {
			if matched, ok := p.findVolumeIndex(pinned); ok {
				primaryIdx = matched
			} else {
				pinnedFallback = true
			}
		}

		vol := p.cachedVolumes[primaryIdx]
		out.PrimaryIndex = primaryIdx
		out.PrimaryMount = vol.Mount
		out.PinnedFallback = pinnedFallback
		out.TotalBytes = vol.TotalBytes
		out.UsedBytes = vol.UsedBytes
		out.FreeBytes = vol.FreeBytes
		out.UsedPercent = vol.UsedPercent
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

func (p *DiskProbe) refreshVolumes(ctx context.Context, provider DiskProvider, ttl int) error {
	parts, rawPartErr := provider.Partitions(ctx)
	var partErr error
	if rawPartErr != nil {
		partErr = fmt.Errorf("disk partitions: %w", rawPartErr)
		if len(p.candidates) == 0 {
			// Cold-start failure: fall back to querying the OS primary root
			// volume while still propagating partErr and retrying next tick.
			p.buildVolumeCandidates(nil)
		}
	} else {
		p.buildVolumeCandidates(parts)
	}

	p.prevVolumes = p.cachedVolumes
	p.prevVolCount = p.cachedVolCount

	var count int
	var rootErr error

	for i := range p.candidates {
		if count >= MaxDiskVolumes {
			break
		}
		cand := &p.candidates[i]
		usage, err := provider.Usage(ctx, cand.queryPath)
		if err != nil && cand.fallbackQueryPath != "" && cand.fallbackQueryPath != cand.queryPath {
			if fallbackUsage, fallbackErr := provider.Usage(ctx, cand.fallbackQueryPath); fallbackErr == nil {
				usage = fallbackUsage
				err = nil
			}
		}
		if err != nil {
			if cand.isRoot && rootErr == nil {
				rootErr = fmt.Errorf("disk usage (%s): %w", cand.queryPath, err)
			}
			continue
		}
		// Skip empty/zero-size virtual or unmounted optical drives, while
		// permitting an explicit single-root fallback sample in synthetic tests.
		if usage.TotalBytes == 0 && (!cand.isRoot || len(p.candidates) != 1) {
			continue
		}

		mount := p.internVolumeString(cand.displayMount)
		label := p.internVolumeString(cand.label)
		p.cachedVolumes[count] = DiskVolume{
			Mount:       mount,
			Label:       label,
			TotalBytes:  usage.TotalBytes,
			UsedBytes:   usage.UsedBytes,
			FreeBytes:   usage.FreeBytes,
			UsedPercent: ClampPercent(float32(usage.UsedPercent)),
		}
		count++
	}

	if count == 0 {
		clear(p.cachedVolumes[:])
		p.cachedVolCount = 0
		p.hasVolumes = false
		p.volumeCountdown = 0
		if partErr != nil || rootErr != nil {
			return errors.Join(partErr, rootErr)
		}
		return fmt.Errorf("disk usage (%s): no mounted volumes", p.primaryPath)
	}

	if count < len(p.cachedVolumes) {
		clear(p.cachedVolumes[count:])
	}
	p.cachedVolCount = uint8(count)
	p.hasVolumes = true
	if partErr != nil {
		p.volumeCountdown = 0
		return partErr
	}
	p.volumeCountdown = ttl - 1
	return nil
}

func (p *DiskProbe) buildVolumeCandidates(parts []DiskPartition) {
	clear(p.candidates)
	p.candidates = p.candidates[:0]

	for i := range parts {
		part := &parts[i]
		cand, ok := p.classifyPartition(part)
		if !ok {
			continue
		}
		if p.hasCandidateMount(cand.displayMount) {
			continue
		}
		p.candidates = append(p.candidates, cand)
	}

	if len(p.candidates) == 0 {
		p.candidates = append(p.candidates, volumeCandidate{
			queryPath:         p.primaryPath,
			fallbackQueryPath: p.fallbackPath,
			displayMount:      p.displayRoot,
			isRoot:            true,
		})
		return
	}

	slices.SortFunc(p.candidates, func(a, b volumeCandidate) int {
		if a.isRoot != b.isRoot {
			if a.isRoot {
				return -1
			}
			return 1
		}
		return strings.Compare(a.displayMount, b.displayMount)
	})
}

func (p *DiskProbe) classifyPartition(part *DiskPartition) (volumeCandidate, bool) {
	mp := strings.TrimSpace(part.Mountpoint)
	if mp == "" {
		return volumeCandidate{}, false
	}

	switch p.goos {
	case "darwin":
		if isDarwinVirtualFS(part.Fstype) {
			return volumeCandidate{}, false
		}
		if mp == "/" || mp == "/System/Volumes/Data" {
			return volumeCandidate{
				queryPath:         p.primaryPath,
				fallbackQueryPath: p.fallbackPath,
				displayMount:      "/",
				isRoot:            true,
			}, true
		}
		if rest, ok := strings.CutPrefix(mp, "/Volumes/"); ok {
			if rest == "" || rest[0] == '.' || isTimeMachineMount(rest) {
				return volumeCandidate{}, false
			}
			return volumeCandidate{
				queryPath:    mp,
				displayMount: mp,
				label:        rest,
				isRoot:       false,
			}, true
		}
		return volumeCandidate{}, false

	case "windows":
		if isWindowsVirtualFS(part.Fstype) {
			return volumeCandidate{}, false
		}
		display := normalizeWindowsMount(mp)
		if display == "" {
			return volumeCandidate{}, false
		}
		isRoot := sameWindowsMount(display, p.displayRoot)
		var fallback string
		if isRoot {
			display = p.displayRoot
			fallback = p.fallbackPath
		}
		return volumeCandidate{
			queryPath:         display,
			fallbackQueryPath: fallback,
			displayMount:      display,
			isRoot:            isRoot,
		}, true

	default:
		if isLinuxVirtualFS(part.Fstype) || isLinuxVirtualMount(mp) {
			return volumeCandidate{}, false
		}
		isRoot := mp == p.displayRoot
		var fallback string
		if isRoot {
			fallback = p.fallbackPath
		}
		return volumeCandidate{
			queryPath:         mp,
			fallbackQueryPath: fallback,
			displayMount:      mp,
			isRoot:            isRoot,
		}, true
	}
}

func (p *DiskProbe) hasCandidateMount(displayMount string) bool {
	for i := range p.candidates {
		if p.goos == "windows" {
			if sameWindowsMount(p.candidates[i].displayMount, displayMount) {
				return true
			}
		} else if p.candidates[i].displayMount == displayMount {
			return true
		}
	}
	return false
}

func (p *DiskProbe) findVolumeIndex(target string) (uint8, bool) {
	n := min(int(p.cachedVolCount), len(p.cachedVolumes))
	for i := range n {
		if matchesVolumeMount(p.goos, p.cachedVolumes[i].Mount, target) {
			return uint8(i), true
		}
	}
	return 0, false
}

func (p *DiskProbe) internVolumeString(s string) string {
	if s == "" {
		return ""
	}
	if s == p.displayRoot {
		return p.displayRoot
	}
	if s == p.primaryPath {
		return p.primaryPath
	}
	n := min(int(p.prevVolCount), len(p.prevVolumes))
	for i := range n {
		if p.prevVolumes[i].Mount == s {
			return p.prevVolumes[i].Mount
		}
		if p.prevVolumes[i].Label == s {
			return p.prevVolumes[i].Label
		}
	}
	return strings.Clone(s)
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

func resolveDisplayRoot(goos, primaryPath string) string {
	if goos == "darwin" {
		return "/"
	}
	if primaryPath != "" {
		return primaryPath
	}
	return "/"
}

func matchesVolumeMount(goos, candidate, target string) bool {
	switch goos {
	case "windows":
		return sameWindowsMount(candidate, target)
	case "darwin":
		if candidate == "/" && target == "/System/Volumes/Data" {
			return true
		}
		return candidate == target
	default:
		return candidate == target
	}
}

func sameWindowsMount(a, b string) bool {
	if strings.EqualFold(a, b) {
		return true
	}
	da, okA := windowsDriveLetter(a)
	db, okB := windowsDriveLetter(b)
	return okA && okB && da == db
}

func windowsDriveLetter(s string) (byte, bool) {
	if len(s) == 2 && isDriveLetter(s[0]) && s[1] == ':' {
		return toUpperASCII(s[0]), true
	}
	if len(s) == 3 && isDriveLetter(s[0]) && s[1] == ':' && (s[2] == '\\' || s[2] == '/') {
		return toUpperASCII(s[0]), true
	}
	return 0, false
}

func normalizeWindowsMount(mp string) string {
	if len(mp) == 3 && mp[0] >= 'A' && mp[0] <= 'Z' && mp[1] == ':' && mp[2] == '\\' {
		return mp
	}
	if dl, ok := windowsDriveLetter(mp); ok {
		return string([]byte{dl, ':', '\\'})
	}
	return mp
}

func isDarwinVirtualFS(fstype string) bool {
	return strings.EqualFold(fstype, "devfs") ||
		strings.EqualFold(fstype, "autofs") ||
		strings.EqualFold(fstype, "tmpfs") ||
		strings.EqualFold(fstype, "nullfs") ||
		strings.EqualFold(fstype, "fdesc") ||
		strings.EqualFold(fstype, "mtmfs") ||
		strings.EqualFold(fstype, "procfs") ||
		strings.EqualFold(fstype, "vmhgfs")
}

func isTimeMachineMount(volumeName string) bool {
	return containsFoldASCII(volumeName, "timemachine") ||
		containsFoldASCII(volumeName, "backups.backupdb")
}

func isWindowsVirtualFS(fstype string) bool {
	return strings.EqualFold(fstype, "cdfs") ||
		strings.EqualFold(fstype, "udf")
}

var linuxVirtualFSTypes = [...]string{
	"proc",
	"sysfs",
	"tmpfs",
	"devtmpfs",
	"devpts",
	"cgroup",
	"cgroup2",
	"overlay",
	"squashfs",
	"autofs",
	"fusectl",
	"debugfs",
	"tracefs",
	"securityfs",
	"pstore",
	"mqueue",
	"hugetlbfs",
	"configfs",
	"rpc_pipefs",
	"nsfs",
	"efivarfs",
	"ramfs",
}

func isLinuxVirtualFS(fstype string) bool {
	for _, vt := range linuxVirtualFSTypes {
		if strings.EqualFold(fstype, vt) {
			return true
		}
	}
	return false
}

var linuxVirtualMountPrefixes = [...]string{
	"/proc",
	"/sys",
	"/dev",
	"/run",
	"/snap",
}

func isLinuxVirtualMount(mp string) bool {
	for _, prefix := range linuxVirtualMountPrefixes {
		if mp == prefix || (len(mp) > len(prefix) && strings.HasPrefix(mp, prefix) && mp[len(prefix)] == '/') {
			return true
		}
	}
	return false
}

func containsFoldASCII(s, needle string) bool {
	if len(needle) == 0 {
		return true
	}
	if len(needle) > len(s) {
		return false
	}
	for i := 0; i <= len(s)-len(needle); i++ {
		if strings.EqualFold(s[i:i+len(needle)], needle) {
			return true
		}
	}
	return false
}

func isDriveLetter(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func toUpperASCII(b byte) byte {
	if b >= 'a' && b <= 'z' {
		return b - ('a' - 'A')
	}
	return b
}
