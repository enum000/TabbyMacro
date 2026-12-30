//go:build kit

package main

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// roadStore — все настоящие дороги в одной папке, как у настоящего пользователя.
func roadStore(t *testing.T) Store {
	s := Store{t.TempDir()}
	files, _ := filepath.Glob("testdata/roads/*.json")
	os.MkdirAll(s.routeDir(), 0o755)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(s.routeDir(), filepath.Base(f)), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// Обход всегда проходит мимо зон, и каждый его кусок можно пройти клавишами.
func TestDetour(t *testing.T) {
	rnd := rand.New(rand.NewPCG(3, 4))
	n := 0
	for range 3000 {
		var blocks []plot
		for range 1 + rnd.IntN(5) {
			x, y := rnd.Float64()*60-30, rnd.Float64()*60-30
			blocks = append(blocks, plot{x, y, x + 3 + rnd.Float64()*20, y + 3 + rnd.Float64()*20})
		}
		a, b := spotXY{rnd.Float64()*100 - 50, -45}, spotXY{rnd.Float64()*100 - 50, 55}
		path, ok := detour(a, b, blocks)
		if !ok {
			continue
		}
		n++
		sum := 0.0
		for _, p := range path {
			if !openWay(a, p, blocks) {
				t.Fatalf("%v: путь %v идёт через зону", blocks, path)
			}
			d := p.sub(a)
			if x, y := math.Abs(d.x), math.Abs(d.y); x > .35 && y > .35 && math.Abs(x-y) > .5 {
				t.Fatalf("кусок %v не в восемь сторон", d)
			}
			sum, a = sum+p.far(a), p
		}
		if a != b || sum > 400 {
			t.Fatalf("не туда: %v, длина %.0f", path, sum)
		}
	}
	if n < 2700 {
		t.Fatal("обходов мало:", n)
	}
}

// Дорога проходит через зону: макрос обходит её и приходит туда же, куда и без неё.
func TestZoneOnRoads(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	store := roadStore(t)
	var tried atomic.Int64
	t.Cleanup(func() {
		if n := tried.Load(); n < 45 {
			t.Error("зон на дорогах мало:", n)
		}
	})
	for _, r := range realRoads(t) {
		if r.Hive > 0 && !r.Back {
			continue
		}
		at, _ := track(r)
		for seed := range uint64(9) {
			rnd := rand.New(rand.NewPCG(seed, uint64(r.Ms)))
			s := newSim()
			s.x, s.z, s.from = 5000, 5000, s.now
			e := newEngine(s, store)
			e.zones.path = filepath.Join(t.TempDir(), "зоны.json")
			m := e.mapRoad(r, nil)
			if m == nil || len(flights(r.Events)) > 0 {
				break
			}
			ms := float64(r.Ms) * (.1 + .7*rnd.Float64())
			on, _ := m.place(ms)
			w, h := 2+rnd.Float64()*8, 2+rnd.Float64()*8
			on = on.add(spotXY{(rnd.Float64() - .5) * w, (rnd.Float64() - .5) * h})
			z, err := e.zones.add(Zone{X0: on.x - w, Y0: on.y - h, X1: on.x + w, Y1: on.y + h})
			if err != nil {
				continue
			}
			walls, _ := e.roadKnown(r)
			list, _ := skirts(r, m, walls, []Zone{z})
			if len(list) == 0 {
				continue
			}
			tried.Add(1)
			off := list[0].off
			for name, w := range map[string]func(*sim){
				"обычно":  func(*sim) {},
				"Haste 5": func(s *sim) { s.haste = func(time.Duration) int { return 5 } },
				"гладко":  func(s *sim) { s.dull = true },
				"камень": func(s *sim) { // сбоку от зоны что-то стоит
					p := rotated(spotXY{z.X0 - 4, z.plot().mid().y}.sub(off), -m.turn)
					s.boxes = []rock{{5000 + p.x - 3, 5000 + p.y - 3, 5000 + p.x + 3, 5000 + p.y + 3, false}}
				},
			} {
				t.Run(fmt.Sprint(r.ID, " ", name, " ", seed), func(t *testing.T) {
					t.Parallel()
					s := newSim()
					s.x, s.z, s.from = 5000, 5000, s.now
					w(s)
					inside := 0
					block := z.plot().shift(off.times(-1))
					s.spy = func() {
						if block.has(rotated(spotXY{s.x - 5000, s.z - 5000}, m.turn)) {
							inside++
						}
					}
					e := newEngine(s, store)
					e.zones.path = filepath.Join(t.TempDir(), "зоны.json")
					e.zones.add(z)
					e.pace()
					err := e.play(r)
					limit, most := 5.0, 0
					if len(s.boxes) > 0 { // у камня место известно хуже
						limit, most = 9, 100
					}
					end := at[len(at)-1]
					dx, dz := s.x-5000-end[0], s.z-5000-end[1]
					if far := math.Hypot(dx, dz); err != nil || far > limit || inside > most {
						t.Errorf("%s %s %s, зона %d (%v): мимо на %.1f %.1f, в зоне %d, %v %v", r.ID, r.Name, name, seed, z, dx, dz, inside, err, e.State().Log)
					}
				})
			}
		}
	}
}

func TestZoneBook(t *testing.T) {
	b := zoneBook{path: filepath.Join(t.TempDir(), "зоны.json")}
	for _, z := range []Zone{{X0: -5, Y0: -5, X1: 5, Y1: 5}, {X0: 100, Y0: 100, X1: 101, Y1: 120}, {X0: -130, Y0: -25, X1: -120, Y1: -10}, {X0: 100, X1: math.NaN(), Y0: 100, Y1: 120}, {X0: 100, X1: 400, Y0: 100, Y1: 120}} {
		if _, err := b.add(z); err == nil {
			t.Error("такую зону нельзя:", z)
		}
	}
	z, err := b.add(Zone{X0: 120, Y0: -520, X1: 100, Y1: -540})
	if err != nil || z.X0 != 100 || z.Y1 != -520 {
		t.Fatal(z, err)
	}
	b = zoneBook{path: b.path}
	if l, _ := b.list(); len(l) != 1 || l[0] != z {
		t.Fatal(l)
	}
	if b.remove(z.ID); len(b.data.Zones) != 0 {
		t.Fatal(b.data)
	}
}
