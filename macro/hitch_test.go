//go:build kit

package main

import (
	"math"
	"testing"
	"time"
)

// Компьютер запинается на полсекунды, и почти всё это время персонаж стоит, а клавиши нажаты. Так было в игре 27 декабря у
// Rose: за три запинки запись ушла вперёд на 30 студов. Макрос видит это по земле и доходит, чего не прошёл.
func TestHitches(t *testing.T) {
	t.Parallel()
	for _, keys := range [][]Key{{KeyW}, {KeyA}, {KeyW, KeyA}, {KeyS, KeyD}} {
		for seed := range 6 {
			s := newSim()
			s.wild = true
			s.x, s.z = 5000, 5000
			s.from = s.now
			next, many := s.now.Add(time.Duration(900+150*seed)*time.Millisecond), 0
			s.lag = func(shot bool) time.Duration {
				if !shot || many == 3 || s.now.Before(next) {
					return 0
				}
				many++
				d := 520*time.Millisecond + time.Duration(seed*30)*time.Millisecond
				next = s.now.Add(d + 420*time.Millisecond)
				s.drag = s.now.Add(d)
				return d
			}
			e := newEngine(s, Store{t.TempDir()})
			e.pace()
			r := &Route{ID: "дорога", Name: "Дорога", Watched: true, Ms: 5200}
			for _, at := range []int{200, 5200} {
				for _, k := range keys {
					r.Events = append(r.Events, Event{at, k, at == 200})
				}
			}
			err := e.play(r)
			dx, dy := way(keys)
			n := math.Hypot(dx, dy)
			x, z := s.x-5000-dx/n*5*base(e), s.z-5000-dy/n*5*base(e)
			if err != nil || many < 3 || math.Hypot(x, z) > 8 {
				t.Errorf("%v %d: мимо на %.1f %.1f, запинок %d, %v", keys, seed, x, z, many, err)
			}
		}
	}
}
