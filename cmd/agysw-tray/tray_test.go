//go:build windows

package main

import (
	"testing"
	"unsafe"
)

func TestNotifyIconDataLayoutAndIconCreation(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) == 8 {
		if got := unsafe.Sizeof(notifyIconDataW{}); got != 976 {
			t.Fatalf("notifyIconDataW size = %d, want 976 on amd64", got)
		}
	}
	for _, signedIn := range []bool{false, true} {
		hIcon := createTrayIcon(signedIn)
		if hIcon == 0 {
			t.Fatalf("createTrayIcon(%v) returned 0", signedIn)
		}
		procDestroyIcon.Call(hIcon)
	}
}
