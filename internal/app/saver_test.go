package app

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"murmur/internal/config"
	"murmur/internal/model"
)

func TestConfigSaverCoalescesRapidUpdates(t *testing.T) {
	t.Parallel()

	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})

	var mu sync.Mutex
	var saved []int
	var calls atomic.Int32

	saver := NewConfigSaver(func(cfg config.Config) error {
		n := calls.Add(1)
		if n == 1 {
			close(firstStarted)
			<-releaseFirst
		}
		mu.Lock()
		saved = append(saved, cfg.SampleIntervalMS)
		mu.Unlock()
		return nil
	}, nil)

	c1 := config.Default()
	c1.SampleIntervalMS = 500
	saver.Save(c1)

	// Wait until the first save is in flight so subsequent rapid saves must coalesce.
	<-firstStarted

	c2 := config.Default()
	c2.SampleIntervalMS = 2000
	saver.Save(c2)

	c3 := config.Default()
	c3.SampleIntervalMS = 3000
	saver.Save(c3)

	c4 := config.Default()
	c4.SampleIntervalMS = 5000
	saver.Save(c4)

	// Mutating c4 after Save must not race with or alter the queued snapshot.
	c4.SampleIntervalMS = 250
	c4.Widgets[model.WidgetCPU] = config.WidgetPlacement{Enabled: false}

	close(releaseFirst)

	if err := saver.Flush(t.Context()); err != nil {
		t.Fatalf("Flush() error = %v", err)
	}
	if err := saver.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(saved) != 2 {
		t.Fatalf("saved count = %d (%v), want 2 (first + coalesced latest)", len(saved), saved)
	}
	if saved[0] != 500 || saved[1] != 5000 {
		t.Fatalf("saved intervals = %v, want [500 5000]", saved)
	}
}

func TestConfigSaverCloseFlushesPendingAndIsIdempotent(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	saver := NewDirConfigSaver(dir, nil)

	cfg := config.Default()
	cfg.TrayStyle = model.StyleRing
	cfg.WidgetsLocked = true
	cfg.SampleIntervalMS = 2000
	cfg.Widgets[model.WidgetDisk] = config.WidgetPlacement{
		Enabled:     true,
		X:           120,
		Y:           240,
		HasPosition: true,
	}
	saver.Save(cfg)

	if err := saver.Close(); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}
	// Second Close() and post-Close Save() must be safe no-ops.
	afterClose := config.Default()
	afterClose.TrayStyle = model.StyleTextNet
	saver.Save(afterClose)
	if err := saver.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}

	loaded, err := config.Load(dir)
	if err != nil {
		t.Fatalf("config.Load() error = %v", err)
	}
	if !loaded.Equal(cfg) {
		t.Fatalf("loaded config = %+v, want %+v", loaded, cfg)
	}
}

func TestConfigSaverFlushRespectsContextAndReportsErrors(t *testing.T) {
	t.Parallel()

	block := make(chan struct{})
	wantErr := errors.New("disk full")
	var gotErr atomic.Pointer[error]

	saver := NewConfigSaver(func(config.Config) error {
		<-block
		return wantErr
	}, func(err error) {
		gotErr.Store(&err)
	})

	saver.Save(config.Default())

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Millisecond)
	defer cancel()
	if err := saver.Flush(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Flush(timeout) = %v, want DeadlineExceeded", err)
	}

	close(block)
	if err := saver.Close(); !errors.Is(err, wantErr) {
		t.Fatalf("Close() = %v, want %v", err, wantErr)
	}
	if reported := gotErr.Load(); reported == nil || !errors.Is(*reported, wantErr) {
		t.Fatalf("onError reported %v, want %v", reported, wantErr)
	}
}

func TestConfigSaverFlushWaitsForInFlightSaveDuringConcurrentClose(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		var finished atomic.Bool

		saver := NewConfigSaver(func(config.Config) error {
			close(started)
			<-release
			finished.Store(true)
			return nil
		}, nil)

		saver.Save(config.Default())
		<-started

		closeDone := make(chan error, 1)
		go func() {
			closeDone <- saver.Close()
		}()

		flushDone := make(chan error, 1)
		go func() {
			flushDone <- saver.Flush(t.Context())
		}()

		// Both Close and Flush must remain durably blocked while saveFn is in flight.
		synctest.Wait()

		select {
		case err := <-flushDone:
			t.Fatalf("Flush returned early while saveFn was still in flight (finished=%v, err=%v)", finished.Load(), err)
		default:
		}
		select {
		case err := <-closeDone:
			t.Fatalf("Close returned early while saveFn was still in flight (finished=%v, err=%v)", finished.Load(), err)
		default:
		}

		close(release)

		if err := <-flushDone; err != nil {
			t.Fatalf("Flush() error = %v", err)
		}
		if !finished.Load() {
			t.Fatal("Flush returned before in-flight saveFn finished")
		}
		if err := <-closeDone; err != nil {
			t.Fatalf("Close() error = %v", err)
		}
	})
}
