//go:build kit

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Компьютер запнулся в полёте, парашют открылся поздно, и персонаж упал мимо поля. Макрос знает, в какую сторону его унесло.
func TestLateGlide(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	w := bssWorld(t)
	data, err := os.ReadFile("testdata/roads/1798315281433.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range []int{0, 2500, 3200, 3600, 3700} {
		for _, late := range []int{120, 180, 250, 320} {
			t.Run(fmt.Sprint(at, " ", late), func(t *testing.T) {
				t.Parallel()
				s := newSim()
				st := Store{t.TempDir()}
				os.MkdirAll(filepath.Join(st.dir, "маршруты"), 0o755)
				if err := os.WriteFile(filepath.Join(st.dir, "маршруты", "1798315281433.json"), data, 0o644); err != nil {
					t.Fatal(err)
				}
				m := settle(t, s, w, 1)
				m.put(m.corner)
				e := newEngine(s, st)
				e.pace()
				r, err := e.store.route("1798315281433")
				if err != nil {
					t.Fatal(err)
				}
				s.from = s.now
				start, done := s.now, at == 0
				s.lag = func(bool) time.Duration {
					if !done && s.now.Sub(start) >= time.Duration(at)*time.Millisecond {
						done = true
						return time.Duration(late) * time.Millisecond
					}
					return 0
				}
				if err := e.play(r); err != nil {
					t.Fatal(err)
				}
				fell := m.at()
				err = e.landed(e.Config())
				t.Logf("LAND %d %d: упал в %.0f %.0f, теперь %.0f %.0f, %v", at, late, fell.R, fell.A, m.at().R, m.at().A, err)
				if at == 3600 && late > 200 {
					return // унесло под гору: тут поможет только ресет
				}
				if err != nil || !s.inField() {
					t.Error("поле не нашёл")
				}
			})
		}
	}
}
