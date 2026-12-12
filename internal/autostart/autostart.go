//go:build windows

package autostart

import (
	"errors"
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

const (
	runKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	valueName  = "agysw-tray"
)

var (
	advapi32          = syscall.NewLazyDLL("advapi32.dll")
	procRegSetValueEx = advapi32.NewProc("RegSetValueExW")
	procRegDeleteVal  = advapi32.NewProc("RegDeleteValueW")
)

// IsEnabled checks whether agysw-tray is registered in HKCU Run.
func IsEnabled() bool {
	var hKey syscall.Handle
	keyPtr, err := syscall.UTF16PtrFromString(runKeyPath)
	if err != nil {
		return false
	}
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, keyPtr, 0, syscall.KEY_QUERY_VALUE, &hKey); err != nil {
		return false
	}
	defer syscall.RegCloseKey(hKey)

	valPtr, err := syscall.UTF16PtrFromString(valueName)
	if err != nil {
		return false
	}
	var typ uint32
	var size uint32
	if err := syscall.RegQueryValueEx(hKey, valPtr, nil, &typ, nil, &size); err != nil {
		return false
	}
	return size > 2
}

// SetEnabled enables or disables auto-start at Windows login for exePath.
func SetEnabled(enabled bool, exePath string) error {
	var hKey syscall.Handle
	keyPtr, err := syscall.UTF16PtrFromString(runKeyPath)
	if err != nil {
		return err
	}
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, keyPtr, 0, syscall.KEY_SET_VALUE, &hKey); err != nil {
		return fmt.Errorf("open Run registry key: %w", err)
	}
	defer syscall.RegCloseKey(hKey)

	valPtr, err := syscall.UTF16PtrFromString(valueName)
	if err != nil {
		return err
	}
	if !enabled {
		r1, _, _ := procRegDeleteVal.Call(uintptr(hKey), uintptr(unsafe.Pointer(valPtr)))
		if r1 != 0 && syscall.Errno(r1) != syscall.ERROR_FILE_NOT_FOUND {
			return fmt.Errorf("delete Run value: %w", syscall.Errno(r1))
		}
		return nil
	}

	exePath = strings.TrimSpace(exePath)
	if exePath == "" {
		return errors.New("empty executable path")
	}
	quoted := `"` + exePath + `"`
	data, err := syscall.UTF16FromString(quoted)
	if err != nil {
		return err
	}
	r1, _, _ := procRegSetValueEx.Call(
		uintptr(hKey),
		uintptr(unsafe.Pointer(valPtr)),
		0,
		uintptr(syscall.REG_SZ),
		uintptr(unsafe.Pointer(&data[0])),
		uintptr(len(data)*2),
	)
	if r1 != 0 {
		return fmt.Errorf("set Run value: %w", syscall.Errno(r1))
	}
	return nil
}
