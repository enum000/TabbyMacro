//go:build kit

package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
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
		prop  bool
		said  string
	}{
		"ровно":       {0, false, false, ""},
		"от улья":     {math.Pi, false, false, "Камера смотрела от улья"},
		"окно пчелы":  {0, true, false, "Камеру у улья что-то закрывало"},
		"и то и то":   {math.Pi, true, false, "Камера смотрела от улья"},
		"подпёр улей": {math.Pi, false, true, "Камера смотрела от улья"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, _, e := pineOn(t, w, 4)
			s.tint = func(x, z float64) (color.RGBA, bool) { // голубой пол перед ульями, улей в z = 0
				return color.RGBA{190, 220, 238, 255}, z < -6 && z > -45
			}
			s.prop = c.prop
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

// TestWrongWay: после ресета камера смотрит от улья, а пол у улья такой, что по нему этого не видно. Макрос замечает, что стенки впереди нет.
func TestWrongWay(t *testing.T) {
	w := bssWorld(t)
	for hive := 1; hive <= 6; hive++ {
		for _, yaw := range []float64{0, math.Pi} {
			for _, fast := range []float64{.75, 1} {
				t.Run(fmt.Sprint(hive, yaw != 0, fast), func(t *testing.T) {
					t.Parallel()
					s := newSim()
					s.from, s.sellSec = s.now, 5
					m := settle(t, s, w, hive)
					m.fast = fast
					s.askew = func(int) float64 { return yaw }
					e := newEngine(s, Store{t.TempDir()})
					cfg := e.Config()
					cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", hive, "Mountain Top", 1
					if err := e.SetConfig(cfg); err != nil {
						t.Fatal(err)
					}
					st := run(t, s, e, func(x State) bool { return x.Cycles >= 1 || s.resets >= 3 })
					log := strings.Join(st.Log, "\n")
					if strings.Contains(log, "Пушку не нашёл") || strings.Contains(log, "Пошёл не к улью") != (yaw != 0) {
						t.Errorf("кругов %d, ресетов %d\n%s", st.Cycles, s.resets, log)
					}
				})
			}
		}
	}
}

// Снимки игроков у улья, сильно уменьшенные: красная и розовая площадка, камера на улей, от улья и вплотную.
func TestVista(t *testing.T) {
	for name, want := range map[string]int{"на-1": 1, "на-2": 1, "от-1": -1, "от-2": -1, "близко": 0} {
		f, err := os.Open("testdata/vista/" + name + ".png")
		if err != nil {
			t.Fatal(err)
		}
		m, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(m.Bounds())
		draw.Draw(img, img.Rect, m, m.Bounds().Min, draw.Src)
		if way, up, low := vista(img); way != want {
			t.Errorf("%s: %d, пола вверху %.2f, внизу %.2f", name, way, up, low)
		} else {
			t.Logf("%s: вверху %.2f, внизу %.2f", name, up, low)
		}
		for y, h := 0, img.Rect.Dy(); y < h/2; y++ { // та же картинка вверх ногами говорит обратное
			for x := range img.Rect.Dx() {
				a, b := img.RGBAAt(x, y), img.RGBAAt(x, h-1-y)
				img.SetRGBA(x, y, b)
				img.SetRGBA(x, h-1-y, a)
			}
		}
		if way, up, low := vista(img); way != -want {
			t.Errorf("%s, наоборот: %d, пола вверху %.2f, внизу %.2f", name, way, up, low)
		}
	}
}

// TestFaceHivePad: площадка улья большая и цветная, пола вокруг персонажа не видно, и раньше макрос уходил к магазину, пока не замечал,
// что стенки впереди нет. Теперь он видит это по всему экрану ещё у улья и не уходит совсем. Так каждый ресет, а не только первый.
func TestFaceHivePad(t *testing.T) {
	w := bssWorld(t)
	for hive := 1; hive <= 6; hive++ {
		for name, yaw := range map[string]func(int) float64{
			"ровно": func(int) float64 { return 0 }, "от улья": func(int) float64 { return math.Pi },
			"через раз": func(n int) float64 { return float64(n%2) * math.Pi },
		} {
			t.Run(fmt.Sprint(hive, name), func(t *testing.T) {
				t.Parallel()
				s := newSim()
				s.from, s.sellSec = s.now, 5
				settle(t, s, w, hive)
				s.askew = yaw
				floor := func(pad float64) func(x, z float64) (color.RGBA, bool) {
					return func(x, z float64) (color.RGBA, bool) { // улей в z = 0
						if z > -pad || z < -70 {
							return color.RGBA{240, 130, 200, 255}, z <= 0 && z > -70
						}
						return color.RGBA{190, 220, 238, 255}, true
					}
				}
				s.tint, s.vista = floor(28), floor(12)
				e := newEngine(s, Store{t.TempDir()})
				cfg := e.Config()
				cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", hive, "Mountain Top", 1
				if err := e.SetConfig(cfg); err != nil {
					t.Fatal(err)
				}
				st := run(t, s, e, func(x State) bool {
					return strings.Count(strings.Join(x.Log, ""), "Фармлю") >= 3 || s.resets >= 5
				})
				log := strings.Join(st.Log, "\n")
				if strings.Count(log, "Фармлю") < 3 || strings.Contains(log, "Пушку не нашёл") || strings.Contains(log, "Пошёл не к улью") ||
					strings.Contains(log, "повернул её обратно") != (name != "ровно") {
					t.Errorf("кругов %d, ресетов %d\n%s", st.Cycles, s.resets, log)
				}
			})
		}
	}
}

// TestNoFalseTurn: у улья по полу видно, что камера стоит верно, но до стенки за ульем персонаж не дошёл: его оттолкнули назад. 1 января
// макрос в таком случае развернул верную камеру кругом.
func TestNoFalseTurn(t *testing.T) {
	w := bssWorld(t)
	for _, seen := range []bool{true, false} {
		s := newSim()
		s.from = s.now
		m := settle(t, s, w, 3)
		s.vista = func(x, z float64) (color.RGBA, bool) {
			return color.RGBA{190, 220, 238, 255}, seen && z < -12 && z > -70
		}
		e := newEngine(s, Store{t.TempDir()})
		cfg := e.Config()
		cfg.Hive = 3
		if err := e.SetConfig(cfg); err != nil {
			t.Fatal(err)
		}
		e.stop, e.speed = make(chan struct{}), 28
		if err := e.reset(cfg); err != nil {
			t.Fatal(err)
		}
		at := m.b.At
		at.A -= 30
		m.put(at)
		was := s.yaw
		if err := (&natroWalk{e: e, at: s.now}).toWall(); err != nil {
			t.Fatal(err)
		}
		if turned := math.Abs(s.yaw-was) > 1; turned == seen {
			t.Errorf("пол виден %v, повернул %v: %s", seen, turned, e.facing)
		}
	}
}
