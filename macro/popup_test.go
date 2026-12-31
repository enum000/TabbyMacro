//go:build kit

package main

import (
	"image"
	"image/draw"
	"path/filepath"
	"testing"
	"time"
)

// Окно «The trade was canceled» с настоящего кадра находится, а на остальных кадрах его нет.
func TestPopupSeen(t *testing.T) {
	pic := load(t, "signs/canceled.png")
	for _, size := range []image.Point{{1920, 1351}, {1280, 720}} {
		img := image.NewRGBA(image.Rectangle{Max: size})
		c := size.Div(2)
		draw.Draw(img, image.Rect(c.X-330, c.Y-185, c.X+330, c.Y+165), pic, pic.Bounds().Min, draw.Src)
		p, ok := popupOK(img.SubImage(popupArea(size, 125)).(*image.RGBA), 125)
		if !ok || abs(p.X-c.X) > 3 || abs(p.Y-c.Y-67) > 6 {
			t.Errorf("%v: %v %v", size, p.Sub(c), ok)
		}
	}
	n := 0
	for _, dir := range []string{"testdata/*.png", "testdata/*/*.png"} {
		files, _ := filepath.Glob(dir)
		for _, f := range files {
			if filepath.Base(f) == "canceled.png" {
				continue
			}
			img := pngFile(t, f)
			b := img.Bounds()
			if b.Dx() < 640 || b.Dy() < 400 {
				continue
			}
			full := image.NewRGBA(image.Rectangle{Max: b.Size()})
			draw.Draw(full, full.Bounds(), img, b.Min, draw.Src)
			n++
			for _, pct := range []int{100, 125} {
				if p, ok := popupOK(full.SubImage(popupArea(b.Size(), pct)).(*image.RGBA), pct); ok {
					t.Errorf("%s: нашёл окно, которого нет: %v", f, p)
				}
			}
		}
	}
	t.Logf("кадров без окна: %d", n)
}

// Окно выскочило у улья посреди сдачи или на дороге домой: макрос закрывает его сам и сдаёт пыльцу без лишнего ресета.
func TestPopupClosed(t *testing.T) {
	w := drawnWorld(t)
	for name, at := range map[string]time.Duration{"до запуска": 0, "на поле": 88 * time.Second, "на поле позже": 97 * time.Second, "перед уходом": 100 * time.Second, "у улья": -1} {
		s := newSim()
		s.from, s.sellSec = s.now, 12
		settle(t, s, w, 5)
		pic, done := load(t, "signs/canceled.png"), false
		spy := s.spy
		s.spy = func() {
			if spy != nil {
				spy()
			}
			if !done && (at >= 0 && s.now.Sub(s.from) >= at || at < 0 && s.making) {
				done, s.notice = true, pic
			}
		}
		e := newEngine(s, Store{t.TempDir()})
		cfg := e.Config()
		cfg.Learn = "off"
		cfg.Hive, cfg.Field, cfg.MaxMin = 5, "Pine Tree", 2
		if err := e.SetConfig(cfg); err != nil {
			t.Fatal(err)
		}
		st := run(t, s, e, func(x State) bool { return x.Cycles >= 2 })
		t.Logf("%s: ресетов %d, окно закрыто: %v, %v", name, s.resets, s.notice == nil, st.Error)
		if st.Error != "" || !done || s.notice != nil || s.resets > 1 {
			t.Errorf("%v", st.Log)
		}
	}
}
