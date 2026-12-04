package collector

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"

	gopsutilnet "github.com/shirou/gopsutil/v4/net"
)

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

type defaultNetworkProvider struct{}

func (defaultNetworkProvider) Interfaces(ctx context.Context) ([]NetworkInterface, error) {
	stats, err := gopsutilnet.InterfacesWithContext(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]NetworkInterface, 0, len(stats))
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
		addrs := make([]string, len(st.Addrs))
		for j, a := range st.Addrs {
			addrs[j] = a.Addr
		}
		out = append(out, NetworkInterface{
			Name:  st.Name,
			Addrs: addrs,
			Flags: flags,
			Index: st.Index,
		})
	}
	return out, nil
}

func (defaultNetworkProvider) IOCounters(ctx context.Context) ([]NetworkIOCounter, error) {
	stats, err := gopsutilnet.IOCountersWithContext(ctx, true)
	if err != nil {
		return nil, err
	}
	out := make([]NetworkIOCounter, len(stats))
	for i := range stats {
		out[i] = NetworkIOCounter{
			Name:      stats[i].Name,
			BytesSent: stats[i].BytesSent,
			BytesRecv: stats[i].BytesRecv,
		}
	}
	return out, nil
}

const (
	ipTierNone       = 0
	ipTierLinkLocal  = 1
	ipTierIPv6Global = 2
	ipTierIPv4Global = 3
)

// NetworkProbe selects the active primary non-loopback network adapter and
// computes upload/download byte-per-second throughput deltas over monotonic
// elapsed intervals.
//
// NetworkProbe maintains mutable previous-tick counters and is intended for
// serialized use by a single [Sampler]. Do not copy a NetworkProbe after first
// use.
type NetworkProbe struct {
	noCopy     noCopy
	provider   NetworkProvider
	lastTime   time.Time
	cachedName string
	prevSent   uint64
	prevRecv   uint64
	hasPrev    bool
}

// NewNetworkProbe returns a [NetworkProbe] backed by provider, or the default
// pure-Go gopsutil/v4 implementation when provider is nil.
func NewNetworkProbe(provider NetworkProvider) *NetworkProbe {
	if provider == nil {
		provider = defaultNetworkProvider{}
	}
	return &NetworkProbe{provider: provider}
}

// Collect samples network interface status and throughput at the current
// monotonic time.
func (p *NetworkProbe) Collect(ctx context.Context, dst *NetworkMetrics) error {
	return p.CollectAt(ctx, time.Now(), dst)
}

// CollectAt samples network interface status and computes throughput rates
// using now for deterministic monotonic elapsed-time calculation.
func (p *NetworkProbe) CollectAt(ctx context.Context, now time.Time, dst *NetworkMetrics) error {
	if dst == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	provider := p.provider
	if provider == nil {
		provider = defaultNetworkProvider{}
	}

	ifaces, ifErr := provider.Interfaces(ctx)
	if ifErr != nil {
		*dst = NetworkMetrics{}
		return fmt.Errorf("network interfaces: %w", ifErr)
	}

	counters, ioErr := provider.IOCounters(ctx)
	if ioErr != nil {
		ioErr = fmt.Errorf("network io counters: %w", ioErr)
	}

	bestIdx := -1
	var bestIP netip.Addr
	var bestRank candidateRank
	var bestCounter NetworkIOCounter
	var bestHasCounter bool

	for i := range ifaces {
		iface := &ifaces[i]
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		if iface.Flags&net.FlagLoopback != 0 || isLoopbackInterfaceName(iface.Name) {
			continue
		}

		ip, tier := selectInterfaceIP(iface.Addrs)
		virtual := isVirtualInterfaceName(iface.Name)
		counter, hasCounter := findNetworkCounter(counters, iface.Name)
		hasTraffic := hasCounter && (counter.BytesSent > 0 || counter.BytesRecv > 0)

		if virtual {
			// Filter out unrouted/link-local-only virtual adapters (e.g. awdl0,
			// utun*, veth*, Wi-Fi Direct) and idle virtual bridges with zero
			// transferred bytes when counter data is available.
			if tier < ipTierIPv6Global {
				continue
			}
			if ioErr == nil && !hasTraffic {
				continue
			}
		} else {
			// Physical NICs without a non-link-local IP are only kept when they
			// have both a link-local address and non-zero traffic.
			if tier == ipTierNone {
				continue
			}
			if tier == ipTierLinkLocal && !hasTraffic {
				continue
			}
		}

		rank := candidateRank{
			routable:  tier >= ipTierIPv6Global,
			physical:  !virtual,
			ipTier:    tier,
			traffic:   hasTraffic,
			isCurrent: p.cachedName != "" && iface.Name == p.cachedName,
		}
		if bestIdx == -1 || rank.betterThan(bestRank) {
			bestIdx = i
			bestIP = ip
			bestRank = rank
			bestCounter = counter
			bestHasCounter = hasCounter
		}
	}

	if bestIdx == -1 {
		p.hasPrev = false
		*dst = NetworkMetrics{}
		return ioErr
	}

	selectedName := ifaces[bestIdx].Name
	ifaceSwitched := selectedName != p.cachedName
	if ifaceSwitched {
		// Clone once on change so cachedName never pins a larger netstat output
		// buffer and subsequent steady-state ticks reuse the immutable header.
		p.cachedName = strings.Clone(selectedName)
	}

	out := NetworkMetrics{
		LocalIP:       bestIP,
		InterfaceName: p.cachedName,
	}

	if ioErr != nil || !bestHasCounter {
		if ifaceSwitched {
			p.hasPrev = false
		}
		*dst = out
		return ioErr
	}

	out.TotalSentBytes = bestCounter.BytesSent
	out.TotalRecvBytes = bestCounter.BytesRecv

	if !p.hasPrev || ifaceSwitched {
		p.prevSent = bestCounter.BytesSent
		p.prevRecv = bestCounter.BytesRecv
		p.lastTime = now
		p.hasPrev = true
		*dst = out
		return nil
	}

	dt := now.Sub(p.lastTime).Seconds()
	if dt > 0 {
		if bestCounter.BytesSent >= p.prevSent {
			out.UploadBytesPerSec = ClampRate(float64(bestCounter.BytesSent-p.prevSent) / dt)
		}
		if bestCounter.BytesRecv >= p.prevRecv {
			out.DownloadBytesPerSec = ClampRate(float64(bestCounter.BytesRecv-p.prevRecv) / dt)
		}
		p.prevSent = bestCounter.BytesSent
		p.prevRecv = bestCounter.BytesRecv
		p.lastTime = now
	} else if bestCounter.BytesSent < p.prevSent || bestCounter.BytesRecv < p.prevRecv {
		// Re-anchor counters immediately if a wraparound/reset is observed on a
		// zero/negative dt sample.
		p.prevSent = bestCounter.BytesSent
		p.prevRecv = bestCounter.BytesRecv
		p.lastTime = now
	}

	*dst = out
	return nil
}

type candidateRank struct {
	routable  bool
	physical  bool
	ipTier    int
	traffic   bool
	isCurrent bool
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
	if r.traffic != other.traffic {
		return r.traffic
	}
	if r.isCurrent != other.isCurrent {
		return r.isCurrent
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
	"awdl",
	"llw",
	"anpi",
	"gif",
	"stf",
	"xhc",
	"pktap",
	"ipsec",
	"tunl",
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
