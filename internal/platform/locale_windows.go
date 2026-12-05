//go:build windows

package platform

import "murmur/internal/model"

var procGetUserDefaultUILanguage = kernel32DLL.NewProc("GetUserDefaultUILanguage")

func detectSystemLanguage() model.Language {
	if procGetUserDefaultUILanguage.Find() != nil {
		return model.LangEN
	}
	r1, _, _ := procGetUserDefaultUILanguage.Call()
	return languageFromWindowsLangID(uint16(r1))
}
