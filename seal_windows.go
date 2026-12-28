package main

import (
	"errors"
	"syscall"
	"unsafe"
)

// sealed says whether saved passwords are encrypted. Windows ties them to the
// signed-in Windows account (DPAPI).
const sealed = true

var (
	crypt32   = syscall.NewLazyDLL("crypt32.dll")
	protect   = crypt32.NewProc("CryptProtectData")
	unprotect = crypt32.NewProc("CryptUnprotectData")
	localFree = syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree")
)

type blob struct {
	n uint32
	p *byte
}

func dpapi(f *syscall.LazyProc, b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("nothing to protect")
	}
	in, out := blob{uint32(len(b)), &b[0]}, blob{}
	const noUI = 1
	r, _, err := f.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, noUI, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, err
	}
	defer localFree.Call(uintptr(unsafe.Pointer(out.p)))
	return append([]byte{}, unsafe.Slice(out.p, out.n)...), nil
}

func seal(b []byte) ([]byte, error)   { return dpapi(protect, b) }
func unseal(b []byte) ([]byte, error) { return dpapi(unprotect, b) }
