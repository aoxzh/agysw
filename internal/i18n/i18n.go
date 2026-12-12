package i18n

import (
	"os"
	"strings"
)

type Lang string

const (
	LangAuto Lang = "auto"
	LangEN   Lang = "en"
	LangZH   Lang = "zh"
)

// Resolve returns either LangEN or LangZH given an optional configured preference.
func Resolve(pref string) Lang {
	if env := strings.ToLower(strings.TrimSpace(os.Getenv("AGYSW_LANG"))); env != "" {
		if strings.HasPrefix(env, "zh") {
			return LangZH
		}
		if strings.HasPrefix(env, "en") {
			return LangEN
		}
	}
	switch strings.ToLower(strings.TrimSpace(pref)) {
	case "zh", "zh-cn", "zh-tw", "cn":
		return LangZH
	case "en", "en-us":
		return LangEN
	}
	return DetectSystem()
}

// Pick returns zh when lang == LangZH, otherwise en.
func Pick(lang Lang, en, zh string) string {
	if lang == LangZH {
		return zh
	}
	return en
}
