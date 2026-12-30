//go:build kit

package main

import (
	"math"
	"testing"
)

func longBack() *Route {
	ev := []Event{{200, KeyS, true}, {10200, KeyS, false}, {10500, KeyA, true}, {11500, KeyA, false}, {11600, KeyW, true}, {12600, KeyW, false}}
	return &Route{ID: "x", Name: "Сосны", Back: true, Ms: 12800, Events: ev, Watched: true}
}

// Посреди длинного прохода при записи было касание. Макрос не считает его концом прохода и не пропускает остальную дорогу.
func TestTouchIsNotEnd(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(*sim, *Route){
		"чисто":   func(*sim, *Route) {},
		"коридор": func(s *sim, _ *Route) { s.plain = func(_, z float64) bool { return z > 100 && z < 260 } },
		"задержка": func(s *sim, r *Route) { // помеха, которая через две секунды пропала
			r.Walls = []Wall{{0, 2000}}
			s.boxes = []rock{{-200, 200, 200, 210, false}}
			from := s.now
			s.spy = func() {
				if s.now.Sub(from).Seconds() > 6 {
					s.boxes = nil
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSim()
			s.x, s.z = 60, 330
			e := newEngine(s, Store{t.TempDir()})
			e.speed = 28
			r := longBack()
			z := s.z
			set(s, r)
			if err := e.play(r); err != nil {
				t.Fatal(err)
			}
			if name == "задержка" { // сколько простоял, столько и не дошёл, но не больше
				if z-s.z < 160 {
					t.Fatalf("прошёл %.0f", z-s.z)
				}
				return
			}
			if st := e.State(); math.Abs(z-s.z-252) > 12 || st.Stuck != 0 {
				t.Fatalf("прошёл %.0f, застрял %d", z-s.z, st.Stuck)
			}
		})
	}
}

func TestLastPush(t *testing.T) {
	t.Parallel()
	ev := []Event{{0, KeyW, true}, {9000, KeyW, false}, {9100, KeyA, true}, {9900, KeyA, false}, {10000, KeyD, true}, {10100, KeyW, true}, {10900, KeyW, false}, {11000, KeyD, false}}
	r := &Route{Back: true, Events: ev, Ms: 11200}
	if lastPush(r, 0) || lastPush(r, 2) || !lastPush(r, 5) {
		t.Fatal(lastPush(r, 0), lastPush(r, 2), lastPush(r, 5))
	}
}

// Настоящая дорога Pine Tree: касание посреди длинного прохода 0.15.15 запомнила как нужный упор.
func TestTrusted(t *testing.T) {
	t.Parallel()
	r := longBack()
	if got := trusted(r, []Wall{{0, 3000}, {0, 9000}, {2, 11300}}); len(got) != 2 || got[0].Ms != 9000 {
		t.Fatal(got)
	}
}
