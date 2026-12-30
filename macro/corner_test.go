//go:build kit

package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// После ресета камера смотрит в другую сторону, как 27 декабря в игре. Из чужого места на поле идти нельзя.
func TestCornerAskew(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	for name, yaw := range map[string]float64{"назад": 3.1416, "вбок": 1.5708, "наискосок": 1} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSim()
			e, err := recorded(t, s, walk)
			if err != nil {
				t.Fatal(err)
			}
			run(t, s, e, func(st State) bool { return st.Cycles >= 1 })
			s.resets, s.askew = 0, func(n int) float64 {
				if n == 2 || n == 3 {
					return yaw
				}
				return 0
			}
			from := e.g.Now()
			st := run(t, s, e, func(st State) bool { return st.Cycles >= 4 })
			if st.Error != "" || st.Cycles < 4 || s.resets > 7 {
				t.Errorf("кругов %d, ресетов %d, %s %v", st.Cycles, s.resets, st.Error, st.Log)
			}
			flew(t, e, from.Format("2006-01-02 15:04:05"))
		})
	}
}

// flew: перед каждым выходом к полю угол должен быть похож.
func flew(t *testing.T, e *Engine, from string) {
	b, err := os.ReadFile(filepath.Join(e.store.dir, "журнал.txt"))
	if err != nil {
		t.Fatal(err)
	}
	like := 100
	for _, l := range strings.Split(string(b), "\n") {
		if l < from {
			continue
		}
		if _, tail, ok := strings.Cut(l, "Угол у пушки похож на записанный на "); ok {
			like, _ = strconv.Atoi(strings.TrimSuffix(tail, "%"))
		}
		if strings.Contains(l, "Этап 2 из") {
			if like < 20 {
				t.Errorf("пошёл на поле, хотя угол похож на %d%%", like)
			}
			like = 100
		}
	}
}

// Снимок угла устарел: игра изменилась. Макрос не должен вечно делать ресеты, он проверяет угол полётом и снимает его заново.
func TestCornerOldShot(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	e, err := recorded(t, s, walk)
	if err != nil {
		t.Fatal(err)
	}
	road, _ := e.store.road(1)
	name := filepath.Join(e.store.dir, cornerShot(road.Name))
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 0; y < 720; y += 24 {
		for x := 0; x < 1280; x += 24 {
			v := uint8(60 + dice(x, y, 7)*140)
			draw.Draw(img, image.Rect(x, y, x+24, y+24), &image.Uniform{color.RGBA{v, v, v, 255}}, image.Point{}, draw.Src)
		}
	}
	f, _ := os.Create(name)
	png.Encode(f, img)
	f.Close()
	s.resets = 0
	st := run(t, s, e, func(st State) bool { return st.Cycles >= 4 })
	if st.Error != "" || st.Cycles < 4 || s.resets > 4+viewOld {
		t.Errorf("кругов %d, ресетов %d, %s %v", st.Cycles, s.resets, st.Error, st.Log)
	}
	if _, err := os.Stat(filepath.Join(e.store.dir, "прежний угол у пушки.png")); err != nil {
		t.Error("снимок угла не обновился")
	}
}
