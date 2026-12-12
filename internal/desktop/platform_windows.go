//go:build windows

package desktop

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

const (
	th32csSnapProcess              uint32 = 0x00000002
	processTerminate               uint32 = 0x0001
	processQueryLimitedInformation uint32 = 0x1000
	wmClose                        uint32 = 0x0010
	createNewProcessGroup          uint32 = 0x00000200
	detachedProcess                uint32 = 0x00000008
)

var (
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procCreateToolhelp32Snapshot = kernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW          = kernel32.NewProc("Process32FirstW")
	procProcess32NextW           = kernel32.NewProc("Process32NextW")
	procQueryFullProcessImageW   = kernel32.NewProc("QueryFullProcessImageNameW")
	user32                       = syscall.NewLazyDLL("user32.dll")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procPostMessageW             = user32.NewProc("PostMessageW")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
)

type processEntry32W struct {
	Size            uint32
	Usage           uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	Threads         uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [syscall.MAX_PATH]uint16
}

func defaultDesktopConfigDirs(home string) (string, []string) {
	if env := strings.TrimSpace(os.Getenv("AGY_DESKTOP_HOME")); env != "" {
		return env, nil
	}
	appData := os.Getenv("APPDATA")
	if appData == "" && home != "" {
		appData = filepath.Join(home, "AppData", "Roaming")
	}
	return filepath.Join(appData, "Antigravity"), nil
}

// FindDesktopBinary locates Antigravity.exe on Windows.
func FindDesktopBinary() string {
	if env := strings.TrimSpace(os.Getenv("AGY_DESKTOP_BIN")); env != "" {
		return env
	}
	var candidates []string
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		candidates = append(candidates, filepath.Join(local, "Programs", "Antigravity", "Antigravity.exe"))
	}
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		candidates = append(candidates, filepath.Join(pf, "Antigravity", "Antigravity.exe"))
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return ""
}

// FindAgyBinary locates agy.exe on Windows.
func FindAgyBinary() string {
	if env := strings.TrimSpace(os.Getenv("AGY_CLI_BIN")); env != "" {
		return env
	}
	if p, err := exec.LookPath("agy"); err == nil {
		return p
	}
	var candidates []string
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		candidates = append(candidates, filepath.Join(local, "agy", "bin", "agy.exe"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".local", "bin", "agy.exe"))
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

func findAntigravityProcesses(binPath string) ([]ProcessInfo, error) {
	snap, _, err := procCreateToolhelp32Snapshot.Call(uintptr(th32csSnapProcess), 0)
	if snap == uintptr(syscall.InvalidHandle) {
		return nil, fmt.Errorf("CreateToolhelp32Snapshot: %w", err)
	}
	defer syscall.CloseHandle(syscall.Handle(snap))

	targetExe := "antigravity.exe"
	installDir := ""
	if binPath != "" {
		if base := filepath.Base(binPath); strings.HasSuffix(strings.ToLower(base), ".exe") {
			targetExe = strings.ToLower(base)
		}
		installDir = strings.ToLower(filepath.Clean(filepath.Dir(binPath)))
	}
	selfPID := uint32(os.Getpid())

	var entry processEntry32W
	entry.Size = uint32(unsafe.Sizeof(entry))
	r1, _, _ := procProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&entry)))
	if r1 == 0 {
		return nil, nil
	}

	var mains, helpers []ProcessInfo
	for {
		pid := entry.ProcessID
		if pid != 0 && pid != selfPID {
			name := syscall.UTF16ToString(entry.ExeFile[:])
			lowerName := strings.ToLower(name)
			switch {
			case lowerName == targetExe:
				mains = append(mains, ProcessInfo{
					PID:       pid,
					Name:      name,
					ImagePath: queryProcessImagePath(pid),
					IsMain:    true,
				})
			case lowerName == "language_server.exe":
				img := queryProcessImagePath(pid)
				lowerImg := strings.ToLower(img)
				if (installDir != "" && strings.HasPrefix(lowerImg, installDir)) ||
					strings.Contains(lowerImg, `\antigravity\`) {
					helpers = append(helpers, ProcessInfo{
						PID:       pid,
						Name:      name,
						ImagePath: img,
						IsMain:    false,
					})
				}
			}
		}
		entry.Size = uint32(unsafe.Sizeof(entry))
		next, _, _ := procProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&entry)))
		if next == 0 {
			break
		}
	}
	return append(mains, helpers...), nil
}

func queryProcessImagePath(pid uint32) string {
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, pid)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(h)

	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	r1, _, _ := procQueryFullProcessImageW.Call(
		uintptr(h), 0,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if r1 == 0 || size == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:size])
}

func gracefulClosePIDs(pids []uint32) error {
	pidSet := make(map[uint32]bool, len(pids))
	for _, p := range pids {
		pidSet[p] = true
	}
	cb := syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		var wpid uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&wpid)))
		if pidSet[wpid] {
			vis, _, _ := procIsWindowVisible.Call(hwnd)
			if vis != 0 {
				procPostMessageW.Call(hwnd, uintptr(wmClose), 0, 0)
			}
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	return nil
}

func forceKillPID(pid uint32) error {
	h, err := syscall.OpenProcess(processTerminate, false, pid)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(h)
	return syscall.TerminateProcess(h, 0)
}

func launchDesktopDetached(binPath string) error {
	cmd := exec.Command(binPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNewProcessGroup | detachedProcess,
	}
	return cmd.Start()
}
