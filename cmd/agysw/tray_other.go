//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"

	"agysw/internal/i18n"
)

func cmdTray(lang i18n.Lang) error {
	if runtime.GOOS == "darwin" {
		for _, appPath := range []string{
			"/Applications/Agysw.app",
			filepath.Join(os.Getenv("HOME"), "Applications", "Agysw.app"),
		} {
			if _, err := os.Stat(appPath); err == nil {
				if err := exec.Command("open", "-a", appPath).Run(); err != nil {
					return err
				}
				fmt.Println(i18n.Pick(lang, "Started Agysw menu bar app.", "已启动 macOS 菜单栏应用 (Agysw.app)。"))
				return nil
			}
		}
		return errors.New(i18n.Pick(lang,
			"Agysw.app not found in /Applications; download Agysw-*-macos-universal.dmg from GitHub Releases",
			"未在 /Applications 中找到 Agysw.app，请从 GitHub Releases 下载 macOS 安装包 (.dmg)",
		))
	}

	// Linux: look beside agysw or in PATH
	self, _ := os.Executable()
	candidates := []string{filepath.Join(filepath.Dir(self), "agysw-tray")}
	if p, err := exec.LookPath("agysw-tray"); err == nil {
		candidates = append(candidates, p)
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			cmd := exec.Command(c)
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			if err := cmd.Start(); err != nil {
				return err
			}
			fmt.Println(i18n.Pick(lang, "Started Linux system tray (agysw-tray).", "已启动 Linux 系统托盘界面 (agysw-tray)。"))
			return nil
		}
	}
	return errors.New(i18n.Pick(lang,
		"agysw-tray not found beside agysw or in PATH; install the Linux release archive or .deb package",
		"未找到 agysw-tray，请从 GitHub Releases 下载完整的 Linux 发行包或 .deb 安装包",
	))
}
