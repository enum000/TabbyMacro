package main

import (
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// Игру ищут сразу несколько потоков, и у одного из них есть своё окно. Спрашивать у него заголовок нельзя:
// ответить он сможет, только когда сам дождётся поиска, и программа замрёт.
func TestFindWithOwnWindow(t *testing.T) {
	g, ready, seen := newGame().(*winGame), make(chan bool), make(chan int, 1)
	go func() {
		runtime.LockOSThread()
		name, _ := syscall.UTF16PtrFromString("STATIC")
		text, _ := syscall.UTF16PtrFromString(title)
		h, _, _ := pCreateWindow.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(text)), 0x10CF0000, 0, 0, 200, 200, 0, 0, 0, 0)
		ready <- h != 0
		n := 0
		for end := time.Now().Add(4 * time.Second); time.Now().Before(end); n++ {
			g.Where()
			var msg winMsg
			for {
				if v, _, _ := user32.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1); v == 0 {
					break
				}
				pDispatch.Call(uintptr(unsafe.Pointer(&msg)))
			}
		}
		seen <- n
	}()
	if !<-ready {
		t.Skip("нет экрана")
	}
	go func() {
		for {
			g.Where()
		}
	}()
	select {
	case n := <-seen:
		t.Log("кругов", n)
	case <-time.After(10 * time.Second):
		t.Fatal("поиск игры замер")
	}
}
