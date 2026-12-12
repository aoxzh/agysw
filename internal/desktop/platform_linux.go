//go:build linux

package desktop

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

func defaultDesktopConfigDirs(home string) (string, []string) {
	if env := strings.TrimSpace(os.Getenv("AGY_DESKTOP_HOME")); env != "" {
		return env, nil
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		base = filepath.Join(home, ".config")
	}
	// On case-sensitive Linux filesystems, language_server writes credential-user-scope under lowercase antigravity.
	extra := []string{filepath.Join(base, "antigravity", scopeFileName)}
	return filepath.Join(base, "Antigravity"), extra
}

// FindDesktopBinary locates Antigravity Desktop binary on Linux.
func FindDesktopBinary() string {
	if env := strings.TrimSpace(os.Getenv("AGY_DESKTOP_BIN")); env != "" {
		return env
	}
	candidates := []string{
		"/opt/antigravity/antigravity",
		"/opt/antigravity/Antigravity-x64/antigravity",
		"/usr/bin/antigravity",
		"/usr/local/bin/antigravity",
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	if p, err := exec.LookPath("antigravity"); err == nil {
		return p
	}
	return candidates[0]
}

// FindAgyBinary locates agy on Linux.
func FindAgyBinary() string {
	if env := strings.TrimSpace(os.Getenv("AGY_CLI_BIN")); env != "" {
		return env
	}
	if p, err := exec.LookPath("agy"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(home, ".local", "bin", "agy"),
		"/usr/local/bin/agy",
		"/usr/bin/agy",
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

func findAntigravityProcesses(_ string) ([]ProcessInfo, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, nil
	}
	selfPID := os.Getpid()
	var mains, helpers []ProcessInfo
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 || pid == selfPID {
			continue
		}
		commBytes, err := os.ReadFile(filepath.Join("/proc", e.Name(), "comm"))
		if err != nil {
			continue
		}
		comm := strings.TrimSpace(string(commBytes))
		cmdBytes, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		cmdStr := strings.ReplaceAll(string(cmdBytes), "\x00", " ")
		switch {
		case strings.EqualFold(comm, "antigravity"):
			if !bytes.Contains(cmdBytes, []byte("--type=")) {
				mains = append(mains, ProcessInfo{PID: uint32(pid), Name: comm, ImagePath: cmdStr, IsMain: true})
			} else {
				helpers = append(helpers, ProcessInfo{PID: uint32(pid), Name: comm, ImagePath: cmdStr, IsMain: false})
			}
		case strings.EqualFold(comm, "language_server"):
			if strings.Contains(strings.ToLower(cmdStr), "/antigravity/") {
				helpers = append(helpers, ProcessInfo{PID: uint32(pid), Name: comm, ImagePath: cmdStr, IsMain: false})
			}
		}
	}
	return append(mains, helpers...), nil
}

func gracefulClosePIDs(pids []uint32) error {
	for _, pid := range pids {
		_ = syscall.Kill(int(pid), syscall.SIGTERM)
	}
	return nil
}

func forceKillPID(pid uint32) error {
	return syscall.Kill(int(pid), syscall.SIGKILL)
}

func launchDesktopDetached(binPath string) error {
	cmd := exec.Command(binPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}
