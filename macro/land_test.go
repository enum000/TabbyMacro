//go:build kit

package main

import (
	"math"
	"testing"
	"time"
)

// После пушки персонажа сносит: рядом он сам доходит до нужного места, а мимо поля ищет его вокруг.
func TestLanding(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	for name, c := range map[string]struct {
		dx, dz  float64
		foreign bool // узор цветов другой: новый сервер
	}{
		"точно":               {0, 0, false},
		"рядом":               {9, -6, false},
		"рядом, новый сервер": {9, -6, true},
		"мимо поля":           {-52, 0, false},
		"мимо поля, новый сервер": {-52, 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.wild = true
			e, err := recorded(t, s, func(d time.Duration) map[Key]bool {
				ms := d.Milliseconds()
				return map[Key]bool{KeyW: ms > 5000 && ms < 5500, KeyE: ms > 2000 && ms < 2100}
			})
			if err != nil {
				t.Fatal(err)
			}
			if c.foreign {
				s.other = func(x, z float64) bool { return math.Abs(x-60) < 45 && math.Abs(z-90) < 45 }
			}
			s.resets, s.bag, s.onField = 0, 0, 0
			var was, moved bool
			s.spy = func() {
				if flying := !s.flying.IsZero(); was && !flying {
					s.x, s.z, moved = s.x+c.dx, s.z+c.dz, true
				} else {
					was = flying
				}
				if moved {
					was = false
				}
			}
			var at spotXY
			st := run(t, s, e, func(x State) bool {
				if x.FieldSec > 1 && at == (spotXY{}) {
					at = spotXY{s.x, s.z}
				}
				return x.FieldSec > 20
			})
			far := math.Hypot(at.x-60, at.y-74)
			t.Logf("начал фармить в %.0f %.0f, ресетов %d, на поле %.0f с", at.x, at.y, s.resets, s.onField.Seconds())
			if st.Error != "" || s.resets > 1 || !s.inField() || !c.foreign && c.dx > -20 && far > 45 {
				t.Errorf("%s %v", st.Error, st.Log)
			}
		})
	}
}
