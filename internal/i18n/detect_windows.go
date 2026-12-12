//go:build windows

package i18n

import "syscall"

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procGetUserDefaultUILang = kernel32.NewProc("GetUserDefaultUILanguage")
)

// DetectSystem queries Windows GetUserDefaultUILanguage; returns LangZH for Chinese locales.
func DetectSystem() Lang {
	r, _, _ := procGetUserDefaultUILang.Call()
	// Primary language ID is lower 10 bits; LANG_CHINESE == 0x04.
	if (uint16(r) & 0x03FF) == 0x04 {
		return LangZH
	}
	return LangEN
}
