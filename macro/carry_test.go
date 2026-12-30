//go:build kit

package main

import (
	"math"
	"testing"
	"time"
)

// Ресет опустошает рюкзак. Пока пыльца при персонаже, макрос не должен думать, что он погиб, и не должен сдаваться у ульев
// с первого раза.
func TestCarriesHome(t *testing.T) {
	w := drawnWorld(t)
	for name, c := range map[string]struct {
		out  time.Duration // столько персонаж посреди фарма считается вышедшим с поля
		r, a float64       // а настолько его сдвинуло перед поиском улья
		hive int
	}{
		"за краем поля":       {out: 25 * time.Second, hive: 5},
		"у ульев правее ряда": {a: 7, hive: 4},
		"у ульев левее ряда":  {a: -8, hive: 4},
		"проскочил улей":      {r: -70, hive: 5},
		"далеко от ульев":     {a: -60, hive: 5},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.from, s.sellSec = s.now, 5
			m := settle(t, s, w, c.hive)
			e := newEngine(s, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Learn = "off"
			cfg.Hive, cfg.Field, cfg.MaxMin = c.hive, "Pine Tree", 2
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			p, _ := w.Place("field", "Pine Tree")
			began := time.Time{}
			s.within = func() bool {
				at := m.b.At
				in := at.R > p.Box[0]-6 && at.R < p.Box[2]+6 && at.A > p.Box[1]-6 && at.A < p.Box[3]+6 && math.Abs(at.H-p.At.H) < 12
				if in && began.IsZero() {
					began = s.now
				}
				if d := s.now.Sub(began); c.out > 0 && d > 40*time.Second && d < 40*time.Second+c.out {
					return false
				}
				return in
			}
			was, moved, spy := 0, 0, s.spy
			s.spy = func() {
				spy()
				if now := e.st.At; now != was {
					if was = now; now == stHome && (c.r != 0 || c.a != 0) {
						m.b.At.R, m.b.At.A = m.b.At.R+c.r, m.b.At.A+c.a
						moved++
						m.show()
					}
				}
			}
			st := run(t, s, e, func(x State) bool { return x.Cycles >= 3 })
			t.Logf("ресетов %d, сдвинуло %d, сдал рюкзаков %.1f, потерял %.1f, %v", s.resets, moved, s.sold, s.lost, st.Error)
			if st.Error != "" || s.resets > 1 || s.lost > 0 || s.sold < 1 {
				t.Errorf("%v", st.Log)
			}
		})
	}
}
