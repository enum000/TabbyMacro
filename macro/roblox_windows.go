package main

import (
	"strings"
	"syscall"
	"unsafe"
)

// Некоторые загрузчики Roblox меняют заголовок окна, например на название игры, поэтому окно узнаётся и по программе.

var (
	pWindowPid = user32.NewProc("GetWindowThreadProcessId")
	pImageName = kernel32.NewProc("QueryFullProcessImageNameW")
)

func isPlayer(exe string) bool {
	exe = strings.ToLower(exe[strings.LastIndexByte(exe, '\\')+1:])
	return strings.HasPrefix(exe, "robloxplayer") && !strings.Contains(exe, "installer") && !strings.Contains(exe, "launcher")
}

// fromPlayer: окно открыл сам Roblox.
func fromPlayer(h uintptr) bool {
	var pid uint32
	if pWindowPid.Call(h, uintptr(unsafe.Pointer(&pid))); pid == 0 {
		return false
	}
	p, err := syscall.OpenProcess(0x1000, false, pid) // только узнать, что это за программа
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(p)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if ok, _, _ := pImageName.Call(uintptr(p), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); ok == 0 {
		return false
	}
	return isPlayer(syscall.UTF16ToString(buf[:n]))
}

// Running: Roblox запущен, даже если его окна ещё нет.
func (g *winGame) Running() bool {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(snap)
	var p syscall.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	for err = syscall.Process32First(snap, &p); err == nil; err = syscall.Process32Next(snap, &p) {
		if isPlayer(syscall.UTF16ToString(p.ExeFile[:])) {
			return true
		}
	}
	return false
}
