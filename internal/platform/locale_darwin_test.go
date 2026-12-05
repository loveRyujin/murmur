//go:build darwin

package platform

import (
	"context"
	"errors"
	"testing"

	"murmur/internal/model"
)

func TestDetectSystemLanguageDarwin(t *testing.T) {
	t.Parallel()

	t.Run("env wins without invoking AppleLanguages fallback", func(t *testing.T) {
		t.Parallel()
		called := false
		got := detectSystemLanguageDarwin(
			func(k string) string {
				if k == "LANG" {
					return "zh_CN.UTF-8"
				}
				return ""
			},
			func(context.Context) (string, error) {
				called = true
				return `("en-US")`, nil
			},
		)
		if got != model.LangZH {
			t.Fatalf("got %v, want LangZH", got)
		}
		if called {
			t.Fatal("AppleLanguages fallback should not be called when env matched")
		}
	})

	t.Run("empty env falls back to AppleLanguages with deadline context", func(t *testing.T) {
		t.Parallel()
		var hasDeadline bool
		got := detectSystemLanguageDarwin(
			func(string) string { return "" },
			func(ctx context.Context) (string, error) {
				_, hasDeadline = ctx.Deadline()
				return "(\n    \"zh-Hans-CN\",\n    \"en-US\"\n)\n", nil
			},
		)
		if !hasDeadline {
			t.Fatal("expected bounded timeout context for AppleLanguages lookup")
		}
		if got != model.LangZH {
			t.Fatalf("got %v, want LangZH", got)
		}
	})

	t.Run("AppleLanguages error falls back to LangEN", func(t *testing.T) {
		t.Parallel()
		got := detectSystemLanguageDarwin(
			func(string) string { return "C.UTF-8" },
			func(context.Context) (string, error) {
				return "", errors.New("defaults failed")
			},
		)
		if got != model.LangEN {
			t.Fatalf("got %v, want LangEN", got)
		}
	})
}
