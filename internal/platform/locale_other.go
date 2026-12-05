//go:build !windows && !darwin

package platform

import (
	"os"

	"murmur/internal/model"
)

func detectSystemLanguage() model.Language {
	if lang, ok := detectLanguageFromEnv(os.Getenv); ok {
		return lang
	}
	return model.LangEN
}
