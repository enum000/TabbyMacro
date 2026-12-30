package main

import (
	"errors"
	"os/exec"
	"syscall"
	"unsafe"
)

// Windows шифрует данные ключом учётной записи: файл не открыть ни на другом компьютере, ни другому пользователю.

var (
	crypt32    = syscall.NewLazyDLL("crypt32.dll")
	pProtect   = crypt32.NewProc("CryptProtectData")
	pUnprotect = crypt32.NewProc("CryptUnprotectData")
	pLocalFree = syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree")
)

type blob struct {
	n uint32
	p *byte
}

func seal(f *syscall.LazyProc, b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("пусто")
	}
	in, out := blob{uint32(len(b)), &b[0]}, blob{}
	const quiet = 1 // без окон Windows
	if ok, _, err := f.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, quiet, uintptr(unsafe.Pointer(&out))); ok == 0 {
		return nil, err
	}
	defer pLocalFree.Call(uintptr(unsafe.Pointer(out.p)))
	return append([]byte{}, unsafe.Slice(out.p, out.n)...), nil
}

func protect(b []byte) ([]byte, error)   { return seal(pProtect, b) }
func unprotect(b []byte) ([]byte, error) { return seal(pUnprotect, b) }

func openBrowser(url string) error {
	return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url).Start()
}
