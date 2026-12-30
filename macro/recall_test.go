//go:build kit

package main

import (
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"
)

// taught — игра и макрос, который по этой дороге уже один раз удачно прошёл.
func taught(t *testing.T, r *Route) (*sim, *Engine) {
	t.Helper()
	s := newSim()
	s.wild = true
	s.x, s.z = 5000, 5000
	s.from = s.now
	e := newEngine(s, Store{t.TempDir()})
	e.fixAll = true
	e.pace()
	for range 3 { // со второго раза он знает, что узнаёт землю
		s.x, s.z, s.yaw = 5000, 5000, 0
		if err := e.play(r); err != nil {
			b, _ := os.ReadFile(e.store.dir + "/журнал.txt")
			t.Fatal("учебный проход:", err, s.x-5000, s.z-5000, string(b))
		}
		e.memorize(e.passed[len(e.passed)-1])
	}
	if tr := e.recall(r.ID); tr == nil || len(tr.marks) < 3 {
		t.Fatal("дорога не запомнилась")
	}
	e.traces = nil // дальше память с диска
	s.x, s.z, s.yaw = 5000, 5000, 0
	return s, e
}

// shove сдвигает персонажа, когда он прошёл такую часть пути.
func shove(s *sim, r *Route, part, dx, dz float64) {
	at, path := track(r)
	_ = at
	gone, x, z, done := 0.0, s.x, s.z, false
	s.spy = func() {
		gone += math.Hypot(s.x-x, s.z-z)
		if x, z = s.x, s.z; !done && gone > path*part {
			done = true
			s.x, s.z = s.x+dx, s.z+dz
			x, z = s.x, s.z
		}
	}
}

// pedometer считает, сколько персонаж прошёл на самом деле.
func pedometer(s *sim) func() float64 {
	spy, sum, x, z := s.spy, 0.0, s.x, s.z
	s.spy = func() {
		if d := math.Hypot(s.x-x, s.z-z); d < 3 { // толчок не в счёт
			sum += d
		}
		if spy != nil {
			spy()
		}
		x, z = s.x, s.z
	}
	return func() float64 { return sum }
}

// patches: земля стала другой, прежней она осталась только на такой части мест, кусками по 24 студа.
func patches(same float64) func(x, z float64) bool {
	return func(x, z float64) bool {
		h := (uint32(math.Floor(x/24))*2654435761 ^ uint32(math.Floor(z/24))*2246822519) * 3266489917
		return float64((h^h>>15)%1000) >= same*1000
	}
}

// Второй проход: персонажа толкает, компьютер подвисает, скорость прочиталась неверно, а макрос всё равно приходит.
func TestRecall(t *testing.T) {
	t.Parallel()
	troubles := map[string]func(*sim, *Engine, *Route, *rand.Rand){
		"спокойно": func(*sim, *Engine, *Route, *rand.Rand) {},
		"толчок 5": func(s *sim, _ *Engine, r *Route, rnd *rand.Rand) {
			a := rnd.Float64() * 2 * math.Pi
			shove(s, r, .3, 5*math.Cos(a), 5*math.Sin(a))
		},
		"толчок 8": func(s *sim, _ *Engine, r *Route, rnd *rand.Rand) {
			a := rnd.Float64() * 2 * math.Pi
			shove(s, r, .4, 8*math.Cos(a), 8*math.Sin(a))
		},
		"унесло 20": func(s *sim, _ *Engine, r *Route, rnd *rand.Rand) {
			a := rnd.Float64() * 2 * math.Pi
			shove(s, r, .3, 20*math.Cos(a), 20*math.Sin(a))
		},
		"вперёд по дороге": func(s *sim, _ *Engine, r *Route, rnd *rand.Rand) {
			at, _ := track(r)
			a, b := at[len(at)*4/10], at[len(at)*6/10]
			shove(s, r, .4, b[0]-a[0]+4, b[1]-a[1]-5)
		},
		"назад по дороге": func(s *sim, _ *Engine, r *Route, rnd *rand.Rand) {
			at, _ := track(r)
			a, b := at[len(at)*6/10], at[len(at)*2/10]
			shove(s, r, .6, b[0]-a[0]+4, b[1]-a[1]-5)
		},
		"подвис": func(s *sim, _ *Engine, r *Route, rnd *rand.Rand) {
			n := 0
			s.lag = func(shot bool) time.Duration {
				if n++; n%150 == 60 {
					return 350 * time.Millisecond
				}
				return time.Duration(rnd.IntN(3)) * time.Millisecond
			}
		},
		"спешит": func(s *sim, _ *Engine, _ *Route, _ *rand.Rand) {
			s.haste = func(time.Duration) int { return 0 }
			s.slick = 1.12
		}, // идёт быстрее, чем написано
		"медлит":       func(s *sim, _ *Engine, _ *Route, _ *rand.Rand) { s.slick = .85 },
		"камень":       func(s *sim, _ *Engine, r *Route, rnd *rand.Rand) { stone(s, r, rnd) },
		"узнаёт редко": func(s *sim, _ *Engine, _ *Route, _ *rand.Rand) { s.other = patches(.25) },
		"узнаёт редко и медлит": func(s *sim, _ *Engine, _ *Route, _ *rand.Rand) { s.other, s.slick = patches(.35), .92 },
		"ничего не узнаёт":      func(s *sim, _ *Engine, _ *Route, _ *rand.Rand) { s.other = patches(0) },
		"ровный пол": func(s *sim, _ *Engine, _ *Route, _ *rand.Rand) {
			s.plain = func(x, z float64) bool { return true }
		},
	}
	for _, r := range realRoads(t) {
		if len(flights(r.Events)) > 0 {
			continue
		}
		q := *r
		r := &q
		r.Watched = true
		at, path := track(r)
		end := at[len(at)-1]
		for name, set := range troubles {
			if name == "камень" && r.Hive > 0 && !r.Back { // к пушке макрос препятствия не обходит
				continue
			}
			t.Run(r.ID+" "+name, func(t *testing.T) {
				t.Parallel()
				s, e := taught(t, r)
				set(s, e, r, rand.New(rand.NewPCG(2, uint64(r.Ms))))
				walked := pedometer(s)
				err := e.play(r)
				tr := e.passed[len(e.passed)-1].track
				if errors.Is(err, errStuck) || err == nil && math.Hypot(s.x-5000-end[0], s.z-5000-end[1]) > 9 { // это заметила бы проверка угла или улья
					_, err = e.retrace(r)
				}
				back := 0.0 // сколько прошёл сверх дороги
				if p := walked(); p > path {
					back = p - path
				}
				off := math.Hypot(s.x-5000-end[0], s.z-5000-end[1])
				t.Logf("путь %.0f, мимо на %.1f (%.1f %.1f), поправок %d до %.1f, лишнего пути %.0f", path, off, s.x-5000-end[0], s.z-5000-end[1], tr.fixed, tr.most, back)
				limit, most := 3.5, 220.0
				if strings.HasPrefix(name, "узнаёт") || strings.HasPrefix(name, "ничего") { // где земля чужая, поправиться не по чему
					limit, most = 3.5+path*.08, 220
				}
				if name == "назад по дороге" {
					most = path
				}
				if err != nil || off > limit || back > most {
					b, _ := os.ReadFile(e.store.dir + "/журнал.txt")
					t.Log(string(b))
					t.Errorf("не туда: %.1f, %v", off, err)
				}
			})
		}
	}
}

// С поля персонаж проскакивает в щель за столбом улья, и вид там похож не совсем. Дорога запоминается, когда он встал в угол.
func TestSettled(t *testing.T) {
	t.Parallel()
	_, e := taught(t, &Route{ID: "до угла", Name: firstField, Back: true, Ms: 4000, Events: []Event{{100, KeyW, true}, {3900, KeyW, false}}})
	p := e.passed[len(e.passed)-1]
	for _, c := range []struct {
		before, after float64
		want          bool
	}{{.74, .7, false}, {.74, 1, true}, {.95, 0, true}} {
		e.forget(p.id)
		e.passed, e.likeness = []passed{p}, c.before
		e.proven()
		if c.after > 0 {
			if e.recall(p.id) != nil {
				t.Error("запомнил дорогу, хотя угол под вопросом")
			}
			e.settled(c.after)
		}
		if known := e.recall(p.id) != nil; known != c.want {
			t.Errorf("%+v: запомнил %v", c, known)
		}
	}
}
