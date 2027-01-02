package main

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"
)

// Рисунок не выводит персонажа за край поля. До 0.23.14 на Mountain Top, Dandelion и Blue Flower он четверть времени ходил там, где
// пыльцы нет, и макрос считал, что персонаж погиб.
func TestInField(t *testing.T) {
	w := bssWorld(t)
	for i, field := range []string{"Sunflower", "Dandelion", "Mushroom", "Blue Flower", "Spider", "Strawberry", "Bamboo", "Pumpkin", "Pine Tree", "Rose"} {
		for _, lag := range []bool{false, true} {
			if lag && field == "Blue Flower" { // поле узкое, и с лагами мимо него промахивается уже посадка
				continue
			}
			name := field
			if lag {
				name += " лаги"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				s := newSim()
				s.from, s.sellSec = s.now, 5
				if lag {
					weathers["лаги"](s, rand.New(rand.NewPCG(7, uint64(i))))
				}
				m := settle(t, s, w, 4)
				e := newEngine(s, Store{t.TempDir()})
				e.finder = func(snap) ([]token, error) { return nil, nil }
				e.finderNow, e.finderRest = true, 200*time.Millisecond
				cfg := e.Config()
				cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", 4, field, 1
				if err := e.SetConfig(cfg); err != nil {
					t.Fatal(err)
				}
				p, _ := w.Place("field", field)
				past := func() float64 {
					a := m.b.At
					return max(p.Box[0]-a.R, a.R-p.Box[2], p.Box[1]-a.A, a.A-p.Box[3])
				}
				s.within = func() bool { return past() < 6 && math.Abs(m.b.At.H-p.At.H) < 12 }
				n, out, far, last := 0, 0, 0., 0
				st := run(t, s, e, func(x State) bool {
					if x.FieldSec > 1 && x.FieldSec != last {
						last = x.FieldSec
						s.mu.Lock()
						d := past()
						s.mu.Unlock()
						n++
						out += btoi(d > 3)
						far = max(far, d)
					}
					return x.Cycles >= 1
				})
				t.Logf("%d с, вне поля %d, дальше всего %.0f", n, out, far)
				if st.Error != "" || n < 10 || out*20 > n {
					t.Errorf("на поле %d с, из них за краем %d, дальше всего %.0f студов, ошибка %q", n, out, far, st.Error)
				}
			})
		}
	}
}
