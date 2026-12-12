//go:build !windows

package main

import (
	"errors"
	"runtime"

	"agysw/internal/i18n"
)

func cmdTray(lang i18n.Lang) error {
	return errors.New(i18n.Pick(lang,
		"agysw-tray GUI is currently built for Windows; on "+runtime.GOOS+", use `agysw ls`, `agysw use <account>`, or `agysw next` directly in your terminal",
		"agysw-tray 图形托盘目前仅提供 Windows 原生版；在 "+runtime.GOOS+" 上请直接使用终端命令 `agysw ls`、`agysw use <账号>` 或 `agysw next`",
	))
}
