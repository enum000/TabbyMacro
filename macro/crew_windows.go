package main

import (
	"syscall"
	"time"
	"unsafe"
)

var (
	pCurrentThread = kernel32.NewProc("GetCurrentThread")
	pPriority      = kernel32.NewProc("SetThreadPriority")
	pDiskFree      = kernel32.NewProc("GetDiskFreeSpaceExW")
)

// humble ставит этому потоку приоритет ниже обычного.
func humble() {
	h, _, _ := pCurrentThread.Call()
	pPriority.Call(h, ^uintptr(0)) // THREAD_PRIORITY_BELOW_NORMAL = -1
}

// cpuSpent — сколько времени процессора программа потратила с самого запуска, на всех ядрах вместе.
func cpuSpent() time.Duration {
	var made, gone, kernel, user syscall.Filetime
	if syscall.GetProcessTimes(^syscall.Handle(0), &made, &gone, &kernel, &user) != nil {
		return 0
	}
	ticks := func(f syscall.Filetime) int64 { return int64(f.HighDateTime)<<32 | int64(f.LowDateTime) } // по 100 нс
	return time.Duration(ticks(kernel)+ticks(user)) * 100
}

// freeBytes — сколько места осталось на диске, где лежит dir.
func freeBytes(dir string) (int64, bool) {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0, false
	}
	var free int64
	v, _, _ := pDiskFree.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&free)), 0, 0)
	return free, v != 0
}
