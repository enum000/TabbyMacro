package main

import (
	"os"
	"testing"
	"time"
)

// Линия появляется над игрой, пока макрос рассказывает, где он, и пропадает, когда он замолчал.
// Нужно окно с заголовком Roblox: TRAIL_LIVE=1 вместе с поддельной игрой.
func TestTrailWindow(t *testing.T) {
	if os.Getenv("TRAIL_LIVE") == "" {
		t.Skip()
	}
	trailBare = true
	a := &App{e: newEngine(newGame(), Store{t.TempDir()})}
	a.runIsland()
	time.Sleep(time.Second)
	w := theIsland.trail
	if w.hwnd == 0 {
		t.Fatal("окна нет")
	}
	t0 := time.Now()
	shown := 0
	for time.Since(t0) < 8*time.Second {
		y := time.Since(t0).Seconds() * 20
		a.e.trail.farm(trailStepAt{time.Now(), 0, y, 0, 20}, trailField{pitch: camPitch, id: w, goal: spotXY{0, y + 20}, r: 2})
		if v, _, _ := user32.NewProc("IsWindowVisible").Call(w.hwnd); v != 0 {
			shown++
		}
		time.Sleep(20 * time.Millisecond)
	}
	a.e.trail.stop()
	time.Sleep(400 * time.Millisecond)
	v, _, _ := user32.NewProc("IsWindowVisible").Call(w.hwnd)
	n := w.frames.Load()
	t.Log("видно", shown, "потом", v, "кадров", n, "на кадр", time.Duration(w.spent.Load()/max(1, n)))
	if shown < 100 || v != 0 {
		t.Fatal("линия не показалась или осталась")
	}
}
