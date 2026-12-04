// Command murmur runs Murmur, a lightweight system status monitor built with
// Go and Viva.
package main

import (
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

func main() {
	os.Exit(run())
}

func run() int {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelWarn,
	}))

	cfgDir, err := config.DefaultDir()
	if err != nil {
		logger.Warn("failed to resolve config directory; running with in-memory defaults", slog.Any("err", err))
		cfgDir = ""
	}

	var autoStart platform.AutoStartManager
	if execPath, exeErr := os.Executable(); exeErr != nil {
		logger.Warn("failed to resolve executable path; auto-start disabled", slog.Any("err", exeErr))
	} else if execPath != "" {
		autoStart = platform.NewAutoStartManager(platform.DefaultAutoStartAppName, execPath)
	}

	coord := murmurapp.NewCoordinator(murmurapp.Options{
		ConfigDir: cfgDir,
		Platform:  platform.NewDesktopManager(),
		AutoStart: autoStart,
		Logger:    logger,
	})

	claim, primary, siErr := singleinstance.SingleInstance(murmurapp.AppID, os.Args[1:], coord.HandleSecondLaunch)
	if siErr != nil {
		logger.Warn("single-instance claim unavailable; continuing unclaimed", slog.Any("err", siErr))
	} else if !primary {
		return 0
	}
	if claim != nil {
		// Release the single-instance claim last, after Shutdown finishes
		// flushing configuration and closing windows.
		defer claim.Close()
	}

	defer func() {
		if shutdownErr := coord.Shutdown(); shutdownErr != nil {
			logger.Error("shutdown completed with error", slog.Any("err", shutdownErr))
		}
	}()

	if err := vivaapp.RunApplication(func(application *vivaapp.Application) error {
		return coord.Start(murmurapp.NewVivaRuntime(application))
	}); err != nil {
		logger.Error("application exited with error", slog.Any("err", err))
		return 1
	}

	return 0
}
