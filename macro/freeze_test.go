//go:build kit

package main

import (
	"math"
	"testing"
	"time"
)

// Компьютер замер на секунду с лишним, пока персонаж шёл к пушке: он пробегает мимо, и макрос возвращается, а не ищет пушку там,
// куда его занесло.
func TestFrozenAtCannon(t *testing.T) {
	t.Parallel()
	for _, haste := range []int{0, 5, 10} {
		s := newSim()
		s.haste = func(time.Duration) int { return haste }
		s.x, s.z = 5000, 5000
		s.cx, s.cz, s.reach = 5025, 5000, 6
		frozen := false
		s.lag = func(bool) time.Duration {
			if !frozen && s.x > 5015 {
				frozen = true
				return 1300 * time.Millisecond
			}
			return 0
		}
		s.from = s.now
		e := newEngine(s, Store{t.TempDir()})
		e.pace()
		r := &Route{ID: "поле", Name: "Поле", Watched: true, Ms: 6000, Events: []Event{
			{200, KeyD, true}, {1100, KeyD, false}, {1300, KeyE, true}, {1400, KeyE, false}}}
		at := 0.0
		s.spy = func() {
			if s.down[KeyE] && at == 0 {
				at = s.x - 5000
			}
		}
		err := e.play(r)
		if !frozen || math.Abs(at-.9*base(e)) > 4 {
			t.Errorf("Haste %d: нажал E в %.1f, а пушка в %.1f, %v: %v", haste, at, .9*base(e), err, e.State().Log)
		}
	}
}

func base(e *Engine) float64 { return e.Config().Speed }

// Компьютер замер, пока макрос обходил препятствие или шёл сразу после него: персонаж пробежал лишние 30-60 студов. Макрос
// возвращается. Сбивается он, только если это случилось, пока он скользил вдоль препятствия: сколько он прошёл вперёд, не узнать.
func TestFrozenDodge(t *testing.T) {
	t.Parallel()
	bad, all := 0, 0
	for _, haste := range []int{0, 5, 10} {
		for when := 680; when < 6000; when += 380 {
			s := newSim()
			s.haste = func(time.Duration) int { return haste }
			s.x, s.z = 5000, 5000
			s.boxes = []rock{{4994, 5040, 5005, 5043, false}}
			touched, frozen := time.Time{}, false
			s.lag = func(bool) time.Duration {
				if touched.IsZero() && s.z > 5038 {
					touched = s.now
				}
				if !frozen && !touched.IsZero() && s.now.Sub(touched) > time.Duration(when)*time.Millisecond {
					frozen = true
					return 1300 * time.Millisecond
				}
				return 0
			}
			s.from = s.now
			e := newEngine(s, Store{t.TempDir()})
			e.pace()
			r := &Route{ID: "дорога", Name: "Дорога", Watched: true, Ms: 6400, Events: []Event{
				{200, KeyW, true}, {4200, KeyW, false}, {4200, KeyD, true}, {6200, KeyD, false}}}
			err := e.play(r)
			all++
			dx, dz := s.x-5000-2*base(e), s.z-5000-4*base(e)
			if err != nil || math.Hypot(dx, dz) > 9 {
				bad++
				t.Logf("Haste %d, замер через %d мс: мимо на %.1f %.1f, %v %v", haste, when, dx, dz, err, e.tried)
			}
		}
	}
	if bad > 3 { // раньше 11
		t.Errorf("мимо %d из %d", bad, all)
	}
}
