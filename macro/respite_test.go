//go:build kit

package main

import (
	"strings"
	"sync/atomic"
	"testing"
)

// TestRespite: после удачного круга пыльца на поле перестаёт прибавляться. Макрос пережидает и продолжает, а если не вышло ни разу, останавливается.
func TestRespite(t *testing.T) {
	w := bssWorld(t)
	for name, good := range map[string]bool{"путь верный": true, "ни одного круга": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.from, s.sellSec = s.now, 5
			settle(t, s, w, 4)
			e := newEngine(s, Store{t.TempDir()})
			var told atomic.Int32 // записей о том, что пыльца не растёт, с местом на поле
			e.oops = func(x Trouble) {
				if strings.Contains(x.Text, "Пыльца не растёт: было") && strings.Contains(x.Text, "от середины") {
					if told.Add(1) == 1 {
						t.Log(x.Text)
					}
				}
			}
			cfg := e.Config()
			cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", 4, "Mountain Top", 1
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			p, _ := w.Place("field", "Mountain Top")
			var farmed, seen atomic.Bool // круг уже был, передышка уже была
			s.within = func() bool {
				near := s.x-worldR > p.Box[0]-6 && s.x-worldR < p.Box[2]+6
				return near && (seen.Load() || good && !farmed.Load())
			}
			st := run(t, s, e, func(x State) bool {
				farmed.Store(x.Cycles > 0)
				if strings.Contains(strings.Join(x.Log, "\n"), "пробую снова через") {
					seen.Store(true)
				}
				return x.Cycles >= 2
			})
			if good && (st.Cycles < 2 || !seen.Load()) || !good && (st.Error == "" || seen.Load()) {
				t.Errorf("кругов %d, пережидал %v, ошибка %q\n%s", st.Cycles, seen.Load(), st.Error, strings.Join(st.Log, "\n"))
			}
			if told.Load() == 0 {
				t.Error("не записал, что видно, когда пыльца не растёт")
			}
		})
	}
}
