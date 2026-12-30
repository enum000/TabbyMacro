//go:build kit

package main

import (
	"image"
	"image/color"
	"math"
	"strings"
	"testing"
)

// Снимки из игры 25–27 декабря у разных ульев: днём, вечером, под шаром. Камера везде стоит ровно, и макрос её не трогает.
// Если такой снимок повернуть кругом, это видно. Снимок «близко» — из запуска, где посреди экрана было открыто окно пчелы.
func TestFloors(t *testing.T) {
	for _, name := range []string{"улей-день", "улей-шар", "улей-вечер", "улей-сдача", "улей-другой", "улей-близко"} {
		p := loadPlate(t, name)
		back, front := p.floors()
		if near := back < floorSeen && front < floorSeen; near != (name == "улей-близко") {
			t.Errorf("%s: пола сзади %.2f, впереди %.2f", name, back, front)
		} else if near {
			continue
		}
		if back-front < floorAround {
			t.Errorf("%s: камера стоит ровно, а пола сзади %.2f, впереди %.2f", name, back, front)
		}
		if back, front = p.spun(4).floors(); front-back < floorAround {
			t.Errorf("%s, кругом: пола сзади %.2f, впереди %.2f", name, back, front)
		}
	}
}

// После ресета камера бывает повёрнута от улья или стоит вплотную, потому что посреди экрана открыто окно.
func TestFaceHive(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	for name, c := range map[string]struct {
		yaw   float64
		popup bool
		said  string
	}{
		"ровно":      {0, false, ""},
		"от улья":    {math.Pi, false, "Камера смотрела от улья"},
		"окно пчелы": {0, true, "Камеру у улья что-то закрывало"},
		"и то и то":  {math.Pi, true, "Камера смотрела от улья"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, _, e := pineOn(t, w, 4)
			s.tint = func(x, z float64) (color.RGBA, bool) { // голубой пол перед ульями, улей в z = 0
				return color.RGBA{190, 220, 238, 255}, z < -6 && z > -45
			}
			s.askew = func(int) float64 {
				if c.popup {
					s.popup = image.Rect(500, 180, 780, 540)
				}
				return c.yaw
			}
			st := run(t, s, e, func(x State) bool { return x.Cycles >= 1 })
			log := strings.Join(st.Log, "\n")
			if st.Cycles < 1 || s.resets > 1 || !strings.Contains(log, c.said) || c.said == "" && strings.Contains(log, "Камер") {
				t.Errorf("кругов %d, ресетов %d\n%s", st.Cycles, s.resets, log)
			}
		})
	}
}
