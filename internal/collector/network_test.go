package collector_test

import (
	"context"
	"errors"
	"math"
	"net"
	"net/netip"
	"testing"
	"time"
	"unsafe"

	"murmur/internal/collector"
)

type stubNetworkProvider struct {
	ifaces   []collector.NetworkInterface
	counters []collector.NetworkIOCounter
	ifErr    error
	ioErr    error
	ifCalls  int
}

func (s *stubNetworkProvider) Interfaces(ctx context.Context) ([]collector.NetworkInterface, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.ifCalls++
	if s.ifErr != nil {
		return nil, s.ifErr
	}
	return s.ifaces, nil
}

func (s *stubNetworkProvider) IOCounters(ctx context.Context) ([]collector.NetworkIOCounter, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.ioErr != nil {
		return nil, s.ioErr
	}
	return s.counters, nil
}

func TestNetworkProbe_FilteringAndSelection(t *testing.T) {
	t.Parallel()

	t0 := time.Now()

	tests := []struct {
		name      string
		ifaces    []collector.NetworkInterface
		counters  []collector.NetworkIOCounter
		wantIface string
		wantIP    netip.Addr
	}{
		{
			name: "filters loopback by name and flag plus down and unrouted virtual NICs",
			ifaces: []collector.NetworkInterface{
				{Name: "lo", Flags: net.FlagUp | net.FlagLoopback, Addrs: []string{"127.0.0.1/8"}},
				{Name: "lo0", Flags: net.FlagUp, Addrs: []string{"127.0.0.1/8", "::1/128"}},
				{Name: "Loopback Pseudo-Interface 1", Flags: net.FlagUp, Addrs: []string{"127.0.0.1/8"}},
				{Name: "eth0", Flags: 0, Addrs: []string{"192.168.1.50/24"}}, // down
				{Name: "awdl0", Flags: net.FlagUp, Addrs: []string{"fe80::1%awdl0/64"}},
				{Name: "utun0", Flags: net.FlagUp | net.FlagPointToPoint, Addrs: []string{"fe80::2%utun0/64"}},
				{Name: "docker0", Flags: net.FlagUp, Addrs: []string{"172.17.0.1/16"}}, // 0 bytes virtual bridge
				{Name: "en0", Flags: net.FlagUp | net.FlagBroadcast, Addrs: []string{"fe80::abcd%en0/64", "192.168.1.42/24"}},
			},
			counters: []collector.NetworkIOCounter{
				{Name: "lo0", BytesSent: 999999, BytesRecv: 999999},
				{Name: "docker0", BytesSent: 0, BytesRecv: 0},
				{Name: "en0", BytesSent: 1024, BytesRecv: 4096},
			},
			wantIface: "en0",
			wantIP:    netip.MustParseAddr("192.168.1.42"),
		},
		{
			name: "prefers physical NIC over active WSL vEthernet virtual switch",
			ifaces: []collector.NetworkInterface{
				{Name: "vEthernet (WSL)", Flags: net.FlagUp, Addrs: []string{"172.24.80.1/20"}},
				{Name: "Local Area Connection* 1", Flags: net.FlagUp, Addrs: []string{"169.254.12.34/16"}},
				{Name: "Ethernet", Flags: net.FlagUp, Addrs: []string{"169.254.99.1/16"}}, // unplugged APIPA
				{Name: "Wi-Fi", Flags: net.FlagUp | net.FlagBroadcast, Addrs: []string{"10.0.0.25/24"}},
			},
			counters: []collector.NetworkIOCounter{
				{Name: "vEthernet (WSL)", BytesSent: 50000, BytesRecv: 50000},
				{Name: "Ethernet", BytesSent: 0, BytesRecv: 0},
				{Name: "Wi-Fi", BytesSent: 12000, BytesRecv: 84000},
			},
			wantIface: "Wi-Fi",
			wantIP:    netip.MustParseAddr("10.0.0.25"),
		},
		{
			name: "falls back to global IPv6 when no IPv4 address exists",
			ifaces: []collector.NetworkInterface{
				{Name: "lo0", Flags: net.FlagUp | net.FlagLoopback, Addrs: []string{"::1/128"}},
				{Name: "eth0", Flags: net.FlagUp, Addrs: []string{"fe80::1%eth0/64", "2001:db8:85a3::8a2e:370:7334/64"}},
			},
			counters: []collector.NetworkIOCounter{
				{Name: "eth0", BytesSent: 512, BytesRecv: 1024},
			},
			wantIface: "eth0",
			wantIP:    netip.MustParseAddr("2001:db8:85a3::8a2e:370:7334"),
		},
		{
			name: "returns zero metrics without error when all non-loopback NICs are down or disconnected",
			ifaces: []collector.NetworkInterface{
				{Name: "lo0", Flags: net.FlagUp | net.FlagLoopback, Addrs: []string{"127.0.0.1/8"}},
				{Name: "en0", Flags: 0, Addrs: []string{"192.168.1.10/24"}},
				{Name: "en1", Flags: net.FlagUp, Addrs: nil},
				{Name: "awdl0", Flags: net.FlagUp, Addrs: []string{"fe80::1%awdl0/64"}},
			},
			counters: []collector.NetworkIOCounter{
				{Name: "lo0", BytesSent: 1000, BytesRecv: 1000},
				{Name: "en1", BytesSent: 0, BytesRecv: 0},
			},
			wantIface: "",
			wantIP:    netip.Addr{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			probe := collector.NewNetworkProbe(&stubNetworkProvider{
				ifaces:   tc.ifaces,
				counters: tc.counters,
			})
			var dst collector.NetworkMetrics
			if err := probe.CollectAt(t.Context(), t0, &dst); err != nil {
				t.Fatalf("CollectAt() unexpected error = %v", err)
			}
			if dst.InterfaceName != tc.wantIface {
				t.Fatalf("InterfaceName = %q, want %q", dst.InterfaceName, tc.wantIface)
			}
			if dst.LocalIP != tc.wantIP {
				t.Fatalf("LocalIP = %v, want %v", dst.LocalIP, tc.wantIP)
			}
			if dst.UploadBytesPerSec != 0 || dst.DownloadBytesPerSec != 0 {
				t.Fatalf("first tick rates = (%v, %v), want (0, 0)", dst.UploadBytesPerSec, dst.DownloadBytesPerSec)
			}
		})
	}
}

func TestNetworkProbe_DeltaRatesWraparoundJitterAndSwitch(t *testing.T) {
	t.Parallel()

	provider := &stubNetworkProvider{
		ifaces: []collector.NetworkInterface{
			{Name: "eth0", Flags: net.FlagUp, Addrs: []string{"192.168.1.10/24"}},
			{Name: "wlan0", Flags: net.FlagUp, Addrs: []string{"192.168.1.20/24"}},
		},
		counters: []collector.NetworkIOCounter{
			{Name: "eth0", BytesSent: 10_000, BytesRecv: 50_000},
			{Name: "wlan0", BytesSent: 900_000, BytesRecv: 1_800_000},
		},
	}
	probe := collector.NewNetworkProbe(provider)
	ctx := t.Context()
	base := time.Now()

	type step struct {
		name         string
		at           time.Time
		ifaces       []collector.NetworkInterface
		counters     []collector.NetworkIOCounter
		wantIface    string
		wantIP       netip.Addr
		wantUpRate   float64
		wantDownRate float64
	}

	steps := []step{
		{
			name:         "initial sample anchors baseline with zero rates",
			at:           base,
			ifaces:       provider.ifaces,
			counters:     provider.counters,
			wantIface:    "eth0",
			wantIP:       netip.MustParseAddr("192.168.1.10"),
			wantUpRate:   0,
			wantDownRate: 0,
		},
		{
			name:   "exact 1s tick computes byte deltas per second",
			at:     base.Add(time.Second),
			ifaces: provider.ifaces,
			counters: []collector.NetworkIOCounter{
				{Name: "eth0", BytesSent: 12_500, BytesRecv: 60_000},
				{Name: "wlan0", BytesSent: 900_000, BytesRecv: 1_800_000},
			},
			wantIface:    "eth0",
			wantIP:       netip.MustParseAddr("192.168.1.10"),
			wantUpRate:   2_500,
			wantDownRate: 10_000,
		},
		{
			name:   "dt jitter 1250ms divides by exact monotonic elapsed seconds",
			at:     base.Add(2250 * time.Millisecond), // dt = 1.25s
			ifaces: provider.ifaces,
			counters: []collector.NetworkIOCounter{
				{Name: "eth0", BytesSent: 15_000, BytesRecv: 85_000}, // +2500 / 1.25s = 2000, +25000 / 1.25s = 20000
				{Name: "wlan0", BytesSent: 900_100, BytesRecv: 1_800_100},
			},
			wantIface:    "eth0",
			wantIP:       netip.MustParseAddr("192.168.1.10"),
			wantUpRate:   2_000,
			wantDownRate: 20_000,
		},
		{
			name:   "counter wraparound when current < prev clamps rate to zero and re-anchors",
			at:     base.Add(3250 * time.Millisecond), // dt = 1.0s
			ifaces: provider.ifaces,
			counters: []collector.NetworkIOCounter{
				{Name: "eth0", BytesSent: 400, BytesRecv: 900}, // reset < prev
				{Name: "wlan0", BytesSent: 900_100, BytesRecv: 1_800_100},
			},
			wantIface:    "eth0",
			wantIP:       netip.MustParseAddr("192.168.1.10"),
			wantUpRate:   0,
			wantDownRate: 0,
		},
		{
			name:   "post-wraparound tick resumes accurate delta calculation",
			at:     base.Add(4250 * time.Millisecond), // dt = 1.0s
			ifaces: provider.ifaces,
			counters: []collector.NetworkIOCounter{
				{Name: "eth0", BytesSent: 1_400, BytesRecv: 3_900},
				{Name: "wlan0", BytesSent: 900_100, BytesRecv: 1_800_100},
			},
			wantIface:    "eth0",
			wantIP:       netip.MustParseAddr("192.168.1.10"),
			wantUpRate:   1_000,
			wantDownRate: 3_000,
		},
		{
			name: "primary interface failover resets rate on switch tick without cross-NIC spike",
			at:   base.Add(5250 * time.Millisecond),
			ifaces: []collector.NetworkInterface{
				{Name: "eth0", Flags: 0, Addrs: []string{"192.168.1.10/24"}}, // unplugged
				{Name: "wlan0", Flags: net.FlagUp, Addrs: []string{"192.168.1.20/24"}},
			},
			counters: []collector.NetworkIOCounter{
				{Name: "eth0", BytesSent: 1_400, BytesRecv: 3_900},
				{Name: "wlan0", BytesSent: 900_500, BytesRecv: 1_805_000},
			},
			wantIface:    "wlan0",
			wantIP:       netip.MustParseAddr("192.168.1.20"),
			wantUpRate:   0,
			wantDownRate: 0,
		},
		{
			name: "subsequent tick on new primary interface reports its delta rate",
			at:   base.Add(5750 * time.Millisecond), // dt = 0.5s
			ifaces: []collector.NetworkInterface{
				{Name: "eth0", Flags: 0, Addrs: []string{"192.168.1.10/24"}},
				{Name: "wlan0", Flags: net.FlagUp, Addrs: []string{"192.168.1.20/24"}},
			},
			counters: []collector.NetworkIOCounter{
				{Name: "wlan0", BytesSent: 902_500, BytesRecv: 1_815_000}, // +2000 / 0.5s = 4000, +10000 / 0.5s = 20000
			},
			wantIface:    "wlan0",
			wantIP:       netip.MustParseAddr("192.168.1.20"),
			wantUpRate:   4_000,
			wantDownRate: 20_000,
		},
	}

	var dst collector.NetworkMetrics
	for _, st := range steps {
		provider.ifaces = st.ifaces
		provider.counters = st.counters
		if err := probe.CollectAt(ctx, st.at, &dst); err != nil {
			t.Fatalf("%s: CollectAt() unexpected error = %v", st.name, err)
		}
		if dst.InterfaceName != st.wantIface {
			t.Fatalf("%s: InterfaceName = %q, want %q", st.name, dst.InterfaceName, st.wantIface)
		}
		if dst.LocalIP != st.wantIP {
			t.Fatalf("%s: LocalIP = %v, want %v", st.name, dst.LocalIP, st.wantIP)
		}
		if math.Abs(dst.UploadBytesPerSec-st.wantUpRate) > 1e-6 {
			t.Fatalf("%s: UploadBytesPerSec = %v, want %v", st.name, dst.UploadBytesPerSec, st.wantUpRate)
		}
		if math.Abs(dst.DownloadBytesPerSec-st.wantDownRate) > 1e-6 {
			t.Fatalf("%s: DownloadBytesPerSec = %v, want %v", st.name, dst.DownloadBytesPerSec, st.wantDownRate)
		}
	}
}

func TestNetworkProbe_NonPositiveDeltaAndWrapReanchoring(t *testing.T) {
	t.Parallel()

	provider := &stubNetworkProvider{
		ifaces: []collector.NetworkInterface{
			{Name: "en0", Flags: net.FlagUp, Addrs: []string{"192.168.1.42/24"}, Index: 4},
		},
		counters: []collector.NetworkIOCounter{
			{Name: "en0", BytesSent: 10_000, BytesRecv: 20_000},
		},
	}
	probe := collector.NewNetworkProbe(provider)
	ctx := t.Context()
	base := time.Now()
	var dst collector.NetworkMetrics

	// Tick 1: anchor baseline at (10_000, 20_000).
	if err := probe.CollectAt(ctx, base, &dst); err != nil {
		t.Fatalf("tick 1 error = %v", err)
	}

	// Tick 2: dt == 0 without wrap -> emits 0 rates and keeps Tick 1 baseline intact.
	provider.counters[0] = collector.NetworkIOCounter{Name: "en0", BytesSent: 11_000, BytesRecv: 22_000}
	if err := probe.CollectAt(ctx, base, &dst); err != nil {
		t.Fatalf("dt==0 monotonic tick error = %v", err)
	}
	if dst.UploadBytesPerSec != 0 || dst.DownloadBytesPerSec != 0 {
		t.Fatalf("dt==0 monotonic rates = (%v, %v), want (0, 0)", dst.UploadBytesPerSec, dst.DownloadBytesPerSec)
	}

	// Tick 3: base + 1s computes full delta against Tick 1 baseline (10_000, 20_000).
	provider.counters[0] = collector.NetworkIOCounter{Name: "en0", BytesSent: 14_000, BytesRecv: 28_000}
	if err := probe.CollectAt(ctx, base.Add(time.Second), &dst); err != nil {
		t.Fatalf("tick 3 error = %v", err)
	}
	if math.Abs(dst.UploadBytesPerSec-4_000) > 1e-6 || math.Abs(dst.DownloadBytesPerSec-8_000) > 1e-6 {
		t.Fatalf("tick 3 rates = (%v, %v), want (4000, 8000)", dst.UploadBytesPerSec, dst.DownloadBytesPerSec)
	}

	// Tick 4: dt == 0 with counter wrap -> emits 0 rates and re-anchors baseline to (200, 500).
	provider.counters[0] = collector.NetworkIOCounter{Name: "en0", BytesSent: 200, BytesRecv: 500}
	if err := probe.CollectAt(ctx, base.Add(time.Second), &dst); err != nil {
		t.Fatalf("dt==0 wrap tick error = %v", err)
	}
	if dst.UploadBytesPerSec != 0 || dst.DownloadBytesPerSec != 0 {
		t.Fatalf("dt==0 wrap rates = (%v, %v), want (0, 0)", dst.UploadBytesPerSec, dst.DownloadBytesPerSec)
	}

	// Tick 5: base + 2s computes exact delta from re-anchored (200, 500).
	provider.counters[0] = collector.NetworkIOCounter{Name: "en0", BytesSent: 1_700, BytesRecv: 3_500}
	if err := probe.CollectAt(ctx, base.Add(2*time.Second), &dst); err != nil {
		t.Fatalf("tick 5 error = %v", err)
	}
	if math.Abs(dst.UploadBytesPerSec-1_500) > 1e-6 || math.Abs(dst.DownloadBytesPerSec-3_000) > 1e-6 {
		t.Fatalf("tick 5 rates = (%v, %v), want (1500, 3000)", dst.UploadBytesPerSec, dst.DownloadBytesPerSec)
	}
}

func TestNetworkProbe_CachesInterfaceNameAcrossTicks(t *testing.T) {
	t.Parallel()

	nameTick1 := string([]byte{'e', 'n', '0'})
	nameTick2 := string([]byte{'e', 'n', '0'})
	if unsafe.StringData(nameTick1) == unsafe.StringData(nameTick2) {
		t.Fatal("test setup failed: distinct backing buffers aliased")
	}

	provider := &stubNetworkProvider{
		ifaces: []collector.NetworkInterface{
			{Name: nameTick1, Flags: net.FlagUp, Addrs: []string{"10.0.0.8/24"}, Index: 2},
		},
		counters: []collector.NetworkIOCounter{
			{Name: "en0", BytesSent: 100, BytesRecv: 200},
		},
	}
	// Use TTL=1 so provider.Interfaces is queried on every tick with distinct string backing.
	probe := collector.NewNetworkProbeWithTopologyTTL(provider, 1)
	base := time.Now()

	var first, second collector.NetworkMetrics
	if err := probe.CollectAt(t.Context(), base, &first); err != nil {
		t.Fatalf("first CollectAt() error = %v", err)
	}

	provider.ifaces[0].Name = nameTick2
	provider.counters[0].BytesSent = 300
	if err := probe.CollectAt(t.Context(), base.Add(time.Second), &second); err != nil {
		t.Fatalf("second CollectAt() error = %v", err)
	}

	if provider.ifCalls != 2 {
		t.Fatalf("Interfaces() calls = %d, want 2", provider.ifCalls)
	}
	if unsafe.StringData(first.InterfaceName) != unsafe.StringData(second.InterfaceName) {
		t.Fatal("InterfaceName string backing pointer changed across unchanged interface ticks")
	}
}

func TestNetworkProbe_TopologyCacheActiveDeltaAndIndexReset(t *testing.T) {
	t.Parallel()

	t.Run("caches topology across DefaultTopologyRefreshTicks and refreshes on counter miss", func(t *testing.T) {
		t.Parallel()
		provider := &stubNetworkProvider{
			ifaces: []collector.NetworkInterface{
				{Name: "en0", Flags: net.FlagUp, Addrs: []string{"192.168.1.42/24"}, Index: 4},
			},
			counters: []collector.NetworkIOCounter{
				{Name: "en0", BytesSent: 1000, BytesRecv: 2000},
			},
		}
		probe := collector.NewNetworkProbe(provider)
		ctx := t.Context()
		now := time.Now()
		var dst collector.NetworkMetrics

		for i := range collector.DefaultTopologyRefreshTicks {
			provider.counters[0].BytesSent += 100
			if err := probe.CollectAt(ctx, now.Add(time.Duration(i)*time.Second), &dst); err != nil {
				t.Fatalf("tick %d error = %v", i+1, err)
			}
		}
		if provider.ifCalls != 1 {
			t.Fatalf("Interfaces() calls across %d ticks = %d, want 1",
				collector.DefaultTopologyRefreshTicks, provider.ifCalls)
		}

		// Tick 11 triggers scheduled TTL refresh.
		provider.counters[0].BytesSent += 100
		if err := probe.CollectAt(ctx, now.Add(10*time.Second), &dst); err != nil {
			t.Fatalf("tick 11 error = %v", err)
		}
		if provider.ifCalls != 2 {
			t.Fatalf("Interfaces() calls at tick 11 = %d, want 2", provider.ifCalls)
		}

		// Mid-TTL counter miss triggers immediate topology refresh and failover.
		provider.ifaces = []collector.NetworkInterface{
			{Name: "en5", Flags: net.FlagUp, Addrs: []string{"192.168.1.88/24"}, Index: 9},
		}
		provider.counters = []collector.NetworkIOCounter{
			{Name: "en5", BytesSent: 5000, BytesRecv: 9000},
		}
		if err := probe.CollectAt(ctx, now.Add(11*time.Second), &dst); err != nil {
			t.Fatalf("counter-miss tick error = %v", err)
		}
		if provider.ifCalls != 3 {
			t.Fatalf("Interfaces() calls after counter miss = %d, want 3", provider.ifCalls)
		}
		if dst.InterfaceName != "en5" || dst.UploadBytesPerSec != 0 {
			t.Fatalf("after counter-miss failover dst = %+v, want en5 with 0 initial rate", dst)
		}
	})

	t.Run("prefers adapter carrying recent delta traffic over idle NIC with lifetime bytes", func(t *testing.T) {
		t.Parallel()
		provider := &stubNetworkProvider{
			ifaces: []collector.NetworkInterface{
				{Name: "Ethernet", Flags: net.FlagUp, Addrs: []string{"192.168.1.10/24"}, Index: 1},
				{Name: "Wi-Fi", Flags: net.FlagUp, Addrs: []string{"192.168.1.20/24"}, Index: 2},
				{Name: "Tailscale", Flags: net.FlagUp, Addrs: []string{"100.64.0.5/32"}, Index: 3},
			},
			counters: []collector.NetworkIOCounter{
				{Name: "Ethernet", BytesSent: 50_000_000, BytesRecv: 100_000_000},
				{Name: "Wi-Fi", BytesSent: 1_000, BytesRecv: 2_000},
				{Name: "Tailscale", BytesSent: 80_000_000, BytesRecv: 80_000_000},
			},
		}
		probe := collector.NewNetworkProbe(provider)
		ctx := t.Context()
		base := time.Now()
		var dst collector.NetworkMetrics

		// Tick 1: no delta yet -> first physical NIC (Ethernet) wins; VPN (Tailscale) deprioritized.
		if err := probe.CollectAt(ctx, base, &dst); err != nil {
			t.Fatalf("tick 1 error = %v", err)
		}
		if dst.InterfaceName != "Ethernet" {
			t.Fatalf("tick 1 InterfaceName = %q, want Ethernet", dst.InterfaceName)
		}

		// Tick 2: Ethernet stays idle (0 delta) while Wi-Fi actively transfers data -> switches to Wi-Fi!
		provider.counters = []collector.NetworkIOCounter{
			{Name: "Ethernet", BytesSent: 50_000_000, BytesRecv: 100_000_000},
			{Name: "Wi-Fi", BytesSent: 3_000, BytesRecv: 12_000},
			{Name: "Tailscale", BytesSent: 80_005_000, BytesRecv: 80_005_000},
		}
		if err := probe.CollectAt(ctx, base.Add(time.Second), &dst); err != nil {
			t.Fatalf("tick 2 error = %v", err)
		}
		if dst.InterfaceName != "Wi-Fi" {
			t.Fatalf("tick 2 InterfaceName = %q, want Wi-Fi", dst.InterfaceName)
		}
		if dst.UploadBytesPerSec != 0 || dst.DownloadBytesPerSec != 0 {
			t.Fatalf("switch tick rates = (%v, %v), want (0, 0)", dst.UploadBytesPerSec, dst.DownloadBytesPerSec)
		}

		// Tick 3: Wi-Fi continues transferring -> computes exact Wi-Fi delta.
		provider.counters = []collector.NetworkIOCounter{
			{Name: "Ethernet", BytesSent: 50_000_000, BytesRecv: 100_000_000},
			{Name: "Wi-Fi", BytesSent: 5_000, BytesRecv: 22_000},
			{Name: "Tailscale", BytesSent: 80_005_000, BytesRecv: 80_005_000},
		}
		if err := probe.CollectAt(ctx, base.Add(2*time.Second), &dst); err != nil {
			t.Fatalf("tick 3 error = %v", err)
		}
		if dst.UploadBytesPerSec != 2_000 || dst.DownloadBytesPerSec != 10_000 {
			t.Fatalf("tick 3 Wi-Fi rates = (%v, %v), want (2000, 10000)",
				dst.UploadBytesPerSec, dst.DownloadBytesPerSec)
		}
	})

	t.Run("resets rate baseline when selected interface Index changes with same Name", func(t *testing.T) {
		t.Parallel()
		provider := &stubNetworkProvider{
			ifaces: []collector.NetworkInterface{
				{Name: "eth0", Flags: net.FlagUp, Addrs: []string{"10.0.0.5/24"}, Index: 2},
			},
			counters: []collector.NetworkIOCounter{
				{Name: "eth0", BytesSent: 1_000, BytesRecv: 2_000},
			},
		}
		probe := collector.NewNetworkProbeWithTopologyTTL(provider, 1)
		ctx := t.Context()
		base := time.Now()
		var dst collector.NetworkMetrics

		if err := probe.CollectAt(ctx, base, &dst); err != nil {
			t.Fatalf("tick 1 error = %v", err)
		}

		// Recreate eth0 with new OS interface Index=7 and higher lifetime counter.
		provider.ifaces[0].Index = 7
		provider.counters[0] = collector.NetworkIOCounter{Name: "eth0", BytesSent: 500_000, BytesRecv: 900_000}
		if err := probe.CollectAt(ctx, base.Add(time.Second), &dst); err != nil {
			t.Fatalf("tick 2 error = %v", err)
		}
		if dst.UploadBytesPerSec != 0 || dst.DownloadBytesPerSec != 0 {
			t.Fatalf("index-change rates = (%v, %v), want (0, 0)", dst.UploadBytesPerSec, dst.DownloadBytesPerSec)
		}

		provider.counters[0] = collector.NetworkIOCounter{Name: "eth0", BytesSent: 503_000, BytesRecv: 907_000}
		if err := probe.CollectAt(ctx, base.Add(2*time.Second), &dst); err != nil {
			t.Fatalf("tick 3 error = %v", err)
		}
		if dst.UploadBytesPerSec != 3_000 || dst.DownloadBytesPerSec != 7_000 {
			t.Fatalf("post-index-change rates = (%v, %v), want (3000, 7000)",
				dst.UploadBytesPerSec, dst.DownloadBytesPerSec)
		}
	})

	t.Run("refreshes topology immediately on mid-TTL sudden zero and IO error", func(t *testing.T) {
		t.Parallel()
		errIO := errors.New("temporary io counter error")
		errIfaces := errors.New("interfaces also failed")

		provider := &stubNetworkProvider{
			ifaces: []collector.NetworkInterface{
				{Name: "eth0", Flags: net.FlagUp, Addrs: []string{"10.0.0.5/24"}, Index: 2},
			},
			counters: []collector.NetworkIOCounter{
				{Name: "eth0", BytesSent: 10_000, BytesRecv: 20_000},
			},
		}
		probe := collector.NewNetworkProbe(provider)
		ctx := t.Context()
		base := time.Now()
		var dst collector.NetworkMetrics

		if err := probe.CollectAt(ctx, base, &dst); err != nil {
			t.Fatalf("tick 1 error = %v", err)
		}
		if provider.ifCalls != 1 {
			t.Fatalf("tick 1 ifCalls = %d, want 1", provider.ifCalls)
		}

		// Tick 2 (mid-TTL): eth0 counters drop to zero after interface recreate with new Index & IP.
		provider.ifaces = []collector.NetworkInterface{
			{Name: "eth0", Flags: net.FlagUp, Addrs: []string{"10.0.0.99/24"}, Index: 9},
		}
		provider.counters = []collector.NetworkIOCounter{
			{Name: "eth0", BytesSent: 0, BytesRecv: 0},
		}
		if err := probe.CollectAt(ctx, base.Add(time.Second), &dst); err != nil {
			t.Fatalf("sudden-zero tick error = %v", err)
		}
		if provider.ifCalls != 2 {
			t.Fatalf("sudden-zero ifCalls = %d, want 2", provider.ifCalls)
		}
		if dst.LocalIP != netip.MustParseAddr("10.0.0.99") {
			t.Fatalf("sudden-zero LocalIP = %v, want 10.0.0.99", dst.LocalIP)
		}

		// Tick 3 (mid-TTL): IOCounters error forces immediate topology refresh while preserving updated IP.
		provider.ifaces = []collector.NetworkInterface{
			{Name: "eth0", Flags: net.FlagUp, Addrs: []string{"10.0.0.100/24"}, Index: 9},
		}
		provider.ioErr = errIO
		if err := probe.CollectAt(ctx, base.Add(2*time.Second), &dst); !errors.Is(err, errIO) {
			t.Fatalf("ioErr tick error = %v, want errors.Is(_, %v)", err, errIO)
		}
		if provider.ifCalls != 3 {
			t.Fatalf("ioErr tick ifCalls = %d, want 3", provider.ifCalls)
		}
		if dst.LocalIP != netip.MustParseAddr("10.0.0.100") {
			t.Fatalf("ioErr tick LocalIP = %v, want 10.0.0.100", dst.LocalIP)
		}

		// Tick 4: recover cleanly so topologyCountdown > 0 again.
		provider.ioErr = nil
		provider.counters = []collector.NetworkIOCounter{
			{Name: "eth0", BytesSent: 500, BytesRecv: 1000},
		}
		if err := probe.CollectAt(ctx, base.Add(3*time.Second), &dst); err != nil {
			t.Fatalf("recovery tick error = %v", err)
		}
		if provider.ifCalls != 4 {
			t.Fatalf("recovery tick ifCalls = %d, want 4", provider.ifCalls)
		}

		// Tick 5 (mid-TTL): both IOCounters and immediate refresh fail -> joins both errors.
		provider.ioErr = errIO
		provider.ifErr = errIfaces
		err := probe.CollectAt(ctx, base.Add(4*time.Second), &dst)
		if !errors.Is(err, errIO) || !errors.Is(err, errIfaces) {
			t.Fatalf("dual-error tick error = %v, want both errIO and errIfaces", err)
		}
		if dst != (collector.NetworkMetrics{}) {
			t.Fatalf("dual-error dst = %+v, want zero", dst)
		}
	})
}

func TestNetworkProbe_PartialAndFullErrors(t *testing.T) {
	t.Parallel()

	errIfaces := errors.New("interfaces query failed")
	errIO := errors.New("netstat io failed")

	t.Run("IOCounters failure preserves active interface and LocalIP", func(t *testing.T) {
		t.Parallel()
		probe := collector.NewNetworkProbe(&stubNetworkProvider{
			ifaces: []collector.NetworkInterface{
				{Name: "en0", Flags: net.FlagUp, Addrs: []string{"192.168.0.15/24"}},
			},
			ioErr: errIO,
		})
		var dst collector.NetworkMetrics
		err := probe.Collect(t.Context(), &dst)
		if !errors.Is(err, errIO) {
			t.Fatalf("Collect() error = %v, want errors.Is(_, %v)", err, errIO)
		}
		if dst.InterfaceName != "en0" || dst.LocalIP != netip.MustParseAddr("192.168.0.15") {
			t.Fatalf("surviving NetworkMetrics = %+v, want en0 / 192.168.0.15", dst)
		}
	})

	t.Run("Interfaces failure clears destination and returns error", func(t *testing.T) {
		t.Parallel()
		probe := collector.NewNetworkProbe(&stubNetworkProvider{ifErr: errIfaces})
		dst := collector.NetworkMetrics{InterfaceName: "stale"}
		err := probe.Collect(t.Context(), &dst)
		if !errors.Is(err, errIfaces) {
			t.Fatalf("Collect() error = %v, want errors.Is(_, %v)", err, errIfaces)
		}
		if dst != (collector.NetworkMetrics{}) {
			t.Fatalf("NetworkMetrics on Interfaces error = %+v, want zero", dst)
		}
	})

	t.Run("canceled context and nil dst", func(t *testing.T) {
		t.Parallel()
		probe := collector.NewNetworkProbe(&stubNetworkProvider{})
		if err := probe.Collect(t.Context(), nil); err != nil {
			t.Fatalf("Collect(nil dst) error = %v, want nil", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		var dst collector.NetworkMetrics
		if err := probe.Collect(ctx, &dst); !errors.Is(err, context.Canceled) {
			t.Fatalf("Collect(canceled ctx) error = %v, want context.Canceled", err)
		}
	})
}

func TestNetworkProbe_SteadyStateZeroAllocs(t *testing.T) {
	provider := &stubNetworkProvider{
		ifaces: []collector.NetworkInterface{
			{Name: "lo0", Flags: net.FlagUp | net.FlagLoopback, Addrs: []string{"127.0.0.1/8"}},
			{Name: "en0", Flags: net.FlagUp | net.FlagBroadcast, Addrs: []string{"fe80::1%en0/64", "192.168.1.42/24"}},
		},
		counters: []collector.NetworkIOCounter{
			{Name: "lo0", BytesSent: 1000, BytesRecv: 1000},
			{Name: "en0", BytesSent: 10000, BytesRecv: 20000},
		},
	}
	probe := collector.NewNetworkProbe(provider)
	ctx := t.Context()
	now := time.Now()
	var dst collector.NetworkMetrics

	// Warm up tick 1 so cachedName and baseline counters are initialized.
	if err := probe.CollectAt(ctx, now, &dst); err != nil {
		t.Fatalf("warmup CollectAt() error = %v", err)
	}

	allocs := testing.AllocsPerRun(1000, func() {
		now = now.Add(time.Second)
		provider.counters[1].BytesSent += 4096
		provider.counters[1].BytesRecv += 16384
		if err := probe.CollectAt(ctx, now, &dst); err != nil {
			t.Fatalf("CollectAt() error = %v", err)
		}
	})
	if allocs != 0 {
		t.Fatalf("steady-state NetworkProbe.CollectAt allocs = %v, want 0", allocs)
	}
}

func TestNetworkProbe_AvailableAdaptersAndPinnedLifecycle(t *testing.T) {
	t.Parallel()

	provider := &stubNetworkProvider{
		ifaces: []collector.NetworkInterface{
			{Name: "lo0", Flags: net.FlagUp | net.FlagLoopback, Addrs: []string{"127.0.0.1/8"}, Index: 1},
			{Name: "awdl0", Flags: net.FlagUp, Addrs: []string{"fe80::1%awdl0/64"}, Index: 2},
			{Name: "utun4", Flags: net.FlagUp, Addrs: []string{"100.64.0.9/32"}, Index: 3},
			{Name: "en0", Flags: net.FlagUp | net.FlagBroadcast, Addrs: []string{"192.168.1.42/24"}, Index: 4},
			{Name: "en5", Flags: net.FlagUp | net.FlagBroadcast, Addrs: []string{"10.0.0.12/24"}, Index: 5},
			{Name: "en9", Flags: 0, Addrs: []string{"10.0.0.99/24"}, Index: 6}, // down -> excluded
		},
		counters: []collector.NetworkIOCounter{
			{Name: "en0", BytesSent: 10_000, BytesRecv: 20_000},
			{Name: "en5", BytesSent: 500, BytesRecv: 1_000},
			{Name: "utun4", BytesSent: 5_000, BytesRecv: 8_000},
		},
	}

	probe := collector.NewNetworkProbe(provider)
	ctx := t.Context()
	now := time.Now()
	var dst collector.NetworkMetrics

	// Tick 1 (Auto): selects physical en0, populates physical adapters before routable VPN.
	if err := probe.CollectAt(ctx, now, &dst); err != nil {
		t.Fatalf("tick 1 error = %v", err)
	}
	if dst.InterfaceName != "en0" || dst.PinnedOffline {
		t.Fatalf("tick 1 = (%q, offline=%v), want (en0, false)", dst.InterfaceName, dst.PinnedOffline)
	}
	wantAdapters := []string{"en0", "en5", "utun4"}
	gotAdapters := dst.Adapters()
	if len(gotAdapters) != len(wantAdapters) {
		t.Fatalf("Adapters() = %v, want %v", gotAdapters, wantAdapters)
	}
	for i, want := range wantAdapters {
		if gotAdapters[i] != want {
			t.Fatalf("Adapters()[%d] = %q, want %q", i, gotAdapters[i], want)
		}
	}

	// Pin secondary adapter en5 -> immediately locks to en5 with 0 initial rate (no cross-NIC spike).
	probe.SetPinnedInterface("en5")
	if probe.PinnedInterface() != "en5" {
		t.Fatalf("PinnedInterface() = %q, want en5", probe.PinnedInterface())
	}
	provider.counters = []collector.NetworkIOCounter{
		{Name: "en0", BytesSent: 50_000, BytesRecv: 90_000},
		{Name: "en5", BytesSent: 1_500, BytesRecv: 4_000},
		{Name: "utun4", BytesSent: 5_000, BytesRecv: 8_000},
	}
	if err := probe.CollectAt(ctx, now.Add(time.Second), &dst); err != nil {
		t.Fatalf("pinned tick 1 error = %v", err)
	}
	if dst.InterfaceName != "en5" || dst.LocalIP != netip.MustParseAddr("10.0.0.12") || dst.PinnedOffline {
		t.Fatalf("pinned tick 1 = %+v, want en5 online", dst)
	}
	if dst.UploadBytesPerSec != 0 || dst.DownloadBytesPerSec != 0 {
		t.Fatalf("pinned switch tick rates = (%v, %v), want (0, 0)", dst.UploadBytesPerSec, dst.DownloadBytesPerSec)
	}

	// Next tick computes en5 delta even while en0 transfers much more data.
	provider.counters = []collector.NetworkIOCounter{
		{Name: "en0", BytesSent: 999_000, BytesRecv: 999_000},
		{Name: "en5", BytesSent: 3_500, BytesRecv: 9_000},
		{Name: "utun4", BytesSent: 5_000, BytesRecv: 8_000},
	}
	if err := probe.CollectAt(ctx, now.Add(2*time.Second), &dst); err != nil {
		t.Fatalf("pinned tick 2 error = %v", err)
	}
	if dst.InterfaceName != "en5" || dst.UploadBytesPerSec != 2_000 || dst.DownloadBytesPerSec != 5_000 {
		t.Fatalf("pinned tick 2 = (%q, up=%v, down=%v), want (en5, 2000, 5000)",
			dst.InterfaceName, dst.UploadBytesPerSec, dst.DownloadBytesPerSec)
	}

	// Disconnect en5 -> MUST NOT jump to en0 or utun4; zero rates + PinnedOffline=true.
	provider.ifaces = []collector.NetworkInterface{
		{Name: "en0", Flags: net.FlagUp | net.FlagBroadcast, Addrs: []string{"192.168.1.42/24"}, Index: 4},
		{Name: "en5", Flags: 0, Addrs: []string{"10.0.0.12/24"}, Index: 5},
		{Name: "utun4", Flags: net.FlagUp, Addrs: []string{"100.64.0.9/32"}, Index: 3},
	}
	provider.counters = []collector.NetworkIOCounter{
		{Name: "en0", BytesSent: 1_200_000, BytesRecv: 1_500_000},
		{Name: "utun4", BytesSent: 9_000, BytesRecv: 12_000},
	}
	if err := probe.CollectAt(ctx, now.Add(3*time.Second), &dst); err != nil {
		t.Fatalf("pinned offline tick error = %v", err)
	}
	if !dst.PinnedOffline || dst.InterfaceName != "en5" || dst.LocalIP.IsValid() {
		t.Fatalf("pinned offline = %+v, want InterfaceName=en5 PinnedOffline=true invalid LocalIP", dst)
	}
	if dst.UploadBytesPerSec != 0 || dst.DownloadBytesPerSec != 0 || dst.TotalSentBytes != 0 || dst.TotalRecvBytes != 0 {
		t.Fatalf("pinned offline rates/totals not zeroed: %+v", dst)
	}
	if len(dst.Adapters()) != 2 {
		t.Fatalf("pinned offline Adapters() = %v, want [en0 utun4]", dst.Adapters())
	}

	// Reconnect en5 -> recovers cleanly with 0 spike on reconnect tick.
	provider.ifaces = []collector.NetworkInterface{
		{Name: "en0", Flags: net.FlagUp | net.FlagBroadcast, Addrs: []string{"192.168.1.42/24"}, Index: 4},
		{Name: "en5", Flags: net.FlagUp | net.FlagBroadcast, Addrs: []string{"10.0.0.12/24"}, Index: 5},
	}
	provider.counters = []collector.NetworkIOCounter{
		{Name: "en0", BytesSent: 1_300_000, BytesRecv: 1_600_000},
		{Name: "en5", BytesSent: 50_000, BytesRecv: 80_000},
	}
	if err := probe.CollectAt(ctx, now.Add(4*time.Second), &dst); err != nil {
		t.Fatalf("pinned reconnect tick error = %v", err)
	}
	if dst.PinnedOffline || dst.InterfaceName != "en5" || dst.UploadBytesPerSec != 0 || dst.DownloadBytesPerSec != 0 {
		t.Fatalf("pinned reconnect mismatch: %+v", dst)
	}

	// Switch back to Auto ("") -> returns to en0 cleanly.
	probe.SetPinnedInterface("")
	if err := probe.CollectAt(ctx, now.Add(5*time.Second), &dst); err != nil {
		t.Fatalf("auto restore tick error = %v", err)
	}
	if dst.PinnedOffline || dst.InterfaceName != "en0" {
		t.Fatalf("auto restore = (%q, offline=%v), want (en0, false)", dst.InterfaceName, dst.PinnedOffline)
	}
}

func TestNetworkProbe_PinnedSteadyStateZeroAllocs(t *testing.T) {
	provider := &stubNetworkProvider{
		ifaces: []collector.NetworkInterface{
			{Name: "en0", Flags: net.FlagUp | net.FlagBroadcast, Addrs: []string{"192.168.1.42/24"}, Index: 4},
			{Name: "en5", Flags: net.FlagUp | net.FlagBroadcast, Addrs: []string{"10.0.0.12/24"}, Index: 5},
		},
		counters: []collector.NetworkIOCounter{
			{Name: "en0", BytesSent: 10_000, BytesRecv: 20_000},
			{Name: "en5", BytesSent: 1_000, BytesRecv: 2_000},
		},
	}
	probe := collector.NewNetworkProbe(provider)
	probe.SetPinnedInterface("en5")
	ctx := t.Context()
	now := time.Now()
	var dst collector.NetworkMetrics

	if err := probe.CollectAt(ctx, now, &dst); err != nil {
		t.Fatalf("warmup CollectAt() error = %v", err)
	}

	allocsOnline := testing.AllocsPerRun(1000, func() {
		now = now.Add(time.Second)
		provider.counters[1].BytesSent += 1024
		provider.counters[1].BytesRecv += 4096
		if err := probe.CollectAt(ctx, now, &dst); err != nil {
			t.Fatalf("CollectAt() error = %v", err)
		}
	})
	if allocsOnline != 0 {
		t.Fatalf("steady-state pinned-online NetworkProbe.CollectAt allocs = %v, want 0", allocsOnline)
	}

	// Also verify 0 allocs when pinned adapter is offline.
	probe.SetPinnedInterface("missing0")
	if err := probe.CollectAt(ctx, now.Add(time.Second), &dst); err != nil {
		t.Fatalf("offline warmup CollectAt() error = %v", err)
	}
	allocsOffline := testing.AllocsPerRun(1000, func() {
		now = now.Add(time.Second)
		if err := probe.CollectAt(ctx, now, &dst); err != nil {
			t.Fatalf("offline CollectAt() error = %v", err)
		}
	})
	if allocsOffline != 0 {
		t.Fatalf("steady-state pinned-offline NetworkProbe.CollectAt allocs = %v, want 0", allocsOffline)
	}
}

func TestNetworkProbe_PinnedInterfaceCaseInsensitiveMatch(t *testing.T) {
	t.Parallel()

	provider := &stubNetworkProvider{
		ifaces: []collector.NetworkInterface{
			{Name: "en0", Flags: net.FlagUp | net.FlagBroadcast, Addrs: []string{"192.168.1.10/24"}, Index: 1},
			{Name: "Wi-Fi", Flags: net.FlagUp | net.FlagBroadcast, Addrs: []string{"10.0.0.25/24"}, Index: 2},
		},
		counters: []collector.NetworkIOCounter{
			{Name: "en0", BytesSent: 100_000, BytesRecv: 200_000},
			{Name: "Wi-Fi", BytesSent: 1_000, BytesRecv: 4_000},
		},
	}

	probe := collector.NewNetworkProbe(provider)
	ctx := t.Context()
	base := time.Now()
	var dst collector.NetworkMetrics

	// Pin with differing ASCII case ("wi-fi" vs canonical "Wi-Fi").
	probe.SetPinnedInterface("wi-fi")
	if err := probe.CollectAt(ctx, base, &dst); err != nil {
		t.Fatalf("tick 1 error = %v", err)
	}
	if dst.PinnedOffline {
		t.Fatalf("case-folded pin falsely reported PinnedOffline=true: %+v", dst)
	}
	if dst.InterfaceName != "Wi-Fi" || dst.LocalIP != netip.MustParseAddr("10.0.0.25") {
		t.Fatalf("tick 1 matched (%q, %v), want (Wi-Fi, 10.0.0.25)", dst.InterfaceName, dst.LocalIP)
	}

	// Next tick computes accurate delta rates on canonical "Wi-Fi".
	provider.counters[1] = collector.NetworkIOCounter{Name: "Wi-Fi", BytesSent: 3_500, BytesRecv: 14_000}
	if err := probe.CollectAt(ctx, base.Add(time.Second), &dst); err != nil {
		t.Fatalf("tick 2 error = %v", err)
	}
	if dst.PinnedOffline || dst.InterfaceName != "Wi-Fi" {
		t.Fatalf("tick 2 = (%q, offline=%v), want (Wi-Fi, false)", dst.InterfaceName, dst.PinnedOffline)
	}
	if dst.UploadBytesPerSec != 2_500 || dst.DownloadBytesPerSec != 10_000 {
		t.Fatalf("tick 2 rates = (%v, %v), want (2500, 10000)", dst.UploadBytesPerSec, dst.DownloadBytesPerSec)
	}

	// Switch to uppercase "EN0" -> resolves cleanly to canonical "en0".
	probe.SetPinnedInterface("EN0")
	if err := probe.CollectAt(ctx, base.Add(2*time.Second), &dst); err != nil {
		t.Fatalf("tick 3 error = %v", err)
	}
	if dst.PinnedOffline || dst.InterfaceName != "en0" || dst.LocalIP != netip.MustParseAddr("192.168.1.10") {
		t.Fatalf("tick 3 = (%q, %v, offline=%v), want (en0, 192.168.1.10, false)",
			dst.InterfaceName, dst.LocalIP, dst.PinnedOffline)
	}
}
