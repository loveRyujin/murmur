package collector

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// DefaultSampleInterval is the default background collection cadence (1 Hz).
	DefaultSampleInterval = time.Second

	// MinSampleInterval is the minimum permitted sampling interval to bound
	// background syscall overhead.
	MinSampleInterval = 100 * time.Millisecond

	// DefaultErrorReminderTicks is the number of consecutive identical failing
	// ticks between periodic reminder reports in [Sampler.Run]. At the default
	// 1 Hz cadence this emits one reminder every 5 minutes.
	DefaultErrorReminderTicks = 300

	maxUptimeSeconds = uint64(math.MaxInt64 / int64(time.Second))
)

// HostProvider supplies host-level system metadata such as uptime.
type HostProvider interface {
	Uptime(ctx context.Context) (time.Duration, error)
}

type defaultHostProvider struct{}

func (defaultHostProvider) Uptime(ctx context.Context) (time.Duration, error) {
	return hostUptime(ctx)
}

func uptimeFromSeconds(secs uint64) time.Duration {
	if secs > maxUptimeSeconds {
		secs = maxUptimeSeconds
	}
	return time.Duration(secs) * time.Second
}

func uptimeFromMillis(ms uint64) time.Duration {
	return uptimeFromSeconds(ms / 1000)
}

// SamplerConfig configures a [Sampler] instance.
type SamplerConfig struct {
	// Interval sets the periodic sampling cadence. Zero defaults to
	// [DefaultSampleInterval] (1s); non-zero values below [MinSampleInterval]
	// (100ms) are clamped to [MinSampleInterval].
	Interval time.Duration

	// Mailbox receives each collected Snapshot via zero-allocation Publish
	// before OnSample runs. Optional.
	Mailbox *SnapshotMailbox

	// OnSample is an optional hook invoked synchronously on the sampling
	// goroutine after Mailbox.Publish with a pointer to the reusable scratch
	// Snapshot (typically for tray icon dirty-checking and conditional
	// Viva Invalidator.Invalidate()).
	//
	// Callers MUST NOT retain the *Snapshot pointer after OnSample returns or
	// call CollectOnce re-entrantly from inside OnSample.
	OnSample func(*Snapshot)

	// OnError is an optional callback invoked when one or more probes fail
	// during a background Run tick (excluding context cancellation). Identical
	// consecutive errors are deduplicated: reported on error transition and
	// again every [DefaultErrorReminderTicks] ticks while the streak persists.
	OnError func(error)

	// Logger is an optional structured logger used to record deduplicated
	// non-cancellation probe errors (Warn) and recovery transitions (Info)
	// during background Run ticks.
	Logger *slog.Logger

	// Optional custom probes/providers. Nil fields default to pure-Go
	// gopsutil/v4 implementations.
	CPU     *CPUProbe
	Memory  *MemoryProbe
	Network *NetworkProbe
	Disk    *DiskProbe
	Host    HostProvider
}

// Sampler coordinates periodic user-mode collection across CPU, memory,
// network, disk, and host uptime probes, publishing each [Snapshot] to a
// [SnapshotMailbox] without steady-state heap allocations.
//
// Do not copy a Sampler after first use.
type Sampler struct {
	noCopy     noCopy
	initOnce   sync.Once
	running    atomic.Bool
	sampleMu   sync.Mutex
	intervalNs atomic.Int64
	intervalCh chan struct{}

	mailbox  *SnapshotMailbox
	onSample func(*Snapshot)
	onError  func(error)
	logger   *slog.Logger

	cpu     *CPUProbe
	memory  *MemoryProbe
	network *NetworkProbe
	disk    *DiskProbe
	host    HostProvider

	scratch Snapshot

	// Error deduplication state; accessed exclusively by the active Run goroutine.
	lastErrMsg string
	errStreak  uint64
}

// NewSampler constructs a ready-to-run [Sampler] from cfg.
func NewSampler(cfg SamplerConfig) *Sampler {
	s := &Sampler{
		mailbox:  cfg.Mailbox,
		onSample: cfg.OnSample,
		onError:  cfg.OnError,
		logger:   cfg.Logger,
		cpu:      cfg.CPU,
		memory:   cfg.Memory,
		network:  cfg.Network,
		disk:     cfg.Disk,
		host:     cfg.Host,
	}
	s.ensureInitWithInterval(normalizeInitialInterval(cfg.Interval))
	return s
}

func (s *Sampler) ensureInit() {
	s.ensureInitWithInterval(DefaultSampleInterval)
}

func (s *Sampler) ensureInitWithInterval(initial time.Duration) {
	s.initOnce.Do(func() {
		s.intervalNs.Store(int64(initial))
		s.intervalCh = make(chan struct{}, 1)
		if s.cpu == nil {
			s.cpu = NewCPUProbe(nil)
		}
		if s.memory == nil {
			s.memory = NewMemoryProbe(nil)
		}
		if s.network == nil {
			s.network = NewNetworkProbe(nil)
		}
		if s.disk == nil {
			s.disk = NewDiskProbe(nil)
		}
		if s.host == nil {
			s.host = defaultHostProvider{}
		}
	})
}

func normalizeInitialInterval(d time.Duration) time.Duration {
	if d == 0 {
		return DefaultSampleInterval
	}
	return max(d, MinSampleInterval)
}

// Interval returns the current clamped sampling interval. Safe for concurrent
// calls from any goroutine.
func (s *Sampler) Interval() time.Duration {
	s.ensureInit()
	return time.Duration(s.intervalNs.Load())
}

// SetInterval dynamically updates the sampling interval (clamping any value
// <= [MinSampleInterval], including 0, to [MinSampleInterval]) in a
// thread-safe, non-blocking manner. If [Sampler.Run] is active, its ticker is
// reset immediately.
func (s *Sampler) SetInterval(d time.Duration) {
	s.ensureInit()
	clamped := max(d, MinSampleInterval)
	prev := time.Duration(s.intervalNs.Swap(int64(clamped)))
	if prev == clamped {
		return
	}
	select {
	case s.intervalCh <- struct{}{}:
	default:
	}
}

// CollectOnce executes a single synchronous collection pass across all
// subsystem probes, publishes the resulting [Snapshot] to the configured
// [SnapshotMailbox] and OnSample callback (unless ctx is canceled), and returns
// a value copy of the snapshot alongside any joined probe errors.
func (s *Sampler) CollectOnce(ctx context.Context) (Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	s.ensureInit()

	s.sampleMu.Lock()
	defer s.sampleMu.Unlock()

	err := s.collectLocked(ctx)
	if ctx.Err() != nil {
		return Snapshot{}, ctx.Err()
	}
	s.publishLocked()
	return s.scratch, err
}

// Run blocks until ctx is canceled and should be executed in its own goroutine.
// It performs an immediate initial sample on startup before entering a periodic
// [time.Ticker] loop. If ctx is nil or already canceled, or if another Run call
// is already active on s, Run returns immediately without sampling.
//
// Shutdown latency is bounded by any in-flight OS probe call (some platform
// syscalls cannot be interrupted mid-call by ctx cancellation). Probe errors on
// individual ticks do not halt the loop; surviving metrics are still published
// and consecutive identical errors are deduplicated before invoking OnError or
// Logger.
func (s *Sampler) Run(ctx context.Context) {
	if ctx == nil || ctx.Err() != nil {
		return
	}
	if !s.running.CompareAndSwap(false, true) {
		return
	}
	defer func() {
		s.lastErrMsg = ""
		s.errStreak = 0
		s.running.Store(false)
	}()
	s.ensureInit()

	// Drain any stale interval-change signal queued prior to Run startup so the
	// ticker below starts cleanly with the latest Interval().
	select {
	case <-s.intervalCh:
	default:
	}

	s.runTick(ctx)
	if ctx.Err() != nil {
		return
	}

	currentInterval := s.Interval()
	ticker := time.NewTicker(currentInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.intervalCh:
			next := s.Interval()
			if next != currentInterval {
				currentInterval = next
				ticker.Reset(currentInterval)
			}
		case <-ticker.C:
			if next := s.Interval(); next != currentInterval {
				currentInterval = next
				ticker.Reset(currentInterval)
			}
			s.runTick(ctx)
			if ctx.Err() != nil {
				return
			}
		}
	}
}

func (s *Sampler) runTick(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}

	s.sampleMu.Lock()
	err := s.collectLocked(ctx)
	canceled := ctx.Err() != nil
	if !canceled {
		s.publishLocked()
	}
	s.sampleMu.Unlock()

	if canceled {
		return
	}
	if err != nil {
		s.reportError(ctx, err)
	} else {
		s.reportRecovery(ctx)
	}
}

func (s *Sampler) collectLocked(ctx context.Context) error {
	now := time.Now()
	s.scratch.Timestamp = now

	var hostErr, cpuErr, memErr, netErr, diskErr error

	uptime, err := s.host.Uptime(ctx)
	if err != nil {
		hostErr = fmt.Errorf("host uptime: %w", err)
		s.scratch.Uptime = 0
	} else {
		s.scratch.Uptime = max(uptime, 0)
	}

	cpuErr = s.cpu.Collect(ctx, &s.scratch.CPU)
	memErr = s.memory.Collect(ctx, &s.scratch.Memory)
	netErr = s.network.Collect(ctx, &s.scratch.Network)
	diskErr = s.disk.Collect(ctx, &s.scratch.Disk)

	if hostErr == nil && cpuErr == nil && memErr == nil && netErr == nil && diskErr == nil {
		return nil
	}
	return errors.Join(hostErr, cpuErr, memErr, netErr, diskErr)
}

func (s *Sampler) publishLocked() {
	if s.mailbox != nil {
		s.mailbox.Publish(&s.scratch)
	}
	if s.onSample != nil {
		s.onSample(&s.scratch)
	}
}

func (s *Sampler) reportError(ctx context.Context, err error) {
	msg := err.Error()
	if msg == s.lastErrMsg {
		s.errStreak++
		if s.errStreak%DefaultErrorReminderTicks != 0 {
			return
		}
	} else {
		s.lastErrMsg = msg
		s.errStreak = 1
	}

	if s.onError != nil {
		s.onError(err)
	}
	if s.logger != nil {
		s.logger.LogAttrs(
			ctx,
			slog.LevelWarn,
			"collector sample incomplete",
			slog.Any("err", err),
			slog.Uint64("streak", s.errStreak),
		)
	}
}

func (s *Sampler) reportRecovery(ctx context.Context) {
	if s.lastErrMsg == "" {
		return
	}
	streak := s.errStreak
	s.lastErrMsg = ""
	s.errStreak = 0
	if s.logger != nil {
		s.logger.LogAttrs(
			ctx,
			slog.LevelInfo,
			"collector recovered",
			slog.Uint64("previous_streak", streak),
		)
	}
}
