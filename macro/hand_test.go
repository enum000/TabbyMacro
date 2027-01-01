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
		for _, dx := range []int{-300, 40, 125, -301, 126} { // 125 точек — это 45°, как на записи игрока
			warp := 1.05 // чувствительность у руки чуть другая
			if dx == -301 || dx == 126 {
				if warp = 2.1; at < 0 { // Windows ускорил мышь; пока не пошёл, сверять ещё не с чем
					continue
				}
			}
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
					s.yaw += float64(d) * .36 * warp * math.Pi / 180
				}
				if err := e.sleep(100 * time.Millisecond); err != nil {
					t.Fatal(err)
				}
				e.vigil = vigil{on: true, view: e.yaw, sure: true}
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

// TestHandReset: человек крутит камеру, пока макрос делает ресет. Игра сама ставит её ровно, когда персонаж появляется, и прежде макрос
// после этого ещё раз возвращал её на столько же: камера смотрела от улья, и дорога к пушке уходила в другую сторону.
func TestHandReset(t *testing.T) {
	w := bssWorld(t)
	for _, away := range []bool{false, true} { // ресет у самого улья и вдали от него
		for _, at := range []float64{.5, 2, 4, 5, 5.7, 6.5, 7.5} {
			for _, dx := range []int{125, 500} { // четверть и половина круга
				t.Run(fmt.Sprint(away, at, dx), func(t *testing.T) {
					t.Parallel()
					s := newSim()
					s.from, s.rounds = s.now, true
					m := settle(t, s, w, 3)
					e := newEngine(s, Store{t.TempDir()})
					cfg := e.Config()
					cfg.Hive, cfg.Field = 3, "Pepper"
					if err := e.SetConfig(cfg); err != nil {
						t.Fatal(err)
					}
					e.stop, e.speed = make(chan struct{}), 28
					if err := e.reset(cfg); err != nil {
						t.Fatal(err)
					}
					if p, ok := w.Place("field", "Dandelion"); away && ok {
						m.put(p.At)
					}
					start, left := s.now, dx
					spy := s.spy
					s.spy = func() {
						spy()
						if left == 0 || s.now.Sub(start).Seconds() < at {
							return
						}
						d := min(12, left)
						left -= d
						s.hand.dx, s.hand.held = s.hand.dx+d, left != 0
						s.yaw += float64(d) * .36 * math.Pi / 180
					}
					if err := e.reset(cfg); err != nil {
						t.Fatal(err)
					}
					for left != 0 {
						if err := e.sleep(100 * time.Millisecond); err != nil {
							t.Fatal(err)
						}
					}
					if err := e.sleep(time.Second); err != nil {
						t.Fatal(err)
					}
					if off := math.Remainder(s.yaw, 2*math.Pi) * 180 / math.Pi; math.Abs(off) > 3 {
						t.Errorf("камера смотрит в сторону на %.0f°: %v", off, e.State().Log)
					}
				})
			}
		}
	}
}

// TestHandWarped: Windows ускоряет мышь, и тем же числом точек камеру назад не вернуть. Макрос сверяется с землёй.
func TestHandWarped(t *testing.T) {
	w := bssWorld(t)
	for _, k := range []float64{.5, 1.7, 2.6} {
		for _, dx := range []int{-300, 125, 380} {
			t.Run(fmt.Sprintf("%v, %d", k, dx), func(t *testing.T) {
				t.Parallel()
				s := newSim()
				s.from, s.sellSec = s.now, 5
				settle(t, s, w, 4)
				e := newEngine(s, Store{t.TempDir()})
				cfg := e.Config()
				cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", 4, "Mountain Top", 1
				if err := e.SetConfig(cfg); err != nil {
					t.Fatal(err)
				}
				left, spy := dx, s.spy
				var out time.Time
				s.spy = func() { // только что пошёл от улья
					if spy != nil {
						spy()
					}
					if out.IsZero() && s.resets > 0 && s.down[KeyW] {
						out = s.now
					}
					if left == 0 || out.IsZero() || s.now.Sub(out) < 200*time.Millisecond {
						return
					}
					d := max(-3, min(3, left))
					left -= d
					s.hand.dx, s.hand.held = s.hand.dx+d, left != 0
					s.yaw += float64(d) * .36 * k * math.Pi / 180
				}
				st := run(t, s, e, func(x State) bool { return strings.Contains(strings.Join(x.Log, ""), "Фармлю") || s.resets >= 4 })
				log := strings.Join(st.Log, "\n")
				if !strings.Contains(log, "Фармлю") || left != 0 || strings.Contains(log, "Пушку не нашёл") || strings.Contains(log, "Пошёл не к улью") {
					t.Errorf("кругов %d, ресетов %d, осталось %d\n%s", st.Cycles, s.resets, left, log)
				}
			})
		}
	}
}
