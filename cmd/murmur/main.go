// Command murmur runs Murmur, a lightweight system status monitor built with
// Go and Viva.
package main

import (
	"io"
	"log/slog"
	"os"
	"runtime"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/app/singleinstance"

	murmurapp "murmur/internal/app"
	"murmur/internal/config"
	"murmur/internal/platform"
)

// Lock the initial goroutine to the OS main thread before main runs so macOS
// AppKit initializes on thread 0.
func init() {
	runtime.LockOSThread()
}

type singleInstanceClaim interface {
	Close()
}

type coordinatorRunner interface {
	Start(murmurapp.Runtime) error
	HandleSecondLaunch([]string)
	ShutdownBackground() error
}

type runDeps struct {
	defaultDir     func() (string, error)
	executable     func() (string, error)
	newDesktop     func() platform.WidgetWindowManager
	newAutoStart   func(appName, execPath string) platform.AutoStartManager
	newCoordinator func(murmurapp.Options) coordinatorRunner
	singleInstance func(id string, args []string, onLaunch func([]string)) (singleInstanceClaim, bool, error)
	runApplication func(start func(murmurapp.Runtime) error) error
	stderr         io.Writer
}

func defaultRunDeps() runDeps {
	return runDeps{
		defaultDir: config.DefaultDir,
		executable: os.Executable,
		newDesktop: func() platform.WidgetWindowManager {
			return platform.NewDesktopManager()
		},
		newAutoStart: platform.NewAutoStartManager,
		newCoordinator: func(opts murmurapp.Options) coordinatorRunner {
			return murmurapp.NewCoordinator(opts)
		},
		singleInstance: func(id string, args []string, onLaunch func([]string)) (singleInstanceClaim, bool, error) {
			claim, primary, err := singleinstance.SingleInstance(id, args, onLaunch)
			if err != nil || !primary || claim == nil {
				return nil, primary, err
			}
			return claim, primary, nil
		},
		runApplication: func(start func(murmurapp.Runtime) error) error {
			return vivaapp.RunApplication(func(application *vivaapp.Application) error {
				return start(murmurapp.NewVivaRuntime(application))
			})
		},
		stderr: os.Stderr,
	}
}

func main() {
	os.Exit(run(os.Args[1:], defaultRunDeps()))
}

func run(args []string, deps runDeps) int {
	stderr := deps.stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{
		Level: slog.LevelWarn,
	}))

	cfgDir := ""
	if deps.defaultDir != nil {
		dir, err := deps.defaultDir()
		if err != nil {
			logger.Warn("failed to resolve config directory; running with in-memory defaults", slog.Any("err", err))
		} else {
			cfgDir = dir
		}
	}

	var autoStart platform.AutoStartManager
	if deps.executable != nil && deps.newAutoStart != nil {
		if execPath, exeErr := deps.executable(); exeErr != nil {
			logger.Warn("failed to resolve executable path; auto-start disabled", slog.Any("err", exeErr))
		} else if execPath != "" {
			autoStart = deps.newAutoStart(platform.DefaultAutoStartAppName, execPath)
		}
	}

	var desktop platform.WidgetWindowManager
	if deps.newDesktop != nil {
		desktop = deps.newDesktop()
	}

	newCoord := deps.newCoordinator
	if newCoord == nil {
		newCoord = func(opts murmurapp.Options) coordinatorRunner {
			return murmurapp.NewCoordinator(opts)
		}
	}
	coord := newCoord(murmurapp.Options{
		ConfigDir: cfgDir,
		Platform:  desktop,
		AutoStart: autoStart,
		Logger:    logger,
	})

	if deps.singleInstance != nil {
		claim, primary, siErr := deps.singleInstance(murmurapp.AppID, args, coord.HandleSecondLaunch)
		if siErr != nil {
			logger.Warn("single-instance claim unavailable; continuing unclaimed", slog.Any("err", siErr))
		} else if !primary {
			return 0
		}
		if claim != nil {
			// Release the single-instance claim last, after ShutdownBackground
			// finishes stopping the sampler and flushing configuration.
			defer claim.Close()
		}
	}

	// Only run safe non-UI teardown after RunApplication returns: if the user
	// quit via RequestQuit, Shutdown already tore down UI and background state;
	// if the event loop exited abnormally, ShutdownBackground stops the sampler
	// and flushes ConfigSaver without touching dead native window handles.
	defer func() {
		if shutdownErr := coord.ShutdownBackground(); shutdownErr != nil {
			logger.Error("background shutdown completed with error", slog.Any("err", shutdownErr))
		}
	}()

	if deps.runApplication == nil {
		logger.Error("application runner is not configured")
		return 1
	}

	if err := deps.runApplication(coord.Start); err != nil {
		logger.Error("application exited with error", slog.Any("err", err))
		return 1
	}

	return 0
}
