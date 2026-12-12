//go:build windows

package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

const (
	lockfileFailImmediately = 0x00000001
	lockfileExclusiveLock   = 0x00000002
	errorLockViolation      = 33
)

var (
	storeKernel32    = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = storeKernel32.NewProc("LockFileEx")
	procUnlockFileEx = storeKernel32.NewProc("UnlockFileEx")
)

type fileOpLock struct {
	f *os.File
}

func lockOpFile(path string, nonBlocking bool) (*fileOpLock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	flags := uintptr(lockfileExclusiveLock)
	if nonBlocking {
		flags |= lockfileFailImmediately
	}
	var ol syscall.Overlapped
	r1, _, callErr := procLockFileEx.Call(
		uintptr(f.Fd()),
		flags,
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&ol)),
	)
	if r1 == 0 {
		_ = f.Close()
		if nonBlocking && (errors.Is(callErr, syscall.Errno(errorLockViolation)) || errors.Is(callErr, syscall.ERROR_IO_PENDING)) {
			return nil, errLockBusy
		}
		return nil, fmt.Errorf("lock %s: %w", path, callErr)
	}
	return &fileOpLock{f: f}, nil
}

func (l *fileOpLock) Release() {
	if l == nil || l.f == nil {
		return
	}
	var ol syscall.Overlapped
	_, _, _ = procUnlockFileEx.Call(
		uintptr(l.f.Fd()),
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&ol)),
	)
	_ = l.f.Close()
	l.f = nil
}
