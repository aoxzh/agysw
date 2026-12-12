//go:build darwin

package desktop

import (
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
	return filepath.Join(home, "Library", "Application Support", "Antigravity"), nil
}

// FindDesktopBinary locates Antigravity.app executable on macOS.
func FindDesktopBinary() string {
	if env := strings.TrimSpace(os.Getenv("AGY_DESKTOP_BIN")); env != "" {
		return env
	}
	return "/Applications/Antigravity.app/Contents/MacOS/Antigravity"
}

// FindAgyBinary locates agy on macOS.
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
		"/opt/homebrew/bin/agy",
		"/usr/local/bin/agy",
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

func findAntigravityProcesses(binPath string) ([]ProcessInfo, error) {
	out, err := exec.Command("ps", "-axo", "pid=,args=").Output()
	if err != nil {
		return nil, nil
	}
	selfPID := os.Getpid()
	lowerBin := strings.ToLower(strings.TrimSpace(binPath))
	bundlePrefix := ""
	if bundle := macOSAppBundle(binPath); bundle != "" {
		bundlePrefix = strings.ToLower(filepath.ToSlash(bundle)) + "/contents/"
	}

	var mains, helpers []ProcessInfo
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil || pid <= 0 || pid == selfPID {
			continue
		}
		args := strings.TrimSpace(strings.TrimPrefix(line, fields[0]))
		lowerArgs := strings.ToLower(args)
		isHelper := strings.Contains(lowerArgs, "--type=")

		if !isHelper && ((lowerBin != "" && strings.HasPrefix(lowerArgs, lowerBin)) ||
			strings.Contains(lowerArgs, "/antigravity.app/contents/macos/antigravity")) {
			mains = append(mains, ProcessInfo{PID: uint32(pid), Name: "Antigravity", ImagePath: args, IsMain: true})
			continue
		}
		if (bundlePrefix != "" && strings.HasPrefix(lowerArgs, bundlePrefix)) ||
			strings.Contains(lowerArgs, "/antigravity.app/contents/frameworks/antigravity helper") ||
			strings.Contains(lowerArgs, "/antigravity.app/contents/resources/bin/language_server") {
			helpers = append(helpers, ProcessInfo{PID: uint32(pid), Name: "Antigravity Helper", ImagePath: args, IsMain: false})
		}
	}
	return append(mains, helpers...), nil
}

func macOSAppBundle(bin string) string {
	slash := filepath.ToSlash(filepath.Clean(bin))
	lower := strings.ToLower(slash)
	const marker = ".app/contents/macos/"
	idx := strings.Index(lower, marker)
	if idx <= 0 {
		return ""
	}
	return filepath.FromSlash(slash[:idx+len(".app")])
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
	if bundle := macOSAppBundle(binPath); bundle != "" {
		return exec.Command("open", "-a", bundle).Run()
	}
	cmd := exec.Command(binPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}
