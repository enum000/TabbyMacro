//go:build kit

package main

import (
	"os"
	"testing"
	"time"
	"unsafe"
)

// Значок в трее: встаёт, возвращается после перезапуска проводника, а «Выключить полностью» останавливает фарм и просит программу
// закрыться. Нужен рабочий стол с треем: TRAY_LIVE=1.
func TestTray(t *testing.T) {
	if os.Getenv("TRAY_LIVE") == "" {
		t.Skip()
	}
	if s := unsafe.Sizeof(trayData{}); s != 976 {
		t.Fatal("NOTIFYICONDATAW другого размера:", s)
	}
	a := &App{e: newEngine(newGame(), Store{t.TempDir()}), quit: make(chan struct{}, 1)}
	a.runTray()
	time.Sleep(3 * time.Second)
	if theTray == nil || !theTray.on {
		t.Fatal("значка нет")
	}
	pPostMessage.Call(theTray.hwnd, theTray.created, 0, 0)
	time.Sleep(time.Second)
	if !theTray.on {
		t.Fatal("после перезапуска проводника значок не вернулся")
	}
	if err := a.e.begin("run", func() error {
		for {
			if err := a.e.sleep(20 * time.Millisecond); err != nil {
				return err
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second)
	if theTray.tip != title+": работает" {
		t.Fatal("подпись:", theTray.tip)
	}
	if os.Getenv("TRAY_LIVE") == "hand" { // меню открывает и нажимает человек или xdotool
		select {
		case <-a.quit:
		case <-time.After(40 * time.Second):
			t.Fatal("не дождался «Выключить полностью»")
		}
	} else {
		go a.shutDown()
		<-a.quit
	}
	a.e.Stop()
	a.e.Wait()
	a.trayGone()
	if s := a.e.State().Mode; s != "idle" {
		t.Fatal("макрос не остановился:", s)
	}
}
