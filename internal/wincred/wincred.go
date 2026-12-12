//go:build windows

package wincred

import (
	"errors"
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

var (
	ErrNotFound   = errors.New("credential not found")
	ErrDataTooBig = errors.New("credential data exceeds Windows Credential Manager 2560-byte limit")
)

const (
	credTypeGeneric         uint32 = 1
	credPersistLocalMachine uint32 = 2
	maxCredentialBlobSize          = 2560
	cryptProtectUIForbidden uint32 = 0x1
)

var (
	advapi32         = syscall.NewLazyDLL("advapi32.dll")
	procCredReadW    = advapi32.NewProc("CredReadW")
	procCredWriteW   = advapi32.NewProc("CredWriteW")
	procCredDeleteW  = advapi32.NewProc("CredDeleteW")
	procCredFree     = advapi32.NewProc("CredFree")
	crypt32          = syscall.NewLazyDLL("crypt32.dll")
	procCryptProtect = crypt32.NewProc("CryptProtectData")
	procCryptUnprot  = crypt32.NewProc("CryptUnprotectData")
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procLocalFree    = kernel32.NewProc("LocalFree")
)

// nativeCredential matches Win32 CREDENTIALW layout on amd64/386/arm64.
type nativeCredential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        syscall.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

type dataBlob struct {
	Size uint32
	Data *byte
}

// Entry represents a generic credential stored in Windows Credential Manager.
type Entry struct {
	TargetName  string
	UserName    string
	Blob        []byte
	LastWritten time.Time
}

// TargetName formats a Go-keyring (zalando/go-keyring) compatible Windows target name.
func TargetName(service, account string) string {
	return service + ":" + account
}

// ReadGeneric reads a CRED_TYPE_GENERIC credential as raw bytes (matching zalando/go-keyring).
func ReadGeneric(target string) (*Entry, error) {
	tPtr, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return nil, fmt.Errorf("invalid target name: %w", err)
	}
	var credPtr *nativeCredential
	r1, _, callErr := procCredReadW.Call(
		uintptr(unsafe.Pointer(tPtr)),
		uintptr(credTypeGeneric),
		0,
		uintptr(unsafe.Pointer(&credPtr)),
	)
	if r1 == 0 {
		if errors.Is(callErr, syscall.ERROR_NOT_FOUND) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("CredReadW(%q): %w", target, callErr)
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(credPtr)))

	blob := make([]byte, credPtr.CredentialBlobSize)
	if credPtr.CredentialBlobSize > 0 && credPtr.CredentialBlob != nil {
		src := unsafe.Slice(credPtr.CredentialBlob, credPtr.CredentialBlobSize)
		copy(blob, src)
	}
	var userName string
	if credPtr.UserName != nil {
		userName = utf16PtrToString(credPtr.UserName)
	}
	return &Entry{
		TargetName:  target,
		UserName:    userName,
		Blob:        blob,
		LastWritten: time.Unix(0, credPtr.LastWritten.Nanoseconds()).UTC(),
	}, nil
}

// WriteGeneric writes raw bytes to a CRED_TYPE_GENERIC credential (matching zalando/go-keyring).
func WriteGeneric(target, username string, blob []byte) error {
	if len(blob) > maxCredentialBlobSize {
		return ErrDataTooBig
	}
	tPtr, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return fmt.Errorf("invalid target name: %w", err)
	}
	uPtr, err := syscall.UTF16PtrFromString(username)
	if err != nil {
		return fmt.Errorf("invalid username: %w", err)
	}
	var blobPtr *byte
	if len(blob) > 0 {
		blobPtr = &blob[0]
	}
	cred := nativeCredential{
		Type:               credTypeGeneric,
		TargetName:         tPtr,
		CredentialBlobSize: uint32(len(blob)),
		CredentialBlob:     blobPtr,
		Persist:            credPersistLocalMachine,
		UserName:           uPtr,
	}
	r1, _, callErr := procCredWriteW.Call(
		uintptr(unsafe.Pointer(&cred)),
		0,
	)
	if r1 == 0 {
		return fmt.Errorf("CredWriteW(%q): %w", target, callErr)
	}
	return nil
}

// DeleteGeneric deletes a CRED_TYPE_GENERIC credential; returns nil if already absent.
func DeleteGeneric(target string) error {
	tPtr, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return fmt.Errorf("invalid target name: %w", err)
	}
	r1, _, callErr := procCredDeleteW.Call(
		uintptr(unsafe.Pointer(tPtr)),
		uintptr(credTypeGeneric),
		0,
	)
	if r1 == 0 {
		if errors.Is(callErr, syscall.ERROR_NOT_FOUND) {
			return nil
		}
		return fmt.Errorf("CredDeleteW(%q): %w", target, callErr)
	}
	return nil
}

// ProtectDPAPI encrypts data using Windows DPAPI scoped to the current Windows user.
func ProtectDPAPI(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, nil
	}
	inBlob := dataBlob{
		Size: uint32(len(plain)),
		Data: &plain[0],
	}
	var outBlob dataBlob
	r1, _, callErr := procCryptProtect.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0, // description
		0, // optional entropy
		0, // reserved
		0, // prompt struct
		uintptr(cryptProtectUIForbidden),
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r1 == 0 {
		return nil, fmt.Errorf("CryptProtectData: %w", callErr)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(outBlob.Data)))

	out := make([]byte, outBlob.Size)
	if outBlob.Size > 0 && outBlob.Data != nil {
		copy(out, unsafe.Slice(outBlob.Data, outBlob.Size))
	}
	return out, nil
}

// UnprotectDPAPI decrypts data previously encrypted by ProtectDPAPI for the current Windows user.
func UnprotectDPAPI(cipher []byte) ([]byte, error) {
	if len(cipher) == 0 {
		return nil, nil
	}
	inBlob := dataBlob{
		Size: uint32(len(cipher)),
		Data: &cipher[0],
	}
	var outBlob dataBlob
	r1, _, callErr := procCryptUnprot.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0, // description out
		0, // optional entropy
		0, // reserved
		0, // prompt struct
		uintptr(cryptProtectUIForbidden),
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r1 == 0 {
		return nil, fmt.Errorf("CryptUnprotectData: %w", callErr)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(outBlob.Data)))

	out := make([]byte, outBlob.Size)
	if outBlob.Size > 0 && outBlob.Data != nil {
		copy(out, unsafe.Slice(outBlob.Data, outBlob.Size))
	}
	return out, nil
}

func utf16PtrToString(p *uint16) string {
	if p == nil {
		return ""
	}
	var chars []uint16
	for ptr := p; *ptr != 0; ptr = (*uint16)(unsafe.Add(unsafe.Pointer(ptr), 2)) {
		chars = append(chars, *ptr)
		if len(chars) > 32768 {
			break
		}
	}
	return syscall.UTF16ToString(chars)
}
