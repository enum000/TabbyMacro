package main

import (
	"syscall"
	"testing"
	"unsafe"
)

func TestQuietNight(t *testing.T) {
	if (&nightWatch{}).quiet() {
		t.Skip("«Тихая ночь» и правда включена")
	}
	c := wndClass{proc: syscall.NewCallback(func(h, m, w, l uintptr) uintptr { r, _, _ := pDefProc.Call(h, m, w, l); return r }), name: nightClass}
	c.size = uint32(unsafe.Sizeof(c))
	pRegisterClass.Call(uintptr(unsafe.Pointer(&c)))
	off, _ := syscall.UTF16PtrFromString("Тихая ночь")
	for title, want := range map[*uint16]bool{off: false, nightTitle: true} {
		h, _, _ := pCreateWindow.Call(0, uintptr(unsafe.Pointer(nightClass)), uintptr(unsafe.Pointer(title)), 0, 0, 0, 10, 10, 0, 0, 0, 0)
		if h == 0 {
			t.Fatal("окно не открылось")
		}
		if got := (&nightWatch{}).quiet(); got != want {
			t.Errorf("ночь %v, а должна быть %v", got, want)
		}
		user32.NewProc("DestroyWindow").Call(h)
	}
	c.name = darkClass
	pRegisterClass.Call(uintptr(unsafe.Pointer(&c)))
	if (&nightWatch{}).dark() {
		t.Error("экран не чёрный")
	}
	h, _, _ := pCreateWindow.Call(0, uintptr(unsafe.Pointer(darkClass)), 0, 0, 0, 0, 10, 10, 0, 0, 0, 0)
	defer user32.NewProc("DestroyWindow").Call(h)
	if !(&nightWatch{}).dark() {
		t.Error("не заметил чёрный экран")
	}
}
