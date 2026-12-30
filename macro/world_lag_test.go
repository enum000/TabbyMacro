//go:build kit

package main

import (
	"fmt"
	"testing"
	"time"

	bss "flozmacro/world"
)

// Игра тормозит, и персонаж несколько секунд еле идёт. Макрос видит по земле, что прошёл меньше, и проходит этот кусок ещё раз.
// Дорогу он идёт впервые, так что узнать место по памяти ещё не может.
func TestGameLags(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	w := bssWorld(t)
	var back *Route
	for _, r := range realRoads(t) {
		if r.Name == "Pine Tree" && r.Back && r.Hive == 0 {
			back = r
		}
	}
	for _, at := range []float64{-560, -480, -400, -330, -250, -150, -120} { // где это случилось
		for _, haste := range []int{0, 6} {
			t.Run(fmt.Sprintf("%.0f, Haste %d", at, haste), func(t *testing.T) {
				t.Parallel()
				s := newSim()
				s.wild = true
				s.from = s.now
				s.haste = func(time.Duration) int { return haste }
				m := settle(t, s, w, 1)
				spy, done := s.spy, false
				s.spy = func() {
					spy()
					if !done && m.b.At.A > at && m.b.At.A < at+10 {
						done, s.drag = true, s.now.Add(2500*time.Millisecond)
					}
				}
				e := newEngine(s, Store{t.TempDir()})
				m.put(bss.Vec{R: 174, A: -609, H: 64})
				done = false
				if err := e.play(back); err != nil {
					t.Fatal(err)
				}
				if to := m.at(); !done || to.Flat(m.corner) > 6 {
					t.Errorf("тормозила: %v, пришёл в %.1f", done, to)
				}
			})
		}
	}
}
