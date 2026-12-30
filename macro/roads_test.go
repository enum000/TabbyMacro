//go:build kit

package main

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// realRoads — дороги, записанные в настоящей игре.
func realRoads(t *testing.T) (out []*Route) {
	files, _ := filepath.Glob("testdata/roads/*.json")
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		r := new(Route)
		if err := json.Unmarshal(b, r); err != nil {
			t.Fatal(f, err)
		}
		out = append(out, r)
	}
	if len(out) < 20 {
		t.Fatal("дорог мало:", len(out))
	}
	return out
}

// track — где человек был через каждую мс записи, вправо и вперёд от начала.
func track(r *Route) (at [][2]float64, path float64) {
	down, last, x, z := map[Key]bool{}, 0, 0.0, 0.0
	for _, ev := range append(r.Events[:len(r.Events):len(r.Events)], Event{Ms: r.Ms}) {
		dx, dz := way(new(Engine).walkKeys(func(k Key) bool { return down[k] }))
		for ; last < ev.Ms; last++ {
			v := paceAt(r.Haste, float64(last), 28) / 1000
			x, z = x+dx*v, z+dz*v
			path += math.Hypot(dx, dz) * v
			at = append(at, [2]float64{x, z})
		}
		down[ev.Key] = ev.Down
	}
	return
}

// stone кладёт на дорогу камень.
func stone(s *sim, r *Route, rnd *rand.Rand) {
	at, _ := track(r)
	for range 100 {
		p := at[len(at)/8+rnd.IntN(len(at)*5/8)]
		far := math.Hypot(p[0], p[1]) > 15
		w, h := 1.5+rnd.Float64()*4, 1+rnd.Float64()*3
		dx, dz := (rnd.Float64()-.5)*w, (rnd.Float64()-.5)*h
		b := rock{5000 + p[0] + dx - w, 5000 + p[1] + dz - h, 5000 + p[0] + dx + w, 5000 + p[1] + dz + h, rnd.IntN(4) == 0}
		if end := at[len(at)-1]; far && math.Hypot(end[0]-p[0], end[1]-p[1]) > 25 {
			s.boxes = []rock{b}
			return
		}
	}
}

// jumpy: Haste меняется каждые полторы секунды, а меню со скоростью отстаёт на late.
func jumpy(late time.Duration) func(*sim, *rand.Rand) {
	return func(s *sim, rnd *rand.Rand) {
		var list [200]int
		for i := range list {
			list[i] = rnd.IntN(11)
			if rnd.IntN(3) == 0 {
				list[i] = 0
			}
		}
		s.menuLag = late
		s.haste = func(d time.Duration) int { return list[int(d/(1500*time.Millisecond))%len(list)] }
	}
}

var stones = map[string]func(s *sim, rnd *rand.Rand){
	"камень":         func(*sim, *rand.Rand) {},
	"камень и Haste": jumpy(200 * time.Millisecond),
	"помеха": func(s *sim, _ *rand.Rand) { // стоит на дороге две секунды и пропадает
		from := time.Time{}
		s.spy = func() {
			if from.IsZero() && s.bumps > 0 {
				from = s.now
			}
			if !from.IsZero() && s.now.Sub(from) > 2*time.Second {
				s.boxes = nil
			}
		}
	},
	"камень 2": func(s *sim, rnd *rand.Rand) { rnd.Uint64N(7) },
	"камень 3": func(s *sim, rnd *rand.Rand) { rnd.Uint64N(7); rnd.Uint64N(9) },
}

var weathers = map[string]func(s *sim, rnd *rand.Rand){
	"обычно":       func(*sim, *rand.Rand) {},
	"ровный пол":   func(s *sim, _ *rand.Rand) { s.plain = func(x, z float64) bool { return true } },
	"гладко":       func(s *sim, _ *rand.Rand) { s.dull = true },
	"Haste 3":      func(s *sim, _ *rand.Rand) { s.haste = func(time.Duration) int { return 3 } },
	"Haste 10":     func(s *sim, _ *rand.Rand) { s.haste = func(time.Duration) int { return 10 } },
	"Haste скачет": jumpy(0),
	"меню 200 мс":  jumpy(200 * time.Millisecond),
	"меню 350 мс":  jumpy(350 * time.Millisecond),
	"лаги": func(s *sim, rnd *rand.Rand) {
		s.lag = func(shot bool) time.Duration {
			switch {
			case rnd.IntN(400) == 0:
				return 250 * time.Millisecond
			case shot:
				return time.Duration(15+rnd.IntN(20)) * time.Millisecond
			}
			return time.Duration(rnd.IntN(3)) * time.Millisecond
		}
	},
}

// drive проводит макрос по дороге и говорит, насколько он пришёл не туда.
func drive(t *testing.T, r *Route, set func(*sim, *rand.Rand), rocks bool) {
	s := newSim()
	s.x, s.z = 5000, 5000
	rnd := rand.New(rand.NewPCG(1, uint64(r.Ms)))
	set(s, rnd)
	if rocks {
		stone(s, r, rnd)
	}
	s.from = s.now
	e := newEngine(s, Store{t.TempDir()})
	e.pace()
	err := e.play(r)
	at, path := track(r)
	end := at[len(at)-1]
	dx, dz := s.x-5000-end[0], s.z-5000-end[1]
	t.Logf("мимо на %.1f", math.Hypot(dx, dz))
	limit := 4.0 // угол в конце дороги прощает и больше
	if rocks || s.lag != nil {
		limit = 9
	}
	if off := math.Hypot(dx, dz); err != nil || off > limit {
		t.Errorf("путь %.0f, мимо на %.1f %.1f, застрял %d, %v %v", path, dx, dz, e.State().Stuck, err, s.boxes)
	}
}

// Все настоящие дороги при любой скорости приводят туда же, куда пришёл человек.
func TestRealRoads(t *testing.T) {
	t.Parallel()
	for _, r := range realRoads(t) {
		if len(flights(r.Events)) > 0 { // полёт в симуляции не такой, как в игре
			continue
		}
		for name, w := range weathers {
			t.Run(r.ID+" "+name, func(t *testing.T) { t.Parallel(); drive(t, r, w, false) })
		}
		if r.Hive > 0 && !r.Back { // к пушке макрос препятствия не обходит
			continue
		}
		r := *r
		r.Watched = true
		for name, w := range stones {
			t.Run(r.ID+" "+name, func(t *testing.T) { t.Parallel(); drive(t, &r, w, true) })
		}
	}
}

// С поля к пушке, оттуда к улью: даже если макрос вышел с поля не с того места, у пушки он встаёт ровно в угол,
// а не в щель за столбом, и к улью приходит точно.
func TestHomeThroughCorner(t *testing.T) {
	t.Parallel()
	roads := realRoads(t)
	for _, back := range roads {
		if back.Hive > 0 || !back.Back || len(flights(back.Events)) > 0 {
			continue
		}
		for _, home := range roads {
			if home.Hive == 0 || !home.Back {
				continue
			}
			t.Run(back.ID+" "+home.ID, func(t *testing.T) {
				t.Parallel()
				rnd := rand.New(rand.NewPCG(uint64(back.Ms), uint64(home.Ms)))
				s := newSim()
				jumpy(200*time.Millisecond)(s, rnd)
				at, _ := track(back)
				end := at[len(at)-1]
				cx, cz := 5000.0, 5000.0 // угол у пушки; дальше вперёд столб, между ним и стенкой щель
				s.boxes = []rock{{cx, cz - 40, cx + 20, cz + 30, false}, {cx - 250, cz, cx - .5, cz + 30, false}, {cx - .5, cz + 3.5, cx, cz + 30, false}}
				s.x, s.z = cx-end[0]-3+rnd.Float64()*6, cz-end[1]-4+rnd.Float64()*6
				s.from = s.now
				e := newEngine(s, Store{t.TempDir()})
				e.pace()
				if err := e.play(back); err != nil {
					t.Fatal(err)
				}
				if err := e.squeeze(sides(back.Events, 0), 1500*time.Millisecond); err != nil {
					t.Fatal(err)
				}
				hx, hz := s.x, s.z
				if err := e.slipOut(); err != nil {
					t.Fatal(err)
				}
				if s.x < cx-1.5 || s.z > cz || s.z < cz-1.5 {
					t.Errorf("не в углу: был в %.1f %.1f, стал в %.1f %.1f", hx-cx, hz-cz, s.x-cx, s.z-cz)
				}
				s.boxes = s.boxes[:1]
				if err := e.play(home); err != nil {
					t.Fatal(err)
				}
				to, _ := track(home)
				want := to[len(to)-1]
				if dx, dz := s.x-cx-want[0], s.z-cz-want[1]; math.Hypot(dx, dz) > 7 { // столько макрос находит сам, ища подсказку улья
					t.Errorf("у улья мимо на %.1f %.1f", dx, dz)
				}
			})
		}
	}
}
