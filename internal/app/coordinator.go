package app

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"sync"
	"sync/atomic"
	"time"

	vivaapp "github.com/vivaui/viva/app"

	"murmur/internal/collector"
	"murmur/internal/config"
	"murmur/internal/i18n"
	"murmur/internal/model"
	"murmur/internal/platform"
	"murmur/internal/tray"
	"murmur/internal/ui/panel"
	"murmur/internal/ui/settings"
	"murmur/internal/ui/widget"
)

const (
	// AppID is Murmur's canonical reverse-DNS application identifier (matching
	// viva.toml) used for per-user single-instance coordination.
	AppID = "io.github.loveryujin.murmur"

	// keeperWindowTitle is used for the hidden 1x1 event-loop keep-alive window
	// so macOS Viva's generated application menu displays "Hide Murmur" and
	// "Quit Murmur" while remaining distinct from widget titles
	// ("MurmurWidget_*") and the Preferences window ("Murmur Preferences").
	keeperWindowTitle = "Murmur"
)

type wakeTarget struct {
	rt  Runtime
	inv *vivaapp.Invalidator
}

// Options configures a Murmur application [Coordinator].
type Options struct {
	// ConfigDir specifies the per-user directory holding config.json. Ignored
	// when LoadConfig and SaveConfig are both supplied.
	ConfigDir string

	// LoadConfig overrides config loading on startup (defaults to
	// config.Load(ConfigDir)).
	LoadConfig func() (config.Config, error)

	// SaveConfig overrides background config persistence (defaults to
	// config.Save(ConfigDir, cfg)).
	SaveConfig func(config.Config) error

	// Platform applies OS-specific desktop widget window hints. Nil disables
	// native patching.
	Platform platform.WidgetWindowManager

	// AutoStart manages per-user launch-at-login registration. Nil disables OS
	// auto-start reconciliation and toggles.
	AutoStart platform.AutoStartManager

	// SamplerConfig provides optional collector probes and error hooks.
	// Interval, Mailbox, and OnSample are always wired by Coordinator.
	SamplerConfig collector.SamplerConfig

	// DisableSampler skips spawning the background sampler goroutine (for
	// deterministic unit tests and benchmarks driving snapshots directly).
	DisableSampler bool

	// PositionDebounce overrides the desktop widget drag settle window
	// (forwarded to [widget.Options.PositionDebounce]).
	PositionDebounce time.Duration

	// PreferOpaqueSurfaces overrides OS opaque-surface detection for desktop
	// widgets (forwarded to [widget.Options.PreferOpaqueSurfaces]). Nil
	// defaults to [platform.PreferOpaqueSurfaces].
	PreferOpaqueSurfaces func() bool

	// DetectSystemLanguage overrides host OS UI language detection used when
	// Config.Language is [model.LangAuto]. Nil defaults to
	// [platform.DetectSystemLanguage].
	DetectSystemLanguage func() model.Language

	// Logger receives structured lifecycle warnings and errors. Nil disables
	// logging.
	Logger *slog.Logger
}

// Coordinator owns Murmur's UI-thread application state and coordinates the
// background metrics sampler, zero-allocation mailbox wake handoff, async
// coalescing config persistence, taskbar status item, anchored detail panel,
// desktop floating widgets, and preferences window.
//
// Threading model:
//   - [Coordinator.Start], UI interaction methods, and [Coordinator.Shutdown]
//     run on Viva's UI main thread.
//   - [Coordinator.ShutdownBackground] performs safe non-UI teardown (stopping
//     the sampler and flushing/closing [ConfigSaver]) after Viva's event loop
//     has already exited.
//   - [Coordinator.HandleSecondLaunch] and [Coordinator.PublishSnapshot] are
//     safe to invoke from any background goroutine.
//
// 1 Hz wake mechanism (Viva v0.6.10):
//   - [Coordinator.PublishSnapshot] / Sampler ticks publish into
//     [collector.SnapshotMailbox] and wake the UI thread via the hidden keeper
//     window's [vivaapp.Invalidator.Invalidate] + OnWake callback rather than
//     [vivaapp.Application.Post] (whose internal posts = posts[1:] queue
//     reallocates on steady-state single-item drains).
//   - Verified in Viva v0.6.10 on both Windows (hiddenByShow triggers OnRedraw
//     -> OnWake with visibilityGate.skipPaint()) and macOS (occluded hidden
//     window runs OnWake and skips Metal rendering on empty frames), achieving
//     0 allocs/tick and 0 GPU submissions while hidden.
//
// Do not copy a Coordinator after construction.
type Coordinator struct {
	noCopy noCopy
	opts   Options
	logger *slog.Logger

	cfg        config.Config
	saver      *ConfigSaver
	systemLang model.Language
	catalog    *i18n.Catalog

	runtime       Runtime
	platformMgr   platform.WidgetWindowManager
	autoStart     platform.AutoStartManager
	hasStatusItem bool

	store         *MetricsStore
	mailbox       *collector.SnapshotMailbox
	procMailbox   *collector.ProcessMailbox
	sampler       *collector.Sampler
	samplerCancel context.CancelFunc
	samplerWG     sync.WaitGroup

	trayCtrl *tray.Controller

	panelView *panel.Panel
	panelWin  Window
	panelInv  *vivaapp.Invalidator
	panelSeq  uint64

	widgetMgr              *widget.Manager
	stopAppearanceWatch    func()
	nativeAppearancePosted bool
	nativeAppearanceFn     func()
	widgetOpsPosted        bool
	widgetSyncNeeded       bool
	widgetResetNeeded      bool
	widgetSnapCorner       model.WidgetCorner
	widgetOpsFn            func()

	settingsView *settings.Settings
	settingsWin  Window
	settingsSeq  uint64

	keeperWin Window
	keeperInv *vivaapp.Invalidator

	// Coalesced zero-allocation wake state. wake is published atomically so
	// PublishSnapshot / onSample are race-free from any goroutine without
	// locking. drainFn is bound once in NewCoordinator to avoid per-tick
	// closure allocations.
	wake           atomic.Pointer[wakeTarget]
	wakePending    atomic.Bool
	drainFn        func()
	secondLaunchFn func()
	openSettingsFn func()
	closePanelFn   func()
	scratch        collector.Snapshot
	procScratch    collector.ProcessSnapshot

	// Cached topology lists propagated to Settings only on change (0 allocs steady state).
	lastAdapters     [collector.MaxNetworkAdapters]string
	lastAdapterCount uint8
	lastVolumes      [collector.MaxDiskVolumes]string
	lastVolumeCount  uint8
	lastGPUs         [collector.MaxGPUs]settings.GPUOption
	lastGPUCount     uint8

	// Cross-goroutine launch/lifecycle synchronization for single-instance
	// notifications that may arrive before Start completes or during Shutdown.
	launchMu            sync.Mutex
	launchRuntime       Runtime
	pendingSecondLaunch bool

	started      atomic.Bool
	quitting     atomic.Bool
	shutdownOnce sync.Once
	shutdownErr  error
}

// NewCoordinator constructs an unstarted [Coordinator] with pre-allocated
// UI-thread store, mailbox, and bound wakeup callbacks.
func NewCoordinator(opts Options) *Coordinator {
	c := &Coordinator{
		opts:        opts,
		logger:      opts.Logger,
		platformMgr: opts.Platform,
		autoStart:   opts.AutoStart,
		store:       NewMetricsStore(),
		mailbox:     collector.NewSnapshotMailbox(),
		procMailbox: collector.NewProcessMailbox(),
	}
	c.drainFn = c.drainMailbox
	c.secondLaunchFn = c.handleSecondLaunchUI
	c.openSettingsFn = c.OpenSettings
	c.closePanelFn = c.closePanelFromUI
	c.widgetOpsFn = c.runScheduledWidgetOps
	c.nativeAppearanceFn = c.applyDeferredNativeAppearance
	return c
}

// Start initializes Murmur on Viva's UI main thread: loads and reconciles
// configuration, opens the hidden event-loop keeper window (required by Viva
// v0.6.10 because StatusItem alone does not keep RunApplication alive when 0
// windows are open on Windows or macOS), attaches the status item, restores
// enabled desktop widgets, and launches the background metrics sampler.
func (c *Coordinator) Start(rt Runtime) error {
	if rt == nil {
		return ErrNilRuntime
	}
	if !c.started.CompareAndSwap(false, true) {
		return ErrAlreadyStarted
	}
	c.runtime = rt

	cfg := c.loadInitialConfig()
	c.cfg = cfg
	c.reconcileAutoStartStartup()

	detectLang := c.opts.DetectSystemLanguage
	if detectLang == nil {
		detectLang = platform.DetectSystemLanguage
	}
	c.systemLang = detectLang()
	c.catalog = i18n.Resolve(c.cfg.Language, c.systemLang)

	// Viva v0.6.10 exits RunApplication on both Windows (application.windows == 0)
	// and macOS (viva_application_windows.count == 0) whenever zero windows exist,
	// and requires at least one OpenWindow during startup (else ErrNoWindows).
	// A 1x1 transparent, immediately hidden WindowNotification keeps the native
	// loop alive with zero taskbar/Alt+Tab presence, zero focus theft, and zero
	// steady-state GPU redraws even when all desktop widgets are disabled.
	// Its Invalidator + OnWake also provides the 0-alloc 1 Hz wake path.
	keeperInv := new(vivaapp.Invalidator)
	keeper, err := rt.OpenWindow(vivaapp.Config{
		Title:       keeperWindowTitle,
		Width:       1,
		Height:      1,
		MinWidth:    1,
		MinHeight:   1,
		WindowMode:  vivaapp.WindowNotification,
		Transparent: true,
		ClearColor:  vivaapp.Color{},
		Invalidator: keeperInv,
		OnWake:      c.drainFn,
		OnCloseRequest: func(allow func()) {
			// The keeper is a hidden 1x1 tool window, so WM_CLOSE only arrives
			// from OS logoff/shutdown or an explicit system close. Trigger
			// graceful teardown and allow close so OS shutdown is never blocked.
			c.RequestQuit()
			allow()
		},
	}, nil)
	if err != nil {
		c.runtime = nil
		c.started.Store(false)
		return fmt.Errorf("app: open keep-alive window: %w", err)
	}
	keeper.Hide()
	c.keeperWin = keeper
	c.keeperInv = keeperInv
	c.wake.Store(&wakeTarget{rt: rt, inv: keeperInv})

	c.saver = c.newConfigSaver()

	c.panelView = panel.New(panel.Actions{
		OnOpenSettings:        c.postOpenSettings,
		OnClose:               c.postClosePanel,
		OnTabChange:           c.onPanelTabChange,
		OnSelectNIC:           c.onPanelSelectNIC,
		OnSelectNetUnit:       c.onPanelSelectNetUnit,
		OnSelectPrimaryVolume: c.onPanelSelectPrimaryVolume,
		OnSelectGPU:           c.onPanelSelectGPU,
	})
	c.panelView.SetCatalog(c.catalog)
	c.panelView.SetNetUnit(c.cfg.NetUnit)
	c.panelView.SetPinnedNIC(c.cfg.PinnedNIC)
	c.panelView.SetPinnedGPU(c.cfg.PinnedGPU)

	c.settingsView = settings.New(c.cfg, settings.Callbacks{
		OnChange:               c.onSettingsChange,
		OnResetWidgetPositions: c.onSettingsResetWidgetPositions,
		OnSnapWidgetCorner:     c.onSettingsSnapWidgetCorner,
		OnToggleAutoStart:      c.onSettingsToggleAutoStart,
	})
	c.settingsView.SetCatalog(c.catalog)
	if c.autoStart != nil {
		c.settingsView.SetAutoStartSupported(c.autoStart.Supported())
	}
	c.settingsView.SetAutoStart(c.cfg.AutoStart)

	c.widgetMgr = widget.NewManager(widget.Options{
		Opener:               runtimeWidgetOpener{rt: rt},
		Platform:             c.platformMgr,
		PositionDebounce:     c.opts.PositionDebounce,
		OnPositionChanged:    c.onWidgetPositionChanged,
		OnError:              c.onWidgetError,
		PreferOpaqueSurfaces: c.opts.PreferOpaqueSurfaces,
	})
	c.widgetMgr.SetCatalog(c.catalog)
	c.widgetMgr.SetNetUnit(c.cfg.NetUnit)

	// Apply initial theme and native appearance BEFORE registering the KVO
	// appearance observer so startup pinning cannot re-enter the watcher.
	c.applyThemeMode(c.cfg.Theme, false)

	if watcher, ok := rt.(appearanceWatcher); ok {
		c.stopAppearanceWatch = watcher.WatchSystemAppearance(func() {
			if c.quitting.Load() {
				return
			}
			if c.widgetMgr != nil {
				c.widgetMgr.RefreshAppearance()
			}
			if c.cfg.Theme == model.ThemeAuto {
				sys := vivaapp.AppearanceUnknown
				if provider, ok := c.runtime.(appearanceProvider); ok {
					sys = provider.SystemAppearance()
				}
				c.syncSurfaceTheme(resolveDarkMode(c.cfg.Theme, sys))
			}
		})
	}

	c.trayCtrl = tray.NewController(nil, c.cfg.TrayStyle, c.cfg.WidgetsLocked, tray.Callbacks{
		OnTogglePanel:  c.TogglePanel,
		OnStyleChange:  c.onTrayStyleChange,
		OnToggleLock:   c.onTrayToggleLock,
		OnOpenSettings: c.OpenSettings,
		OnQuit:         c.RequestQuit,
	})
	c.trayCtrl.SetCatalog(c.catalog)
	c.trayCtrl.SetNetUnit(c.cfg.NetUnit)

	c.hasStatusItem = false
	statusCfg := c.trayCtrl.StatusItemConfig(c.cfg.TrayStyle, collector.Snapshot{})
	sink, statusErr := rt.AddStatusItem(statusCfg)
	if statusErr != nil {
		c.logWarn("status item unavailable", slog.Any("err", statusErr))
	} else if sink != nil {
		c.trayCtrl.Attach(sink)
		c.hasStatusItem = true
	}

	if err := c.widgetMgr.SyncConfig(c.cfg); err != nil {
		c.logWarn("initial widget sync incomplete", slog.Any("err", err))
	}
	c.hydrateOpenWidgets()

	// If no status area is available and no desktop widgets are visible, open
	// Preferences so the user has an interactive window.
	if !c.hasStatusItem && c.widgetMgr.OpenCount() == 0 {
		c.OpenSettings()
	}

	if !c.opts.DisableSampler {
		samplerCfg := c.opts.SamplerConfig
		samplerCfg.Interval = c.cfg.SampleInterval()
		samplerCfg.PinnedInterface = c.cfg.PinnedNIC
		samplerCfg.PrimaryVolume = c.cfg.PrimaryVolume
		samplerCfg.PinnedGPU = c.cfg.PinnedGPU
		samplerCfg.Mailbox = c.mailbox
		samplerCfg.ProcessMailbox = c.procMailbox
		samplerCfg.OnSample = c.onSample
		samplerCfg.OnProcessSample = c.onProcessSample
		if samplerCfg.Logger == nil {
			samplerCfg.Logger = c.logger
		}
		c.sampler = collector.NewSampler(samplerCfg)
		c.syncGPUActive()
		samplerCtx, cancel := context.WithCancel(context.Background())
		c.samplerCancel = cancel
		c.samplerWG.Go(func() {
			c.sampler.Run(samplerCtx)
		})
	}

	c.launchMu.Lock()
	c.launchRuntime = rt
	pendingLaunch := c.pendingSecondLaunch
	c.pendingSecondLaunch = false
	c.launchMu.Unlock()
	if pendingLaunch {
		rt.Post(c.secondLaunchFn)
	}

	return nil
}

// Config returns a deep copy of the active UI-thread configuration.
func (c *Coordinator) Config() config.Config {
	return c.cfg.Clone()
}

// Catalog returns the currently active UI localization catalog, defaulting to
// [i18n.EN] before [Coordinator.Start].
func (c *Coordinator) Catalog() *i18n.Catalog {
	if c.catalog == nil {
		return i18n.Default()
	}
	return c.catalog
}

// Store returns Murmur's UI-thread [MetricsStore].
func (c *Coordinator) Store() *MetricsStore {
	return c.store
}

// Mailbox returns Murmur's zero-allocation cross-thread [collector.SnapshotMailbox].
func (c *Coordinator) Mailbox() *collector.SnapshotMailbox {
	return c.mailbox
}

// ProcessMailbox returns Murmur's zero-allocation cross-thread
// [collector.ProcessMailbox] for demand-gated top-process updates.
func (c *Coordinator) ProcessMailbox() *collector.ProcessMailbox {
	return c.procMailbox
}

// Tray returns Murmur's taskbar [tray.Controller] after [Coordinator.Start].
func (c *Coordinator) Tray() *tray.Controller {
	return c.trayCtrl
}

// Panel returns Murmur's details popup [panel.Panel] after [Coordinator.Start].
func (c *Coordinator) Panel() *panel.Panel {
	return c.panelView
}

// Widgets returns Murmur's desktop [widget.Manager] after [Coordinator.Start].
func (c *Coordinator) Widgets() *widget.Manager {
	return c.widgetMgr
}

// Settings returns Murmur's preferences [settings.Settings] after
// [Coordinator.Start].
func (c *Coordinator) Settings() *settings.Settings {
	return c.settingsView
}

// Sampler returns Murmur's background [collector.Sampler], or nil when
// [Options.DisableSampler] is set or before [Coordinator.Start].
func (c *Coordinator) Sampler() *collector.Sampler {
	return c.sampler
}

// PublishSnapshot publishes snap into the coordinator's mailbox and schedules
// a coalesced UI-thread wakeup without allocating per-tick closures. Safe to
// call concurrently from any goroutine at any point in the lifecycle.
func (c *Coordinator) PublishSnapshot(snap *collector.Snapshot) {
	if snap == nil || c.quitting.Load() {
		return
	}
	c.mailbox.Publish(snap)
	c.onSample(snap)
}

// PublishProcesses publishes a demand-gated top-process snapshot into the
// coordinator's process mailbox and schedules a coalesced UI-thread wakeup.
// Safe to call concurrently from any goroutine.
func (c *Coordinator) PublishProcesses(ps *collector.ProcessSnapshot) {
	if ps == nil || c.quitting.Load() {
		return
	}
	c.procMailbox.Publish(ps)
	c.onProcessSample(ps)
}

// HandleSecondLaunch is safe to pass directly to
// [github.com/vivaui/viva/app/singleinstance.SingleInstance]. It schedules a
// UI-thread wakeup that focuses the open Preferences or Details Panel window,
// or opens the Details Panel when neither is open. If invoked before
// [Coordinator.Start] completes, the wakeup is deferred until startup finishes.
func (c *Coordinator) HandleSecondLaunch(_ []string) {
	if c.quitting.Load() {
		return
	}
	c.launchMu.Lock()
	rt := c.launchRuntime
	if rt == nil {
		c.pendingSecondLaunch = true
		c.launchMu.Unlock()
		return
	}
	c.launchMu.Unlock()
	rt.Post(c.secondLaunchFn)
}

// TogglePanel opens the tray-anchored detail popup panel when closed, or
// closes it when already open. Must run on Viva's UI main thread.
func (c *Coordinator) TogglePanel(anchor vivaapp.StatusAnchor) {
	if c.quitting.Load() || c.runtime == nil || c.panelView == nil {
		return
	}
	if c.panelOpen() {
		c.closePanel()
		return
	}
	c.openPanel(anchor)
}

// OpenSettings opens Murmur's single Preferences window or raises/focuses it
// when already open, reconciling OS auto-start state before display. Must run
// on Viva's UI main thread.
func (c *Coordinator) OpenSettings() {
	if c.quitting.Load() || c.runtime == nil || c.settingsView == nil {
		return
	}

	c.reconcileAutoStart()

	if c.settingsOpen() {
		c.settingsWin.Show()
		return
	}

	c.settingsView.SetConfig(c.cfg)
	c.settingsView.SetAvailableAdapters(c.lastAdapters[:c.lastAdapterCount])
	c.settingsView.SetAvailableVolumes(c.lastVolumes[:c.lastVolumeCount])
	c.settingsView.SetAvailableGPUs(c.lastGPUs[:c.lastGPUCount])
	if c.autoStart != nil {
		c.settingsView.SetAutoStartSupported(c.autoStart.Supported())
	}
	c.settingsView.SetAutoStart(c.cfg.AutoStart)

	inv := new(vivaapp.Invalidator)
	seq := c.settingsSeq + 1
	c.settingsSeq = seq

	winCfg := c.settingsView.WindowConfig(inv, nil, func() {
		c.handleSettingsClosed(seq)
	})
	prevActivate := winCfg.OnActivate
	winCfg.OnActivate = func() {
		c.reconcileAutoStart()
		if prevActivate != nil {
			prevActivate()
		}
	}

	win, err := c.runtime.OpenWindow(winCfg, nil)
	if err != nil {
		c.logWarn("open preferences window failed", slog.Any("err", err))
		return
	}
	if win == nil {
		return
	}
	if c.settingsSeq != seq {
		if !win.Closed() {
			win.Close()
		}
		return
	}
	c.settingsWin = win
	c.syncGPUActive()
}

func (c *Coordinator) clearSavedWidgetPositions() bool {
	clearedAny := false
	if c.cfg.WidgetPosition.HasPosition || c.cfg.WidgetPosition.X != 0 || c.cfg.WidgetPosition.Y != 0 {
		c.cfg.WidgetPosition = config.WidgetPosition{}
		clearedAny = true
	}
	for _, id := range model.AllWidgetIDs() {
		placement := c.cfg.Widgets[id]
		if placement.HasPosition || placement.X != 0 || placement.Y != 0 {
			placement.X = 0
			placement.Y = 0
			placement.HasPosition = false
			c.cfg.Widgets[id] = placement
			clearedAny = true
		}
	}
	return clearedAny
}

// ResetWidgetPositions clears saved widget coordinates across configuration,
// preferences, and open desktop widgets, reopening active widgets at OS default
// placement and persisting any config changes asynchronously. Must run on
// Viva's UI main thread.
func (c *Coordinator) ResetWidgetPositions() error {
	if c.quitting.Load() {
		return nil
	}
	clearedAny := c.clearSavedWidgetPositions()
	if clearedAny && c.settingsView != nil {
		c.settingsView.SetConfig(c.cfg)
		c.settingsView.SetAvailableAdapters(c.lastAdapters[:c.lastAdapterCount])
		c.settingsView.SetAvailableVolumes(c.lastVolumes[:c.lastVolumeCount])
		c.settingsView.SetAvailableGPUs(c.lastGPUs[:c.lastGPUCount])
	}
	var err error
	if c.widgetMgr != nil {
		c.primeWidgetSnapshot()
		err = c.widgetMgr.ResetPositions()
		c.hydrateOpenWidgets()
		c.syncGPUActive()
	}
	if clearedAny {
		c.persistConfig()
	}
	return err
}

// ReattachShellOwners re-applies desktop shell ownership and bottom Z-order
// across all open desktop widgets (for example after Explorer restarts). Must
// run on Viva's UI main thread.
func (c *Coordinator) ReattachShellOwners() error {
	if c.quitting.Load() || c.widgetMgr == nil {
		return nil
	}
	return c.widgetMgr.ReattachShellOwners()
}

// FlushConfig waits for all pending asynchronous configuration saves to finish
// on disk.
func (c *Coordinator) FlushConfig(ctx context.Context) error {
	if c.saver == nil {
		return nil
	}
	return c.saver.Flush(ctx)
}

// RequestQuit triggers a graceful shutdown and exits Viva's event loop. Must
// run on Viva's UI main thread.
func (c *Coordinator) RequestQuit() {
	_ = c.Shutdown()
}

// Shutdown stops the background sampler, flushes pending widget positions,
// closes all open windows, removes the status item, flushes and closes the
// async config saver, and signals Viva's event loop to exit. Must run on Viva's
// UI main thread (while the event loop is active) or before [Coordinator.Start].
// Shutdown is idempotent.
func (c *Coordinator) Shutdown() error {
	c.shutdownOnce.Do(func() {
		c.quitting.Store(true)
		c.wake.Store(nil)
		c.nativeAppearancePosted = false
		c.widgetOpsPosted = false
		c.widgetSyncNeeded = false
		c.widgetResetNeeded = false
		c.widgetSnapCorner = 0

		c.launchMu.Lock()
		rt := c.launchRuntime
		c.launchRuntime = nil
		c.pendingSecondLaunch = false
		c.launchMu.Unlock()

		// 1. Stop background sampler and system appearance watcher before closing
		//    UI state so no further callbacks publish or wake the loop.
		if c.samplerCancel != nil {
			c.samplerCancel()
		}
		c.samplerWG.Wait()
		if c.sampler != nil {
			if err := c.sampler.Close(); err != nil {
				c.logWarn("close sampler failed", slog.Any("err", err))
			}
		}
		if c.stopAppearanceWatch != nil {
			c.stopAppearanceWatch()
			c.stopAppearanceWatch = nil
		}

		// 2. Close desktop widgets first so any unsaved drag coordinates flush
		//    through onWidgetPositionChanged into ConfigSaver before it closes.
		if c.widgetMgr != nil {
			c.widgetMgr.CloseAll()
		}

		// 3. Close transient and host windows.
		c.closePanel()
		c.closeSettings()
		c.closeKeeper()

		// 4. Remove OS status item cleanly.
		if c.trayCtrl != nil {
			c.trayCtrl.Close()
		}

		// 5. Flush and close the background config saver.
		if c.saver != nil {
			c.shutdownErr = c.saver.Close()
		}

		// 6. End Viva's event loop if running.
		if rt == nil {
			rt = c.runtime
		}
		if rt != nil {
			rt.Quit()
		}
	})
	return c.shutdownErr
}

// ShutdownBackground performs safe non-UI teardown after Viva's native event
// loop has already exited (stopping the background sampler and flushing/closing
// [ConfigSaver] without touching native windows or status items). If
// [Coordinator.Shutdown] already ran during the event loop, ShutdownBackground
// is a no-op returning the prior shutdown error.
func (c *Coordinator) ShutdownBackground() error {
	c.shutdownOnce.Do(func() {
		c.quitting.Store(true)
		c.wake.Store(nil)
		c.nativeAppearancePosted = false
		c.widgetOpsPosted = false
		c.widgetSyncNeeded = false
		c.widgetResetNeeded = false
		c.widgetSnapCorner = 0

		c.launchMu.Lock()
		c.launchRuntime = nil
		c.pendingSecondLaunch = false
		c.launchMu.Unlock()

		if c.samplerCancel != nil {
			c.samplerCancel()
		}
		c.samplerWG.Wait()
		if c.sampler != nil {
			if err := c.sampler.Close(); err != nil {
				c.logWarn("close sampler failed", slog.Any("err", err))
			}
		}

		if c.saver != nil {
			c.shutdownErr = c.saver.Close()
		}
	})
	return c.shutdownErr
}

func (c *Coordinator) loadInitialConfig() config.Config {
	var (
		cfg config.Config
		err error
	)
	switch {
	case c.opts.LoadConfig != nil:
		cfg, err = c.opts.LoadConfig()
	case c.opts.ConfigDir != "":
		cfg, err = config.Load(c.opts.ConfigDir)
	default:
		cfg = config.Default()
	}
	if err != nil {
		c.logWarn("failed to load configuration; using defaults", slog.Any("err", err))
		cfg = config.Default()
	}
	cfg.Normalize()
	return cfg
}

func (c *Coordinator) newConfigSaver() *ConfigSaver {
	onErr := func(err error) {
		c.logWarn("failed to persist configuration", slog.Any("err", err))
	}
	if c.opts.SaveConfig != nil {
		return NewConfigSaver(c.opts.SaveConfig, onErr)
	}
	return NewDirConfigSaver(c.opts.ConfigDir, onErr)
}

func (c *Coordinator) reconcileAutoStartStartup() {
	if c.autoStart == nil {
		return
	}
	if c.autoStart.Supported() {
		enabled, err := c.autoStart.Enabled()
		if err != nil {
			c.logWarn("failed to query OS auto-start state", slog.Any("err", err))
			return
		}
		c.cfg.AutoStart = enabled
		return
	}
	if err := c.autoStart.SetEnabled(c.cfg.AutoStart); err != nil {
		c.logWarn("failed to seed preview auto-start state", slog.Any("err", err))
	}
}

func (c *Coordinator) reconcileAutoStart() {
	if c.autoStart == nil || !c.autoStart.Supported() {
		return
	}
	enabled, err := c.autoStart.Enabled()
	if err != nil {
		c.logWarn("failed to query OS auto-start state", slog.Any("err", err))
		return
	}
	c.cfg.AutoStart = enabled
	if c.settingsView != nil {
		c.settingsView.SetAutoStart(enabled)
	}
}

func (c *Coordinator) onSample(_ *collector.Snapshot) {
	c.scheduleWake()
}

func (c *Coordinator) onProcessSample(_ *collector.ProcessSnapshot) {
	c.scheduleWake()
}

func (c *Coordinator) scheduleWake() {
	if c.quitting.Load() {
		return
	}
	if !c.wakePending.CompareAndSwap(false, true) {
		return
	}
	target := c.wake.Load()
	if target == nil {
		c.wakePending.Store(false)
		return
	}
	target.rt.Wake(target.inv)
}

func (c *Coordinator) drainMailbox() {
	// Clear wakePending BEFORE Consume so any concurrent Publish racing with
	// Consume either is observed by this Consume or triggers a fresh Wake.
	c.wakePending.Store(false)
	if c.quitting.Load() {
		return
	}
	if _, ok := c.mailbox.Consume(&c.scratch); ok {
		c.applySnapshot(&c.scratch)
	}
	if _, ok := c.procMailbox.Consume(&c.procScratch); ok {
		c.applyProcesses(&c.procScratch)
	}
}

func (c *Coordinator) applySnapshot(snap *collector.Snapshot) {
	c.store.Ingest(snap)
	c.syncTopologyToSettings(snap)

	if c.trayCtrl != nil {
		if _, err := c.trayCtrl.Update(*snap); err != nil {
			c.logWarn("tray update failed", slog.Any("err", err))
		}
	}

	if c.panelView != nil && c.panelView.Open() {
		if c.panelView.ApplyHistories(snap, c.store.PanelHistoryViews()) && c.panelInv != nil {
			c.panelInv.Invalidate()
		}
	}

	if c.widgetMgr != nil && c.widgetMgr.OpenCount() > 0 {
		c.widgetMgr.Apply(snap)
	}
}

func (c *Coordinator) syncTopologyToSettings(snap *collector.Snapshot) {
	adapters := snap.Network.Adapters()
	adaptersChanged := len(adapters) != int(c.lastAdapterCount)
	if !adaptersChanged {
		for i, name := range adapters {
			if c.lastAdapters[i] != name {
				adaptersChanged = true
				break
			}
		}
	}
	if adaptersChanged {
		n := copy(c.lastAdapters[:], adapters)
		if n < int(c.lastAdapterCount) {
			clear(c.lastAdapters[n:c.lastAdapterCount])
		}
		c.lastAdapterCount = uint8(n)
		if c.settingsView != nil {
			c.settingsView.SetAvailableAdapters(c.lastAdapters[:n])
		}
	}

	vols := snap.Disk.ActiveVolumes()
	volsChanged := len(vols) != int(c.lastVolumeCount)
	if !volsChanged {
		for i := range vols {
			if c.lastVolumes[i] != vols[i].Mount {
				volsChanged = true
				break
			}
		}
	}
	if volsChanged {
		n := min(len(vols), len(c.lastVolumes))
		for i := range n {
			c.lastVolumes[i] = vols[i].Mount
		}
		if n < int(c.lastVolumeCount) {
			clear(c.lastVolumes[n:c.lastVolumeCount])
		}
		c.lastVolumeCount = uint8(n)
		if c.settingsView != nil {
			c.settingsView.SetAvailableVolumes(c.lastVolumes[:n])
		}
	}

	gpus := snap.GPU.ActiveAdapters()
	gpusChanged := len(gpus) != int(c.lastGPUCount)
	if !gpusChanged {
		for i := range gpus {
			if c.lastGPUs[i].ID != gpus[i].ID || c.lastGPUs[i].Name != gpus[i].Name {
				gpusChanged = true
				break
			}
		}
	}
	if gpusChanged {
		n := min(len(gpus), len(c.lastGPUs))
		for i := range n {
			c.lastGPUs[i] = settings.GPUOption{ID: gpus[i].ID, Name: gpus[i].Name}
		}
		if n < int(c.lastGPUCount) {
			clear(c.lastGPUs[n:c.lastGPUCount])
		}
		c.lastGPUCount = uint8(n)
		if c.settingsView != nil {
			c.settingsView.SetAvailableGPUs(c.lastGPUs[:n])
		}
	}
}

func (c *Coordinator) applyProcesses(ps *collector.ProcessSnapshot) {
	if c.panelView == nil || !c.panelView.Open() {
		return
	}
	if c.panelView.ApplyProcesses(ps) && c.panelInv != nil {
		c.panelInv.Invalidate()
	}
}

func (c *Coordinator) syncProcessSampling(triggerImmediate bool) {
	if c.sampler == nil {
		return
	}
	panelOpen := c.panelView != nil && c.panelView.Open()
	tab := panel.TabAll
	if panelOpen {
		tab = c.panelView.Tab()
	}
	enabled := panelOpen && tab.NeedsProcesses()
	c.sampler.SetGPUProcessSampling(enabled && tab == panel.TabGPU)
	c.sampler.SetProcessSampling(enabled)
	if enabled && triggerImmediate {
		c.sampler.TriggerProcessSample()
	}
}

func (c *Coordinator) syncGPUActive() {
	if c.sampler == nil {
		return
	}
	gpuWidgetVisible := c.widgetMgr != nil && c.widgetMgr.IsGPUVisible()
	c.sampler.SetGPUActive(c.panelOpen() || gpuWidgetVisible || c.settingsOpen())
}

func (c *Coordinator) clearCachedProcesses() {
	// Discard any unread snapshot published before panel close or tab leave.
	_, _ = c.procMailbox.Consume(&c.procScratch)
	c.procScratch = collector.ProcessSnapshot{}
	if c.panelView != nil {
		c.panelView.ClearProcesses()
	}
}

func (c *Coordinator) onPanelTabChange(tab panel.Tab) {
	if c.quitting.Load() {
		return
	}
	if !tab.NeedsProcesses() {
		c.clearCachedProcesses()
	}
	c.syncProcessSampling(tab.NeedsProcesses())
	if c.panelView != nil && c.panelView.Open() && c.panelInv != nil {
		c.panelInv.Invalidate()
	}
}

func (c *Coordinator) panelOpen() bool {
	return (c.panelView != nil && c.panelView.Open()) || (c.panelWin != nil && !c.panelWin.Closed())
}

func (c *Coordinator) settingsOpen() bool {
	return c.settingsWin != nil && !c.settingsWin.Closed()
}

func (c *Coordinator) quitIfNoVisibleSurfaceWithoutTray() {
	if c.hasStatusItem || c.quitting.Load() {
		return
	}
	if c.settingsOpen() || c.panelOpen() {
		return
	}
	if c.widgetMgr != nil && c.widgetMgr.OpenCount() > 0 {
		return
	}
	// Without a status area icon, closing the last visible window would leave
	// an unreachable hidden keeper process alive; exit cleanly instead.
	c.RequestQuit()
}

func (c *Coordinator) openPanel(anchor vivaapp.StatusAnchor) {
	c.panelView.SetOpen(true)
	c.panelView.SetNetUnit(c.cfg.NetUnit)
	c.panelView.SetPinnedNIC(c.cfg.PinnedNIC)
	c.panelView.SetPinnedGPU(c.cfg.PinnedGPU)
	c.clearCachedProcesses()
	if snap, ok := c.store.Latest(); ok {
		c.panelView.ApplyHistories(snap, c.store.PanelHistoryViews())
	}

	inv := new(vivaapp.Invalidator)
	seq := c.panelSeq + 1
	c.panelSeq = seq
	c.panelInv = inv

	winCfg := c.panelView.WindowConfig(anchor, inv, nil, func() {
		c.handlePanelClosed(seq)
	})
	win, err := c.runtime.OpenWindow(winCfg, nil)
	if err != nil {
		c.panelView.SetOpen(false)
		if c.panelSeq == seq {
			c.panelInv = nil
		}
		c.syncProcessSampling(false)
		c.syncGPUActive()
		c.logWarn("open details panel failed", slog.Any("err", err))
		return
	}
	if win == nil {
		c.panelView.SetOpen(false)
		if c.panelSeq == seq {
			c.panelInv = nil
		}
		c.syncProcessSampling(false)
		c.syncGPUActive()
		return
	}
	if c.panelSeq != seq || !c.panelView.Open() {
		if !win.Closed() {
			win.Close()
		}
		c.syncProcessSampling(false)
		c.syncGPUActive()
		return
	}
	c.panelWin = win
	c.syncProcessSampling(true)
	c.syncGPUActive()
}

func (c *Coordinator) closePanel() {
	win := c.panelWin
	c.panelSeq++
	c.panelWin = nil
	c.panelInv = nil
	if c.panelView != nil {
		c.panelView.SetOpen(false)
	}
	c.syncProcessSampling(false)
	c.syncGPUActive()
	c.clearCachedProcesses()
	if win != nil && !win.Closed() {
		win.Close()
	}
}

func (c *Coordinator) handlePanelClosed(seq uint64) {
	if c.panelSeq != seq {
		return
	}
	c.panelSeq++
	c.panelWin = nil
	c.panelInv = nil
	if c.panelView != nil {
		c.panelView.SetOpen(false)
	}
	c.syncProcessSampling(false)
	c.syncGPUActive()
	c.clearCachedProcesses()
	c.quitIfNoVisibleSurfaceWithoutTray()
}

func (c *Coordinator) closeSettings() {
	win := c.settingsWin
	c.settingsSeq++
	c.settingsWin = nil
	c.syncGPUActive()
	if win != nil && !win.Closed() {
		win.Close()
	}
}

func (c *Coordinator) handleSettingsClosed(seq uint64) {
	if c.settingsSeq != seq {
		return
	}
	c.settingsSeq++
	c.settingsWin = nil
	c.syncGPUActive()
	c.quitIfNoVisibleSurfaceWithoutTray()
}

func (c *Coordinator) closeKeeper() {
	win := c.keeperWin
	c.keeperWin = nil
	c.keeperInv = nil
	if win != nil && !win.Closed() {
		win.Close()
	}
}

func (c *Coordinator) postOpenSettings() {
	if c.quitting.Load() || c.runtime == nil {
		return
	}
	// Defer opening Settings to the next UI loop turn so Panel's button-click
	// paint pass finishes cleanly before Settings activates and dismisses Panel.
	c.runtime.Post(c.openSettingsFn)
}

func (c *Coordinator) postClosePanel() {
	if c.quitting.Load() || c.runtime == nil {
		return
	}
	// Defer closing Panel to the next UI loop turn so Panel's Escape shortcut
	// paint pass finishes cleanly before native window teardown runs.
	c.runtime.Post(c.closePanelFn)
}

func (c *Coordinator) closePanelFromUI() {
	if c.quitting.Load() || !c.panelOpen() {
		return
	}
	c.closePanel()
	c.quitIfNoVisibleSurfaceWithoutTray()
}

func (c *Coordinator) scheduleWidgetOps(syncCfg, resetPos bool) {
	if c.quitting.Load() || c.widgetMgr == nil || c.runtime == nil {
		return
	}
	if syncCfg {
		c.widgetSyncNeeded = true
	}
	if resetPos {
		c.widgetResetNeeded = true
		c.widgetSnapCorner = 0
	}
	if c.widgetOpsPosted || (!c.widgetSyncNeeded && !c.widgetResetNeeded && !c.widgetSnapCorner.Valid()) {
		return
	}
	c.widgetOpsPosted = true
	c.runtime.Post(c.widgetOpsFn)
}

func (c *Coordinator) runScheduledWidgetOps() {
	syncCfg := c.widgetSyncNeeded
	resetPos := c.widgetResetNeeded
	snapCorner := c.widgetSnapCorner
	c.widgetOpsPosted = false
	c.widgetSyncNeeded = false
	c.widgetResetNeeded = false
	c.widgetSnapCorner = 0
	if c.quitting.Load() || c.widgetMgr == nil {
		return
	}
	if syncCfg {
		c.primeWidgetSnapshot()
		if err := c.widgetMgr.SyncConfig(c.cfg); err != nil {
			c.logWarn("sync widgets from preferences failed", slog.Any("err", err))
		}
	}
	if resetPos {
		c.primeWidgetSnapshot()
		if err := c.widgetMgr.ResetPositions(); err != nil {
			c.logWarn("reset widget positions failed", slog.Any("err", err))
		}
	}
	if snapCorner.Valid() {
		c.primeWidgetSnapshot()
		pos, err := c.widgetMgr.SnapToCorner(snapCorner)
		if err != nil {
			c.logWarn("snap widget to corner failed", slog.Any("err", err))
		}
		if pos.HasPosition {
			c.clearSavedWidgetPositions()
			c.cfg.WidgetPosition = pos
			if c.settingsView != nil {
				c.settingsView.SetWidgetPositionForCorner(pos, snapCorner)
			}
			c.persistConfig()
		}
	}
	if syncCfg || resetPos || snapCorner.Valid() {
		c.hydrateOpenWidgets()
		c.syncGPUActive()
	}
}

func (c *Coordinator) handleSecondLaunchUI() {
	if c.quitting.Load() || c.runtime == nil {
		return
	}
	if c.settingsOpen() {
		c.settingsWin.Show()
		return
	}
	if c.panelWin != nil && !c.panelWin.Closed() {
		c.panelWin.Show()
		return
	}
	if c.panelView != nil {
		c.openPanel(vivaapp.StatusAnchor{})
		if c.panelWin != nil {
			return
		}
	}
	c.OpenSettings()
}

func (c *Coordinator) onTrayStyleChange(style model.TrayStyle) {
	if c.quitting.Load() || !style.Valid() || c.cfg.TrayStyle == style {
		return
	}
	c.cfg.TrayStyle = style
	if c.settingsView != nil {
		c.settingsView.SetConfig(c.cfg)
		c.settingsView.SetAvailableAdapters(c.lastAdapters[:c.lastAdapterCount])
		c.settingsView.SetAvailableVolumes(c.lastVolumes[:c.lastVolumeCount])
		c.settingsView.SetAvailableGPUs(c.lastGPUs[:c.lastGPUCount])
	}
	c.persistConfig()
}

// onTrayToggleLock handles native status-item MenuItem.OnSelect callbacks,
// which Viva dispatches after menu dismissal (outside any Page.View paint
// pass), so click-through state can safely sync to widget windows immediately.
//
// It MUST NOT be called from inside a Viva Page.View paint/click pass; any
// in-paint caller must defer native widget style mutations to the next UI turn
// via scheduleWidgetOps rather than re-entering paint.
func (c *Coordinator) onTrayToggleLock(locked bool) {
	if c.quitting.Load() || c.cfg.WidgetsLocked == locked {
		return
	}
	c.cfg.WidgetsLocked = locked
	if c.widgetMgr != nil {
		if err := c.widgetMgr.SetLocked(locked); err != nil {
			c.logWarn("update widget click-through lock failed", slog.Any("err", err))
		}
	}
	if c.settingsView != nil {
		c.settingsView.SetConfig(c.cfg)
		c.settingsView.SetAvailableAdapters(c.lastAdapters[:c.lastAdapterCount])
		c.settingsView.SetAvailableVolumes(c.lastVolumes[:c.lastVolumeCount])
		c.settingsView.SetAvailableGPUs(c.lastGPUs[:c.lastGPUCount])
	}
	c.persistConfig()
}

func (c *Coordinator) onSettingsChange(nextCfg config.Config) {
	if c.quitting.Load() {
		return
	}
	next := nextCfg.Clone()
	next.Normalize()

	prev := c.cfg
	if next.Equal(prev) {
		return
	}

	styleChanged := next.TrayStyle != prev.TrayStyle
	langChanged := next.Language != prev.Language
	themeChanged := next.Theme != prev.Theme
	netUnitChanged := next.NetUnit != prev.NetUnit
	nicChanged := next.PinnedNIC != prev.PinnedNIC
	volChanged := next.PrimaryVolume != prev.PrimaryVolume
	gpuChanged := next.PinnedGPU != prev.PinnedGPU
	lockChanged := next.WidgetsLocked != prev.WidgetsLocked
	intervalChanged := next.SampleIntervalMS != prev.SampleIntervalMS
	widgetVisibleChanged := next.WidgetVisible != prev.WidgetVisible
	widgetLayoutChanged := next.WidgetLayout != prev.WidgetLayout
	widgetPosChanged := next.WidgetPosition != prev.WidgetPosition
	widgetsChanged := !maps.Equal(next.Widgets, prev.Widgets)
	enablementChanged := widgetEnablementChanged(prev.Widgets, next.Widgets)

	c.cfg = next

	if langChanged {
		if nextCat := i18n.Resolve(next.Language, c.systemLang); nextCat != c.catalog {
			c.applyCatalog(nextCat)
		}
	}
	if themeChanged {
		c.applyThemeMode(next.Theme, true)
	}

	if netUnitChanged {
		c.applyNetUnit(next.NetUnit)
	}
	if nicChanged {
		if c.panelView != nil {
			c.panelView.SetPinnedNIC(next.PinnedNIC)
			if c.panelView.Open() && c.panelInv != nil {
				c.panelInv.Invalidate()
			}
		}
		if c.sampler != nil {
			c.sampler.SetPinnedInterface(next.PinnedNIC)
		}
	}
	if volChanged && c.sampler != nil {
		c.sampler.SetPrimaryVolume(next.PrimaryVolume)
	}
	if gpuChanged {
		if c.panelView != nil {
			c.panelView.SetPinnedGPU(next.PinnedGPU)
			if c.panelView.Open() && c.panelInv != nil {
				c.panelInv.Invalidate()
			}
		}
		if c.sampler != nil {
			c.sampler.SetPinnedGPU(next.PinnedGPU)
			if c.panelView != nil && c.panelView.Open() && c.panelView.Tab() == panel.TabGPU {
				c.sampler.TriggerProcessSample()
			}
		}
	}

	if styleChanged && c.trayCtrl != nil {
		if err := c.trayCtrl.SetStyle(next.TrayStyle); err != nil {
			c.logWarn("update tray style failed", slog.Any("err", err))
		}
	}
	if lockChanged && c.trayCtrl != nil {
		c.trayCtrl.SetWidgetsLocked(next.WidgetsLocked)
	}
	if intervalChanged && c.sampler != nil {
		c.sampler.SetInterval(next.SampleInterval())
	}

	// Settings.resetWidgetPositions emits OnChange (clearing saved positions
	// only) immediately followed by OnResetWidgetPositions. Skip widget sync
	// here when only saved coordinates were cleared so the summary widget does
	// not close and reopen twice, and always defer window mutations out of
	// Viva's Page.View paint pass via scheduleWidgetOps.
	anyWidgetChanged := widgetVisibleChanged || widgetLayoutChanged || enablementChanged || lockChanged || widgetPosChanged || widgetsChanged
	onlyPositionsCleared := (widgetPosChanged || widgetsChanged) &&
		!widgetVisibleChanged && !widgetLayoutChanged && !enablementChanged && !lockChanged &&
		summaryPositionsClearedOnly(prev, next)
	if anyWidgetChanged && !onlyPositionsCleared {
		c.scheduleWidgetOps(true, false)
	}

	c.persistConfig()
}

func resolveDarkMode(mode model.ThemeMode, sys vivaapp.Appearance) bool {
	switch mode {
	case model.ThemeLight:
		return false
	case model.ThemeDark:
		return true
	default:
		return sys != vivaapp.AppearanceLight
	}
}

func nativeAppearanceFor(mode model.ThemeMode) vivaapp.Appearance {
	switch mode {
	case model.ThemeLight:
		return vivaapp.AppearanceLight
	case model.ThemeDark:
		return vivaapp.AppearanceDark
	default:
		return vivaapp.AppearanceUnknown
	}
}

func (c *Coordinator) syncSurfaceTheme(dark bool) {
	if c.panelView != nil {
		if c.panelView.SetDark(dark) && c.panelView.Open() && c.panelInv != nil {
			c.panelInv.Invalidate()
		}
	}
	if c.settingsView != nil {
		c.settingsView.SetDark(dark)
	}
	if c.widgetMgr != nil {
		c.widgetMgr.SetDark(dark)
	}
}

func (c *Coordinator) applyThemeMode(mode model.ThemeMode, deferNative bool) {
	sys := vivaapp.AppearanceUnknown
	provider, hasProvider := c.runtime.(appearanceProvider)
	if hasProvider {
		sys = provider.SystemAppearance()
	}
	c.syncSurfaceTheme(resolveDarkMode(mode, sys))

	if !hasProvider {
		return
	}
	if deferNative {
		if c.runtime != nil && !c.nativeAppearancePosted {
			c.nativeAppearancePosted = true
			c.runtime.Post(c.nativeAppearanceFn)
		}
		return
	}
	provider.SetNativeAppearance(nativeAppearanceFor(mode))
}

func (c *Coordinator) applyDeferredNativeAppearance() {
	c.nativeAppearancePosted = false
	if c.quitting.Load() {
		return
	}
	if provider, ok := c.runtime.(appearanceProvider); ok {
		provider.SetNativeAppearance(nativeAppearanceFor(c.cfg.Theme))
	}
}

func (c *Coordinator) applyCatalog(cat *i18n.Catalog) {
	if cat == nil {
		cat = i18n.Default()
	}
	c.catalog = cat
	if c.trayCtrl != nil {
		c.trayCtrl.SetCatalog(cat)
	}
	if c.panelView != nil {
		c.panelView.SetCatalog(cat)
		if c.panelView.Open() && c.panelInv != nil {
			c.panelInv.Invalidate()
		}
	}
	if c.widgetMgr != nil {
		c.widgetMgr.SetCatalog(cat)
	}
	if c.settingsView != nil {
		c.settingsView.SetCatalog(cat)
	}
}

func (c *Coordinator) applyNetUnit(unit model.NetUnit) {
	if !unit.Valid() {
		unit = model.NetUnitBytes
	}
	if c.trayCtrl != nil {
		c.trayCtrl.SetNetUnit(unit)
	}
	if c.panelView != nil {
		c.panelView.SetNetUnit(unit)
		if c.panelView.Open() && c.panelInv != nil {
			c.panelInv.Invalidate()
		}
	}
	if c.widgetMgr != nil {
		c.widgetMgr.SetNetUnit(unit)
	}
}

func (c *Coordinator) onPanelSelectNetUnit(unit model.NetUnit) {
	if c.quitting.Load() || !unit.Valid() || c.cfg.NetUnit == unit {
		return
	}
	c.cfg.NetUnit = unit
	c.applyNetUnit(unit)
	if c.settingsView != nil {
		c.settingsView.SetConfig(c.cfg)
	}
	c.persistConfig()
}

func (c *Coordinator) onPanelSelectNIC(name string) {
	if c.quitting.Load() {
		return
	}
	next := c.cfg.Clone()
	next.PinnedNIC = name
	next.Normalize()
	if c.cfg.PinnedNIC == next.PinnedNIC {
		return
	}
	c.cfg.PinnedNIC = next.PinnedNIC
	if c.panelView != nil {
		c.panelView.SetPinnedNIC(c.cfg.PinnedNIC)
		if c.panelView.Open() && c.panelInv != nil {
			c.panelInv.Invalidate()
		}
	}
	if c.sampler != nil {
		c.sampler.SetPinnedInterface(c.cfg.PinnedNIC)
	}
	if c.settingsView != nil {
		c.settingsView.SetConfig(c.cfg)
	}
	c.persistConfig()
}

func (c *Coordinator) onPanelSelectPrimaryVolume(mount string) {
	if c.quitting.Load() {
		return
	}
	next := c.cfg.Clone()
	next.PrimaryVolume = mount
	next.Normalize()
	if c.cfg.PrimaryVolume == next.PrimaryVolume {
		return
	}
	c.cfg.PrimaryVolume = next.PrimaryVolume
	if c.sampler != nil {
		c.sampler.SetPrimaryVolume(c.cfg.PrimaryVolume)
	}
	if c.settingsView != nil {
		c.settingsView.SetConfig(c.cfg)
	}
	c.persistConfig()
}

func (c *Coordinator) onPanelSelectGPU(id string) {
	if c.quitting.Load() {
		return
	}
	next := c.cfg.Clone()
	next.PinnedGPU = id
	next.Normalize()
	if c.cfg.PinnedGPU == next.PinnedGPU {
		return
	}
	c.cfg.PinnedGPU = next.PinnedGPU
	if c.panelView != nil {
		c.panelView.SetPinnedGPU(c.cfg.PinnedGPU)
		if c.panelView.Open() && c.panelInv != nil {
			c.panelInv.Invalidate()
		}
	}
	if c.sampler != nil {
		c.sampler.SetPinnedGPU(c.cfg.PinnedGPU)
		if c.panelView != nil && c.panelView.Open() && c.panelView.Tab() == panel.TabGPU {
			c.sampler.TriggerProcessSample()
		}
	}
	if c.settingsView != nil {
		c.settingsView.SetConfig(c.cfg)
		c.settingsView.SetAvailableAdapters(c.lastAdapters[:c.lastAdapterCount])
		c.settingsView.SetAvailableVolumes(c.lastVolumes[:c.lastVolumeCount])
		c.settingsView.SetAvailableGPUs(c.lastGPUs[:c.lastGPUCount])
	}
	c.persistConfig()
}

func (c *Coordinator) onSettingsResetWidgetPositions() {
	if c.quitting.Load() {
		return
	}
	clearedAny := c.clearSavedWidgetPositions()
	if clearedAny && c.settingsView != nil {
		c.settingsView.SetConfig(c.cfg)
		c.settingsView.SetAvailableAdapters(c.lastAdapters[:c.lastAdapterCount])
		c.settingsView.SetAvailableVolumes(c.lastVolumes[:c.lastVolumeCount])
		c.settingsView.SetAvailableGPUs(c.lastGPUs[:c.lastGPUCount])
	}
	if clearedAny {
		c.persistConfig()
	}
	c.scheduleWidgetOps(false, true)
}

func (c *Coordinator) onSettingsSnapWidgetCorner(corner model.WidgetCorner) {
	if c.quitting.Load() || !corner.Valid() {
		return
	}
	c.widgetSnapCorner = corner
	c.scheduleWidgetOps(false, false)
}

func (c *Coordinator) onSettingsToggleAutoStart(enabled bool) error {
	if c.quitting.Load() || c.autoStart == nil {
		return nil
	}
	return c.autoStart.SetEnabled(enabled)
}

func (c *Coordinator) onWidgetPositionChanged(x, y int) {
	if c.cfg.WidgetPosition.HasPosition && c.cfg.WidgetPosition.X == x && c.cfg.WidgetPosition.Y == y {
		return
	}
	c.cfg.WidgetPosition = config.WidgetPosition{
		X:           x,
		Y:           y,
		HasPosition: true,
	}

	// Keep Settings in sync so "Reset Positions" and subsequent unrelated
	// Settings edits observe dragged coordinates immediately without wiping an
	// active auto-start error banner.
	if !c.quitting.Load() && c.settingsView != nil {
		if c.settingsView.AutoStartError() != "" {
			c.settingsView.SetWidgetPosition(c.cfg.WidgetPosition)
		} else {
			c.settingsView.SetConfig(c.cfg)
			c.settingsView.SetAvailableAdapters(c.lastAdapters[:c.lastAdapterCount])
			c.settingsView.SetAvailableVolumes(c.lastVolumes[:c.lastVolumeCount])
			c.settingsView.SetAvailableGPUs(c.lastGPUs[:c.lastGPUCount])
		}
	}
	c.persistConfig()
}

func (c *Coordinator) onWidgetError(err error) {
	c.logWarn("desktop widget error", slog.Any("err", err))
}

func (c *Coordinator) primeWidgetSnapshot() {
	if c.widgetMgr == nil {
		return
	}
	if snap, ok := c.store.Latest(); ok {
		c.widgetMgr.PrimeSnapshot(*snap)
	}
}

func (c *Coordinator) hydrateOpenWidgets() {
	if c.widgetMgr == nil || c.widgetMgr.OpenCount() == 0 {
		return
	}
	if snap, ok := c.store.Latest(); ok {
		c.widgetMgr.Apply(snap)
	}
}

func (c *Coordinator) persistConfig() {
	if c.saver != nil {
		c.saver.Save(c.cfg)
	}
}

func (c *Coordinator) logWarn(msg string, attrs ...any) {
	if c.logger != nil {
		c.logger.Warn(msg, attrs...)
	}
}

func widgetEnablementChanged(a, b map[model.WidgetID]config.WidgetPlacement) bool {
	for _, id := range model.AllWidgetIDs() {
		if a[id].Enabled != b[id].Enabled {
			return true
		}
	}
	return false
}

func summaryPositionsClearedOnly(prev, next config.Config) bool {
	clearedAny := false
	if prev.WidgetPosition != next.WidgetPosition {
		if next.WidgetPosition.HasPosition || next.WidgetPosition.X != 0 || next.WidgetPosition.Y != 0 {
			return false
		}
		clearedAny = true
	}
	for _, id := range model.AllWidgetIDs() {
		p := prev.Widgets[id]
		n := next.Widgets[id]
		if p.Enabled != n.Enabled {
			return false
		}
		if p != n {
			if n.HasPosition || n.X != 0 || n.Y != 0 {
				return false
			}
			clearedAny = true
		}
	}
	return clearedAny
}
