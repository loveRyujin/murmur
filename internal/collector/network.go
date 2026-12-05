package collector

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	gopsutilnet "github.com/shirou/gopsutil/v4/net"
)

// DefaultTopologyRefreshTicks is the default number of sampling ticks between
// full network interface/address topology enumerations during steady-state
// operation. Topology is refreshed immediately on counter misses, I/O errors,
// zero active interfaces, or primary adapter switches.
const DefaultTopologyRefreshTicks = 10

// NetworkInterface describes a host network adapter and its assigned addresses.
type NetworkInterface struct {
	Name  string
	Addrs []string
	Flags net.Flags
	Index int
}

// NetworkIOCounter holds cumulative byte counters for a single network adapter.
type NetworkIOCounter struct {
	Name      string
	BytesSent uint64
	BytesRecv uint64
}

// NetworkProvider supplies host network adapter metadata and cumulative I/O
// byte counters.
type NetworkProvider interface {
	Interfaces(ctx context.Context) ([]NetworkInterface, error)
	IOCounters(ctx context.Context) ([]NetworkIOCounter, error)
}

type defaultNetworkProvider struct {
	ifaces   []NetworkInterface
	addrPool []string
	counters []NetworkIOCounter
}

func (d *defaultNetworkProvider) Interfaces(ctx context.Context) ([]NetworkInterface, error) {
	stats, err := gopsutilnet.InterfacesWithContext(ctx)
	if err != nil {
		return nil, err
	}

	totalAddrs := 0
	for i := range stats {
		totalAddrs += len(stats[i].Addrs)
	}
	clear(d.addrPool)
	d.addrPool = slices.Grow(d.addrPool[:0], totalAddrs)
	clear(d.ifaces)
	d.ifaces = slices.Grow(d.ifaces[:0], len(stats))

	for i := range stats {
		st := &stats[i]
		var flags net.Flags
		for _, f := range st.Flags {
			switch f {
			case "up":
				flags |= net.FlagUp
			case "broadcast":
				flags |= net.FlagBroadcast
			case "loopback":
				flags |= net.FlagLoopback
			case "pointtopoint":
				flags |= net.FlagPointToPoint
			case "multicast":
				flags |= net.FlagMulticast
			}
		}

		start := len(d.addrPool)
		for _, a := range st.Addrs {
			d.addrPool = append(d.addrPool, a.Addr)
		}
		end := len(d.addrPool)

		d.ifaces = append(d.ifaces, NetworkInterface{
			Name:  st.Name,
			Addrs: d.addrPool[start:end:end],
			Flags: flags,
			Index: st.Index,
		})
	}
	return d.ifaces, nil
}

func (d *defaultNetworkProvider) IOCounters(ctx context.Context) ([]NetworkIOCounter, error) {
	stats, err := gopsutilnet.IOCountersWithContext(ctx, true)
	if err != nil {
		return nil, err
	}
	clear(d.counters)
	d.counters = slices.Grow(d.counters[:0], len(stats))
	for i := range stats {
		d.counters = append(d.counters, NetworkIOCounter{
			Name:      stats[i].Name,
			BytesSent: stats[i].BytesSent,
			BytesRecv: stats[i].BytesRecv,
		})
	}
	return d.counters, nil
}

const (
	ipTierNone       = 0
	ipTierLinkLocal  = 1
	ipTierIPv6Global = 2
	ipTierIPv4Global = 3
)

type netIOState struct {
	name      string
	bytesSent uint64
	bytesRecv uint64
}

// NetworkProbe selects the active primary non-loopback network adapter and
// computes upload/download byte-per-second throughput deltas over monotonic
// elapsed intervals.
//
// NetworkProbe caches interface topology across [DefaultTopologyRefreshTicks]
// ticks (refreshing immediately on counter miss, error, zero interfaces, or
// adapter switch) and is intended for serialized [NetworkProbe.Collect] /
// [NetworkProbe.CollectAt] use by a single [Sampler]. [NetworkProbe.SetPinnedInterface]
// and [NetworkProbe.PinnedInterface] are safe for concurrent calls from the UI
// thread. Do not copy a NetworkProbe after first use.
type NetworkProbe struct {
	noCopy            noCopy
	provider          NetworkProvider
	lastTime          time.Time
	cachedName        string
	cachedIndex       int
	hasSelected       bool
	topologyTTL       int
	topologyCountdown int
	cachedIfaces      []NetworkInterface
	cachedAddrPool    []string
	availableAdapters [MaxNetworkAdapters]string
	availableCount    uint8
	prevAdapters      [MaxNetworkAdapters]string
	prevAdapterCount  uint8
	pinnedMu          sync.Mutex
	pinnedName        string
	pinnedDirty       bool
	pinnedCachedName  string
	prevCounters      []netIOState
	currCounters      []netIOState
	prevSent          uint64
	prevRecv          uint64
	hasPrev           bool
}

// NewNetworkProbe returns a [NetworkProbe] backed by provider (or the default
// pure-Go gopsutil/v4 implementation when provider is nil) using
// [DefaultTopologyRefreshTicks].
func NewNetworkProbe(provider NetworkProvider) *NetworkProbe {
	return NewNetworkProbeWithTopologyTTL(provider, DefaultTopologyRefreshTicks)
}

// NewNetworkProbeWithTopologyTTL returns a [NetworkProbe] that re-queries
// [NetworkProvider.Interfaces] every refreshTicks steady-state samples (clamped
// to >= 1).
func NewNetworkProbeWithTopologyTTL(provider NetworkProvider, refreshTicks int) *NetworkProbe {
	if provider == nil {
		provider = &defaultNetworkProvider{}
	}
	return &NetworkProbe{
		provider:     provider,
		topologyTTL:  max(refreshTicks, 1),
		prevCounters: make([]netIOState, 0, 8),
		currCounters: make([]netIOState, 0, 8),
	}
}

// PinnedInterface returns the currently pinned network adapter name, or ""
// when automatic primary adapter selection is active. Safe for concurrent calls.
func (p *NetworkProbe) PinnedInterface() string {
	p.pinnedMu.Lock()
	name := p.pinnedName
	p.pinnedMu.Unlock()
	return name
}

// SetPinnedInterface locks monitoring to a specific network adapter name, or
// "" to restore automatic primary adapter selection. When pinned to an adapter
// that is disconnected or absent, [NetworkProbe.Collect] zeroes throughput
// rates and sets [NetworkMetrics.PinnedOffline] instead of jumping to another
// adapter. Safe for concurrent calls from any goroutine.
func (p *NetworkProbe) SetPinnedInterface(name string) {
	trimmed := strings.TrimSpace(name)
	p.pinnedMu.Lock()
	if p.pinnedName != trimmed {
		p.pinnedName = trimmed
		p.pinnedDirty = true
	}
	p.pinnedMu.Unlock()
}

// Collect samples network interface status and throughput, capturing the
// monotonic sample timestamp immediately after reading network I/O counters.
func (p *NetworkProbe) Collect(ctx context.Context, dst *NetworkMetrics) error {
	return p.collect(ctx, time.Time{}, false, dst)
}

// CollectAt samples network interface status and computes throughput rates
// using now for deterministic monotonic elapsed-time calculation.
func (p *NetworkProbe) CollectAt(ctx context.Context, now time.Time, dst *NetworkMetrics) error {
	return p.collect(ctx, now, true, dst)
}

func (p *NetworkProbe) collect(ctx context.Context, explicitNow time.Time, hasExplicitNow bool, dst *NetworkMetrics) error {
	if dst == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	if p.provider == nil {
		p.provider = &defaultNetworkProvider{}
	}
	provider := p.provider

	ttl := p.topologyTTL
	if ttl <= 0 {
		ttl = DefaultTopologyRefreshTicks
	}

	p.pinnedMu.Lock()
	pinned := p.pinnedName
	pinnedChanged := p.pinnedDirty
	p.pinnedDirty = false
	p.pinnedMu.Unlock()

	if pinnedChanged {
		if pinned != p.pinnedCachedName {
			p.pinnedCachedName = strings.Clone(pinned)
		}
		p.hasSelected = false
		p.hasPrev = false
		p.topologyCountdown = 0
	}

	refreshedTopology := false
	if p.topologyCountdown <= 0 || len(p.cachedIfaces) == 0 || !p.hasSelected {
		if err := p.refreshTopology(ctx, provider, ttl); err != nil {
			*dst = NetworkMetrics{}
			return err
		}
		refreshedTopology = true
	} else {
		p.topologyCountdown--
	}

	counters, rawIOErr := provider.IOCounters(ctx)
	now := explicitNow
	if !hasExplicitNow {
		now = time.Now()
	}

	var ioErr error
	if rawIOErr != nil {
		ioErr = fmt.Errorf("network io counters: %w", rawIOErr)
		p.topologyCountdown = 0
	}

	// Refresh topology immediately on I/O error, counter miss, or counter
	// reset / sudden zero for the active interface.
	if !refreshedTopology {
		needRefresh := rawIOErr != nil
		if !needRefresh && p.hasSelected {
			c, ok := findNetworkCounter(counters, p.cachedName)
			if !ok {
				needRefresh = true
			} else if p.hasPrev && (c.BytesSent < p.prevSent || c.BytesRecv < p.prevRecv) {
				needRefresh = true
			}
		}
		if needRefresh {
			if err := p.refreshTopology(ctx, provider, ttl); err != nil {
				*dst = NetworkMetrics{}
				if ioErr != nil {
					return errors.Join(err, ioErr)
				}
				return err
			}
			refreshedTopology = true
			if rawIOErr != nil {
				p.topologyCountdown = 0
			}
		}
	}

	var sel primarySelection
	if pinned != "" {
		sel = p.selectPinned(pinned, counters)
		if !refreshedTopology && sel.idx == -1 {
			if err := p.refreshTopology(ctx, provider, ttl); err != nil {
				*dst = NetworkMetrics{}
				if ioErr != nil {
					return errors.Join(err, ioErr)
				}
				return err
			}
			sel = p.selectPinned(pinned, counters)
		}
	} else {
		sel = p.selectPrimary(counters, ioErr == nil)

		// If cached topology produced no candidate or switched adapters, verify
		// against fresh interface state right away on this tick.
		if !refreshedTopology && (sel.idx == -1 ||
			p.cachedIfaces[sel.idx].Name != p.cachedName ||
			p.cachedIfaces[sel.idx].Index != p.cachedIndex) {
			if err := p.refreshTopology(ctx, provider, ttl); err != nil {
				*dst = NetworkMetrics{}
				return err
			}
			sel = p.selectPrimary(counters, ioErr == nil)
		}
	}

	if ioErr == nil {
		p.recordPrevCounters(counters)
	}

	if sel.idx == -1 {
		p.hasSelected = false
		p.hasPrev = false
		p.topologyCountdown = 0
		if pinned != "" {
			*dst = NetworkMetrics{
				InterfaceName:     p.pinnedCachedName,
				AvailableAdapters: p.availableAdapters,
				AdapterCount:      p.availableCount,
				PinnedOffline:     true,
			}
		} else {
			*dst = NetworkMetrics{
				AvailableAdapters: p.availableAdapters,
				AdapterCount:      p.availableCount,
			}
		}
		return ioErr
	}

	selected := &p.cachedIfaces[sel.idx]
	ifaceSwitched := !p.hasSelected || selected.Name != p.cachedName || selected.Index != p.cachedIndex
	if selected.Name != p.cachedName {
		// Clone once on change so cachedName never pins a larger netstat output
		// buffer and subsequent steady-state ticks reuse the immutable header.
		p.cachedName = strings.Clone(selected.Name)
	}
	p.cachedIndex = selected.Index
	p.hasSelected = true

	out := NetworkMetrics{
		LocalIP:           sel.ip,
		InterfaceName:     p.cachedName,
		AvailableAdapters: p.availableAdapters,
		AdapterCount:      p.availableCount,
	}

	if ioErr != nil || !sel.hasCounter {
		if ifaceSwitched {
			p.hasPrev = false
		}
		p.topologyCountdown = 0
		*dst = out
		return ioErr
	}

	out.TotalSentBytes = sel.counter.BytesSent
	out.TotalRecvBytes = sel.counter.BytesRecv

	if !p.hasPrev || ifaceSwitched {
		p.prevSent = sel.counter.BytesSent
		p.prevRecv = sel.counter.BytesRecv
		p.lastTime = now
		p.hasPrev = true
		*dst = out
		return nil
	}

	dt := now.Sub(p.lastTime).Seconds()
	if dt > 0 {
		if sel.counter.BytesSent >= p.prevSent {
			out.UploadBytesPerSec = ClampRate(float64(sel.counter.BytesSent-p.prevSent) / dt)
		}
		if sel.counter.BytesRecv >= p.prevRecv {
			out.DownloadBytesPerSec = ClampRate(float64(sel.counter.BytesRecv-p.prevRecv) / dt)
		}
		p.prevSent = sel.counter.BytesSent
		p.prevRecv = sel.counter.BytesRecv
		p.lastTime = now
	} else if sel.counter.BytesSent < p.prevSent || sel.counter.BytesRecv < p.prevRecv {
		// Re-anchor counters immediately if a wraparound/reset is observed on a
		// zero/negative dt sample.
		p.prevSent = sel.counter.BytesSent
		p.prevRecv = sel.counter.BytesRecv
		p.lastTime = now
	}

	*dst = out
	return nil
}

func (p *NetworkProbe) refreshTopology(ctx context.Context, provider NetworkProvider, ttl int) error {
	ifaces, err := provider.Interfaces(ctx)
	if err != nil {
		clear(p.cachedAddrPool)
		p.cachedAddrPool = p.cachedAddrPool[:0]
		clear(p.cachedIfaces)
		p.cachedIfaces = p.cachedIfaces[:0]
		clear(p.availableAdapters[:])
		p.availableCount = 0
		p.hasSelected = false
		p.hasPrev = false
		p.topologyCountdown = 0
		return fmt.Errorf("network interfaces: %w", err)
	}

	totalAddrs := 0
	for i := range ifaces {
		totalAddrs += len(ifaces[i].Addrs)
	}
	clear(p.cachedAddrPool)
	p.cachedAddrPool = slices.Grow(p.cachedAddrPool[:0], totalAddrs)
	clear(p.cachedIfaces)
	p.cachedIfaces = slices.Grow(p.cachedIfaces[:0], len(ifaces))

	for i := range ifaces {
		src := &ifaces[i]
		start := len(p.cachedAddrPool)
		p.cachedAddrPool = append(p.cachedAddrPool, src.Addrs...)
		end := len(p.cachedAddrPool)

		name := src.Name
		if name == p.cachedName {
			name = p.cachedName
		}
		p.cachedIfaces = append(p.cachedIfaces, NetworkInterface{
			Name:  name,
			Addrs: p.cachedAddrPool[start:end:end],
			Flags: src.Flags,
			Index: src.Index,
		})
	}

	p.rebuildAvailableAdapters()
	p.topologyCountdown = ttl - 1
	return nil
}

func (p *NetworkProbe) rebuildAvailableAdapters() {
	p.prevAdapters = p.availableAdapters
	p.prevAdapterCount = p.availableCount

	count := 0
	for pass := range 2 {
		wantVirtual := pass == 1
		for i := range p.cachedIfaces {
			if count >= MaxNetworkAdapters {
				break
			}
			iface := &p.cachedIfaces[i]
			if iface.Name == "" || iface.Flags&net.FlagUp == 0 {
				continue
			}
			if iface.Flags&net.FlagLoopback != 0 || isLoopbackInterfaceName(iface.Name) {
				continue
			}
			virtual := isVirtualInterfaceName(iface.Name)
			if virtual != wantVirtual {
				continue
			}
			_, tier := selectInterfaceIP(iface.Addrs)
			if virtual {
				if tier < ipTierIPv6Global {
					continue
				}
			} else if tier == ipTierNone {
				continue
			}
			if slices.Contains(p.availableAdapters[:count], iface.Name) {
				continue
			}
			p.availableAdapters[count] = p.internAdapterName(iface.Name)
			count++
		}
	}

	if count < len(p.availableAdapters) {
		clear(p.availableAdapters[count:])
	}
	p.availableCount = uint8(count)
}

func (p *NetworkProbe) internAdapterName(name string) string {
	if name == p.cachedName && p.cachedName != "" {
		return p.cachedName
	}
	if name == p.pinnedCachedName && p.pinnedCachedName != "" {
		return p.pinnedCachedName
	}
	n := min(int(p.prevAdapterCount), len(p.prevAdapters))
	for i := range n {
		if p.prevAdapters[i] == name {
			return p.prevAdapters[i]
		}
	}
	return strings.Clone(name)
}

func (p *NetworkProbe) selectPinned(pinned string, counters []NetworkIOCounter) primarySelection {
	for i := range p.cachedIfaces {
		if p.cachedIfaces[i].Name == pinned {
			return p.evaluatePinnedCandidate(i, counters)
		}
	}
	for i := range p.cachedIfaces {
		if strings.EqualFold(p.cachedIfaces[i].Name, pinned) {
			return p.evaluatePinnedCandidate(i, counters)
		}
	}
	return primarySelection{idx: -1}
}

func (p *NetworkProbe) evaluatePinnedCandidate(idx int, counters []NetworkIOCounter) primarySelection {
	iface := &p.cachedIfaces[idx]
	if iface.Flags&net.FlagUp == 0 {
		return primarySelection{idx: -1}
	}
	if iface.Flags&net.FlagLoopback != 0 || isLoopbackInterfaceName(iface.Name) {
		return primarySelection{idx: -1}
	}
	ip, tier := selectInterfaceIP(iface.Addrs)
	if tier == ipTierNone {
		return primarySelection{idx: -1}
	}
	counter, hasCounter := findNetworkCounter(counters, iface.Name)
	return primarySelection{
		idx:        idx,
		ip:         ip,
		counter:    counter,
		hasCounter: hasCounter,
	}
}

type primarySelection struct {
	idx        int
	ip         netip.Addr
	counter    NetworkIOCounter
	hasCounter bool
}

func (p *NetworkProbe) selectPrimary(counters []NetworkIOCounter, countersValid bool) primarySelection {
	res := primarySelection{idx: -1}
	var bestRank candidateRank

	for i := range p.cachedIfaces {
		iface := &p.cachedIfaces[i]
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		if iface.Flags&net.FlagLoopback != 0 || isLoopbackInterfaceName(iface.Name) {
			continue
		}

		ip, tier := selectInterfaceIP(iface.Addrs)
		virtual := isVirtualInterfaceName(iface.Name)
		counter, hasCounter := findNetworkCounter(counters, iface.Name)
		hasLifetimeTraffic := hasCounter && (counter.BytesSent > 0 || counter.BytesRecv > 0)

		hasActiveDelta := false
		if countersValid && hasCounter {
			if prev, ok := findNetIOState(p.prevCounters, iface.Name); ok {
				hasActiveDelta = counter.BytesSent > prev.bytesSent || counter.BytesRecv > prev.bytesRecv
			}
		}

		if virtual {
			// Filter out unrouted/link-local-only virtual adapters (e.g. awdl0,
			// utun*, veth*, Wi-Fi Direct) and idle virtual bridges/tunnels with
			// zero transferred bytes when counter data is available.
			if tier < ipTierIPv6Global {
				continue
			}
			if countersValid && !hasLifetimeTraffic {
				continue
			}
		} else {
			if tier == ipTierNone {
				continue
			}
			if tier == ipTierLinkLocal && !hasLifetimeTraffic {
				continue
			}
		}

		rank := candidateRank{
			routable:        tier >= ipTierIPv6Global,
			physical:        !virtual,
			ipTier:          tier,
			activeDelta:     hasActiveDelta,
			isCurrent:       p.hasSelected && iface.Name == p.cachedName && iface.Index == p.cachedIndex,
			lifetimeTraffic: hasLifetimeTraffic,
		}
		if res.idx == -1 || rank.betterThan(bestRank) {
			res.idx = i
			res.ip = ip
			res.counter = counter
			res.hasCounter = hasCounter
			bestRank = rank
		}
	}
	return res
}

func (p *NetworkProbe) recordPrevCounters(counters []NetworkIOCounter) {
	clear(p.currCounters)
	p.currCounters = slices.Grow(p.currCounters[:0], len(counters))
	for i := range counters {
		c := &counters[i]
		name := p.internCounterName(c.Name)
		p.currCounters = append(p.currCounters, netIOState{
			name:      name,
			bytesSent: c.BytesSent,
			bytesRecv: c.BytesRecv,
		})
	}
	p.prevCounters, p.currCounters = p.currCounters, p.prevCounters
}

func (p *NetworkProbe) internCounterName(name string) string {
	if name == p.cachedName && p.cachedName != "" {
		return p.cachedName
	}
	for i := range p.prevCounters {
		if p.prevCounters[i].name == name {
			return p.prevCounters[i].name
		}
	}
	return strings.Clone(name)
}

func findNetIOState(states []netIOState, name string) (netIOState, bool) {
	for i := range states {
		if states[i].name == name {
			return states[i], true
		}
	}
	for i := range states {
		if strings.EqualFold(states[i].name, name) {
			return states[i], true
		}
	}
	return netIOState{}, false
}

type candidateRank struct {
	routable        bool
	physical        bool
	ipTier          int
	activeDelta     bool
	isCurrent       bool
	lifetimeTraffic bool
}

func (r candidateRank) betterThan(other candidateRank) bool {
	if r.routable != other.routable {
		return r.routable
	}
	if r.physical != other.physical {
		return r.physical
	}
	if r.ipTier != other.ipTier {
		return r.ipTier > other.ipTier
	}
	if r.activeDelta != other.activeDelta {
		return r.activeDelta
	}
	if r.isCurrent != other.isCurrent {
		return r.isCurrent
	}
	if r.lifetimeTraffic != other.lifetimeTraffic {
		return r.lifetimeTraffic
	}
	return false
}

func findNetworkCounter(counters []NetworkIOCounter, name string) (NetworkIOCounter, bool) {
	for i := range counters {
		if counters[i].Name == name {
			return counters[i], true
		}
	}
	for i := range counters {
		if strings.EqualFold(counters[i].Name, name) {
			return counters[i], true
		}
	}
	return NetworkIOCounter{}, false
}

func selectInterfaceIP(addrs []string) (netip.Addr, int) {
	var best netip.Addr
	bestTier := ipTierNone

	for _, raw := range addrs {
		ip, ok := parseCandidateAddr(raw)
		if !ok {
			continue
		}
		var tier int
		switch {
		case ip.IsLinkLocalUnicast():
			tier = ipTierLinkLocal
		case ip.Is4():
			tier = ipTierIPv4Global
		default:
			tier = ipTierIPv6Global
		}
		if tier > bestTier {
			best = ip
			bestTier = tier
			if bestTier == ipTierIPv4Global {
				break
			}
		}
	}
	return best, bestTier
}

func parseCandidateAddr(raw string) (netip.Addr, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return netip.Addr{}, false
	}
	if before, _, ok := strings.Cut(s, "/"); ok {
		s = before
	}
	if before, _, ok := strings.Cut(s, "%"); ok {
		s = before
	}
	ip, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, false
	}
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() {
		return netip.Addr{}, false
	}
	return ip, true
}

func isLoopbackInterfaceName(name string) bool {
	return strings.EqualFold(name, "lo") ||
		strings.EqualFold(name, "lo0") ||
		hasFoldPrefix(name, "loopback")
}

var virtualInterfacePrefixes = [...]string{
	"veth",
	"docker",
	"br-",
	"virbr",
	"bridge",
	"vmnet",
	"vboxnet",
	"vethernet",
	"vmware",
	"virtualbox",
	"utun",
	"tun",
	"tap",
	"wg",
	"wireguard",
	"wintun",
	"tailscale",
	"zerotier",
	"zt",
	"ppp",
	"awdl",
	"llw",
	"anpi",
	"gif",
	"stf",
	"xhc",
	"pktap",
	"ipsec",
	"vxlan",
	"flannel",
	"cni",
	"cali",
	"teredo",
	"isatap",
	"6to4",
	"local area connection*",
	"bluetooth",
	"npcap",
}

func isVirtualInterfaceName(name string) bool {
	if strings.EqualFold(name, "ap1") {
		return true
	}
	for _, prefix := range virtualInterfacePrefixes {
		if hasFoldPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// hasFoldPrefix reports whether s begins with ASCII prefix case-insensitively
// without allocating a lowercased copy of s.
func hasFoldPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}
