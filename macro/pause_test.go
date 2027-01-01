//go:build kit

package main

import (
	"fmt"
	"math"
	"testing"
	"time"
)

// На паузе персонаж стоит, клавиши отпущены, а время поля не идёт; потом фарм продолжается.
func TestPause(t *testing.T) {
	s, e := newSim(), (*Engine)(nil)
	e = newEngine(s, Store{t.TempDir()})
	s.x, s.z = 60, 90
	e.stop = make(chan struct{})
	e.st.Mode = "run"
	cfg := e.cfg
	cfg.PerField = map[string]FieldSet{"Rose": {Min: 2, Pattern: "diamonds"}}
	cfg.Sprinkler, cfg.Tokens, cfg.BagFull, cfg.Balloon = 0, false, 100, "never"
	e.cfg = cfg
	s.sellSec, s.instant = 20, true
	start, stood := s.Now(), time.Duration(0)
	e.g = &pauser{sim: s, t: t, e: e, start: start, stood: &stood}
	if err := e.farm(cfg, "Rose"); err != nil {
		t.Fatal(err)
	}
	total := s.Now().Sub(start)
	if stood < 50*time.Second {
		t.Fatal("не стоял на паузе", stood)
	}
	if on := total - stood; on < 118*time.Second || on > 125*time.Second {
		t.Error("на поле был", on, "вместо двух минут")
	}
	if !s.inField() {
		t.Error("ушёл с поля", s.x, s.z)
	}
}

type pauser struct {
	*sim
	t     *testing.T
	e     *Engine
	start time.Time
	stood *time.Duration
	n     int
}

func (p *pauser) Sleep(d time.Duration) {
	at := p.sim.Now().Sub(p.start)
	if p.n == 0 && at > 20*time.Second || p.n == 1 && at > 80*time.Second {
		p.n++
		p.e.Pause()
	}
	st := p.e.State()
	x, z := p.sim.x, p.sim.z
	p.sim.Sleep(d)
	if st.Phase == "pause" {
		*p.stood += d
		if p.sim.x != x || p.sim.z != z || p.sim.Pressed(MouseL) {
			p.t.Error("на паузе двигается")
		}
	}
}

// away открывает поверх игры другое окно. Windows отпускает клавиши игры, когда она теряет фокус.
func away(s *sim, d time.Duration) {
	s.unfocusedTill = s.now.Add(d)
	for k := range s.down {
		s.down[k] = false
	}
}

// Другое окно открывают каждые полминуты в любом месте круга, кроме полёта: ни одного лишнего ресета.
func TestAwayAnywhere(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	for _, first := range []int{3, 4, 7, 11, 13, 17, 24} {
		t.Run(fmt.Sprint(first), func(t *testing.T) {
			t.Parallel()
			n := 0
			defer func() {
				if n < 10 {
					t.Error("окон было всего", n)
				}
			}()
			circlesWith(t, w, 4, "", func(s *sim) {
				next, spy := s.now.Add(time.Duration(first)*time.Second), s.spy
				s.spy = func() {
					spy()
					if s.now.After(next) && s.flying.IsZero() && s.resets > 0 {
						next = s.now.Add(29 * time.Second)
						n++
						away(s, 5*time.Second)
					}
				}
			})
		})
	}
}

// Поверх игры открыли другое окно: макрос ждёт и продолжает с того же места, а не начинает круг с ресета.
func TestAway(t *testing.T) {
	t.Parallel()
	r := &Route{ID: "9", Watched: true, Back: true, Hive: 1, Haste: []Pace{{Speed: 28}}, Ms: 9000, Events: []Event{
		{0, KeyW, true}, {3000, KeyD, true}, {3500, KeyW, false}, {6000, KeyD, false}}}
	at, _ := track(r)
	want := at[len(at)-1]
	for _, when := range []time.Duration{900, 2990, 3200, 4000, 5950} {
		for _, long := range []time.Duration{2, 20, 90} {
			s := newSim()
			s.x, s.z, s.from = 5000, 5000, s.now
			start, left := s.now, false
			s.spy = func() {
				if !left && s.now.Sub(start) > when*time.Millisecond {
					left = true
					away(s, long*time.Second)
				}
			}
			e := newEngine(s, Store{t.TempDir()})
			e.pace()
			err := e.play(r)
			off := math.Hypot(s.x-5000-want[0], s.z-5000-want[1])
			if long > 60 {
				if err != errFocus {
					t.Errorf("%d мс, %d с: надо начать заново, а тут %v", when, long, err)
				}
			} else if err != nil || off > 3 {
				t.Errorf("%d мс, %d с: мимо на %.1f, %v %s", when, long, off, err, e.State().Log)
			}
			if s.typedAway > 0 || len(e.held) > 0 {
				t.Errorf("%d мс, %d с: в чужое окно ушло %d, осталось нажато %v", when, long, s.typedAway, e.held)
			}
		}
	}

	s := newSim()
	s.x, s.z = 60, 90
	s.sellSec, s.instant = 20, true
	e := newEngine(s, Store{t.TempDir()})
	cfg := e.cfg
	cfg.PerField = map[string]FieldSet{"Rose": {Min: 1, Pattern: "diamonds"}}
	cfg.Sprinkler, cfg.Tokens, cfg.BagFull, cfg.Balloon = 0, false, 100, "never"
	e.cfg = cfg
	start, n := s.now, 0
	s.spy = func() {
		if n < 3 && s.now.Sub(start) > time.Duration(10+30*n)*time.Second {
			n++
			away(s, 9*time.Second)
		}
	}
	if err := e.farm(cfg, "Rose"); err != nil {
		t.Fatal(err)
	}
	if on := s.now.Sub(start) - 27*time.Second; n != 3 || on < 57*time.Second || on > 66*time.Second || !s.inField() {
		t.Errorf("ушёл с поля или не досчитал время: %v, окон %d, на поле %v", on, n, s.inField())
	}
}
