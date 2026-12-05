//go:build darwin

package platform

import (
	"context"
	"os"
	"os/exec"
	"time"

	"murmur/internal/model"
)

const appleLanguagesTimeout = 500 * time.Millisecond

func detectSystemLanguage() model.Language {
	return detectSystemLanguageDarwin(os.Getenv, readDarwinAppleLanguages)
}

func detectSystemLanguageDarwin(
	getenv func(string) string,
	readAppleLanguages func(context.Context) (string, error),
) model.Language {
	if lang, ok := detectLanguageFromEnv(getenv); ok {
		return lang
	}
	if readAppleLanguages != nil {
		ctx, cancel := context.WithTimeout(context.Background(), appleLanguagesTimeout)
		defer cancel()

		if out, err := readAppleLanguages(ctx); err == nil {
			if lang, ok := parseAppleLanguagesOutput(out); ok {
				return lang
			}
		}
	}
	return model.LangEN
}

func readDarwinAppleLanguages(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/defaults", "read", "-g", "AppleLanguages").Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}
