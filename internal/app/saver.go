package app

import (
	"context"
	"sync"

	"murmur/internal/config"
)

// ConfigSaver persists [config.Config] updates asynchronously on a single
// background goroutine with latest-wins coalescing so Viva UI-thread callbacks
// never block on filesystem fsync or Windows rename retries.
//
// Call [ConfigSaver.Save] from the UI thread (or any goroutine); it clones cfg
// immediately so callers never race on the Widgets map, overwrites any queued
// older configuration, and returns without performing disk I/O. Call
// [ConfigSaver.Flush] to wait for all previously submitted saves to finish, and
// call [ConfigSaver.Close] during shutdown to drain the latest pending config
// and stop the worker goroutine cleanly.
type ConfigSaver struct {
	saveFn  func(config.Config) error
	onError func(error)

	mu           sync.Mutex
	pending      config.Config
	hasPending   bool
	submittedGen uint64
	completedGen uint64
	lastErr      error
	closed       bool
	progressCh   chan struct{}

	wakeCh chan struct{}
	doneCh chan struct{}
	wg     sync.WaitGroup
}

// NewConfigSaver starts a latest-wins background [ConfigSaver] backed by
// saveFn. If saveFn is nil, saves are treated as no-ops (useful when running
// without a writable configuration directory). Optional onError is invoked on
// the background saver goroutine whenever saveFn returns a non-nil error.
func NewConfigSaver(saveFn func(config.Config) error, onError func(error)) *ConfigSaver {
	s := &ConfigSaver{
		saveFn:     saveFn,
		onError:    onError,
		progressCh: make(chan struct{}),
		wakeCh:     make(chan struct{}, 1),
		doneCh:     make(chan struct{}),
	}
	s.wg.Go(s.run)
	return s
}

// NewDirConfigSaver creates a [ConfigSaver] that atomically persists configs
// into dir via [config.Save]. If dir is empty, saves become no-ops.
func NewDirConfigSaver(dir string, onError func(error)) *ConfigSaver {
	var saveFn func(config.Config) error
	if dir != "" {
		saveFn = func(cfg config.Config) error {
			return config.Save(dir, cfg)
		}
	}
	return NewConfigSaver(saveFn, onError)
}

// Save clones cfg immediately and enqueues it for background persistence,
// coalescing over any not-yet-written pending snapshot. Save never performs
// filesystem I/O on the caller's thread. Calls after [ConfigSaver.Close] are
// ignored.
func (s *ConfigSaver) Save(cfg config.Config) {
	cloned := cfg.Clone()
	cloned.Normalize()

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.pending = cloned
	s.hasPending = true
	s.submittedGen++
	s.mu.Unlock()

	s.signal()
}

// Flush blocks until every [ConfigSaver.Save] submitted before Flush has been
// persisted (or superseded by a newer completed write), or until the worker
// goroutine has exited after [ConfigSaver.Close], returning the error from the
// most recent completed write or ctx.Err() if ctx expires first.
func (s *ConfigSaver) Flush(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}

	s.mu.Lock()
	target := s.submittedGen
	for {
		if s.completedGen >= target {
			err := s.lastErr
			s.mu.Unlock()
			return err
		}
		select {
		case <-s.doneCh:
			err := s.lastErr
			s.mu.Unlock()
			return err
		default:
		}
		ch := s.progressCh
		s.mu.Unlock()

		select {
		case <-ch:
		case <-s.doneCh:
		case <-ctx.Done():
			return ctx.Err()
		}

		s.mu.Lock()
	}
}

// Close marks s closed, waits for the background worker to finish writing any
// pending latest configuration, and returns the error from the last write (if
// any). Close is idempotent.
func (s *ConfigSaver) Close() error {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
	}
	s.mu.Unlock()

	s.signal()
	s.wg.Wait()

	s.mu.Lock()
	err := s.lastErr
	s.mu.Unlock()
	return err
}

func (s *ConfigSaver) signal() {
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}

func (s *ConfigSaver) run() {
	defer close(s.doneCh)
	for {
		s.mu.Lock()
		for !s.hasPending && !s.closed {
			s.mu.Unlock()
			<-s.wakeCh
			s.mu.Lock()
		}
		if !s.hasPending && s.closed {
			s.notifyProgressLocked()
			s.mu.Unlock()
			return
		}
		cfg := s.pending
		gen := s.submittedGen
		s.hasPending = false
		s.mu.Unlock()

		var err error
		if s.saveFn != nil {
			err = s.saveFn(cfg)
		}
		if err != nil && s.onError != nil {
			s.onError(err)
		}

		s.mu.Lock()
		s.completedGen = gen
		s.lastErr = err
		s.notifyProgressLocked()
		s.mu.Unlock()
	}
}

func (s *ConfigSaver) notifyProgressLocked() {
	close(s.progressCh)
	s.progressCh = make(chan struct{})
}
