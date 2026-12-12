//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"agysw/internal/i18n"
)

func cmdTray(lang i18n.Lang) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	trayExe := filepath.Join(filepath.Dir(self), "agysw-tray.exe")
	if _, err := os.Stat(trayExe); err != nil {
		return fmt.Errorf(i18n.Pick(lang,
			"%s not found; build or download the Windows tray bundle first",
			"未找到 %s，请先编译或下载包含系统托盘的 Windows 发行包",
		), trayExe)
	}
	cmd := exec.Command(trayExe)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: 0x00000200 | 0x00000008,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	fmt.Println(i18n.Pick(lang, "Started Windows system tray (agysw-tray.exe).", "已启动 Windows 系统托盘界面 (agysw-tray.exe)。"))
	return nil
}
