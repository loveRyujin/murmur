package app

import (
	"testing"

	vivaapp "github.com/vivaui/viva/app"

	"murmur/internal/config"
	"murmur/internal/model"
)

func BenchmarkDrainMailboxClosedSurfaces(b *testing.B) {
	allDisabled := config.Default()
	for _, id := range model.AllWidgetIDs() {
		allDisabled.Widgets[id] = config.WidgetPlacement{Enabled: false}
	}

	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		LoadConfig:     func() (config.Config, error) { return allDisabled, nil },
		SaveConfig:     func(config.Config) error { return nil },
		DisableSampler: true,
	})
	if err := coord.Start(rt); err != nil {
		b.Fatalf("Start() error = %v", err)
	}
	b.Cleanup(func() { _ = coord.Shutdown() })

	snap := sampleSnapshot(38, 62, 512_000, 128_000)
	coord.mailbox.Publish(&snap)
	coord.drainMailbox()

	b.ReportAllocs()
	for b.Loop() {
		coord.mailbox.Publish(&snap)
		coord.drainMailbox()
	}
}

func BenchmarkDrainMailboxOpenPanelAndWidgets(b *testing.B) {
	rt := &fakeRuntime{}
	coord := NewCoordinator(Options{
		LoadConfig:     func() (config.Config, error) { return config.Default(), nil },
		SaveConfig:     func(config.Config) error { return nil },
		DisableSampler: true,
	})
	if err := coord.Start(rt); err != nil {
		b.Fatalf("Start() error = %v", err)
	}
	b.Cleanup(func() { _ = coord.Shutdown() })

	coord.TogglePanel(vivaapp.StatusAnchor{})

	snap := sampleSnapshot(38, 62, 512_000, 128_000)
	coord.mailbox.Publish(&snap)
	coord.drainMailbox()
	coord.mailbox.Publish(&snap)
	coord.drainMailbox()

	b.ReportAllocs()
	for b.Loop() {
		coord.mailbox.Publish(&snap)
		coord.drainMailbox()
	}
}

func BenchmarkPublishAndDrainMailbox(b *testing.B) {
	rt := &fakeRuntime{posts: make([]func(), 0, 8)}
	coord := NewCoordinator(Options{
		LoadConfig:     func() (config.Config, error) { return config.Default(), nil },
		SaveConfig:     func(config.Config) error { return nil },
		DisableSampler: true,
	})
	if err := coord.Start(rt); err != nil {
		b.Fatalf("Start() error = %v", err)
	}
	b.Cleanup(func() { _ = coord.Shutdown() })

	snap := sampleSnapshot(38, 62, 512_000, 128_000)
	coord.PublishSnapshot(&snap)
	rt.drainPosts()

	b.ReportAllocs()
	for b.Loop() {
		coord.PublishSnapshot(&snap)
		fn := rt.posts[0]
		rt.posts = rt.posts[:0]
		fn()
	}
}
