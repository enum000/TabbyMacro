//go:build kit

package main

import (
	"fmt"
	"os"
	"testing"
	"time"

	bss "flozmacro/world"
)

// Компьютер подвис в полёте из пушки: парашют раскрылся позже, повороты сбились. Макрос возвращает это рулением.
func TestWorldFlight(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	w := bssWorld(t)
	var road *Route
	for _, r := range realRoads(t) {
		if r.Name == "Pine Tree" && !r.Back && r.Hive == 0 {
			road = r
		}
	}
	fly := func(t *testing.T, at, d time.Duration, walk bool) (bss.Vec, error) {
		s := newSim()
		s.from = s.now
		m := settle(t, s, w, 1)
		m.put(m.corner)
		from, done := time.Time{}, false
		s.lag = func(bool) time.Duration {
			if from.IsZero() && !s.flying.IsZero() {
				from = s.now
			}
			if !done && !from.IsZero() && s.now.Sub(from) > at {
				done = true
				return d
			}
			return 0
		}
		e := newEngine(s, Store{t.TempDir()})
		e.pace()
		err := e.play(road)
		if walk {
			if err == nil {
				err = e.landed(e.Config())
			}
			if !s.inField() {
				t.Errorf("не на поле: %.0f", m.at())
			}
			return m.at(), err
		}
		if err == nil {
			err = e.sleep(3 * time.Second)
		}
		return m.at(), err
	}
	want, err := fly(t, time.Hour, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []time.Duration{100, 200, 300, 400} {
		for at := time.Duration(0); at < 8000; at += 210 {
			t.Run(fmt.Sprintf("%d мс на %d", d, at), func(t *testing.T) {
				t.Parallel()
				if at > 1000 && at < 1400 && d >= 300 { // у самого раскрытия: он теряет столько высоты, что до поля уже не долететь
					if _, err := fly(t, at*time.Millisecond, d*time.Millisecond, true); err != nil {
						t.Error(err)
					}
					return
				}
				got, err := fly(t, at*time.Millisecond, d*time.Millisecond, false)
				if os.Getenv("FLIGHT") != "" {
					t.Logf("мимо на %.0f: %.0f", got.Flat(want), got)
				}
				if err != nil || got.Flat(want) > 25 {
					t.Errorf("приземлился в %.0f, а надо в %.0f, %v", got, want, err)
				}
			})
		}
	}
}
