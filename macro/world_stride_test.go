//go:build kit

package main

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
	"time"

	bss "flozmacro/world"
)

// Слабый компьютер снимает экран долго, а персонаж в это время идёт. Короткий шаг всё равно выходит таким, как надо.
func TestStrideOnSlowComputer(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	for slow, most := range map[int][2]float64{0: {.4, 1}, 15: {1.5, 3}, 40: {2.8, 6}} { // мс на снимок: в среднем и хуже всего
		for _, haste := range []int{0, 7} {
			t.Run(fmt.Sprintf("%d мс, Haste %d", slow, haste), func(t *testing.T) {
				t.Parallel()
				s := newSim()
				s.wild = true
				s.from = s.now
				s.haste = func(time.Duration) int { return haste }
				m := settle(t, s, w, 1)
				rnd := rand.New(rand.NewPCG(1, 2))
				s.lag = func(shot bool) time.Duration {
					if shot && slow > 0 {
						return time.Duration(rnd.IntN(2*slow)) * time.Millisecond
					}
					return 0
				}
				e := newEngine(s, Store{t.TempDir()})
				e.pace()
				for _, want := range []float64{1.3, 3, 5, 9, 14} {
					worst, sum := 0.0, 0.0
					for n := range 20 {
						m.put(bss.Vec{R: -80 + float64(n), A: -40})
						e.sleep(200 * time.Millisecond)
						from := m.at().R
						if _, err := e.stride([]Key{KeyD}, want, false); err != nil {
							t.Fatal(err)
						}
						d := m.at().R - from - want
						worst, sum = max(worst, math.Abs(d)), sum+d
					}
					if math.Abs(sum/20) > most[0] || worst > most[1] {
						t.Errorf("шаг %.1f: лишнего в среднем %.1f, хуже всего %.1f", want, sum/20, worst)
					}
				}
			})
		}
	}
}
