package collector

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"murmur/internal/platform"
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
)

// HostProvider supplies host-level system metadata such as uptime.
type HostProvider interface {
	Uptime(ctx context.Context) (time.Duration, error)
}

type defaultHostProvider struct{}

func (defaultHostProvider) Uptime(ctx context.Context) (time.Duration, error) {
	return hostUptime(ctx)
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

	// ProcessMailbox receives demand-gated top-process snapshots when process
	// sampling is enabled via [Sampler.SetProcessSampling]. Optional; if nil,
	// [NewSampler] allocates an internal [ProcessMailbox] accessible via
	// [Sampler.ProcessMailbox].
	ProcessMailbox *ProcessMailbox

	// ProcessInterval controls the periodic refresh cadence while process
	// sampling is enabled. Zero defaults to [DefaultProcessSampleInterval]
	// (2s); non-zero values below [MinSampleInterval] are clamped.
	ProcessInterval time.Duration

	// ProcessTimeout bounds each individual demand-gated process scan. Zero
	// defaults to [DefaultProcessSampleTimeout] (1500ms); non-zero values
	// below [MinSampleInterval] are clamped.
	ProcessTimeout time.Duration

	// OnSample is an optional hook invoked synchronously on the sampling
	// goroutine after Mailbox.Publish with a pointer to the reusable scratch
	// Snapshot (typically for tray icon dirty-checking and conditional
	// Viva Invalidator.Invalidate()).
	//
	// Callers MUST NOT retain the *Snapshot pointer after OnSample returns or
	// call CollectOnce re-entrantly from inside OnSample.
	OnSample func(*Snapshot)

	// OnProcessSample is an optional hook invoked synchronously on the sampling
	// goroutine after ProcessMailbox.Publish when demand-gated process sampling
	// publishes a new snapshot (typically to call Invalidator.Invalidate()).
	//
	// Callers MUST NOT retain the *ProcessSnapshot pointer after OnProcessSample
	// returns.
	OnProcessSample func(*ProcessSnapshot)

	// OnError is an optional callback invoked when one or more probes fail
	// during a background Run tick (excluding context cancellation). Identical
	// consecutive errors are deduplicated: reported on error transition and
	// again every [DefaultErrorReminderTicks] ticks while the streak persists.
	OnError func(error)

	// Logger is an optional structured logger used to record deduplicated
	// non-cancellation probe errors (Warn) and recovery transitions (Info)
	// during background Run ticks.
	Logger *slog.Logger

	// PinnedInterface optionally pins network telemetry to a specific adapter
	// name on startup ("" = Auto). Can be changed live via
	// [Sampler.SetPinnedInterface].
	PinnedInterface string

	// PrimaryVolume optionally pins disk telemetry to a specific volume mount
	// path on startup ("" = OS default primary drive). Can be changed live via
	// [Sampler.SetPrimaryVolume].
	PrimaryVolume string

	// PinnedGPU optionally pins GPU telemetry to a specific adapter ID on
	// startup ("" = Auto, preferring discrete / largest VRAM). Can be changed
	// live via [Sampler.SetPinnedGPU].
	PinnedGPU string

	// Optional custom probes/providers. Nil fields default to pure-Go
	// gopsutil/v4 implementations, except Host which uses native
	// [platform.HostUptime] (kernel32!GetTickCount64) on Windows and
	// gopsutil/v4/host on non-Windows targets, and Process which defaults to
	// [platform.NewProcessSampler].
	CPU     *CPUProbe
	Memory  *MemoryProbe
	Network *NetworkProbe
	Disk    *DiskProbe
	Battery *BatteryProbe
	GPU     *GPUProbe
	Host    HostProvider
	Process ProcessProvider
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

	mailbox         *SnapshotMailbox
	procMailbox     *ProcessMailbox
	procInterval    time.Duration
	procTimeout     time.Duration
	procEnabled     atomic.Bool
	procGPUEnabled  atomic.Bool
	procStateCh     chan struct{}
	procTriggerCh   chan struct{}
	procScanMu      sync.Mutex
	procScanCancel  context.CancelFunc
	onSample        func(*Snapshot)
	onProcessSample func(*ProcessSnapshot)
	onError         func(error)
	logger          *slog.Logger

	cpu     *CPUProbe
	memory  *MemoryProbe
	network *NetworkProbe
	disk    *DiskProbe
	battery *BatteryProbe
	gpu     *GPUProbe
	host    HostProvider
	process ProcessProvider

	initialPinnedNIC     string
	initialPrimaryVolume string
	initialPinnedGPU     string

	gpuPinGen       atomic.Uint64
	gpuFilterMu     sync.Mutex
	lastGPUFilterID string
	lastAutoGPUID   string
	lastGPUAdapters [MaxGPUs]GPUAdapterMetrics
	lastGPUCount    uint8

	procCloseOnce sync.Once
	procCloseErr  error

	scratch     Snapshot
	procScratch ProcessSnapshot

	// Error deduplication state; accessed exclusively by the active Run goroutine.
	lastErrMsg string
	errStreak  uint64
}

// NewSampler constructs a ready-to-run [Sampler] from cfg.
func NewSampler(cfg SamplerConfig) *Sampler {
	s := &Sampler{
		mailbox:              cfg.Mailbox,
		procMailbox:          cfg.ProcessMailbox,
		procInterval:         normalizeProcessInterval(cfg.ProcessInterval),
		procTimeout:          normalizeProcessTimeout(cfg.ProcessTimeout),
		onSample:             cfg.OnSample,
		onProcessSample:      cfg.OnProcessSample,
		onError:              cfg.OnError,
		logger:               cfg.Logger,
		cpu:                  cfg.CPU,
		memory:               cfg.Memory,
		network:              cfg.Network,
		disk:                 cfg.Disk,
		battery:              cfg.Battery,
		gpu:                  cfg.GPU,
		host:                 cfg.Host,
		process:              cfg.Process,
		initialPinnedNIC:     cfg.PinnedInterface,
		initialPrimaryVolume: cfg.PrimaryVolume,
		initialPinnedGPU:     cfg.PinnedGPU,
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
		s.procStateCh = make(chan struct{}, 1)
		s.procTriggerCh = make(chan struct{}, 1)
		if s.procInterval <= 0 {
			s.procInterval = DefaultProcessSampleInterval
		}
		if s.procTimeout <= 0 {
			s.procTimeout = DefaultProcessSampleTimeout
		}
		if s.procMailbox == nil {
			s.procMailbox = NewProcessMailbox()
		}
		if s.cpu == nil {
			s.cpu = NewCPUProbe(nil)
		}
		if s.memory == nil {
			s.memory = NewMemoryProbe(nil)
		}
		if s.network == nil {
			s.network = NewNetworkProbe(nil)
		}
		if s.initialPinnedNIC != "" {
			s.network.SetPinnedInterface(s.initialPinnedNIC)
		}
		if s.disk == nil {
			s.disk = NewDiskProbe(nil)
		}
		if s.initialPrimaryVolume != "" {
			s.disk.SetPrimaryVolume(s.initialPrimaryVolume)
		}
		if s.battery == nil {
			s.battery = NewBatteryProbe(nil)
		}
		if s.gpu == nil {
			s.gpu = NewGPUProbe(nil)
		}
		if s.initialPinnedGPU != "" {
			s.gpu.SetPinnedGPU(s.initialPinnedGPU)
		}
		if s.host == nil {
			s.host = defaultHostProvider{}
		}
		if s.process == nil {
			s.process = platform.NewProcessSampler()
		}
		if ctrl, ok := s.process.(platform.GPUProcessControl); ok {
			ctrl.SetGPUProcessEnabled(s.procGPUEnabled.Load())
		}
		if s.initialPinnedGPU != "" {
			trimmed := strings.TrimSpace(s.initialPinnedGPU)
			if isHexAdapterID(trimmed) {
				s.gpuFilterMu.Lock()
				s.lastGPUFilterID = trimmed
				if setter, ok := s.process.(platform.GPUProcessFilterSetter); ok {
					setter.SetGPUAdapterID(trimmed)
				}
				s.gpuFilterMu.Unlock()
			}
		}
	})
}

func normalizeProcessInterval(d time.Duration) time.Duration {
	if d == 0 {
		return DefaultProcessSampleInterval
	}
	return max(d, MinSampleInterval)
}

func normalizeProcessTimeout(d time.Duration) time.Duration {
	if d == 0 {
		return DefaultProcessSampleTimeout
	}
	return max(d, MinSampleInterval)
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

// SetPinnedInterface updates the pinned network adapter name ("" = Auto) on the
// underlying [NetworkProbe] in a thread-safe, non-blocking manner without
// restarting the sampler.
func (s *Sampler) SetPinnedInterface(name string) {
	s.ensureInit()
	s.network.SetPinnedInterface(name)
}

// SetPrimaryVolume updates the pinned primary disk volume mount path ("" = OS
// default primary drive) on the underlying [DiskProbe] in a thread-safe,
// non-blocking manner without restarting the sampler.
func (s *Sampler) SetPrimaryVolume(mount string) {
	s.ensureInit()
	s.disk.SetPrimaryVolume(mount)
}

// SetPinnedGPU updates the pinned GPU adapter identifier ("" = Auto) on the
// underlying [GPUProbe] in a thread-safe, non-blocking manner without
// restarting the sampler. If the process sampler implements
// [platform.GPUProcessFilterSetter], the active adapter filter is updated
// immediately whenever id resolves to a known adapter ID or hex LUID.
func (s *Sampler) SetPinnedGPU(id string) {
	s.ensureInit()
	trimmed := strings.TrimSpace(id)
	s.gpuPinGen.Add(1)
	s.gpu.SetPinnedGPU(trimmed)

	s.gpuFilterMu.Lock()
	if nextID, ok := s.resolveGPUFilterIDLocked(trimmed); ok && s.lastGPUFilterID != nextID {
		s.lastGPUFilterID = nextID
		if setter, ok := s.process.(platform.GPUProcessFilterSetter); ok {
			setter.SetGPUAdapterID(nextID)
		}
	}
	s.gpuFilterMu.Unlock()
}

func (s *Sampler) resolveGPUFilterIDLocked(pinned string) (string, bool) {
	if pinned == "" {
		return s.lastAutoGPUID, true
	}
	n := min(int(s.lastGPUCount), len(s.lastGPUAdapters))
	for i := range n {
		if s.lastGPUAdapters[i].ID == pinned {
			return s.lastGPUAdapters[i].ID, true
		}
	}
	for i := range n {
		if s.lastGPUAdapters[i].Name == pinned {
			return s.lastGPUAdapters[i].ID, true
		}
	}
	if isHexAdapterID(pinned) {
		return pinned, true
	}
	return "", false
}

func (s *Sampler) syncGPUProcessFilterFromCollect(pinGenBefore uint64, gpu *GPUMetrics, activeID, autoID string) {
	s.gpuFilterMu.Lock()
	n := min(int(gpu.Count), len(s.lastGPUAdapters))
	copy(s.lastGPUAdapters[:n], gpu.Adapters[:n])
	if n < int(s.lastGPUCount) {
		clear(s.lastGPUAdapters[n:s.lastGPUCount])
	}
	s.lastGPUCount = uint8(n)
	s.lastAutoGPUID = autoID

	// Only update the process filter if no newer SetPinnedGPU raced while
	// gpu.Collect was in flight.
	if s.gpuPinGen.Load() == pinGenBefore && s.lastGPUFilterID != activeID {
		s.lastGPUFilterID = activeID
		if setter, ok := s.process.(platform.GPUProcessFilterSetter); ok {
			setter.SetGPUAdapterID(activeID)
		}
	}
	s.gpuFilterMu.Unlock()
}

func isHexAdapterID(id string) bool {
	if len(id) < 3 || id[0] != '0' || (id[1] != 'x' && id[1] != 'X') {
		return false
	}
	hexPart := id[2:]
	if len(hexPart) == 0 || len(hexPart) > 16 {
		return false
	}
	for i := range len(hexPart) {
		c := hexPart[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

// SetGPUProcessSampling enables or disables per-process GPU VRAM PDH
// collection on supporting backends (Windows). Callers disable it on CPU and
// Memory tabs so those tabs incur zero GPU PDH overhead. Safe for concurrent
// calls.
func (s *Sampler) SetGPUProcessSampling(enabled bool) {
	s.ensureInit()
	s.procGPUEnabled.Store(enabled)
	if ctrl, ok := s.process.(platform.GPUProcessControl); ok {
		ctrl.SetGPUProcessEnabled(enabled)
	}
}

// SetGPUActive toggles demand-gated GPU sampling on the underlying [GPUProbe]
// (used on macOS to skip ioreg subprocesses when no GPU UI surface is visible).
// Safe for concurrent calls.
func (s *Sampler) SetGPUActive(enabled bool) {
	s.ensureInit()
	s.gpu.SetActive(enabled)
}

// Close releases persistent OS probe resources owned by s (such as Windows
// DXGI COM interfaces and PDH queries). Safe to call multiple times after
// [Sampler.Run] exits.
func (s *Sampler) Close() error {
	s.ensureInit()
	s.sampleMu.Lock()
	defer s.sampleMu.Unlock()

	var gpuErr error
	if s.gpu != nil {
		gpuErr = s.gpu.Close()
	}
	s.procCloseOnce.Do(func() {
		if closer, ok := s.process.(io.Closer); ok {
			s.procCloseErr = closer.Close()
		}
	})
	return errors.Join(gpuErr, s.procCloseErr)
}

// ProcessMailbox returns the [ProcessMailbox] populated by demand-gated process
// sampling.
func (s *Sampler) ProcessMailbox() *ProcessMailbox {
	s.ensureInit()
	return s.procMailbox
}

// SetProcessSampling enables or disables demand-gated top-process sampling.
// When disabled, any in-flight process scan context is canceled immediately and
// [Sampler] performs zero process syscalls and zero allocations. Safe for
// concurrent calls from any goroutine (including the UI thread).
func (s *Sampler) SetProcessSampling(enabled bool) {
	s.ensureInit()
	prev := s.procEnabled.Swap(enabled)
	if !enabled {
		s.procScanMu.Lock()
		cancel := s.procScanCancel
		s.procScanMu.Unlock()
		if cancel != nil {
			cancel()
		}
	}
	if prev != enabled {
		select {
		case s.procStateCh <- struct{}{}:
		default:
		}
	}
}

// TriggerProcessSample requests an immediate top-process collection on the
// active [Sampler.Run] loop when process sampling is enabled. When disabled,
// TriggerProcessSample is a lock-free no-op.
func (s *Sampler) TriggerProcessSample() {
	s.ensureInit()
	if !s.procEnabled.Load() {
		return
	}
	select {
	case s.procTriggerCh <- struct{}{}:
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
	// ticker below starts cleanly with current settings.
	select {
	case <-s.intervalCh:
	default:
	}

	// Isolate demand-gated process sampling in its own child goroutine so a slow
	// OS process scan can never stall the core 1 Hz telemetry loop.
	var procWG sync.WaitGroup
	procWG.Go(func() {
		s.runProcessLoop(ctx)
	})
	defer procWG.Wait()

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

func (s *Sampler) runProcessLoop(ctx context.Context) {
	// Drain any stale pre-start signals; if already enabled at startup, sample once below.
	select {
	case <-s.procStateCh:
	default:
	}
	select {
	case <-s.procTriggerCh:
	default:
	}

	var procTimer *time.Timer
	var procCh <-chan time.Time
	defer func() {
		if procTimer != nil {
			procTimer.Stop()
		}
	}()
	armProcTimer := func() {
		if procTimer == nil {
			procTimer = time.NewTimer(s.procInterval)
		} else {
			procTimer.Reset(s.procInterval)
		}
		procCh = procTimer.C
	}
	stopProcTimer := func() {
		if procTimer != nil {
			procTimer.Stop()
		}
		procCh = nil
	}

	if s.procEnabled.Load() {
		s.runProcessTick(ctx)
		if ctx.Err() != nil {
			return
		}
		if s.procEnabled.Load() {
			armProcTimer()
		}
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.procStateCh:
			if !s.procEnabled.Load() {
				stopProcTimer()
			} else if procCh == nil {
				armProcTimer()
			}
		case <-s.procTriggerCh:
			if !s.procEnabled.Load() {
				stopProcTimer()
				continue
			}
			s.runProcessTick(ctx)
			if ctx.Err() != nil {
				return
			}
			if s.procEnabled.Load() {
				armProcTimer()
			} else {
				stopProcTimer()
			}
		case <-procCh:
			if !s.procEnabled.Load() {
				stopProcTimer()
				continue
			}
			s.runProcessTick(ctx)
			if ctx.Err() != nil {
				return
			}
			if s.procEnabled.Load() {
				armProcTimer()
			} else {
				stopProcTimer()
			}
		}
	}
}

func (s *Sampler) runProcessTick(ctx context.Context) {
	if ctx.Err() != nil || !s.procEnabled.Load() {
		return
	}

	scanCtx, cancel := context.WithTimeout(ctx, s.procTimeout)
	s.procScanMu.Lock()
	if !s.procEnabled.Load() || ctx.Err() != nil {
		s.procScanMu.Unlock()
		cancel()
		return
	}
	s.procScanCancel = cancel
	s.procScanMu.Unlock()

	raw, err := s.process.SampleTopProcesses(scanCtx)

	s.procScanMu.Lock()
	s.procScanCancel = nil
	s.procScanMu.Unlock()
	cancel()

	if ctx.Err() != nil || !s.procEnabled.Load() {
		return
	}
	if err != nil {
		gpuSupported := s.procScratch.GPUSupported || (s.procGPUEnabled.Load() && platform.SupportsGPUProcessMemory())
		s.procScratch = ProcessSnapshot{
			Timestamp:    time.Now(),
			Unavailable:  true,
			GPUSupported: gpuSupported,
		}
	} else {
		fillProcessSnapshot(&s.procScratch, raw)
	}
	if s.procMailbox != nil {
		s.procMailbox.Publish(&s.procScratch)
	}
	if s.onProcessSample != nil {
		s.onProcessSample(&s.procScratch)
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

	var hostErr, cpuErr, memErr, netErr, diskErr, batErr, gpuErr error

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
	batErr = s.battery.Collect(ctx, &s.scratch.Battery)
	pinGenBefore := s.gpuPinGen.Load()
	gpuErr = s.gpu.Collect(ctx, &s.scratch.GPU)

	var activeGPUID, autoGPUID string
	if active, ok := s.scratch.GPU.Active(); ok {
		activeGPUID = active.ID
	}
	if s.scratch.GPU.Available && s.scratch.GPU.Count > 0 {
		autoIdx := selectActiveGPUIndex(&s.scratch.GPU, "")
		if int(autoIdx) < len(s.scratch.GPU.Adapters) && s.scratch.GPU.Adapters[autoIdx].Valid {
			autoGPUID = s.scratch.GPU.Adapters[autoIdx].ID
		}
	}
	s.syncGPUProcessFilterFromCollect(pinGenBefore, &s.scratch.GPU, activeGPUID, autoGPUID)

	if hostErr == nil && cpuErr == nil && memErr == nil && netErr == nil && diskErr == nil && batErr == nil && gpuErr == nil {
		return nil
	}
	return errors.Join(hostErr, cpuErr, memErr, netErr, diskErr, batErr, gpuErr)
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
