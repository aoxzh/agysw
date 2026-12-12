//go:build !windows

package i18n

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// DetectSystem checks standard POSIX locale variables and macOS AppleLanguages.
func DetectSystem() Lang {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := strings.ToLower(strings.TrimSpace(os.Getenv(key))); v != "" {
			if strings.HasPrefix(v, "zh") {
				return LangZH
			}
			if v != "c" && v != "posix" {
				return LangEN
			}
		}
	}
	if runtime.GOOS == "darwin" {
		if out, err := exec.Command("defaults", "read", "-g", "AppleLanguages").Output(); err == nil {
			s := strings.ToLower(string(out))
			if idx := strings.Index(s, `"zh`); idx >= 0 && idx < 40 {
				return LangZH
			}
		}
	}
	return LangEN
}
