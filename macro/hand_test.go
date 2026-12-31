package main

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

func (s *sim) Swung() swing {
	defer s.lock()()
	h := s.hand
	s.hand.dx, s.hand.dy = 0, 0
	return h
}

// TestHandCamera: на дороге домой человек повернул камеру мышкой. Прежде макрос шёл дальше наискосок и до улья не доходил.
func TestHandCamera(t *testing.T) {
	w := bssWorld(t)
	p, ok := w.Place("field", "Pepper")
	if !ok {
		t.Skip("на этой карте нет Pepper")
	}
	for _, at := range []float64{-1, .5, 2, 5, 9, 13} { // -1: камеру повернули ещё на поле
		for _, dx := range []int{-300, 40, 125} { // 125 точек — это 45°, как на записи игрока
			t.Run(fmt.Sprintf("%v с, %d", at, dx), func(t *testing.T) {
				t.Parallel()
				s := newSim()
				s.from, s.rounds = s.now, true
				m := settle(t, s, w, 5)
				e := newEngine(s, Store{t.TempDir()})
				cfg := e.Config()
				cfg.Hive, cfg.Field = 5, "Pepper"
				if err := e.SetConfig(cfg); err != nil {
					t.Fatal(err)
				}
				e.stop, e.speed = make(chan struct{}), 28
				if err := e.reset(cfg); err != nil {
					t.Fatal(err)
				}
				if err := e.turn(2); err != nil {
					t.Fatal(err)
				}
				e.fieldYaw = e.yaw
				m.put(p.At)
				s.bag, s.from = 1, s.now
				start, left := s.now, dx
				spy := s.spy
				s.spy = func() { // рука ведёт мышь плавно
					spy()
					if left == 0 || s.now.Sub(start).Seconds() < at {
						return
					}
					d := max(-3, min(3, left))
					left -= d
					s.hand.dx, s.hand.held = s.hand.dx+d, left != 0
					s.yaw += float64(d) * .36 * 1.05 * math.Pi / 180 // чувствительность у руки чуть другая
				}
				if err := e.sleep(100 * time.Millisecond); err != nil {
					t.Fatal(err)
				}
				here, _, err := e.natroHome(cfg, "Pepper")
				if err != nil || !here || left != 0 {
					t.Errorf("дошёл %v, %v; поворот %.0f°", here, err, s.yaw*180/math.Pi)
				}
				if e.hands != 1 {
					t.Errorf("вернул камеру %d раз", e.hands)
				}
			})
		}
	}
}

// TestHandOften: человек то и дело крутит камеру, и на поле тоже. Круги всё равно получаются.
func TestHandOften(t *testing.T) {
	w := bssWorld(t)
	for seed := range 6 {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.from, s.rounds, s.sellSec = s.now, true, 5
			hive := 1 + seed
			settle(t, s, w, hive)
			e := newEngine(s, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", hive, "Pine Tree", 1
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			spy, left, next := s.spy, 0, s.now.Add(40*time.Second)
			s.spy = func() {
				spy()
				if s.now.After(next) && s.flying.IsZero() {
					next = s.now.Add(time.Duration(17+seed) * time.Second)
					left = (next.Nanosecond()/1000%7 - 3) * 60
				}
				if left != 0 {
					d := max(-3, min(3, left))
					left -= d
					s.hand.dx, s.hand.dy, s.hand.held = s.hand.dx+d, s.hand.dy-2, left != 0
					s.yaw += float64(d) * .36 * math.Pi / 180
				}
			}
			st := run(t, s, e, func(x State) bool { return x.Cycles >= 2 })
			log := strings.Join(st.Log, "\n")
			t.Logf("вернул камеру %d раз, улей с первого раза не нашёл %d, ресетов %d", e.hands, strings.Count(log, "Свой улей не нашёл"), s.resets)
			if e.hands == 0 || strings.Contains(log, "Свой улей не нашёл") {
				t.Error(log)
			}
		})
	}
}
