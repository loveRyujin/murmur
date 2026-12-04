package main

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	murmurapp "murmur/internal/app"
	"murmur/internal/platform"
	"murmur/internal/tray"
)

type fakeClaim struct {
	onClose func()
}

func (c *fakeClaim) Close() {
	if c.onClose != nil {
		c.onClose()
	}
}

type fakeCoordinator struct {
	onStart            func(murmurapp.Runtime) error
	onSecondLaunch     func([]string)
	onShutdownBg       func() error
	secondLaunchCalled bool
}

func (c *fakeCoordinator) Start(rt murmurapp.Runtime) error {
	if c.onStart != nil {
		return c.onStart(rt)
	}
	return nil
}

func (c *fakeCoordinator) HandleSecondLaunch(args []string) {
	c.secondLaunchCalled = true
	if c.onSecondLaunch != nil {
		c.onSecondLaunch(args)
	}
}

func (c *fakeCoordinator) ShutdownBackground() error {
	if c.onShutdownBg != nil {
		return c.onShutdownBg()
	}
	return nil
}

type stubRuntime struct{}

func (stubRuntime) OpenWindow(vivaapp.Config, *gfx.Canvas) (murmurapp.Window, error) {
	return nil, nil
}
func (stubRuntime) OpenPageWindow(vivaapp.Config, ui.PageConfig) (murmurapp.Window, error) {
	return nil, nil
}
func (stubRuntime) AddStatusItem(vivaapp.StatusItemConfig) (tray.StatusItemSink, error) {
	return nil, nil
}
func (stubRuntime) Wake(*vivaapp.Invalidator) {}
func (stubRuntime) Post(func())               {}
func (stubRuntime) Quit()                     {}

func TestRunSecondaryInstanceExitsCleanly(t *testing.T) {
	t.Parallel()

	runAppCalled := false
	shutdownCalled := false
	var gotID string
	var gotArgs []string

	deps := runDeps{
		defaultDir: func() (string, error) { return t.TempDir(), nil },
		executable: func() (string, error) { return "/usr/local/bin/murmur", nil },
		newCoordinator: func(murmurapp.Options) coordinatorRunner {
			return &fakeCoordinator{
				onShutdownBg: func() error {
					shutdownCalled = true
					return nil
				},
			}
		},
		singleInstance: func(id string, args []string, _ func([]string)) (singleInstanceClaim, bool, error) {
			gotID = id
			gotArgs = slices.Clone(args)
			return nil, false, nil
		},
		runApplication: func(func(murmurapp.Runtime) error) error {
			runAppCalled = true
			return nil
		},
		stderr: &bytes.Buffer{},
	}

	code := run([]string{"--focus"}, deps)
	if code != 0 {
		t.Fatalf("run(secondary) = %d, want 0", code)
	}
	if gotID != murmurapp.AppID {
		t.Errorf("singleInstance id = %q, want %q", gotID, murmurapp.AppID)
	}
	if !slices.Equal(gotArgs, []string{"--focus"}) {
		t.Errorf("singleInstance args = %v, want [--focus]", gotArgs)
	}
	if runAppCalled {
		t.Fatal("secondary instance must not call runApplication")
	}
	if shutdownCalled {
		t.Fatal("secondary instance must not run background shutdown")
	}
}

func TestRunPrimaryWiringAndTeardownOrder(t *testing.T) {
	t.Parallel()

	wantDir := t.TempDir()
	wantExec := "/Applications/Murmur.app/Contents/MacOS/murmur"

	var (
		events         []string
		capturedOpts   murmurapp.Options
		capturedApp    string
		capturedExec   string
		capturedLaunch func([]string)
		coord          *fakeCoordinator
	)

	deps := runDeps{
		defaultDir: func() (string, error) { return wantDir, nil },
		executable: func() (string, error) { return wantExec, nil },
		newDesktop: func() platform.WidgetWindowManager {
			return platform.NewDesktopManager()
		},
		newAutoStart: func(appName, execPath string) platform.AutoStartManager {
			capturedApp = appName
			capturedExec = execPath
			return platform.NewAutoStartManager(appName, execPath)
		},
		newCoordinator: func(opts murmurapp.Options) coordinatorRunner {
			capturedOpts = opts
			coord = &fakeCoordinator{
				onStart: func(murmurapp.Runtime) error {
					events = append(events, "start")
					return nil
				},
				onSecondLaunch: func(args []string) {
					events = append(events, "second_launch")
				},
				onShutdownBg: func() error {
					events = append(events, "shutdown_bg")
					return nil
				},
			}
			return coord
		},
		singleInstance: func(id string, _ []string, onLaunch func([]string)) (singleInstanceClaim, bool, error) {
			capturedLaunch = onLaunch
			return &fakeClaim{
				onClose: func() {
					events = append(events, "claim_close")
				},
			}, true, nil
		},
		runApplication: func(start func(murmurapp.Runtime) error) error {
			if err := start(stubRuntime{}); err != nil {
				return err
			}
			if capturedLaunch != nil {
				capturedLaunch([]string{"--show"})
			}
			return nil
		},
		stderr: &bytes.Buffer{},
	}

	code := run(nil, deps)
	if code != 0 {
		t.Fatalf("run(primary) = %d, want 0", code)
	}
	if capturedOpts.ConfigDir != wantDir {
		t.Errorf("ConfigDir = %q, want %q", capturedOpts.ConfigDir, wantDir)
	}
	if capturedOpts.Platform == nil {
		t.Error("Platform was nil")
	}
	if capturedOpts.AutoStart == nil {
		t.Error("AutoStart was nil")
	}
	if capturedApp != platform.DefaultAutoStartAppName || capturedExec != wantExec {
		t.Errorf("newAutoStart(%q, %q), want (%q, %q)", capturedApp, capturedExec, platform.DefaultAutoStartAppName, wantExec)
	}
	if !coord.secondLaunchCalled {
		t.Error("second-launch callback was not wired to Coordinator.HandleSecondLaunch")
	}

	wantEvents := []string{"start", "second_launch", "shutdown_bg", "claim_close"}
	if !slices.Equal(events, wantEvents) {
		t.Fatalf("lifecycle order = %v, want %v", events, wantEvents)
	}
}

func TestRunErrorExitCodeAndGracefulDegradation(t *testing.T) {
	t.Parallel()

	var events []string
	var stderr bytes.Buffer

	deps := runDeps{
		defaultDir: func() (string, error) { return "", errors.New("no config dir") },
		executable: func() (string, error) { return "", errors.New("no exe path") },
		newAutoStart: func(string, string) platform.AutoStartManager {
			t.Fatal("newAutoStart must not be called when executable lookup fails")
			return nil
		},
		newCoordinator: func(opts murmurapp.Options) coordinatorRunner {
			if opts.ConfigDir != "" {
				t.Errorf("ConfigDir = %q, want empty fallback", opts.ConfigDir)
			}
			if opts.AutoStart != nil {
				t.Errorf("AutoStart = %v, want nil fallback", opts.AutoStart)
			}
			return &fakeCoordinator{
				onShutdownBg: func() error {
					events = append(events, "shutdown_bg")
					return nil
				},
			}
		},
		singleInstance: func(string, []string, func([]string)) (singleInstanceClaim, bool, error) {
			return nil, false, errors.New("socket error")
		},
		runApplication: func(func(murmurapp.Runtime) error) error {
			events = append(events, "run_app_error")
			return errors.New("display lost")
		},
		stderr: &stderr,
	}

	code := run(nil, deps)
	if code != 1 {
		t.Fatalf("run(error) = %d, want 1", code)
	}
	wantEvents := []string{"run_app_error", "shutdown_bg"}
	if !slices.Equal(events, wantEvents) {
		t.Fatalf("events = %v, want %v", events, wantEvents)
	}
	if stderr.Len() == 0 {
		t.Fatal("expected warnings and fatal error to be logged to stderr")
	}
}
