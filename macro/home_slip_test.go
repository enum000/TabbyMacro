//go:build kit

package main

import (
	"errors"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// По дороге со Stump персонаж перед поворотом секунду упирается в стенку. В записи упор не замечен, обойти стенку нельзя:
// макрос делал ресет, хотя дальше по записи всё равно поворот. А если стенка стоит посреди длинного отрезка, дальше идти нечего.
func TestWallBeforeTurn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		turn int     // на какой мс записи поворот
		side float64 // где стенки по бокам
		shut bool
	}{{"перед поворотом", 2900, 200, false}, {"в тупике", 2900, 2, false}, {"посреди отрезка", 9000, 200, true}} {
		s := newSim()
		s.x, s.z = 0, -60
		s.boxes = []rock{{-200, -30, 200, 0, false}, {-c.side - 30, -50, -c.side, -30, false}, {c.side, -50, c.side + 30, -30, false}}
		e := newEngine(s, Store{t.TempDir()})
		r := &Route{ID: "дорога", Name: "Пень", Back: true, Watched: true, Ms: c.turn + 2300,
			Events: []Event{{200, KeyW, true}, {c.turn, KeyW, false}, {c.turn + 100, KeyS, true}, {c.turn + 1100, KeyS, false}, {c.turn + 1200, KeyD, true}, {c.turn + 2200, KeyD, false}}}
		err := e.play(r)
		if c.shut {
			if !errors.Is(err, errStuck) {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		if err != nil || math.Abs(s.x-28) > 6 || math.Abs(s.z+58) > 6 {
			t.Errorf("%s: %v, стоит в %.1f %.1f, а должен в 28 -58: %v", c.name, err, s.x, s.z, e.State().Log)
		}
	}
}

// После полёта из жёлтой пушки персонаж иногда проскакивает за столб улья 6, до угла ещё целый улей. Раньше был ресет.
func TestBehindPillar(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		x, z float64
		at   int
		want bool
	}{{"за столбом", 13, 36.4, stCannon, true}, {"у самого столба", 13, 28, stCannon, true}, {"на дороге к пушке", 13, 36.4, stOut, false}} {
		s := newSim()
		s.boxes = []rock{{42, 0, 60, 60, false}, {14, 30, 60, 60, false}, {-30, 30, 7, 60, false}, {-30, 37, 60, 60, false}}
		s.sight = func() float64 { return min(.9, .08*math.Hypot(s.x-41.9, s.z-29.9)) }
		e := newEngine(s, Store{t.TempDir()})
		road := &Route{ID: "угол", Name: "Улей 1", Hive: 1}
		cornerPicture(t, s, e, road.Name)
		s.x, s.z = c.x, c.z
		e.stage(c.at)
		err := e.inCorner(road, []Key{KeyW, KeyD})
		if got := err == nil && math.Hypot(s.x-41.9, s.z-29.9) < 3; got != c.want {
			t.Errorf("%s: %v, стоит в %.1f %.1f: %v", c.name, err, s.x, s.z, e.State().Log)
		}
	}
}

// cornerPicture снимает угол у пушки, как при записи дороги.
func cornerPicture(t *testing.T, s *sim, e *Engine, road string) {
	t.Helper()
	s.x, s.z = 41.9, 29.9
	size, _ := s.Window()
	img, err := s.Capture(image.Rectangle{Max: size})
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(e.store.dir, cornerShot(road)))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(f, img), f.Close()); err != nil {
		t.Fatal(err)
	}
}

// По дороге от улья к пушке персонажа толкают вперёд, в нишу между столбами ульев: вправо оттуда не выйти, и пары шагов назад
// мало. Раньше макрос ждал там, пока столб отойдёт, и делал ресет.
func TestPushedIntoNiche(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	for name, c := range map[string]struct{ from, niche float64 }{"улей 5": {-32, -20}, "улей 2": {-143, -100}} {
		s := newSim()
		s.boxes = []rock{{42, 0, 60, 60, false}, {c.niche + 25, 30, 60, 60, false}, {-200, 30, c.niche, 60, false}, {-200, 37, 60, 60, false}}
		s.sight = func() float64 { return min(.9, .08*math.Hypot(s.x-41.9, s.z-29.9)) }
		e := newEngine(s, Store{t.TempDir()})
		hive, right := 5, int(1000*(42-c.from)/28)
		if c.from < -100 {
			hive = 2
		}
		r := Route{Name: "Улей " + itoa(hive), Hive: hive, Watched: true, Ms: 2200 + right,
			Events: []Event{{200, KeyW, true}, {1000, KeyW, false}, {1200, KeyD, true}, {1200 + right, KeyW, true}, {1800 + right, KeyW, false}, {1800 + right, KeyD, false}}}
		if _, err := e.store.put(&r, s.Now()); err != nil {
			t.Fatal(err)
		}
		cornerPicture(t, s, e, r.Name)
		s.x, s.z = c.from, 12
		pushed := false
		s.spy = func() {
			if !pushed && s.x > c.niche+4 {
				pushed = true
				s.z += 5
			}
		}
		cfg := e.Config()
		cfg.Hive = hive
		err := e.walkCorner(cfg)
		if err != nil || !pushed || math.Hypot(s.x-41.9, s.z-29.9) > 1.5 {
			t.Errorf("%s: %v, толкнули %v, стоит в %.1f %.1f: %v", name, err, pushed, s.x, s.z, e.State().Log)
		}
	}
}
