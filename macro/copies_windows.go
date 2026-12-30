package main

import (
	"os"
	"strings"
	"syscall"
	"unsafe"
)

const oldTitle = "Floz Macro" // так программа называлась до 0.12.0

// closeCopies закрывает другие запущенные версии этой же программы.
func closeCopies() {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer syscall.CloseHandle(snap)
	var p syscall.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	for err = syscall.Process32First(snap, &p); err == nil; err = syscall.Process32Next(snap, &p) {
		name := strings.ToLower(syscall.UTF16ToString(p.ExeFile[:]))
		if int(p.ProcessID) == os.Getpid() || !strings.HasPrefix(name, "tabbymacro") && !strings.HasPrefix(name, "flozmacro") {
			continue
		}
		if h, err := syscall.OpenProcess(syscall.PROCESS_TERMINATE, false, p.ProcessID); err == nil {
			syscall.TerminateProcess(h, 0)
			syscall.CloseHandle(h)
		}
	}
}

var (
	pPostMessage = user32.NewProc("PostMessageW")
	closeCB      = syscall.NewCallback(func(h, _ uintptr) uintptr {
		if !strings.HasPrefix(winText(pGetClass, h), "Chrome_WidgetWin") {
			return 1
		}
		if t := winText(pGetText, h); t == title || t == oldTitle {
			pPostMessage.Call(h, 0x0010, 0, 0) // WM_CLOSE
		}
		return 1
	})
)

// closeWindows закрывает окна меню: заголовок у них ровно такой, вкладки обычного браузера не подходят.
func closeWindows() { pEnumWindows.Call(closeCB, 0) }
