package main

import (
	"syscall"
	"time"
	"unsafe"
)

// Программа «Тихая ночь» пишет в заголовке своего окна, что ночь включена. Тогда линия дороги и окошки не нужны: на них
// никто не смотрит, а видеокарта перерисовывает их поверх игры каждый кадр. На саму работу макроса это не влияет.
// Когда «Тихая ночь» ещё и закрыла экран чёрным окном, прячется и остров: он тоже лежит поверх всех и светился бы на чёрном.

var (
	nightClass, _ = syscall.UTF16PtrFromString("TihayaNochWindow")
	nightTitle, _ = syscall.UTF16PtrFromString("Тихая ночь включена")
	darkClass, _  = syscall.UTF16PtrFromString("TihayaNochDark")
)

type nightWatch struct {
	on, black bool
	at        time.Time
}

func (w *nightWatch) look() {
	if time.Since(w.at) > time.Second {
		h, _, _ := pFindWindow.Call(uintptr(unsafe.Pointer(nightClass)), uintptr(unsafe.Pointer(nightTitle)))
		d, _, _ := pFindWindow.Call(uintptr(unsafe.Pointer(darkClass)), 0)
		w.on, w.black, w.at = h != 0, d != 0, time.Now()
	}
}

func (w *nightWatch) quiet() bool { w.look(); return w.on }
func (w *nightWatch) dark() bool  { w.look(); return w.black }
